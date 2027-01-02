package jmap

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/mailimport"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

// server는 Stalwart처럼 공개 주소를 알려 주는 JMAP 서버이다.
type server struct {
	requests []string // 메서드, 호스트, 경로
	calls    []string
	bodies   []string
	emails   string
}

const publicSession = `{"apiUrl":"https://mail.example.com/jmap/","downloadUrl":"https://mail.example.com/jmap/download/{accountId}/{blobId}/{name}?accept={type}",
	"primaryAccounts":{"urn:ietf:params:jmap:mail":"acc"}}`

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.requests = append(s.requests, r.Method+" "+r.Host+r.URL.RequestURI())
	if user, password, ok := r.BasicAuth(); !ok || user != "inbox" || password != "test" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	switch {
	case r.URL.Path == wellKnown:
		_, _ = io.WriteString(w, publicSession)
	case strings.HasPrefix(r.URL.Path, "/jmap/download/"):
		_, _ = io.WriteString(w, "%PDF-1.7")
	case r.URL.Path == "/jmap/":
		body, _ := io.ReadAll(r.Body)
		s.bodies = append(s.bodies, string(body))
		var request struct {
			MethodCalls [][]json.RawMessage `json:"methodCalls"`
		}
		_ = json.Unmarshal(body, &request)
		var replies []string
		for _, call := range request.MethodCalls {
			var name string
			_ = json.Unmarshal(call[0], &name)
			s.calls = append(s.calls, name)
			result := map[string]string{"Mailbox/query": `{"ids":["in"]}`, "Email/query": `{"ids":["m1"]}`, "Email/get": s.emails,
				"Email/set": `{"updated":{"m1":null},"notUpdated":{"gone":{"type":"notFound"}}}`}[name]
			replies = append(replies, `["`+name+`",`+result+`,`+string(call[2])+`]`)
		}
		_, _ = io.WriteString(w, `{"methodResponses":[`+strings.Join(replies, ",")+`]}`)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

// inside는 클러스터 안의 이름으로 온 요청만 시험 서버로 보낸다.
type inside struct {
	t      *testing.T
	target *httptest.Server
}

const serviceHost = "stalwart-admin.stalwart.svc:8080"

func (i inside) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme != "http" || r.URL.Host != serviceHost {
		i.t.Errorf("설정하지 않은 호스트로 나간 요청: %s", r.URL.Host)
		return nil, errors.New("blocked")
	}
	clone := r.Clone(r.Context())
	clone.Host = r.URL.Host
	clone.URL.Host = strings.TrimPrefix(i.target.URL, "http://")
	return http.DefaultTransport.RoundTrip(clone)
}

func open(t *testing.T, emails string) (*Client, *server) {
	t.Helper()
	fake := &server{emails: emails}
	target := httptest.NewServer(fake)
	t.Cleanup(target.Close)
	client, err := New(app.Config{SessionURL: "http://" + serviceHost, Username: "inbox", Password: "test"}, inside{t, target})
	if err != nil {
		t.Fatal(err)
	}
	return client, fake
}

const listed = `{"list":[{"id":"m1","messageId":["a@example.com"],"receivedAt":"2027-01-02T03:04:05Z",
	"header:From:asAddresses:all":[[{"name":"시험","email":"me@example.com"}]],
	"header:Authentication-Results:asText:all":["mail.test; dkim=pass header.d=example.com","forged.test; dkim=pass"],
	"header:Authentication-Results:asRaw:all":[" mail.test; dkim=pass header.d=example.com"," forged.test; dkim=pass"]},
	{"id":"m2","messageId":null,"receivedAt":"2027-01-02T03:04:05Z","header:From:asAddresses:all":[[{"email":"a@example.com"}],[{"email":"b@example.com"}]],
	"header:Authentication-Results:asText:all":["mail.test; dkim=pass header.i=\"\"; dkim=pass header.d=example.com"],
	"header:Authentication-Results:asRaw:all":[" mail.test; dkim=pass header.i=\"=?utf-8?q?=22=3B?=\""]}]}`

// 세션이 공개 주소를 알려 줘도 모든 요청을 설정한 클러스터 안의 주소로 보낸다.
func TestHostRewrite(t *testing.T) {
	client, fake := open(t, listed)
	if _, err := client.Pending(t.Context(), 50); err != nil {
		t.Fatal(err)
	}
	data, err := client.Download(t.Context(), app.Attachment{BlobID: "b/1"}, 100)
	if err != nil || string(data) != "%PDF-1.7" {
		t.Fatalf("첨부 %q, %v", data, err)
	}
	want := []string{"GET " + serviceHost + "/.well-known/jmap", "POST " + serviceHost + "/jmap/", "POST " + serviceHost + "/jmap/",
		"GET " + serviceHost + "/.well-known/jmap", "GET " + serviceHost + "/jmap/download/acc/b%2F1/attachment?accept=application%2Foctet-stream"}
	if !slices.Equal(fake.requests, want) {
		t.Errorf("요청\n got %v\nwant %v", fake.requests, want)
	}
}

