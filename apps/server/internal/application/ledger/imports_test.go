package ledger

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/secret"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/migrations"
)

// testdata/imports의 파일은 가게, 금액, 번호를 모두 지어낸 것이다.

// importWorld는 중복 키를 기억하는 시험용 저장소이다. 결제의 저장과 판정도 대신한다.
type importWorld struct {
	*Imports
	profiles []ImportProfile
	stored   map[domain.ID]StoredImport
	owners   map[domain.ID]string
	keys     map[string]NewCapture
	matched  map[string]domain.ID // 중복 키마다 이미 있는 거래
	handled  []domain.ID
	failing  map[domain.ID]error
	jobs     []kit.Job
	yen, won domain.ID
	hidden   domain.ID // 상대가 잔액만 공개한 계정
	clock    time.Time
	lost     bool // 판정한 뒤에 다른 요청이 먼저 저장한 경우
}

func importBox(t *testing.T, seed byte) *secret.Box {
	t.Helper()
	box, err := secret.New(bytes.Repeat([]byte{seed}, 32), nil)
	if err != nil {
		t.Fatal(err)
	}
	return box
}

func importID(t *testing.T) domain.ID {
	t.Helper()
	id, err := newID()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func newImportWorld(t *testing.T) *importWorld {
	t.Helper()
	w := &importWorld{stored: map[domain.ID]StoredImport{}, owners: map[domain.ID]string{}, keys: map[string]NewCapture{},
		matched: map[string]domain.ID{}, failing: map[domain.ID]error{}, yen: importID(t), won: importID(t), hidden: importID(t),
		clock: time.Date(2027, 2, 1, 9, 0, 0, 0, homeLocation)}
	// 형식은 배포하는 마이그레이션의 값을 그대로 쓴다.
	sql, err := migrations.Files.ReadFile("0018_stage6.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, found := range regexp.MustCompile(`\(journey_uuidv7\(\), '([^']+)', true, \$j\$(.+?)\$j\$\)`).FindAllSubmatch(sql, -1) {
		w.profiles = append(w.profiles, ImportProfile{ID: importID(t), Name: string(found[1]), Builtin: true, Spec: found[2]})
	}
	if len(w.profiles) != 6 {
		t.Fatalf("형식 %d개", len(w.profiles))
	}
	m := &memory{accounts: map[domain.ID]Account{
		w.yen:    {ID: w.yen, Currency: "JPY", Visibility: VisibilityShared},
		w.won:    {ID: w.won, Currency: "KRW", Visibility: VisibilityShared},
		w.hidden: {ID: w.hidden, Currency: "JPY", Visibility: VisibilityBalanceOnly, OwnerSub: ptr(userB)},
	}}
	w.Imports = &Imports{Ledger: &Service{Tx: m, Accounts: m}, Repo: w, Jobs: w, Cipher: importBox(t, 1), Sink: w, Previewer: w, Matcher: w,
		Now: func() time.Time { return w.clock }}
	return w
}

func (w *importWorld) ImportProfiles(context.Context) ([]ImportProfile, error) {
	return slices.Clone(w.profiles), nil
}
func (w *importWorld) SaveImportProfile(_ context.Context, v ImportProfile) (ImportProfile, error) {
	for i, profile := range w.profiles {
		if profile.Name == v.Name {
			if profile.Builtin {
				return ImportProfile{}, domain.ErrAlreadyExists
			}
			w.profiles[i].Spec = v.Spec
			return w.profiles[i], nil
		}
	}
	w.profiles = append(w.profiles, v)
	return v, nil
}
func (w *importWorld) SaveImport(_ context.Context, userSub string, v StoredImport) error {
	w.stored[v.ID], w.owners[v.ID] = v, userSub
	return nil
}
func (w *importWorld) LockImport(_ context.Context, userSub string, id domain.ID) (StoredImport, error) {
	if v, ok := w.stored[id]; ok && w.owners[id] == userSub {
		return v, nil
	}
	return StoredImport{}, domain.ErrNotFound
}
func (w *importWorld) CommitImport(_ context.Context, _ string, v StoredImport) error {
	v.State = ImportCommitted
	w.stored[v.ID] = v
	return nil
}
func (w *importWorld) FinishImport(_ context.Context, _ string, id domain.ID, state ImportState) error {
	v := w.stored[id]
	v.State = state
	w.stored[id] = v
	return nil
}
func (w *importWorld) ImportCaptures(_ context.Context, _ string, id domain.ID, fresh bool) ([]domain.ID, error) {
	var ids []domain.ID
	for _, capture := range w.keys {
		if *capture.ImportID == id && (!fresh || !slices.Contains(w.handled, capture.ID)) {
			ids = append(ids, capture.ID)
		}
	}
	slices.SortFunc(ids, func(a, b domain.ID) int { return bytes.Compare(a[:], b[:]) })
	return ids, nil
}
func (w *importWorld) EnqueueJob(_ context.Context, job kit.Job) (bool, error) {
	w.jobs = append(w.jobs, job)
	return true, nil
}
func (w *importWorld) PreviewCaptures(_ context.Context, _ string, in []NewCapture) ([]CapturePreview, error) {
	result := make([]CapturePreview, len(in))
	for i, capture := range in {
		key := capture.DedupKeys[0]
		result[i].Status = PreviewNew
		if _, ok := w.keys[string(key)]; ok {
			result[i].Status = PreviewDuplicate
		} else if id, ok := w.matched[string(key)]; ok {
			result[i] = CapturePreview{Status: PreviewMatched, TransactionID: &id}
		}
	}
	return result, nil
}

// SaveCaptures는 실제 구현처럼 이미 있던 결제도 함께 반환한다.
func (w *importWorld) SaveCaptures(_ context.Context, _ string, in []NewCapture) (CaptureBatch, error) {
	var batch CaptureBatch
	for i, capture := range in {
		key := string(capture.DedupKeys[0])
		if w.lost && i == 0 {
			other := capture
			other.ID = domain.ID{}
			w.keys[key] = other
		}
		if _, ok := w.keys[key]; ok {
			batch.Duplicates++
		} else {
			w.keys[key] = capture
		}
		batch.Captures = append(batch.Captures, Capture{ID: w.keys[key].ID})
	}
	return batch, nil
}
func (w *importWorld) MatchCapture(_ context.Context, userSub string, id domain.ID) error {
	if err := w.failing[id]; err != nil {
		return err
	}
	if userSub != userA {
		return domain.ErrNotFound
	}
	w.handled = append(w.handled, id)
	return nil
}

func importFixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "imports", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func (w *importWorld) preview(t *testing.T, name string) ImportPreview {
	t.Helper()
	return w.previewData(t, ImportFile{AccountID: w.yen, Data: importFixture(t, name)})
}

func (w *importWorld) previewData(t *testing.T, in ImportFile) ImportPreview {
	t.Helper()
	preview, err := w.Preview(t.Context(), userA, in)
	if err != nil {
		t.Fatal(err)
	}
	return preview
}

func (w *importWorld) commit(t *testing.T, in ImportCommit) BatchResult {
	t.Helper()
	result, err := w.Commit(t.Context(), userA, in)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func importCounts(p ImportPreview) [5]int {
	return [5]int{p.New, p.Matched, p.Duplicates, p.Skipped, p.Errors}
}

// describeImport는 줄을 한 줄의 글로 바꾼다.
func describeImport(row ImportRow) string {
	value := fmt.Sprintf("%d %s", row.Line, row.Status)
	if row.OccurredOn != nil {
		value += " " + string(*row.OccurredOn)
	}
	if row.Amount != nil {
		value += fmt.Sprintf(" %d%s", row.Amount.Minor, row.Amount.Currency)
	}
	if row.MerchantText != nil {
		value += " " + *row.MerchantText
	}
	if row.Message != nil {
		value += " !" + *row.Message
	}
	return value
}

func TestImportBuiltinProfiles(t *testing.T) {
	for _, sample := range []struct {
		file, profile, encoding string
		kinds                   string
		rows                    []string
	}{
		{"paypay.csv", "PayPay", encodingUTF8, "payment charge payment refund payment", []string{
			"2 new 2027-01-03 850JPY 架空カフェ一号店", "3 new 2027-01-04 5000JPY 架空銀行", "4 new 2027-01-05 1234JPY 架空書店",
			"5 new 2027-01-06 300JPY 架空書店", "6 new 2027-01-07 1500JPY KAKU DINER"}},
		{"rakuten.csv", "楽天カード", encodingUTF8BOM, "payment payment payment payment refund", []string{
			"2 new 2027-01-02 3200JPY 架空スーパー", "3 new 2027-01-02 150JPY 架空自販機", "4 new 2027-01-02 150JPY 架空自販機",
			"5 skipped !no_date", "6 new 2027-01-05 30000JPY 架空家電", "7 new 2027-01-08 500JPY 架空家電"}},
		{"smbc.csv", "三井住友カード", encodingCP932, "payment payment payment", []string{
			"1 skipped !no_date", "2 new 2027-01-03 540JPY 架空コンビニ", "3 new 2027-01-04 1980JPY 架空①号店㈱",
			"4 error 2027-01-05 !too_many_columns", "5 new 2027-01-06 60000JPY 架空旅行", "6 skipped !no_date"}},
		{"mufg.csv", "三菱UFJ銀行", encodingCP932, "payment payment refund", []string{
			"2 new 2027-01-04 2000JPY ｶｸｳ ｽｰﾊﾟｰ", "3 new 2027-01-04 2000JPY ｶｸｳ ｽｰﾊﾟｰ", "4 new 2027-01-25 250000JPY ｶｸｳｼﾖｳｼﾞ(ｶ"}},
		{"moneyforward.csv", "Money Forward ME", encodingCP932, "payment transfer charge", []string{
			"2 new 2027-01-03 980JPY 架空ランチ", "3 skipped 2027-01-03 !excluded_by_source", "4 new 2027-01-10 20000JPY 口座間移動",
			"5 new 2027-01-10 20000JPY 口座間移動"}},
		{"zaim.csv", "Zaim", encodingUTF8, "payment payment refund transfer payment", []string{
			"2 new 2027-01-03 300JPY 架空青果店", "3 new 2027-01-03 300JPY 架空青果店", "4 new 2027-01-04 1200JPY income",
			"5 new 2027-01-05 10000JPY transfer", "6 new 2027-01-06 750JPY KAKU CAFE"}},
	} {
		t.Run(sample.profile, func(t *testing.T) {
			w := newImportWorld(t)
			preview := w.preview(t, sample.file)
			if preview.ProfileID == nil || preview.Encoding != sample.encoding {
				t.Fatalf("형식 %v 인코딩 %s", preview.ProfileID, preview.Encoding)
			}
			at := slices.IndexFunc(w.profiles, func(p ImportProfile) bool { return p.ID == *preview.ProfileID })
			if w.profiles[at].Name != sample.profile {
				t.Errorf("형식 %s", w.profiles[at].Name)
			}
			var rows []string
			for _, row := range preview.Rows {
				rows = append(rows, describeImport(row))
			}
			if !slices.Equal(rows, sample.rows) {
				t.Errorf("줄\n%s\n원하는 값\n%s", strings.Join(rows, "\n"), strings.Join(sample.rows, "\n"))
			}
			w.commit(t, ImportCommit{ImportID: preview.ID})
			captures := importSaved(w)
			var kinds []string
			for _, capture := range captures {
				kinds = append(kinds, string(capture.Kind))
				if capture.Source != CaptureCSV || *capture.AccountID != w.yen || *capture.ImportID != preview.ID || capture.Raw != nil || len(capture.DedupKeys[0]) != 32 {
					t.Errorf("결제 %+v", capture)
				}
			}
			if strings.Join(kinds, " ") != sample.kinds {
				t.Errorf("종류 %v", kinds)
			}
			for _, file := range []string{sample.file} { // 같은 파일을 다시 올린다.
				again := w.preview(t, file)
				if again.New != 0 || again.Matched != 0 || again.Duplicates != len(captures) {
					t.Errorf("다시 올린 파일 %v", importCounts(again))
				}
				if got := w.commit(t, ImportCommit{ImportID: again.ID}); len(got.Succeeded) != 0 || len(w.keys) != len(captures) {
					t.Errorf("다시 저장한 결제 %d건", len(got.Succeeded))
				}
			}
		})
	}
}

// importSaved는 저장한 결제를 줄의 순서로 반환한다.
func importSaved(w *importWorld) []NewCapture {
	var captures []NewCapture
	for _, capture := range w.keys {
		captures = append(captures, capture)
	}
	slices.SortFunc(captures, func(a, b NewCapture) int { return *a.Detail.Line - *b.Detail.Line })
	return captures
}

func TestImportDetails(t *testing.T) {
	w := newImportWorld(t)
	w.commit(t, ImportCommit{ImportID: w.preview(t, "paypay.csv").ID})
	saved := importSaved(w)
	if first := saved[0]; first.OccurredAt == nil || first.OccurredOn != nil || first.OccurredAt.Format(time.RFC3339) != "2027-01-03T12:10:05+09:00" ||
		first.Detail.ExternalID != "90000000000000000001" {
		t.Errorf("시각이 있는 줄 %+v", first)
	}
	if abroad := saved[4].Detail; *abroad.LocalMinor != 1000 || abroad.LocalCode != "USD" || abroad.Rate != "150.00" {
		t.Errorf("해외 결제 %+v", abroad)
	}
	w = newImportWorld(t)
	w.commit(t, ImportCommit{ImportID: w.preview(t, "rakuten.csv").ID})
	if plan := importSaved(w)[3]; plan.OccurredAt != nil || *plan.OccurredOn != "2027-01-05" || plan.Detail.Installment != "分割3回払い" || *plan.Detail.FeeMinor != 600 {
		t.Errorf("할부 %+v", plan)
	}
	w = newImportWorld(t)
	w.commit(t, ImportCommit{ImportID: w.preview(t, "zaim.csv").ID})
	saved = importSaved(w)
	if move := saved[3]; move.Detail.Counterparty == nil || *move.Detail.Counterparty != "架空財布" {
		t.Errorf("이체 %+v", move)
	}
	if abroad := saved[4]; abroad.Amount.Currency != "JPY" || *abroad.Detail.LocalMinor != 500 || abroad.Detail.LocalCode != "USD" || abroad.Detail.Category != "食費" {
		t.Errorf("외화 %+v", abroad)
	}
}

// 기간이 겹치는 파일에서는 새 줄만 저장한다. 같은 날 같은 금액의 결제 두 건은 둘 다 남는다.
func TestImportOverlap(t *testing.T) {
	for first, want := range map[string]int{"paypay": 6, "rakuten": 6} {
		t.Run(first, func(t *testing.T) {
			for _, files := range [][]string{{first + ".csv", first + "_overlap.csv"}, {first + "_overlap.csv", first + ".csv"}} {
				w := newImportWorld(t)
				for _, file := range files {
					w.commit(t, ImportCommit{ImportID: w.preview(t, file).ID})
				}
				if len(w.keys) != want {
					t.Errorf("%v: %d건", files, len(w.keys))
				}
			}
		})
	}
	// 계정이 다르면 거래 번호가 같아도 다른 결제이다.
	w := newImportWorld(t)
	w.commit(t, ImportCommit{ImportID: w.preview(t, "paypay.csv").ID})
	if other := w.previewData(t, ImportFile{AccountID: w.won, Data: importFixture(t, "paypay.csv")}); other.New != 5 {
		t.Errorf("다른 계정 %v", importCounts(other))
	}
}

const koreanSpec = `{"header":true,"date_formats":["2006.01.02"],"columns":{"date":"이용일자","merchant":"이용가맹점","out":"이용금액"},"skip_rows_without_date":true}`

func TestImportCustomProfile(t *testing.T) {
	w := newImportWorld(t)
	data := importFixture(t, "korean_card.csv")
	unknown := w.previewData(t, ImportFile{AccountID: w.won, Data: data})
	if unknown.ProfileID != nil || unknown.Encoding != encodingCP949 || len(unknown.Rows) != 0 ||
		!slices.Equal(unknown.Columns, []string{"이용일자", "이용가맹점", "이용금액", "비고"}) || len(unknown.Sample) != 4 || unknown.Sample[1][1] != "가상커피 1호점" {
		t.Fatalf("모르는 형식 %+v", unknown)
	}
	if _, err := w.Commit(t.Context(), userA, ImportCommit{ImportID: unknown.ID}); !errors.Is(err, domain.ErrValidation) {
		t.Errorf("형식 없이 확정: %v", err)
	}
	preview := w.previewData(t, ImportFile{AccountID: w.won, Data: data, Spec: json.RawMessage(koreanSpec)})
	if importCounts(preview) != [5]int{2, 0, 0, 1, 0} || preview.ProfileID != nil || preview.Rows[1].Amount.Currency != "KRW" {
		t.Fatalf("지정한 형식 %+v", preview)
	}
	if len(w.profiles) != 6 {
		t.Error("확정하기 전에 형식을 저장했다")
	}
	save := json.RawMessage(`{"name":" 가상카드 ","spec":` + strings.Replace(koreanSpec, `{`, `{"unknown":"x",`, 1) + `}`)
	w.commit(t, ImportCommit{ImportID: preview.ID, SaveProfile: save})
	saved := w.profiles[6]
	if saved.Name != "가상카드" || saved.Builtin || *w.stored[preview.ID].ProfileID != saved.ID || strings.Contains(string(saved.Spec), "unknown") {
		t.Errorf("저장한 형식 %+v", saved)
	}
	if again := w.previewData(t, ImportFile{AccountID: w.won, Data: data}); again.ProfileID == nil || *again.ProfileID != saved.ID || again.Duplicates != 2 {
		t.Errorf("다음 파일 %+v", again)
	}
	if got := importSaved(w)[0].OccurredTZ; got != "Asia/Seoul" {
		t.Errorf("시간대 %s", got)
	}
	preview = w.preview(t, "paypay.csv")
	if _, err := w.Commit(t.Context(), userA, ImportCommit{ImportID: preview.ID, SaveProfile: json.RawMessage(`{"name":"PayPay"}`)}); !errors.Is(err, domain.ErrAlreadyExists) {
		t.Errorf("처음부터 있던 형식의 이름: %v", err)
	}
	// 번호로 고른 형식이 파일과 맞지 않으면 열을 지정하게 한다.
	if wrong := w.previewData(t, ImportFile{AccountID: w.yen, ProfileID: &w.profiles[1].ID, Data: importFixture(t, "paypay.csv")}); wrong.ProfileID != nil || len(wrong.Rows) != 0 {
		t.Errorf("맞지 않는 형식 %+v", wrong)
	}
}

func TestImportCommit(t *testing.T) {
	w := newImportWorld(t)
	preview := w.preview(t, "rakuten.csv")
	if len(w.keys) != 0 || len(w.jobs) != 0 {
		t.Fatal("미리 보기가 결제나 작업을 저장했다")
	}
	// 미리 본 뒤에 같은 결제가 저장됐다.
	other := w.preview(t, "rakuten_overlap.csv")
	w.commit(t, ImportCommit{ImportID: other.ID})
	before := len(w.keys)
	got := w.commit(t, ImportCommit{ImportID: preview.ID, ExcludeLines: []int{7, 5, 7}})
	if len(got.Succeeded) != 1 || len(w.keys) != before+1 {
		t.Errorf("저장한 결제 %d건", len(got.Succeeded))
	}
	job := w.jobs[1]
	if job.Type != ImportJob || job.DedupKey != "ledger.import:"+preview.ID.String() || *job.OwnerSub != userA || w.stored[preview.ID].State != ImportCommitted {
		t.Errorf("작업 %+v", job)
	}
	again := w.commit(t, ImportCommit{ImportID: preview.ID, ExcludeLines: []int{5, 7}})
	if !slices.Equal(again.Succeeded, got.Succeeded) || len(w.jobs) != 2 {
		t.Errorf("같은 확정 %v, 작업 %d개", again, len(w.jobs))
	}
	fresh := func() domain.ID { return w.preview(t, "mufg.csv").ID }
	expired, emptied, rekeyed, moved := fresh(), fresh(), fresh(), fresh()
	value := w.stored[emptied]
	value.Raw = nil
	w.stored[emptied] = value
	value = w.stored[expired]
	value.RawExpiresAt = w.clock
	w.stored[expired] = value
	value = w.stored[rekeyed]
	sealed, err := importBox(t, 2).Seal(importTable, rekeyed, importFixture(t, "mufg.csv"))
	if err != nil {
		t.Fatal(err)
	}
	value.Raw = &sealed
	w.stored[rekeyed] = value
	value = w.stored[moved]
	value.AccountID = w.hidden // 미리 본 뒤에 계정이 비공개가 됐다.
	w.stored[moved] = value
	for name, sample := range map[string]struct {
		user string
		in   ImportCommit
		want error
	}{
		"다른 내용으로 다시 확정": {userA, ImportCommit{ImportID: preview.ID, ExcludeLines: []int{5}}, domain.ErrConflict},
		"보관 기간이 지난 원본":  {userA, ImportCommit{ImportID: expired}, domain.ErrConflict},
		"비운 원본":         {userA, ImportCommit{ImportID: emptied}, domain.ErrConflict},
		"열 수 없는 원본":     {userA, ImportCommit{ImportID: rekeyed}, domain.ErrConflict},
		"권한이 없어진 계정":    {userA, ImportCommit{ImportID: moved}, domain.ErrForbidden},
		"상대의 명세서":       {userB, ImportCommit{ImportID: preview.ID}, domain.ErrNotFound},
		"없는 줄":          {userA, ImportCommit{ImportID: fresh(), ExcludeLines: []int{99}}, domain.ErrValidation},
		"0번 줄":          {userA, ImportCommit{ImportID: fresh(), ExcludeLines: []int{0}}, domain.ErrValidation},
		"이름이 없는 저장할 형식": {userA, ImportCommit{ImportID: fresh(), SaveProfile: json.RawMessage(`{"name":" "}`)}, domain.ErrValidation},
	} {
		if _, err := w.Commit(t.Context(), sample.user, sample.in); !errors.Is(err, sample.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	w.Cipher = new(secret.Box)
	if _, err := w.Commit(t.Context(), userA, ImportCommit{ImportID: fixtureImport(w)}); !errors.Is(err, domain.ErrProviderUnavailable) {
		t.Errorf("키 없는 확정: %v", err)
	}
}

// fixtureImport는 아직 확정할 수 있는 명세서이다.
func fixtureImport(w *importWorld) domain.ID {
	for id, value := range w.stored {
		if value.State == ImportPreviewed && value.Raw != nil && w.clock.Before(value.RawExpiresAt) && value.AccountID == w.yen {
			return id
		}
	}
	return domain.ID{}
}

func TestImportMatchedAndRace(t *testing.T) {
	w := newImportWorld(t)
	tx := importID(t)
	w.commit(t, ImportCommit{ImportID: w.preview(t, "mufg.csv").ID})
	for key := range w.keys {
		w.matched[key] = tx
	}
	w.keys = map[string]NewCapture{}
	preview := w.preview(t, "mufg.csv")
	if preview.Matched != 3 || *preview.Rows[0].TransactionID != tx {
		t.Errorf("이미 있는 거래 %+v", preview)
	}
	w.lost = true
	if got := w.commit(t, ImportCommit{ImportID: preview.ID}); len(got.Succeeded) != 2 {
		t.Errorf("먼저 저장된 결제를 내 것으로 셌다: %d건", len(got.Succeeded))
	}
}

func TestImportPreviewRejects(t *testing.T) {
	w := newImportWorld(t)
	good := importFixture(t, "paypay.csv")
	header, _, _ := bytes.Cut(good, []byte("\n"))
	lines := func(count int) []byte {
		return append(append(slices.Clone(header), '\n'), bytes.Repeat([]byte("2027/01/03,1,-,-,-,-,-,支払い,架空,-,-,-,-\n"), count-1)...)
	}
	for name, sample := range map[string]struct {
		in   ImportFile
		want error
	}{
		"5MiB 초과":    {ImportFile{AccountID: w.yen, Data: bytes.Repeat([]byte("1"), MaxImportBytes+1)}, ErrTooLarge},
		"5,001줄":     {ImportFile{AccountID: w.yen, Data: lines(5001)}, ErrTooLarge},
		"빈 파일":       {ImportFile{AccountID: w.yen, Data: []byte(" \n")}, domain.ErrValidation},
		"엑셀 파일":      {ImportFile{AccountID: w.yen, Data: []byte("PK\x03\x04\x00\x00")}, domain.ErrValidation},
		"알 수 없는 인코딩": {ImportFile{AccountID: w.yen, Data: []byte("a,\xff\xff\xff\n")}, domain.ErrValidation},
		"없는 계정":      {ImportFile{AccountID: importID(t), Data: good}, domain.ErrValidation},
		"상대의 계정":     {ImportFile{AccountID: w.hidden, Data: good}, domain.ErrForbidden},
		"없는 형식":      {ImportFile{AccountID: w.yen, ProfileID: ptr(importID(t)), Data: good}, domain.ErrValidation},
		"파일에 없는 열":   {ImportFile{AccountID: w.yen, Spec: json.RawMessage(koreanSpec), Data: good}, domain.ErrValidation},
		"형식 두 개":     {ImportFile{AccountID: w.yen, Spec: json.RawMessage(koreanSpec), ProfileID: &w.profiles[0].ID, Data: good}, domain.ErrValidation},
	} {
		if _, err := w.Preview(t.Context(), userA, sample.in); !errors.Is(err, sample.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, cipher := range map[string]secret.Cipher{"없음": nil, "빈 키": new(secret.Box)} {
		w.Cipher = cipher
		if _, err := w.Preview(t.Context(), userA, ImportFile{AccountID: w.yen, Data: good}); !errors.Is(err, domain.ErrProviderUnavailable) {
			t.Errorf("암호화 키 %s: %v", name, err)
		}
	}
	if len(w.stored) != 0 {
		t.Errorf("거절한 명세서 %d건을 저장했다", len(w.stored))
	}
	w.Cipher = importBox(t, 1)
	full := w.previewData(t, ImportFile{AccountID: w.yen, Data: lines(5000)})
	if full.New != 4999 || len(full.Sample) != 10 {
		t.Errorf("5,000줄 %v, 예시 %d줄", importCounts(full), len(full.Sample))
	}
}

func TestImportStoresSealedOriginal(t *testing.T) {
	w := newImportWorld(t)
	data := importFixture(t, "smbc.csv")
	stored := w.stored[w.preview(t, "smbc.csv").ID]
	if bytes.Contains(stored.Raw.Data, data[:20]) || stored.RawExpiresAt != w.clock.AddDate(0, 0, 1) {
		t.Errorf("확정하지 않은 명세서의 보관 기한 %s", stored.RawExpiresAt)
	}
	w.commit(t, ImportCommit{ImportID: stored.ID})
	if until := w.stored[stored.ID].RawExpiresAt; until != w.clock.AddDate(0, 0, 30) {
		t.Errorf("확정한 명세서의 보관 기한 %s", until)
	}
	if plain, err := w.Cipher.Open("ledger_imports", stored.ID, *stored.Raw); err != nil || !bytes.Equal(plain, data) {
		t.Errorf("원본을 열 수 없다: %v", err)
	}
	if _, err := w.Cipher.Open("ledger_imports", importID(t), *stored.Raw); !errors.Is(err, secret.ErrUnreadable) {
		t.Errorf("다른 행에서 열었다: %v", err)
	}
}

func TestImportJob(t *testing.T) {
	w := newImportWorld(t)
	preview := w.preview(t, "paypay.csv")
	ids := w.commit(t, ImportCommit{ImportID: preview.ID}).Succeeded
	payload, err := json.Marshal(w.jobs[0].Payload)
	if err != nil {
		t.Fatal(err)
	}
	run := func(attempts int) error {
		return w.JobHandlers()[ImportJob](t.Context(), domain.OutboxJob{Payload: payload, OwnerSub: ptr(userA), Attempts: attempts, MaxAttempts: 6})
	}
	broken := errors.New("DB 연결")
	w.failing[ids[1]] = broken
	if err := run(1); !errors.Is(err, broken) || len(w.handled) != 4 || w.stored[preview.ID].State != ImportCommitted {
		t.Errorf("첫 시도 %v, 처리 %d건, %s", err, len(w.handled), w.stored[preview.ID].State)
	}
	if err := run(6); !errors.Is(err, broken) || len(w.handled) != 4 || w.stored[preview.ID].State != ImportFailed {
		t.Errorf("마지막 시도 %v, 처리 %d건, %s", err, len(w.handled), w.stored[preview.ID].State)
	}
	value := w.stored[preview.ID]
	value.State = ImportCommitted
	w.stored[preview.ID] = value
	clear(w.failing)
	if err := run(2); err != nil || len(w.handled) != 5 || w.stored[preview.ID].State != ImportDone {
		t.Errorf("다시 실행 %v, 처리 %d건, %s", err, len(w.handled), w.stored[preview.ID].State)
	}
	if err := w.JobHandlers()[ImportJob](t.Context(), domain.OutboxJob{Payload: []byte(`{}`)}); !errors.Is(err, domain.ErrValidation) {
		t.Errorf("잘못된 작업: %v", err)
	}
	w.Matcher = nil
	if err := run(1); !errors.Is(err, ErrNotReady) {
		t.Errorf("연결하지 않은 Matcher: %v", err)
	}
}
