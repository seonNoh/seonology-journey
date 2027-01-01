package ai

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"regexp"
	"strings"
	"time"

	shared "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

const (
	receiptSchemaName = "receipt_v1"
	receiptMaxPages   = 10
	receiptCostHeader = "x-litellm-response-cost"
	mimePDF           = "application/pdf"
)

var (
	// ErrReceiptTruncated는 답이 길어서 잘린 경우이다. 쪽을 반으로 나눠 다시 요청한다.
	ErrReceiptTruncated = errors.New("receipt response truncated")
	// ErrReceiptRefused는 모델이나 콘텐츠 필터가 답을 거절한 경우이다.
	ErrReceiptRefused = errors.New("receipt response refused")
	// ErrReceiptFormat은 응답이 약속한 형식이 아닌 경우이다.
	ErrReceiptFormat = errors.New("receipt response malformed")
)

var (
	receiptCountry = regexp.MustCompile(`^[A-Z]{2}$`)
	// 비용은 "0.00123" 또는 "1.2e-05"로 온다. 지수 자릿수를 제한해 뒤에서 big.Rat으로 바꿀 때 값이 커지지 않게 한다.
	receiptCost = regexp.MustCompile(`^[0-9]{1,18}(\.[0-9]{1,40})?([eE][+-]?[0-9]{1,2})?$`)
)

type ReceiptModel string

const (
	ReceiptModelPrimary  ReceiptModel = "primary"
	ReceiptModelFallback ReceiptModel = "fallback"
)

type ReceiptConfig struct {
	HTTP          shared.HTTP
	APIKey        string
	PrimaryModel  string // 비우면 gemini-flash
	FallbackModel string // 비우면 예비 모델을 쓰지 않음
	Prompt        string
	Schema        json.RawMessage
	MaxBytes      int64         // 한 요청에 담는 파일 크기의 합. 0이면 20MiB
	Timeout       time.Duration // 호출 한 번의 제한 시간. 0이면 90초
}

func (cfg ReceiptConfig) Validate() error {
	if cfg.APIKey == "" || strings.TrimSpace(cfg.Prompt) == "" || len(cfg.Schema) == 0 || !shared.HTTPURL(cfg.HTTP.BaseURL) {
		return ErrNotConfigured
	}
	var schema map[string]json.RawMessage
	if cfg.MaxBytes < 0 || cfg.Timeout < 0 || json.Unmarshal(cfg.Schema, &schema) != nil || schema == nil {
		return domain.ErrValidation
	}
	return nil
}

func (cfg ReceiptConfig) withDefaults() ReceiptConfig {
	if cfg.PrimaryModel == "" {
		cfg.PrimaryModel = DefaultLiteLLMModel
	}
	if cfg.MaxBytes == 0 {
		cfg.MaxBytes = 20 << 20
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = 90 * time.Second
	}
	cfg.HTTP.Timeout = cfg.Timeout
	cfg.HTTP = cfg.HTTP.WithDefault("")
	return cfg
}

// ReceiptPage의 Data는 그대로 전송한다. EXIF 위치는 넘기기 전에 지워야 한다.
type ReceiptPage struct {
	MIMEType string
	Data     []byte
}

type ReceiptRequest struct {
	Model    ReceiptModel
	Effort   string // low, medium. 비우면 low
	Pages    []ReceiptPage
	Captured *time.Time // 촬영한 곳의 시간대를 가진 시각
	Country  string     // ISO 3166-1 alpha-2
	Feedback string     // 다시 인식할 때 실패한 식과 차이
}

type ReceiptUsage struct {
	Model            string `json:"model"`
	PromptTokens     int64  `json:"prompt_tokens"`
	CompletionTokens int64  `json:"completion_tokens"`
	CostUSD          string `json:"cost_usd"` // 응답 헤더의 십진 문자열. 없으면 빈 문자열
	ElapsedMS        int64  `json:"elapsed_ms"`
}

