package ledger

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/secret"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

// ImportJob은 확정한 명세서의 결제를 차례로 거래와 연결하거나 거래로 만든다.
const ImportJob = "ledger.import"

const (
	importTable       = "ledger_imports"
	previewRawDays    = 1  // 확정하지 않은 명세서의 보관 기간
	importRawDays     = 30 // 확정한 뒤의 보관 기간
	importProfileName = 60
)

// Imports는 명세서이다. 줄의 저장, 판정, 거래 생성은 Sink, Previewer, Matcher에 맡긴다. 셋 모두 *Captures이다.
type Imports struct {
	Ledger    *Service
	Repo      ImportRepo
	Jobs      kit.JobQueue
	Cipher    secret.Cipher
	Sink      CaptureSink
	Previewer CapturePreviewer
	Matcher   CaptureMatcher
	Log       *slog.Logger
	Now       func() time.Time // 시험에서만 바꾼다. nil이면 time.Now이다
}

type ImportState string

const (
	ImportPreviewed ImportState = "previewed"
	ImportCommitted ImportState = "committed"
	ImportDone      ImportState = "done"
	ImportFailed    ImportState = "failed"
)

// StoredImport는 올린 명세서 한 건이다. Raw가 nil이면 보관 기간이 지나 원본을 비운 것이다.
type StoredImport struct {
	ID            domain.ID
	AccountID     domain.ID
	ProfileID     *domain.ID
	Spec          json.RawMessage // 미리 보기에 쓴 형식. 형식을 찾지 못했으면 nil
	Encoding      string
	SHA256        []byte
	Raw           *secret.Sealed
	RawExpiresAt  time.Time
	State         ImportState
	ExcludedLines []int
}

// LogValue는 형식과 원문이 로그에 남지 않게 한다.
func (StoredImport) LogValue() slog.Value { return masked }

// ImportRepo는 Imports의 저장소이다. postgres/ledger의 Repository가 구현한다. 명세서는 올린 사람만 읽고 쓴다.
type ImportRepo interface {
	// ImportProfiles는 처음부터 있던 형식, 사람이 저장한 형식의 순서이다.
	ImportProfiles(ctx context.Context) ([]ImportProfile, error)
	// SaveImportProfile은 이름이 같은 형식을 바꾼다. 처음부터 있던 형식의 이름이면 domain.ErrAlreadyExists이다.
	SaveImportProfile(ctx context.Context, profile ImportProfile) (ImportProfile, error)
	// SaveImport는 같은 계정에 같은 파일로 만든 미리 보기가 남아 있으면 새 미리 보기로 바꾼다.
	SaveImport(ctx context.Context, userSub string, value StoredImport) error
	// LockImport는 트랜잭션이 끝날 때까지 행을 잠근다.
	LockImport(ctx context.Context, userSub string, id domain.ID) (StoredImport, error)
	// CommitImport는 상태를 committed로 바꾸고 형식, 제외한 줄, 원본의 보관 기한을 저장한다.
	CommitImport(ctx context.Context, userSub string, value StoredImport) error
	// FinishImport는 committed인 명세서의 상태만 바꾼다.
	FinishImport(ctx context.Context, userSub string, id domain.ID, state ImportState) error
	// ImportCaptures는 명세서로 저장한 결제이다. fresh이면 아직 한 번도 처리하지 않은 결제만 반환한다.
	ImportCaptures(ctx context.Context, userSub string, id domain.ID, fresh bool) ([]domain.ID, error)
}

var _ ImportUseCases = (*Imports)(nil)

type importPayload struct {
	ImportID domain.ID `json:"import_id"`
}

func (i *Imports) now() time.Time {
	if i.Now != nil {
		return i.Now()
	}
	return time.Now()
}

func (i *Imports) ListProfiles(ctx context.Context, _ string) ([]ImportProfile, error) {
	return i.Repo.ImportProfiles(ctx)
}

// account는 명세서를 넣을 수 있는 계정이다. 상대의 계정은 잔액만 공개했어도 넣을 수 없다.
func (i *Imports) account(ctx context.Context, userSub string, id domain.ID) (Account, error) {
	account, err := i.Ledger.account(ctx, userSub, id)
	if errors.Is(err, domain.ErrNotFound) {
		return Account{}, invalid("계정")
	}
	if err == nil && !account.ownedBy(userSub) {
		return Account{}, domain.ErrForbidden
	}
	return account, err
}

