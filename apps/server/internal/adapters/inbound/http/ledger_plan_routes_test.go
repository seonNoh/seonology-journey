package http

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// fakePlans는 부른 순서와 받은 입력을 fakeLedger에 기록한다.
type fakePlans struct{ *fakeLedger }

func (f fakePlans) ListRecurring(_ context.Context, user string, in ledger.RecurringQuery) (ports.Page[ledger.RecurringRule], error) {
	return ports.Page[ledger.RecurringRule]{Items: []ledger.RecurringRule{{}}}, f.seen("ListRecurring", user, in)
}
func (f fakePlans) CreateRecurring(_ context.Context, user string, in ledger.RecurringRuleInput) (ledger.RecurringRule, error) {
	return ledger.RecurringRule{ID: in.ID}, f.seen("CreateRecurring", user, in)
}
func (f fakePlans) PatchRecurring(_ context.Context, user string, id domain.ID, in ledger.RecurringRulePatch) (ledger.RecurringRule, error) {
	return ledger.RecurringRule{ID: id}, f.seen("PatchRecurring", user, in)
}
func (f fakePlans) PrepareOccurrence(_ context.Context, user string, _ domain.ID, in ledger.OccurrenceInput) error {
	return f.seen("PrepareOccurrence", user, in)
}
func (f fakePlans) ResolveOccurrence(_ context.Context, user string, id domain.ID, in ledger.OccurrenceInput) (ledger.Occurrence, error) {
	return ledger.Occurrence{Rule: ledger.RecurringRule{ID: id}}, f.seen("ResolveOccurrence", user, in)
}
func (f fakePlans) ListSuggestions(_ context.Context, user string) ([]ledger.RecurringSuggestion, error) {
	return []ledger.RecurringSuggestion{{Name: "Netflix", RRule: "FREQ=MONTHLY;BYMONTHDAY=27"}}, f.seen("ListSuggestions", user, nil)
}
func (f fakePlans) DismissSuggestion(_ context.Context, user string, id domain.ID) error {
	return f.seen("DismissSuggestion", user, id)
}
func (f fakePlans) ListStatements(_ context.Context, user string, in ledger.StatementQuery) (ports.Page[ledger.CardStatement], error) {
	return ports.Page[ledger.CardStatement]{}, f.seen("ListStatements", user, in)
}
func (f fakePlans) PatchStatement(_ context.Context, user string, id domain.ID, in ledger.CardStatementPatch) (ledger.CardStatement, error) {
	return ledger.CardStatement{ID: id}, f.seen("PatchStatement", user, in)
}
func (f fakePlans) ListGoals(_ context.Context, user string, in ledger.GoalQuery) (ports.Page[ledger.SavingsGoal], error) {
	return ports.Page[ledger.SavingsGoal]{}, f.seen("ListGoals", user, in)
}
func (f fakePlans) CreateGoal(_ context.Context, user string, in ledger.SavingsGoalInput) (ledger.SavingsGoal, error) {
	return ledger.SavingsGoal{ID: in.ID}, f.seen("CreateGoal", user, in)
}
func (f fakePlans) PatchGoal(_ context.Context, user string, id domain.ID, in ledger.SavingsGoalPatch) (ledger.SavingsGoal, error) {
	return ledger.SavingsGoal{ID: id}, f.seen("PatchGoal", user, in)
}
func (f fakePlans) AddGoalEntry(_ context.Context, user string, id domain.ID, in ledger.GoalEntryInput) (ledger.SavingsGoal, error) {
	return ledger.SavingsGoal{ID: id}, f.seen("AddGoalEntry", user, in)
}