type ReceiptResponse struct {
	Raw   json.RawMessage
	Usage ReceiptUsage
}

type ReceiptAdapter struct{ cfg ReceiptConfig }

func NewReceiptAdapter(cfg ReceiptConfig) (*ReceiptAdapter, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return &ReceiptAdapter{cfg.withDefaults()}, nil
}

// Recognize는 모델을 한 번 호출한다. 재시도와 예비 모델 전환은 호출자가 정한다.
// 잘림, 거절, 형식 오류에도 비용이 들므로 오류와 함께 Usage를 돌려준다.
func (a *ReceiptAdapter) Recognize(ctx context.Context, in ReceiptRequest) (ReceiptResponse, error) {
	model, err := a.model(in)
	if err != nil {
		return ReceiptResponse{}, err
	}
	input, err := a.request(model, in)
	if err != nil {
		return ReceiptResponse{}, err
	}
	out := ReceiptResponse{Usage: ReceiptUsage{Model: model}}
	started := time.Now()
	body, headers, err := a.cfg.HTTP.DoWithHeaders(ctx, http.MethodPost, "/v1/chat/completions", nil, liteLLMHeaders(a.cfg.APIKey, true), input)
	out.Usage.ElapsedMS = time.Since(started).Milliseconds()
	if cost := strings.TrimSpace(headers.Get(receiptCostHeader)); receiptCost.MatchString(cost) {
		out.Usage.CostUSD = cost
	}
	if err != nil {
		return out, err
	}
	var reply receiptReply
	if json.Unmarshal(body, &reply) != nil {
		return out, ErrReceiptFormat
	}
	out.Usage.PromptTokens = tokenCount(reply.Usage.PromptTokens)
	out.Usage.CompletionTokens = tokenCount(reply.Usage.CompletionTokens)
	out.Raw, err = reply.content()
	return out, err
}

func (a *ReceiptAdapter) model(in ReceiptRequest) (string, error) {
	switch in.Model {
	case ReceiptModelPrimary:
		return a.cfg.PrimaryModel, nil
	case ReceiptModelFallback:
		if a.cfg.FallbackModel == "" {
			return "", ErrNotConfigured
		}
		if ReceiptHasPDF(in.Pages) {
			return "", fmt.Errorf("PDF is not sent to the fallback model: %w", domain.ErrValidation)
		}
		return a.cfg.FallbackModel, nil
	default:
		return "", domain.ErrValidation
	}
}

type receiptMessage struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

type receiptInput struct {
	Model           string           `json:"model"`
	ReasoningEffort string           `json:"reasoning_effort"`
	Messages        []receiptMessage `json:"messages"`
	ResponseFormat  receiptFormat    `json:"response_format"`
}

type receiptFormat struct {
	Type       string `json:"type"`
	JSONSchema struct {
		Name   string          `json:"name"`
		Strict bool            `json:"strict"`
		Schema json.RawMessage `json:"schema"`
	} `json:"json_schema"`
}

func (a *ReceiptAdapter) request(model string, in ReceiptRequest) (receiptInput, error) {
	effort := in.Effort
	if effort == "" {
		effort = "low"
	}
	if (effort != "low" && effort != "medium") || len(in.Pages) == 0 || len(in.Pages) > receiptMaxPages ||
		(in.Country != "" && !receiptCountry.MatchString(in.Country)) {
		return receiptInput{}, domain.ErrValidation
	}
	parts := make([]contentPart, 1, len(in.Pages)+1)
	parts[0] = contentPart{Type: "text", Text: receiptText(in)}
	var size int64
	for _, page := range in.Pages {
		size += int64(len(page.Data))
		if size > a.cfg.MaxBytes {
			return receiptInput{}, domain.ErrValidation
		}
		part, err := receiptPart(page)
		if err != nil {
			return receiptInput{}, err
		}
		parts = append(parts, part)
	}
	out := receiptInput{Model: model, ReasoningEffort: effort, Messages: []receiptMessage{
		{Role: "system", Content: a.cfg.Prompt}, {Role: "user", Content: parts},
	}}
	out.ResponseFormat.Type = "json_schema"
	out.ResponseFormat.JSONSchema.Name = receiptSchemaName
	out.ResponseFormat.JSONSchema.Strict = true
	out.ResponseFormat.JSONSchema.Schema = a.cfg.Schema
	return out, nil
}