func TestPending(t *testing.T) {
	client, fake := open(t, listed)
	found, err := client.Pending(t.Context(), 50)
	if err != nil || len(found) != 2 {
		t.Fatalf("%d통, %v", len(found), err)
	}
	if first := found[0]; first.ID != "m1" || first.MessageID != "a@example.com" || !slices.Equal(first.From, []string{"me@example.com"}) ||
		first.AuthResults != "mail.test; dkim=pass header.d=example.com" || first.ReceivedAt.IsZero() {
		t.Error("머리글을 그대로 읽지 못했습니다")
	}
	// 부호화한 글자가 든 결과는 쓰지 않고, From이 둘이면 둘 다 넘긴다.
	if second := found[1]; second.AuthResults != "" || len(second.From) != 2 || second.MessageID != "" {
		t.Error("위조할 수 있는 머리글을 받았습니다")
	}
	query := fake.bodies[1]
	for _, part := range []string{`"header:Authentication-Results:asText:all"`, `"notKeyword":"journey-polled"`, `"inMailbox":"in"`} {
		if !strings.Contains(query, part) {
			t.Errorf("요청에 %s가 없습니다", part)
		}
	}
	if strings.Contains(query, "bodyValues") {
		t.Error("목록을 확인하면서 본문을 읽었습니다")
	}
	if err := client.MarkPolled(t.Context(), []string{"m1", "gone"}); err != nil {
		t.Error(err)
	}
}

func TestFetch(t *testing.T) {
	client, _ := open(t, `{"list":[{"subject":"제목","htmlBody":[{"partId":"2","type":"text/html"}],"textBody":[{"partId":"1","type":"text/plain"}],
		"attachments":[{"blobId":"b1","type":"application/octet-stream","name":"Ticket.PDF","size":10}],
		"bodyValues":{"1":{"value":"글자\u0000"},"2":{"value":"<img src=\"https://tracker.example/a.png\"><a href=\"https://tracker.example\">본문</a>"}}}]}`)
	content, err := client.Fetch(t.Context(), "m1")
	if err != nil || content.Subject.Reveal() != "제목" || content.Text.Reveal() != "글자" || !strings.Contains(content.HTML.Reveal(), "본문") ||
		len(content.Attachments) != 1 || content.Attachments[0] != (app.Attachment{BlobID: "b1", MIMEType: "application/octet-stream", PDFName: true, Size: 10}) {
		t.Errorf("내용을 그대로 읽지 못했습니다: %v", err)
	}
	client, _ = open(t, `{"list":[],"notFound":["m1"]}`)
	if _, err := client.Fetch(t.Context(), "m1"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("없는 메일: %v", err)
	}
}

// 오류에는 주소, 계정, 응답의 내용이 없다. 다른 호스트로 보내는 응답은 따라가지 않는다.
func TestErrors(t *testing.T) {
	for name, handler := range map[string]http.HandlerFunc{
		"인증 실패": func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "inbox private", http.StatusUnauthorized)
		},
		"다른 호스트로 이동": func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "https://tracker.example/", http.StatusFound)
		},
		"세션 없음": func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) },
		"다른 형식": func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `private`) },
	} {
		target := httptest.NewServer(handler)
		client, err := New(app.Config{SessionURL: target.URL, Username: "inbox", Password: "secret-test"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		_, err = client.Pending(t.Context(), 1)
		if !errors.Is(err, domain.ErrProviderUnavailable) {
			t.Errorf("%s: %v", name, err)
		}
		for _, hidden := range []string{"inbox", "secret-test", "private", "127.0.0.1", "tracker"} {
			if err != nil && strings.Contains(err.Error(), hidden) {
				t.Errorf("%s: 오류에 %s가 있습니다", name, hidden)
			}
		}
		target.Close()
	}
	for _, address := range []string{"", "mail.test", "ftp://mail.test", "http://user:pw@mail.test"} {
		if _, err := New(app.Config{SessionURL: address, Username: "a", Password: "b"}, nil); err == nil {
			t.Errorf("잘못된 주소 %q를 받았습니다", address)
		}
	}
}

func TestOnlyHost(t *testing.T) {
	guard := onlyHost{scheme: "http", host: "a.test", next: http.DefaultTransport}
	for _, address := range []string{"http://b.test/", "https://a.test/", "http://a.test:81/"} {
		request, err := http.NewRequest(http.MethodGet, address, nil)
		if err != nil {
			t.Fatal(err)
		}
		response, err := guard.RoundTrip(request)
		if err == nil {
			_ = response.Body.Close()
			t.Errorf("%s로 나가는 요청을 막지 않았습니다", address)
		}
	}
}
