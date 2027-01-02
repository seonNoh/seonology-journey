package household

import (
	"cmp"
	"context"
	"math/big"
	"slices"
	"strconv"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	household "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/household"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
)

const budgetMonths = 3 // 예산 조정안의 중앙값을 구하는 달 수

// GetReport는 코드와 값만 만든다. 문장은 화면이 쓰며 모델을 부르지 않는다.
func (s *Service) GetReport(ctx context.Context, userSub, month string) (Report, error) {
	overview, figures, err := s.overview(ctx, userSub, month)
	if err != nil {
		return Report{}, err
	}
	summary, err := s.Ledger.GetSummary(ctx, userSub, month)
	if err != nil {
		return Report{}, err
	}
	first := domain.Date(month + "-01")
	report, err := s.Repo.ReportFigures(ctx, userSub, first)
	if err != nil {
		return Report{}, err
	}
	result := Report{Month: month, Overview: overview, Summary: summary}
	before, err := figures.Flows[addMonths(first, -1)].Ratios()
	if err != nil {
		return Report{}, calculated(err)
	}
	if overview.SavingsRate != nil {
		params := map[string]string{"current": decimal(overview.SavingsRate)}
		if before.Savings != nil {
			params["previous"] = decimal(before.Savings)
		}
		result.Highlights = append(result.Highlights, Highlight{Code: "savings_rate", Params: params})
	}
	result.Highlights = append(result.Highlights, Highlight{Code: "net_worth", Params: map[string]string{
		"current": yen(overview.NetWorthJPY), "change": yen(overview.NetWorthChangeJPY),
	}})
	for _, row := range household.LargestChanges(categoryHistory(first, report.Categories)) {
		highlight := Highlight{Code: "category_down", Params: map[string]string{
			"category_id": row.Key, "current": yen(row.Current), "previous": yen(row.Previous),
		}}
		if row.Increased() {
			highlight.Code = "category_up"
		}
		if row.LastYear != nil {
			highlight.Params["last_year"] = yen(*row.LastYear)
		}
		result.Highlights = append(result.Highlights, highlight)
	}
	result.Proposals, err = proposals(first, report)
	return result, calculated(err)
}

func decimal(value *big.Rat) string { return value.FloatString(4) }

func yen(value int64) string { return strconv.FormatInt(value, 10) }

// categoryHistory는 분류마다 이 달, 지난달, 작년 같은 달의 지출이다.
func categoryHistory(month domain.Date, rows []CategoryMonth) []household.CategoryHistory {
	previous, lastYear := addMonths(month, -1), addMonths(month, -12)
	recorded := slices.ContainsFunc(rows, func(row CategoryMonth) bool { return row.Month == lastYear })
	byID := make(map[domain.ID]*household.CategoryHistory)
	var found []*household.CategoryHistory
	for _, row := range rows {
		if row.Month != month && row.Month != previous && row.Month != lastYear {
			continue
		}
		history := byID[row.CategoryID]
		if history == nil {
			history = &household.CategoryHistory{Key: row.CategoryID.String()}
			if recorded {
				history.LastYear = new(int64)
			}
			byID[row.CategoryID] = history
			found = append(found, history)
		}
		switch row.Month {
		case month:
			history.Current = row.SpentJPY
		case previous:
			history.Previous = row.SpentJPY
		default:
			*history.LastYear = row.SpentJPY
		}
	}
	result := make([]household.CategoryHistory, len(found))
	for i, history := range found {
		result[i] = *history
	}
	return result
}

// proposals는 다음 달 예산의 조정안이다. 분류의 지출에는 하위 분류의 지출을 더한다.
// 3개월의 자료가 없으면 조정안을 만들지 않는다.
func proposals(month domain.Date, figures ReportFigures) ([]Proposal, error) {
	oldest := addMonths(month, 1-budgetMonths)
	if !slices.ContainsFunc(figures.Categories, func(row CategoryMonth) bool { return row.Month <= oldest }) {
		return nil, nil
	}
	spent := make(map[domain.ID][]int64, len(figures.Budgets))
	ids := make(map[string]domain.ID, len(figures.Budgets))
	for id := range figures.Budgets {
		spent[id] = make([]int64, budgetMonths)
		ids[id.String()] = id
	}
	for _, row := range figures.Categories {
		if row.Month < oldest || row.Month > month {
			continue
		}
		index := 0
		for addMonths(oldest, index) < row.Month {
			index++
		}
		targets := [][]int64{spent[row.CategoryID]}
		if row.ParentID != nil {
			targets = append(targets, spent[*row.ParentID])
		}
		for _, target := range targets {
			if target == nil {
				continue
			}
			var err error
			if target[index], err = household.Sum(target[index], row.SpentJPY); err != nil {
				return nil, err
			}
		}
	}
	budgets := make([]household.CategoryBudget, 0, len(spent))
	for id, budget := range figures.Budgets {
		budgets = append(budgets, household.CategoryBudget{Key: id.String(), Budget: budget, Median: money.Median(spent[id])})
	}
	adjustments, err := household.Adjustments(budgets)
	if err != nil {
		return nil, err
	}
	var result []Proposal
	for _, value := range adjustments {
		proposal := Proposal{CategoryID: ids[value.Key], CurrentJPY: value.Budget, ProposedJPY: value.Proposed, Reason: "median_above"}
		if value.Proposed < value.Budget {
			proposal.Reason = "median_below"
		}
		result = append(result, proposal)
	}
	return result, nil
}

// GetWeek는 월요일부터 일요일까지이고, 출금 예정은 다음 주이다.
func (s *Service) GetWeek(ctx context.Context, userSub string, on domain.Date) (Week, error) {
	if !on.Valid() {
		return Week{}, invalid("날짜")
	}
	const days = 7
	from := addDays(on, -((int(timeOf(on).Weekday()) - int(time.Monday) + days) % days))
	week := Week{From: from, To: addDays(from, days-1)}
	figures, err := s.Repo.WeekFigures(ctx, userSub, from, week.To, addDays(from, -days))
	if err != nil {
		return Week{}, err
	}
	week.Categories, week.Days, week.ReviewCount, week.HiddenCount = figures.Categories, figures.Days, figures.ReviewCount, figures.HiddenCount
	for _, row := range figures.Categories {
		if week.ExpenseJPY, err = household.Sum(week.ExpenseJPY, row.SpentJPY); err != nil {
			return Week{}, calculated(err)
		}
		if week.PreviousJPY, err = household.Sum(week.PreviousJPY, row.PreviousJPY); err != nil {
			return Week{}, calculated(err)
		}
	}
	slices.SortFunc(week.Categories, func(a, b ledger.CategoryAmount) int {
		return cmp.Or(cmp.Compare(b.SpentJPY, a.SpentJPY), cmp.Compare(a.CategoryID.String(), b.CategoryID.String()))
	})
	next := max(addDays(from, days), s.today())
	last := addDays(from, 2*days-1)
	if next > last {
		return week, nil
	}
	items, err := s.Upcoming.Upcoming(ctx, userSub, next, last)
	if err != nil {
		return Week{}, err
	}
	for _, item := range items {
		if item.Type != ledger.TypeIncome {
			week.Upcoming = append(week.Upcoming, item.UpcomingPayment)
		}
	}
	return week, nil
}