func (i *Imports) Preview(ctx context.Context, userSub string, in ImportFile) (ImportPreview, error) {
	if in.ProfileID != nil && len(in.Spec) > 0 {
		return ImportPreview{}, invalid("명세서 형식")
	}
	if len(in.Data) > MaxImportBytes {
		return ImportPreview{}, ErrTooLarge
	}
	if i.Cipher == nil {
		return ImportPreview{}, ErrNotReady
	}
	account, err := i.account(ctx, userSub, in.AccountID)
	if err != nil {
		return ImportPreview{}, err
	}
	id, err := newID()
	if err != nil {
		return ImportPreview{}, err
	}
	sealed, err := i.Cipher.Seal(importTable, id, in.Data) // 키가 없으면 파일을 읽기 전에 멈춘다.
	if err != nil {
		return ImportPreview{}, err
	}
	texts, err := decodeImport(in.Data)
	if err != nil {
		return ImportPreview{}, err
	}
	match, known, err := i.match(ctx, texts, in)
	if err != nil {
		return ImportPreview{}, err
	}
	sum := sha256.Sum256(in.Data)
	stored := StoredImport{ID: id, AccountID: account.ID, Encoding: texts[0].encoding, SHA256: sum[:], Raw: &sealed,
		RawExpiresAt: i.now().AddDate(0, 0, previewRawDays), State: ImportPreviewed}
	preview := ImportPreview{ID: id, Encoding: texts[0].encoding}
	records := texts[0].records
	if known {
		for _, text := range texts {
			if text.encoding == match.encoding {
				records = text.records
			}
		}
		stored.Encoding, preview.Encoding, preview.Columns = match.encoding, match.encoding, match.layout.columns
		if match.profile != nil {
			stored.ProfileID, preview.ProfileID = &match.profile.ID, &match.profile.ID
		}
		if stored.Spec, err = json.Marshal(match.layout.spec); err != nil {
			return ImportPreview{}, err
		}
		rows, err := i.judge(ctx, match.layout, importOwner{userSub: userSub, account: account, importID: id})
		if err != nil {
			return ImportPreview{}, err
		}
		for _, row := range rows {
			preview.add(row)
		}
	} else {
		preview.Columns = importOutline(records)
	}
	preview.Sample = importSample(records)
	return preview, i.Repo.SaveImport(ctx, userSub, stored)
}

// match는 지정한 형식이나 저장한 형식에서 파일과 맞는 것을 찾는다.
// 직접 지정한 열이 파일에 없으면 잘못 지정한 것이므로 거절하고, 저장한 형식이 맞지 않으면 열을 지정하게 한다.
func (i *Imports) match(ctx context.Context, texts []importText, in ImportFile) (importMatch, bool, error) {
	if len(in.Spec) > 0 {
		spec, err := parseImportSpec(in.Spec)
		if err != nil {
			return importMatch{}, false, err
		}
		match, ok := matchImport(texts, spec)
		if !ok {
			return importMatch{}, false, invalid("명세서의 열")
		}
		return match, true, nil
	}
	profiles, err := i.Repo.ImportProfiles(ctx)
	if err != nil {
		return importMatch{}, false, err
	}
	if in.ProfileID == nil {
		match, ok := detectImport(texts, profiles)
		return match, ok, nil
	}
	at := slices.IndexFunc(profiles, func(profile ImportProfile) bool { return profile.ID == *in.ProfileID })
	if at < 0 {
		return importMatch{}, false, invalid("명세서 형식")
	}
	spec, err := parseImportSpec(profiles[at].Spec)
	if err != nil {
		return importMatch{}, false, err
	}
	match, ok := matchImport(texts, spec)
	match.profile = &profiles[at]
	return match, ok, nil
}

// importJudged는 저장된 결제와 비교한 줄이다.
type importJudged struct {
	importLine
	transactionID *domain.ID
}

// judge는 파일의 줄을 읽고 지금 저장된 결제, 거래와 비교한다. 미리 보기와 확정이 함께 쓴다.
func (i *Imports) judge(ctx context.Context, layout importLayout, owner importOwner) ([]importJudged, error) {
	lines, err := layout.lines(owner)
	if err != nil {
		return nil, err
	}
	rows := make([]importJudged, len(lines))
	var captures []NewCapture
	var at []int
	for n, line := range lines {
		rows[n].importLine = line
		if line.capture != nil && line.status == "" {
			captures, at = append(captures, *line.capture), append(at, n)
		}
	}
	if len(captures) == 0 {
		return rows, nil
	}
	found, err := i.Previewer.PreviewCaptures(ctx, owner.userSub, captures)
	if err != nil {
		return nil, err
	}
	if len(found) != len(captures) {
		return nil, errors.New("명세서 판정의 수가 줄의 수와 다릅니다")
	}
	for n, value := range found {
		row := &rows[at[n]]
		row.transactionID = value.TransactionID
		switch value.Status {
		case PreviewDuplicate:
			row.status = ImportDuplicate
		case PreviewMatched:
			row.status = ImportMatched
		default:
			row.status = ImportNew
		}
	}
	return rows, nil
}

