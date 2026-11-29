package ai

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	shared "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider/providertest"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

func TestLiteLLMJSONSchemaAndMedia(t *testing.T) {
	for _, tc := range []struct{ name, mime, part, input, response string }{
		{"voucher PDF", "application/pdf", "file", "%PDF-fixture", `{"category":"transit","title":"Rail","booking_ref":"ABC","start_at":"2026-12-01T08:00:00+09:00","end_at":null,"place_name_local":"東京駅","seat_info":"3A","cost_amount":1250,"cost_currency":"JPY"}`},
		{"voucher image", "image/png", "image_url", "PNG-fixture", `{"category":"transit","title":"Rail","booking_ref":"ABC","start_at":"2026-12-01T08:00:00+09:00","end_at":null,"place_name_local":"東京駅","seat_info":"3A","cost_amount":1250,"cost_currency":"JPY"}`},
		{"photo", "image/jpeg", "image_url", "JPEG-fixture", `{"scene":"food","tags":["음식","食事"],"caption":"식사","score":0.95}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.Method != "POST" || r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer fixture" || r.Header.Get("Content-Type") != "application/json" {
					t.Error("LiteLLM request")
				}
				var in struct {
					Model    string
					Messages []struct {
						Role    string
						Content json.RawMessage
					}
					ResponseFormat struct {
						Type   string
						Schema struct {
							Name   string
							Strict bool
							Schema map[string]any
						} `json:"json_schema"`
					} `json:"response_format"`
				}
				if json.NewDecoder(r.Body).Decode(&in) != nil || len(in.Messages) != 2 {
					t.Error("messages")
					return
				}
				var content []contentPart
				if json.Unmarshal(in.Messages[1].Content, &content) != nil || len(content) != 1 || content[0].Type != tc.part {
					t.Error("media part")
					return
				}
				part := content[0]
				if tc.part == "file" && !strings.HasPrefix(part.File["file_data"], "data:application/pdf;base64,") {
					t.Error("PDF file data")
				}
				if tc.part == "image_url" && !strings.HasPrefix(part.ImageURL["url"], "data:"+tc.mime+";base64,") {
					t.Error("image data")
				}
				schema := in.ResponseFormat.Schema
				if in.Model != DefaultLiteLLMModel || in.ResponseFormat.Type != "json_schema" || !schema.Strict || schema.Name == "" || schema.Schema["additionalProperties"] != false {
					t.Error("structured output")
				}
				body := map[string]any{"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]string{"content": tc.response}}}}
				if err := json.NewEncoder(w).Encode(body); err != nil {
					t.Error(err)
				}
			}))
			defer server.Close()
			cache := shared.Cache{Repository: &providertest.Repository{}}
			cfg := LiteLLMConfig{HTTP: shared.HTTP{BaseURL: server.URL}, APIKey: "fixture", CacheTTL: time.Minute}
			for i := 0; i < 2; i++ {
				doc := ports.Document{MIMEType: tc.mime, Body: strings.NewReader(tc.input)}
				if tc.name == "photo" {
					a, err := NewLiteLLMVisionAdapter(cfg, cache)
					if err != nil {
						t.Fatal(err)
					}
					out, err := a.AnalyzePhoto(context.Background(), doc)
					if err != nil || out.Scene != "food" || len(out.Tags) != 2 || out.Score != 0.95 {
						t.Fatalf("photo %#v %v", out, err)
					}
				} else {
					a, err := NewLiteLLMVoucherAdapter(cfg, cache)
					if err != nil {
						t.Fatal(err)
					}
					out, err := a.ParseTravelVoucher(context.Background(), doc)
					if err != nil || out.Title != "Rail" || out.Category != domain.CategoryTransit || *out.BookingRef != "ABC" ||
						*out.CostAmount != 125000 || *out.Details.(*domain.TransitDetails).SeatInfo != "3A" {
						t.Fatalf("voucher %#v %v", out, err)
					}
				}
			}
			if calls.Load() != 1 {
				t.Fatalf("cached calls %d", calls.Load())
			}
		})
	}
}

func TestLiteLLMProviderErrors(t *testing.T) {
	quota := providertest.Fixture(t, "litellm-5.json")
	for _, tc := range []struct {
		status int
		want   error
	}{{401, shared.ErrUnavailable}, {429, shared.ErrRateLimited}, {503, shared.ErrUnavailable}} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(tc.status); providertest.Write(w, quota) }))
		a, err := NewLiteLLMVisionAdapter(LiteLLMConfig{HTTP: shared.HTTP{BaseURL: server.URL}, APIKey: "fixture"}, shared.Cache{})
		if err != nil {
			server.Close()
			t.Fatal(err)
		}
		_, err = a.AnalyzePhoto(context.Background(), ports.Document{MIMEType: "image/png", Body: strings.NewReader("fixture")})
		server.Close()
		if !errors.Is(err, tc.want) {
			t.Errorf("status %d: %v", tc.status, err)
		}
	}
}

func TestUIEmbedClipImageTextAndDimensions(t *testing.T) {
	for _, dims := range []int{1024, 768} {
		var calls atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			var body map[string]json.RawMessage
			if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&body) != nil {
				t.Error("embedding request")
				return
			}
			switch r.URL.Path {
			case "/embed/image":
				var images []map[string]string
				if json.Unmarshal(body["images"], &images) != nil || len(images) != 1 || images[0]["url"] != "https://assets.example.test/allowed/p.jpg?signature=fixture" {
					t.Error("image URL or shape")
				}
			case "/embed/text":
				if string(body["slot"]) != `"img"` || string(body["kind"]) != `"query"` || string(body["texts"]) != `["도쿄"]` {
					t.Error("text CLIP slot")
				}
			default:
				t.Error("embedding path")
			}
			vector := make([]float32, dims)
			vector[0] = 0.5
			if err := json.NewEncoder(w).Encode(map[string]any{"model": clipModel, "dimensions": dims, "embeddings": [][]float32{vector}, "errors": []any{}}); err != nil {
				t.Error(err)
			}
		}))
		a, err := NewUIEmbedClipAdapter(UIEmbedClipConfig{HTTP: shared.HTTP{BaseURL: server.URL}, AllowedURLPrefixes: []string{"https://assets.example.test/allowed/"}}, shared.Cache{})
		if err != nil {
			server.Close()
			t.Fatal(err)
		}
		text, txtErr := a.EmbedTextVector(t.Context(), "도쿄")
		image, imgErr := a.EmbedImageURL(t.Context(), "https://assets.example.test/allowed/p.jpg?signature=fixture")
		switch dims {
		case 1024:
			if txtErr != nil || imgErr != nil || text[0] != 0.5 || image[0] != 0.5 {
				t.Fatalf("embedding errors: %v, %v", txtErr, imgErr)
			}
			if len(domain.Embedding{}) == EmbeddingDimension {
				if out, err := a.EmbedText(t.Context(), "도쿄"); err != nil || out[0] != 0.5 {
					t.Fatalf("embedding port: %v", err)
				}
			}
		case 768:
			if !errors.Is(txtErr, shared.ErrUnavailable) || !errors.Is(imgErr, shared.ErrUnavailable) {
				t.Fatalf("bad dimensions accepted %v %v", txtErr, imgErr)
			}
		}
		before := calls.Load()
		for _, bad := range []string{"https://assets.example.test.evil/allowed/a", "https://assets.example.test:9999/allowed/a",
			"https://assets.example.test/allowed/../a", "https://assets.example.test/allowed/%2E%2E/a", "https://assets.example.test/allowed/%252e%252e/a", "https://assets.example.test/allowedness/a"} {
			if _, err := a.EmbedImageURL(t.Context(), bad); !errors.Is(err, domain.ErrValidation) {
				t.Errorf("URL allowlist accepted %s", bad)
			}
		}
		server.Close()
		if calls.Load() != before {
			t.Fatal("disallowed URL made a request")
		}
	}
}

type albumFormat struct{}

func (albumFormat) Params(r ports.AlbumCurationRequest) (map[string]any, error) {
	return map[string]any{"trip_id": r.TripID.String(), "photos": len(r.Photos)}, nil
}
func (albumFormat) Result(r json.RawMessage, _ []json.RawMessage) (ports.AlbumCurationResult, error) {
	var out struct {
		IDs []domain.ID `json:"highlight_ids"`
	}
	err := json.Unmarshal(r, &out)
	return ports.AlbumCurationResult{HighlightIDs: out.IDs}, err
}

func TestColabJobSubmissionAndPolling(t *testing.T) {
	id, err := domain.ParseID("01890a82-0d79-7000-8000-000000000001")
	if err != nil {
		t.Fatal(err)
	}
	var gets atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "POST" && r.URL.Path == "/v1/jobs":
			var body struct {
				Type   string `json:"job_type"`
				Params map[string]any
			}
			if json.NewDecoder(r.Body).Decode(&body) != nil || body.Type != "fixture-album" || body.Params["trip_id"] != id.String() || body.Params["photos"] != float64(1) {
				t.Error("job submit schema")
			}
			w.WriteHeader(http.StatusAccepted)
			providertest.Write(w, []byte(`{"job_id":"fixture-job","job_type":"fixture-album","status":"queued"}`))
		case r.Method == "GET" && r.URL.Path == "/v1/jobs/fixture-job":
			if gets.Add(1) == 1 {
				providertest.Write(w, []byte(`{"job_id":"fixture-job","job_type":"fixture-album","status":"running","result":null}`))
				return
			}
			providertest.Write(w, []byte(`{"job_id":"fixture-job","job_type":"fixture-album","status":"succeeded","result":{"highlight_ids":["`+id.String()+`"]},"artifacts":[]}`))
		default:
			t.Error("unexpected Colab request")
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	a, err := NewColabBatchAdapter(ColabBatchConfig{HTTP: shared.HTTP{BaseURL: server.URL}, JobType: "fixture-album", Format: albumFormat{}, CacheTTL: time.Minute},
		shared.Cache{Repository: &providertest.Repository{}})
	if err != nil {
		t.Fatal(err)
	}
	job, err := a.SubmitAlbumCuration(t.Context(), ports.AlbumCurationRequest{TripID: id, Photos: []ports.CurationPhoto{{MediaID: id, URL: "https://example.test/p.jpg"}}})
	if err != nil || job != "fixture-job" {
		t.Fatalf("job %s %v", job, err)
	}
	for i, want := range []domain.OutboxStatus{domain.OutboxRunning, domain.OutboxDone, domain.OutboxDone} {
		out, err := a.GetJobResult(t.Context(), job)
		if err != nil || out.Status != want || (i > 0 && (len(out.HighlightIDs) != 1 || out.HighlightIDs[0] != id)) {
			t.Fatalf("result %#v %v", out, err)
		}
	}
	if gets.Load() != 2 {
		t.Fatalf("poll count %d", gets.Load())
	}
}