func receiptText(in ReceiptRequest) string {
	text := fmt.Sprintf("Images: %d.", len(in.Pages))
	if in.Captured != nil {
		text += " Captured: " + in.Captured.Format("2006-01-02T15:04-07:00") + "."
	}
	if in.Country != "" {
		text += " Country: " + in.Country + "."
	}
	if feedback := strings.TrimSpace(in.Feedback); feedback != "" {
		text += "\nThe previous transcription failed these checks. Read the printed numbers again.\n" + feedback
	}
	return text
}

func receiptPart(page ReceiptPage) (contentPart, error) {
	mimeType, _, err := mime.ParseMediaType(page.MIMEType)
	if err != nil || len(page.Data) == 0 {
		return contentPart{}, domain.ErrValidation
	}
	payload := "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(page.Data)
	switch mimeType {
	case "image/jpeg", "image/png", "image/webp":
		return contentPart{Type: "image_url", ImageURL: map[string]string{"url": payload, "detail": "high"}}, nil
	case mimePDF:
		return contentPart{Type: "file", File: map[string]string{"file_data": payload, "format": mimePDF}}, nil
	default:
		return contentPart{}, domain.ErrValidation
	}
}

type receiptReply struct {
	Choices []struct {
		FinishReason string `json:"finish_reason"`
		Message      struct {
			Content string `json:"content"`
			Refusal string `json:"refusal"`
		} `json:"message"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     json.Number `json:"prompt_tokens"`
		CompletionTokens json.Number `json:"completion_tokens"`
	} `json:"usage"`
}

func (r receiptReply) content() (json.RawMessage, error) {
	if len(r.Choices) == 0 {
		return nil, ErrReceiptFormat
	}
	choice := r.Choices[0]
	switch {
	case choice.FinishReason == "length":
		return nil, ErrReceiptTruncated
	case choice.FinishReason == "content_filter" || choice.Message.Refusal != "":
		return nil, ErrReceiptRefused
	case choice.FinishReason != "stop":
		return nil, ErrReceiptFormat
	}
	raw := []byte(choice.Message.Content)
	var shape struct {
		DocType  string                       `json:"doc_type"`
		Receipts []map[string]json.RawMessage `json:"receipts"`
	}
	if json.Unmarshal(raw, &shape) != nil || shape.DocType == "" || shape.Receipts == nil {
		return nil, ErrReceiptFormat
	}
	for _, receipt := range shape.Receipts {
		if receipt == nil {
			return nil, ErrReceiptFormat
		}
	}
	return bytes.TrimSpace(raw), nil
}

func tokenCount(value json.Number) int64 {
	count, err := value.Int64()
	if err != nil || count < 0 {
		return 0
	}
	return count
}

// ReceiptHasPDF는 쪽 가운데 PDF가 있는지 확인한다.
func ReceiptHasPDF(pages []ReceiptPage) bool {
	for _, page := range pages {
		if mimeType, _, err := mime.ParseMediaType(page.MIMEType); err == nil && mimeType == mimePDF {
			return true
		}
	}
	return false
}

// ShouldFallback은 예비 모델로 넘길 오류인지 확인한다. 5xx와 시간 초과만 해당하며 PDF는 넘기지 않는다.
func ShouldFallback(err error, hasPDF bool) bool {
	if err == nil || hasPDF {
		return false
	}
	status := shared.Status(err)
	return (status >= 500 && status <= 599) || errors.Is(err, context.DeadlineExceeded)
}
