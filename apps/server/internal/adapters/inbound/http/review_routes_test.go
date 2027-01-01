package http

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/receipts"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
)

type fakeReview struct {
	userSub string
	query   receipts.ReviewQuery
	page    receipts.ReviewPage
	err     error
}

func (f *fakeReview) ListReview(_ context.Context, userSub string, query receipts.ReviewQuery) (receipts.ReviewPage, error) {
	f.userSub, f.query = userSub, query
	return f.page, f.err
}

func TestListReviewItems(t *testing.T) {
	id, err := domain.ParseID("01941f29-7c00-7000-8000-000000000001")
	if err != nil {
		t.Fatal(err)
	}
	key, url, next := "receipts/secret.jpg", "https://storage.example/1", "next"
	at := time.Date(2026, 12, 20, 3, 0, 0, 0, time.UTC)
	fake := &fakeReview{page: receipts.ReviewPage{
		Items: []receipts.ReviewItem{
			{Kind: receipts.ReviewReceipt, ID: id, Title: "가게", Amount: &money.Money{Minor: 1234, Currency: "USD"}, OccurredAt: &at,
				ImageKey: &key, ImageURL: &url, CategoryIDs: []domain.ID{id}, Version: 2, CreatedAt: at},
			{Kind: receipts.ReviewReceiptFailed, ID: id, Title: "push.notify", Version: 1, CreatedAt: at},
		},
		NextCursor: &next,
		Counts:     map[receipts.ReviewKind]int{receipts.ReviewReceipt: 1, receipts.ReviewReceiptFailed: 1, receipts.ReviewTransaction: 0},
	}}
	request := func(target string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, target, nil)
		(&API{Review: fake}).Handler().ServeHTTP(recorder, r.WithContext(context.WithValue(r.Context(), userKey{}, domain.User{Sub: "sub-a"})))
		return recorder
	}

	response := request("/api/v1/review?kind=receipt&mine=true&limit=2&cursor=abc")
	want := `{"counts":{"receipt":1,"receipt_failed":1,"transaction":0},"items":[` +
		`{"amount":{"currency":"USD","minor":1234},"category_ids":["01941f29-7c00-7000-8000-000000000001"],"created_at":"2026-12-20T03:00:00Z",` +
		`"id":"01941f29-7c00-7000-8000-000000000001","image_url":"https://storage.example/1","kind":"receipt","occurred_at":"2026-12-20T03:00:00Z",` +
		`"reviewer_sub":null,"subtitle":null,"title":"가게","version":2},` +
		`{"amount":null,"category_ids":[],"created_at":"2026-12-20T03:00:00Z","id":"01941f29-7c00-7000-8000-000000000001","image_url":null,` +
		`"kind":"receipt_failed","occurred_at":null,"reviewer_sub":null,"subtitle":null,"title":"push.notify","version":1}],"nextCursor":"next"}`
	if body := strings.TrimSpace(response.Body.String()); response.Code != http.StatusOK || body != want {
		t.Fatalf("%d %s", response.Code, body)
	}
	query := fake.query
	if fake.userSub != "sub-a" || query.Kind == nil || *query.Kind != receipts.ReviewReceipt || !query.Mine || *query.Limit != 2 || *query.Cursor != "abc" {
		t.Fatal("query was not passed to the service")
	}

	fake.err = domain.ErrValidation
	if response := request("/api/v1/review"); response.Code != http.StatusBadRequest || fake.query.Kind != nil || fake.query.Mine {
		t.Fatalf("validation error = %d", response.Code)
	}
}
