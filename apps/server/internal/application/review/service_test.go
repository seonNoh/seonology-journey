package review

import (
	"context"
	"errors"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/receipts"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

type fakeRepo struct {
	userSub string
	query   receipts.ReviewQuery
}

func (r *fakeRepo) ReviewItems(_ context.Context, userSub string, query receipts.ReviewQuery) (receipts.ReviewPage, error) {
	r.userSub, r.query = userSub, query
	first, second := "receipts/1.jpg", "receipts/2.jpg"
	return receipts.ReviewPage{Items: []receipts.ReviewItem{{ImageKey: &first}, {}, {ImageKey: &second}}}, nil
}

type fakeSigner struct {
	calls int
	err   error
}

func (s *fakeSigner) PresignDownload(_ context.Context, key string, _ time.Duration) (ports.SignedURL, error) {
	s.calls++
	return ports.SignedURL{URL: "https://storage.example/" + key}, s.err
}

func TestListReview(t *testing.T) {
	ctx, repo := context.Background(), &fakeRepo{}
	kind := receipts.ReviewReceipt
	signer := &fakeSigner{}
	page, err := (&Service{Repository: repo, Storage: signer}).ListReview(ctx, "sub-a", receipts.ReviewQuery{Kind: &kind, Mine: true})
	if err != nil {
		t.Fatal(err)
	}
	if repo.userSub != "sub-a" || !repo.query.Mine || repo.query.Kind != &kind || signer.calls != 2 {
		t.Fatalf("query %s, %d signatures", repo.userSub, signer.calls)
	}
	if page.Items[0].ImageURL == nil || *page.Items[0].ImageURL != "https://storage.example/receipts/1.jpg" || page.Items[1].ImageURL != nil {
		t.Fatal("image URL is wrong")
	}

	// 저장소를 쓸 수 없어도 목록은 보낸다.
	broken := &fakeSigner{err: errors.New("down")}
	for _, service := range []*Service{{Repository: repo, Storage: broken}, {Repository: repo}} {
		page, err = service.ListReview(ctx, "sub-a", receipts.ReviewQuery{})
		if err != nil || len(page.Items) != 3 || page.Items[0].ImageURL != nil || page.Items[2].ImageURL != nil {
			t.Fatalf("list without storage: %v", err)
		}
	}
	if broken.calls != 1 {
		t.Fatalf("%d calls to broken storage", broken.calls)
	}

	unknown := receipts.ReviewKind("unknown")
	if _, err := (&Service{Repository: repo}).ListReview(ctx, "sub-a", receipts.ReviewQuery{Kind: &unknown}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("unknown kind = %v", err)
	}
}