func (p *ImportPreview) add(row importJudged) {
	value := ImportRow{Line: row.line, Status: row.status, OccurredOn: row.on, TransactionID: row.transactionID}
	if row.capture != nil {
		value.Amount, value.MerchantText = row.capture.Amount, row.capture.MerchantText
	}
	if row.code != "" {
		value.Message = &row.code
	}
	switch row.status {
	case ImportNew:
		p.New++
	case ImportDuplicate:
		p.Duplicates++
	case ImportMatched:
		p.Matched++
	case ImportSkipped:
		p.Skipped++
	case ImportError:
		p.Errors++
	}
	p.Rows = append(p.Rows, value)
}

// Commit은 결제만 저장한다. 거래는 ImportJob이 만든다.
func (i *Imports) Commit(ctx context.Context, userSub string, in ImportCommit) (BatchResult, error) {
	excluded := slices.Clone(in.ExcludeLines)
	slices.Sort(excluded)
	excluded = slices.Compact(excluded)
	if len(excluded) > maxImportLines || len(excluded) > 0 && excluded[0] < 1 {
		return BatchResult{}, invalid("제외할 줄")
	}
	var result BatchResult
	err := i.Ledger.Tx.WithinTx(ctx, func(ctx context.Context) error {
		result = BatchResult{}
		stored, err := i.Repo.LockImport(ctx, userSub, in.ImportID)
		if err != nil {
			return err
		}
		if stored.State != ImportPreviewed {
			if !slices.Equal(stored.ExcludedLines, excluded) {
				return fmt.Errorf("%w: 다른 내용으로 확정한 명세서", domain.ErrConflict)
			}
			result.Succeeded, err = i.Repo.ImportCaptures(ctx, userSub, stored.ID, false)
			return err
		}
		if stored.Raw == nil || !i.now().Before(stored.RawExpiresAt) {
			return fmt.Errorf("%w: 보관 기간이 지난 명세서", domain.ErrConflict)
		}
		if len(stored.Spec) == 0 {
			return invalid("명세서 형식")
		}
		account, err := i.account(ctx, userSub, stored.AccountID)
		if err != nil {
			return err
		}
		captures, err := i.reread(ctx, stored, importOwner{userSub: userSub, account: account, importID: stored.ID}, excluded)
		if err != nil {
			return err
		}
		if len(in.SaveProfile) > 0 {
			if stored.ProfileID, err = i.saveProfile(ctx, stored, in.SaveProfile); err != nil {
				return err
			}
		}
		if result.Succeeded, err = i.save(ctx, userSub, captures); err != nil {
			return err
		}
		stored.ExcludedLines, stored.RawExpiresAt = excluded, i.now().AddDate(0, 0, importRawDays)
		if err := i.Repo.CommitImport(ctx, userSub, stored); err != nil {
			return err
		}
		_, err = i.Jobs.EnqueueJob(ctx, kit.Job{Type: ImportJob, DedupKey: ImportJob + ":" + stored.ID.String(),
			Payload: importPayload{ImportID: stored.ID}, OwnerSub: &userSub})
		return err
	})
	if err != nil {
		return BatchResult{}, err
	}
	return result, nil
}

// reread는 보관한 원본을 다시 읽어 지금 저장할 결제를 고른다. 미리 본 뒤에 생긴 중복은 빠진다.
func (i *Imports) reread(ctx context.Context, stored StoredImport, owner importOwner, excluded []int) ([]NewCapture, error) {
	if i.Cipher == nil {
		return nil, ErrNotReady
	}
	data, err := i.Cipher.Open(importTable, stored.ID, *stored.Raw)
	if errors.Is(err, secret.ErrUnreadable) { // 키를 바꾼 뒤 이전 키까지 없앴다. 파일을 다시 올려야 한다.
		return nil, fmt.Errorf("%w: %w", domain.ErrConflict, err)
	}
	if err != nil {
		return nil, err
	}
	spec, err := parseImportSpec(stored.Spec)
	if err != nil {
		return nil, err
	}
	text, ok := importDecode(data, stored.Encoding)
	if !ok {
		return nil, invalid("명세서의 인코딩")
	}
	layout, ok := spec.fit(importText{stored.Encoding, readImport(text)})
	if !ok {
		return nil, invalid("명세서의 열")
	}
	rows, err := i.judge(ctx, layout, owner)
	if err != nil {
		return nil, err
	}
	for _, line := range excluded {
		if !slices.ContainsFunc(rows, func(row importJudged) bool { return row.line == line }) {
			return nil, invalid("제외할 줄")
		}
	}
	var captures []NewCapture
	for _, row := range rows {
		if _, skip := slices.BinarySearch(excluded, row.line); !skip && (row.status == ImportNew || row.status == ImportMatched) {
			captures = append(captures, *row.capture)
		}
	}
	return captures, nil
}