func TestPlanRoutes(t *testing.T) {
	fake := &fakeLedger{keys: map[domain.ID]kit.StoredResponse{}}
	api := &API{Plans: fakePlans{fake}, Service: &application.Service{Repositories: application.Repositories{Kit: kit.Kit{Tx: fake, Idempotency: fake}}}}
	request := func(method, target, key, body string) (int, string) {
		fake.calls, fake.input = nil, nil
		recorder := httptest.NewRecorder()
		r := httptest.NewRequest(method, "/api/v1"+target, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if key != "" {
			r.Header.Set("Idempotency-Key", key)
		}
		api.Handler().ServeHTTP(recorder, r.WithContext(context.WithValue(r.Context(), userKey{}, domain.User{Sub: "sub-a"})))
		return recorder.Code, recorder.Body.String()
	}
	const id = "/" + ledgerKey
	for _, sample := range []struct {
		method, target, body string
		status               int
		calls                []string
		input                string // 사용 사례가 받은 입력의 JSON에 있어야 하는 글
	}{
		{"GET", "/ledger/recurring?include_closed=true&limit=5", "", 200, []string{"ListRecurring"}, `"Limit":5,"IncludeClosed":true`},
		{"POST", "/ledger/recurring", `{"id":"` + ledgerKey + `","name":"a","type":"expense","rrule":"FREQ=MONTHLY","account_id":"` + ledgerKey + `","amount":{"minor":980,"currency":"JPY"},"link_transactions":["` + ledgerKey + `"]}`,
			201, []string{"CreateRecurring"}, `"LinkTransactions":["` + ledgerKey + `"]`},
		{"PATCH", "/ledger/recurring" + id, `{"version":1,"ended_on":null}`, 200, []string{"PatchRecurring"}, `"EndedOn":{"Set":true,"Value":null}`},
		{"POST", "/ledger/recurring" + id + "/occurrences", `{"version":2,"action":"confirm","due_on":"2027-01-27","paid_on":"2027-01-28"}`, 200, []string{"PrepareOccurrence", "ResolveOccurrence"},
			`"DueOn":"2027-01-27","Amount":null,"PaidOn":"2027-01-28"`},
		{"GET", "/ledger/recurring:suggestions", "", 200, []string{"ListSuggestions"}, "null"},
		{"POST", "/ledger/recurring:dismiss", `{"merchant_id":"` + ledgerKey + `"}`, 204, []string{"DismissSuggestion"}, ledgerKey},
		{"GET", "/ledger/statements?account=" + ledgerKey + "&from=2027-01-01", "", 200, []string{"ListStatements"}, `"From":"2027-01-01","To":null`},
		{"PATCH", "/ledger/statements" + id, `{"version":1,"billed_minor":50000}`, 200, []string{"PatchStatement"}, `"BilledMinor":{"Set":true,"Value":50000},"PaymentTransactionID":{"Set":false,"Value":null}`},
		{"GET", "/ledger/goals", "", 200, []string{"ListGoals"}, `"IncludeClosed":false`},
		{"POST", "/ledger/goals", `{"id":"` + ledgerKey + `","name":"a","target":{"minor":1000,"currency":"JPY"},"due_on":null}`, 201, []string{"CreateGoal"}, `"DueOn":null`},
		{"PATCH", "/ledger/goals" + id, `{"version":1,"closed":true}`, 200, []string{"PatchGoal"}, `"Closed":true`},
		{"POST", "/ledger/goals" + id + "/entries", `{"id":"` + ledgerKey + `","amount_minor":-500,"added_on":"2027-01-10"}`, 201, []string{"AddGoalEntry"}, `"AmountMinor":-500,"AddedOn":"2027-01-10"`},
	} {
		t.Run(sample.method+" "+sample.target, func(t *testing.T) {
			status, body := request(sample.method, sample.target, "", sample.body)
			input, err := json.Marshal(fake.input)
			if err != nil || status != sample.status || !slices.Equal(fake.calls, sample.calls) || !strings.Contains(string(input), sample.input) {
				t.Fatalf("%d %v %s\n%s", status, fake.calls, body, input)
			}
			for err, want := range map[error]int{domain.ErrNotFound: 404, domain.ErrValidation: 400, domain.ErrForbidden: 403, domain.ErrConflict: 409, domain.VersionConflictError{CurrentVersion: 4}: 409} {
				fake.err = err
				if status, body := request(sample.method, sample.target, "", sample.body); status != want {
					t.Errorf("%v = %d %s", err, status, body)
				}
			}
			fake.err = nil
			if sample.method == http.MethodGet {
				return
			}
			clear(fake.keys)
			first, firstBody := request(sample.method, sample.target, ledgerKey, sample.body)
			last := sample.calls[len(sample.calls)-1]
			// 외부 환율은 트랜잭션을 열기 전에 받는다.
			if want := slices.Insert(slices.Clone(sample.calls), len(sample.calls)-1, "begin"); first != sample.status || !slices.Equal(fake.calls, want) {
				t.Fatalf("첫 요청 %d %v", first, fake.calls)
			}
			if again, againBody := request(sample.method, sample.target, ledgerKey, sample.body); again != first || firstBody != againBody || slices.Contains(fake.calls, last) {
				t.Fatalf("다시 보낸 요청 %d %v %s", again, fake.calls, againBody)
			}
		})
	}
}
