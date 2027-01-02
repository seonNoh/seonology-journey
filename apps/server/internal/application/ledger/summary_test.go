package ledger

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

type plannedRepo struct {
	reportRepo
	figures MonthFigures
}

func (r *plannedRepo) MonthFigures(context.Context, string, MonthRange) (MonthFigures, error) {
	return r.figures, nil
}

type plannedUpcoming struct {
	items []UpcomingItem
	err   error
	asked []domain.Date
}

func (p *plannedUpcoming) Upcoming(_ context.Context, _ string, from, to domain.Date) ([]UpcomingItem, error) {
	p.asked = append(p.asked, from, to)
	return p.items, p.err
}

func TestPlannedSummary(t *testing.T) {
	at := time.Date(2026, 12, 29, 3, 0, 0, 0, time.UTC)
	repo := &plannedRepo{figures: MonthFigures{ExpenseJPY: 1000, ReservedJPY: 200}}
	item := func(kind string, kindOf TransactionType, amount int64) UpcomingItem {
		return UpcomingItem{UpcomingPayment: UpcomingPayment{Kind: kind, RefID: reportID(t), BaseJPY: amount}, Type: kindOf}
	}
	posted := item("recurring", TypeExpense, 900)
	posted.TransactionID = ptr(reportID(t))
	plans := &plannedUpcoming{items: []UpcomingItem{
		item("recurring", TypeExpense, 300), posted, item("recurring", TypeIncome, 7000), item("recurring", TypeTransfer, 500),
		item("card", TypeTransfer, 8000), item("installment", TypeExpense, 600),
	}}
	service := &Service{Tx: reportTx{}, Settings: reportSettings{}, Budgets: &repo.reportRepo, Summaries: repo, Now: func() time.Time { return at }}
	planned := PlannedService{Service: service, Plans: plans}
	got, err := planned.GetSummary(t.Context(), "me", "2026-12")
	if err != nil {
		t.Fatal(err)
	}
	// 예산 5,000 - 쓴 돈 1,000 - 예약금 200 - 아직 만들지 않은 정기 지출 300
	if *got.RemainingJPY != 3500 || got.ForecastJPY != 1500 {
		t.Errorf("remaining = %d, forecast = %d", *got.RemainingJPY, got.ForecastJPY)
	}
	if len(got.Upcoming) != 5 || slices.ContainsFunc(got.Upcoming, func(v UpcomingPayment) bool { return v.BaseJPY == 7000 }) {
		t.Errorf("upcoming = %+v", got.Upcoming)
	}
	// 시작일이 25일이므로 12월은 1월 24일까지이고 오늘부터 조회한다.
	if !slices.Equal(plans.asked, []domain.Date{"2026-12-29", "2027-01-24"}) {
		t.Errorf("asked = %v", plans.asked)
	}
	if service.Summaries != SummaryRepo(repo) {
		t.Error("요청이 공유하는 서비스를 바꿈")
	}
	plans.asked = nil
	if got, err = planned.GetSummary(t.Context(), "me", "2026-11"); err != nil || len(plans.asked) != 0 || len(got.Upcoming) != 0 || got.ForecastJPY != 1000 {
		t.Errorf("지난달 = %+v, %v, %v", got, plans.asked, err)
	}
	if _, err = planned.GetSummary(t.Context(), "me", "2027-01"); err != nil || !slices.Equal(plans.asked, []domain.Date{"2027-01-25", "2027-02-24"}) {
		t.Errorf("다음 달 = %v, %v", plans.asked, err)
	}
	plans.err = ErrNotReady
	if _, err = planned.GetSummary(t.Context(), "me", "2026-12"); !errors.Is(err, ErrNotReady) {
		t.Errorf("오류 = %v", err)
	}
}