// save는 새로 저장한 결제의 ID를 반환한다. 판정한 뒤에 다른 요청이 먼저 저장한 결제는 넣지 않는다.
func (i *Imports) save(ctx context.Context, userSub string, captures []NewCapture) ([]domain.ID, error) {
	if len(captures) == 0 {
		return nil, nil
	}
	batch, err := i.Sink.SaveCaptures(ctx, userSub, captures)
	if err != nil {
		return nil, err
	}
	saved := make(map[domain.ID]bool, len(batch.Captures))
	for _, capture := range batch.Captures {
		saved[capture.ID] = true
	}
	var ids []domain.ID
	for _, capture := range captures {
		if saved[capture.ID] {
			ids = append(ids, capture.ID)
		}
	}
	return ids, nil
}

// saveProfile은 지정한 형식을 저장해 다음에 같은 파일을 바로 알아보게 한다. spec이 없으면 미리 보기에 쓴 형식이다.
func (i *Imports) saveProfile(ctx context.Context, stored StoredImport, raw json.RawMessage) (*domain.ID, error) {
	var in struct {
		Name string          `json:"name"`
		Spec json.RawMessage `json:"spec"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, invalid("저장할 형식")
	}
	name, err := text(in.Name, "형식의 이름", importProfileName)
	if err != nil {
		return nil, err
	}
	if len(in.Spec) == 0 {
		in.Spec = stored.Spec
	}
	spec, err := parseImportSpec(in.Spec)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(spec.Encodings, stored.Encoding) {
		spec.Encodings = append(spec.Encodings, stored.Encoding)
	}
	id, err := newID()
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(spec) // 모르는 칸은 저장하지 않는다.
	if err != nil {
		return nil, err
	}
	profile, err := i.Repo.SaveImportProfile(ctx, ImportProfile{ID: id, Name: name, Spec: body})
	return &profile.ID, err
}

// JobHandlers는 작업 종류별 처리 함수이다.
func (i *Imports) JobHandlers() map[string]func(context.Context, domain.OutboxJob) error {
	return map[string]func(context.Context, domain.OutboxJob) error{ImportJob: i.handle}
}

// handle은 결제를 하나씩 따로 커밋한다. 도중에 멈춰도 처리하지 않은 결제부터 이어서 한다.
// 한 결제가 실패해도 나머지를 처리하고, 실패한 결제는 작업을 다시 실행할 때 처리한다.
func (i *Imports) handle(ctx context.Context, job domain.OutboxJob) error {
	var payload importPayload
	if err := json.Unmarshal(job.Payload, &payload); err != nil || job.OwnerSub == nil || !payload.ImportID.Valid() {
		return fmt.Errorf("%w: %s 작업", domain.ErrValidation, ImportJob)
	}
	if i.Matcher == nil {
		return ErrNotReady
	}
	owner := *job.OwnerSub
	ids, err := i.Repo.ImportCaptures(ctx, owner, payload.ImportID, true)
	if err != nil {
		return err
	}
	var failed error
	failures := 0
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			failed = err
			break
		}
		if err := i.Matcher.MatchCapture(ctx, owner, id); err != nil && !errors.Is(err, domain.ErrNotFound) {
			failures++
			if failed == nil {
				failed = err
			}
		}
	}
	if failed == nil {
		return i.Repo.FinishImport(ctx, owner, payload.ImportID, ImportDone)
	}
	if i.Log != nil {
		i.Log.Warn("명세서의 결제를 처리하지 못했습니다", "import_id", payload.ImportID, "captures", len(ids), "failures", failures)
	}
	if job.MaxAttempts > 0 && job.Attempts >= job.MaxAttempts && !errors.Is(failed, context.Canceled) {
		// 작업의 제한 시간이 끝났어도 마지막 상태는 남긴다.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		return errors.Join(failed, i.Repo.FinishImport(ctx, owner, payload.ImportID, ImportFailed))
	}
	return failed
}
