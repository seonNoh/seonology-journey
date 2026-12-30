package application

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

type txMark struct{}

type systemFake struct {
	SystemStore
	ports.StoragePort
	calls   []string
	batches [][]string
	jobs    []kit.Job
	list    string
	first   *time.Time
	from    time.Time
	fail    map[string]error
}

func (f *systemFake) call(name string) error { f.calls = append(f.calls, name); return f.fail[name] }

func (f *systemFake) WithinTx(ctx context.Context, run func(context.Context) error) error {
	return run(context.WithValue(ctx, txMark{}, true))
}

func (f *systemFake) TakeExpiredFiles(ctx context.Context, _ time.Time, _ int) (int, []string, error) {
	if ctx.Value(txMark{}) == nil {
		return 0, nil, errors.New("no transaction")
	}
	if err := f.call("files"); err != nil || len(f.batches) == 0 {
		return 0, nil, err
	}
	keys := f.batches[0]
	f.batches = f.batches[1:]
	return max(len(keys), 1), keys, nil
}

func (f *systemFake) EnqueueJob(ctx context.Context, job kit.Job) (bool, error) {
	if ctx.Value(txMark{}) == nil {
		return false, errors.New("no transaction")
	}
	f.jobs = append(f.jobs, job)
	return true, nil
}

func (f *systemFake) PurgeTrips(context.Context, time.Time) (int, []domain.ID, error) {
	return 1, []domain.ID{{9}}, f.call("trips")
}

func (f *systemFake) PurgeRows(context.Context, time.Time) (map[string]int64, error) {
	return nil, f.call("rows")
}

func (f *systemFake) ListOriginals(context.Context) ([]OriginalFile, error) {
	return []OriginalFile{{Key: "trips/a/original.jpg", SHA256Hex: "aa", ByteSize: 12, MediaID: domain.ID{1}}}, f.call("originals")
}

func (f *systemFake) PutObject(ctx context.Context, key, _ string, body io.Reader) error {
	if ctx.Value(txMark{}) != nil {
		return errors.New("storage call inside a transaction")
	}
	data, err := io.ReadAll(body)
	f.list = key + "|" + string(data)
	return errors.Join(err, f.call("put"))
}

func (f *systemFake) FirstUnconvertedExpense(context.Context) (*time.Time, error) {
	return f.first, f.call("first")
}

func (f *systemFake) Rates(ctx context.Context, from time.Time) ([]FXRate, error) {
	if ctx.Value(txMark{}) != nil {
		return nil, errors.New("provider call inside a transaction")
	}
	f.from = from
	return []FXRate{{Quote: "KRW"}}, f.call("rates")
}

func (f *systemFake) SaveRates(context.Context, []FXRate) error { return f.call("save") }

func (f *systemFake) BackfillExpenses(context.Context) (int, error) { return 1, f.call("backfill") }

func runSystemJob(t *testing.T, f *systemFake, kind string) error {
	t.Helper()
	jobs := SystemJobs{Store: f, Tx: f, Jobs: f, Storage: f, FX: f, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	handle := jobs.SystemJobHandlers()[kind]
	if handle == nil {
		t.Fatalf("no handler for %s", kind)
	}
	return handle(t.Context(), domain.OutboxJob{})
}

func TestSystemCleanup(t *testing.T) {
	var keys []string
	for i := range 60 {
		keys = append(keys, fmt.Sprint("key-", i))
	}
	f := &systemFake{batches: [][]string{keys, {}}} // 둘째 묶음은 행만 있고 지울 파일이 없다.
	if err := runSystemJob(t, f, SystemCleanupJob); err != nil {
		t.Fatal(err)
	}
	if want := []string{"files", "files", "files", "trips", "rows", "originals", "put"}; !slices.Equal(f.calls, want) {
		t.Fatalf("calls = %v", f.calls)
	}
	if len(f.jobs) != 2 || f.jobs[0].Type != mediaDeleteJob || len(f.jobs[0].Payload.([]string)) != 50 || len(f.jobs[1].Payload.([]string)) != 10 {
		t.Fatalf("jobs = %+v", f.jobs)
	}
	if want := "backup/originals.tsv|trips/a/original.jpg\taa\t12\t" + (domain.ID{1}).String() + "\n"; f.list != want {
		t.Fatalf("list = %q", f.list)
	}
}

func TestSystemCleanupKeepsGoing(t *testing.T) {
	broken := errors.New("broken")
	for _, sample := range []struct {
		step string
		want []string
	}{
		{"files", []string{"files", "rows", "originals", "put"}}, // 업로드 파일이 남지 않도록 여행은 지우지 않는다.
		{"trips", []string{"files", "trips", "rows", "originals", "put"}},
		{"rows", []string{"files", "trips", "rows", "originals", "put"}},
		{"put", []string{"files", "trips", "rows", "originals", "put"}},
	} {
		f := &systemFake{fail: map[string]error{sample.step: broken}}
		if err := runSystemJob(t, f, SystemCleanupJob); !errors.Is(err, broken) || !slices.Equal(f.calls, sample.want) {
			t.Errorf("%s: calls %v, err %v", sample.step, f.calls, err)
		}
	}
}

func TestFXFetch(t *testing.T) {
	week := time.Now().UTC().AddDate(0, 0, -7).Format(time.DateOnly)
	old, recent := time.Date(2026, 5, 3, 0, 0, 0, 0, time.UTC), time.Now().UTC()
	for _, sample := range []struct {
		name  string
		first *time.Time
		want  string
	}{
		{"미룬 지출 없음", nil, week},
		{"오래된 지출", &old, "2026-04-26"},
		{"오늘 지출", &recent, week},
	} {
		f := &systemFake{first: sample.first}
		if err := runSystemJob(t, f, FXFetchJob); err != nil {
			t.Fatal(err)
		}
		if f.from.Format(time.DateOnly) != sample.want || !slices.Equal(f.calls, []string{"first", "rates", "save", "backfill"}) {
			t.Errorf("%s: from %v, calls %v", sample.name, f.from, f.calls)
		}
	}
	f := &systemFake{fail: map[string]error{"rates": domain.ErrProviderUnavailable}}
	if err := runSystemJob(t, f, FXFetchJob); !errors.Is(err, domain.ErrProviderUnavailable) || !slices.Equal(f.calls, []string{"first", "rates"}) {
		t.Fatalf("failure: calls %v, err %v", f.calls, err)
	}
}
