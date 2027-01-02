package receipts

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"slices"
	"strings"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/receipt"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const (
	promptVersion = "receipt_v1"
	parseTimeout  = 280 * time.Second // 작업의 제한 시간과 같다
	callTimeout   = 90 * time.Second
	saveReserve   = 4 * time.Second // 결과를 저장할 시간
	saveTimeout   = 5 * time.Second
	minCallTime   = 5 * time.Second

	pdfRetrySuffix = ":pdfretry"
)

// failure는 다시 실행해도 결과가 같은 인식 실패이다. receipt_scans.failure_code에 저장하고 작업은 정상으로 끝낸다.
// dead 작업이 한 건이라도 있으면 경보가 울리므로 오류로 반환하지 않는다.
type failure string

func (f failure) Error() string { return "receipt recognition failed: " + string(f) }

const (
	failModel       failure = "MODEL_UNAVAILABLE"
	failImage       failure = "IMAGE_UNREADABLE"
	failFileMissing failure = "FILE_MISSING"
	failTruncated   failure = "RESPONSE_TRUNCATED"
	failRefused     failure = "RESPONSE_REFUSED"
	failFormat      failure = "RESPONSE_FORMAT"
	failNotReceipt  failure = "NOT_RECEIPT"
	failBooking     failure = "BOOKING_FAILED"
)

// errRetryPDF는 기본 모델이 두 번 실패한 PDF이다. 예비 모델에 보내지 않고 10분 뒤에 다시 시도한다.
var errRetryPDF = errors.New("pdf recognition postponed")

// JobHandlers는 작업 처리기에 등록할 함수이다.
func (s *Service) JobHandlers() map[string]func(context.Context, domain.OutboxJob) error {
	return map[string]func(context.Context, domain.OutboxJob) error{ParseJob: s.parse}
}

func (s *Service) parse(ctx context.Context, job domain.OutboxJob) error {
	var payload ParsePayload
	if err := json.Unmarshal(job.Payload, &payload); err != nil || job.OwnerSub == nil {
		return fmt.Errorf("%w: %s 작업", domain.ErrValidation, ParseJob)
	}
	run := &recognition{service: s, owner: *job.OwnerSub, deadline: s.now().Add(parseTimeout), model: ModelPrimary}
	if limit, ok := ctx.Deadline(); ok && limit.Before(run.deadline) {
		run.deadline = limit
	}
	claimed, err := s.claim(ctx, run, payload)
	if err != nil || !claimed {
		return err
	}
	err = run.execute(ctx)
	retried := job.DedupKey != nil && strings.HasSuffix(*job.DedupKey, pdfRetrySuffix)
	var failed failure
	switch {
	case err == nil:
		return nil
	case errors.Is(err, errRetryPDF) && !retried:
		return s.postpone(ctx, run, payload)
	case errors.Is(err, errRetryPDF):
		failed = failModel
	case errors.As(err, &failed):
	case job.MaxAttempts > 0 && job.Attempts >= job.MaxAttempts && !errors.Is(err, context.Canceled):
		// 저장소나 모델에 연결하지 못한 오류는 작업이 다시 실행한다. 마지막 시도이면 실패로 남긴다.
		failed = failModel
	default:
		return err
	}
	s.log().Warn("receipt recognition failed", "scan_id", run.scan.ID.String(), "code", string(failed))
	return s.fail(ctx, run, failed)
}

// claim은 스캔을 reading으로 바꾸고 시도 횟수를 올린다. 결과를 저장할 때 횟수가 다르면 다른 작업이 이어받은 것이다.
// 공개 범위를 바꿔도 버전이 오르므로, 기다리는 스캔은 버전이 달라져도 처리한다.
func (s *Service) claim(ctx context.Context, run *recognition, payload ParsePayload) (bool, error) {
	claimed := false
	err := s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		scan, err := s.Repo.LockScan(ctx, run.owner, payload.ScanID)
		if errors.Is(err, domain.ErrNotFound) {
			return nil
		}
		if err != nil || scan.Version < payload.Version || scan.State != ScanQueued && scan.State != ScanReading {
			return err
		}
		scan.State = ScanReading
		scan.Attempts++
		run.scan, err = s.Repo.SaveScan(ctx, run.owner, scan, scan.Version)
		claimed = err == nil
		return err
	})
	return claimed, err
}

// finish는 이 작업이 맡은 스캔이 그대로일 때만 change를 실행한다. 그 사이에 지웠거나 다시 인식을 시작했으면 결과를 버린다.
func (s *Service) finish(ctx context.Context, run *recognition, change func(context.Context, Scan) error) error {
	save, cancel := context.WithTimeout(context.WithoutCancel(ctx), saveTimeout)
	defer cancel()
	return s.Tx.WithinTx(save, func(ctx context.Context) error {
		scan, err := s.Repo.LockScan(ctx, run.owner, run.scan.ID)
		if errors.Is(err, domain.ErrNotFound) {
			return nil
		}
		if err != nil || scan.State != ScanReading || scan.Attempts != run.scan.Attempts {
			return err
		}
		return change(ctx, scan)
	})
}

func (s *Service) fail(ctx context.Context, run *recognition, code failure) error {
	return s.finish(ctx, run, func(ctx context.Context, scan Scan) error {
		scan.State, scan.FailureCode = ScanFailed, pointer(string(code))
		run.describe(&scan)
		_, err := s.Repo.SaveScan(ctx, run.owner, scan, scan.Version)
		return err
	})
}

func (s *Service) postpone(ctx context.Context, run *recognition, payload ParsePayload) error {
	return s.finish(ctx, run, func(ctx context.Context, scan Scan) error {
		scan.State = ScanQueued
		run.describe(&scan)
		scan, err := s.Repo.SaveScan(ctx, run.owner, scan, scan.Version)
		if err != nil {
			return err
		}
		return s.enqueueParse(ctx, scan, payload, pdfRetrySuffix, s.now().Add(PDFRetryDelay))
	})
}

// recognition은 작업 한 번의 상태이다.
type recognition struct {
	service  *Service
	owner    string
	scan     Scan
	deadline time.Time
	model    Model  // 마지막으로 답한 모델
	alias    string // usage에 남은 모델 이름
	trip     *TripPeriod
	captured *time.Time
	country  string
}

func (r *recognition) describe(scan *Scan) {
	if r.alias != "" {
		scan.Model, scan.PromptVersion = &r.alias, pointer(promptVersion)
	}
	for i, file := range scan.Files {
		for _, own := range r.scan.Files {
			if own.ID == file.ID {
				scan.Files[i].WidthPX, scan.Files[i].HeightPX, scan.Files[i].DHash = own.WidthPX, own.HeightPX, own.DHash
			}
		}
	}
}

func (r *recognition) execute(ctx context.Context) error {
	s := r.service
	if r.scan.TripID != nil {
		trip, err := s.Trips.TripPeriod(ctx, *r.scan.TripID)
		if err != nil && !errors.Is(err, domain.ErrNotFound) {
			return err
		}
		if err == nil {
			r.trip = &trip
		}
	}
	r.locate()
	parts, err := s.loadParts(ctx, r.scan.Files)
	if err != nil {
		return err
	}
	document, whole, err := r.transcribe(ctx, parts)
	if err != nil {
		return modelFailure(err)
	}
	// 나눠서 읽은 답은 어느 조각이 틀렸는지 알 수 없으므로 다시 인식하지 않는다.
	if whole {
		document = r.recheck(ctx, parts, document)
	}
	var booking *domain.VoucherDraft
	if draft, shared, err := r.audience(ctx, document.DocType == receipt.DocBooking && s.Bookings != nil); err != nil {
		return err
	} else if draft {
		if booking, err = r.parseBooking(ctx, shared); err != nil && len(document.Receipts) == 0 {
			return err
		}
	} else if document.DocType != receipt.DocBooking && len(document.Receipts) == 0 {
		return failNotReceipt
	}
	return r.save(ctx, document, booking)
}

// locate는 모델에 알려 줄 촬영 시각과 나라를 정한다. 좌표는 쓰지 않는다.
func (r *recognition) locate() {
	name := ""
	if r.scan.CapturedTZ != nil {
		name = *r.scan.CapturedTZ
	} else if r.trip != nil {
		name = r.trip.Timezone
	}
	r.country = map[string]string{"Asia/Tokyo": "JP", "Asia/Seoul": "KR"}[name]
	if r.scan.CapturedAt == nil {
		return
	}
	captured := *r.scan.CapturedAt
	if zone, err := loadZone(name); err == nil {
		captured = captured.In(zone)
	}
	r.captured = &captured
}

// modelFailure는 모델이 준 쓸 수 없는 답을 실패로 바꾼다. 연결 오류는 작업이 다시 실행하도록 그대로 둔다.
func modelFailure(err error) error {
	switch {
	case errors.Is(err, ErrTruncated):
		return failTruncated
	case errors.Is(err, ErrRefused):
		return failRefused
	case errors.Is(err, ErrFormat), errors.Is(err, receipt.ErrInvalid), errors.Is(err, domain.ErrValidation):
		return failFormat
	}
	return err
}

// transcribe는 답이 잘리면 쪽을 반으로 나눠 다시 요청하고 두 답을 합친다. 한 번에 모두 읽었으면 whole이 참이다.
func (r *recognition) transcribe(ctx context.Context, parts []part) (document receipt.ParsedDocument, whole bool, err error) {
	if fitsRequest(parts) {
		document, err = r.ask(ctx, parts)
		if !errors.Is(err, ErrTruncated) {
			return document, true, err
		}
	}
	first, second := parts[:len(parts)/2], parts[len(parts)/2:]
	if len(parts) == 1 {
		top, bottom, ok := halve(ctx, parts[0])
		if !ok {
			return document, false, ErrTruncated
		}
		first, second = []part{top}, []part{bottom}
	}
	left, _, err := r.transcribe(ctx, first)
	if err != nil {
		return document, false, err
	}
	right, _, err := r.transcribe(ctx, second)
	if err != nil {
		return document, false, err
	}
	return joinDocuments(left, right), false, nil
}

func fitsRequest(parts []part) bool {
	total := 0
	for _, part := range parts {
		total += len(part.Data)
	}
	return len(parts) <= maxScanFiles && (total <= maxScanBytes || len(parts) == 1)
}

// ask는 기본 모델이 5xx나 시간 초과로 두 번 실패하면 예비 모델을 한 번 부른다. PDF는 예비 모델에 보내지 않는다.
func (r *recognition) ask(ctx context.Context, parts []part) (receipt.ParsedDocument, error) {
	recognizer := r.service.Recognizer
	var err error
	for range 2 {
		var document receipt.ParsedDocument
		document, err = r.call(ctx, ModelPrimary, EffortLow, parts, "")
		if err == nil || !recognizer.ShouldFallback(err, false) {
			return document, err
		}
		if ctx.Err() != nil {
			return receipt.ParsedDocument{}, ctx.Err()
		}
	}
	if recognizer.ReceiptHasPDF(modelPages(parts)) {
		return receipt.ParsedDocument{}, errRetryPDF
	}
	document, err := r.call(ctx, ModelFallback, EffortLow, parts, "")
	switch {
	case err == nil, errors.Is(err, ErrTruncated), errors.Is(err, ErrRefused), errors.Is(err, ErrFormat), ctx.Err() != nil:
		return document, err
	}
	return receipt.ParsedDocument{}, failModel
}

func modelPages(parts []part) []Page {
	pages := make([]Page, len(parts))
	for i, part := range parts {
		pages[i] = part.Page
	}
	return pages
}

// call은 모델을 한 번 부른다. 오류가 있어도 비용은 들었으므로 결과의 저장과 다른 트랜잭션에서 사용량을 먼저 더한다.
func (r *recognition) call(ctx context.Context, model Model, effort string, parts []part, feedback string) (receipt.ParsedDocument, error) {
	left := r.deadline.Sub(r.service.now()) - saveReserve
	if left < minCallTime {
		return receipt.ParsedDocument{}, failModel
	}
	limited, cancel := context.WithTimeout(ctx, min(callTimeout, left))
	answer, err := r.service.Recognizer.Recognize(limited, RecognizeInput{Model: model, Effort: effort, Pages: modelPages(parts),
		Captured: r.captured, Country: r.country, Feedback: feedback})
	cancel()
	if usageErr := r.addUsage(ctx, answer.Usage); usageErr != nil {
		return receipt.ParsedDocument{}, usageErr
	}
	if err != nil {
		return receipt.ParsedDocument{}, err
	}
	r.model = model
	raw, err := withoutNUL(answer.Raw)
	if err != nil {
		return receipt.ParsedDocument{}, ErrFormat
	}
	document, err := receipt.DecodeDocument(raw)
	if err != nil {
		return receipt.ParsedDocument{}, fmt.Errorf("%w: %w", ErrFormat, err)
	}
	for i := range document.Receipts {
		document.Receipts[i].Pages = originalPages(document.Receipts[i].Pages, parts)
	}
	return document, nil
}

func (r *recognition) addUsage(ctx context.Context, usage Usage) error {
	if usage.Model == "" {
		return nil // 모델을 부르기 전에 실패했다
	}
	r.alias = usage.Model
	save, cancel := context.WithTimeout(context.WithoutCancel(ctx), saveTimeout)
	defer cancel()
	return r.service.Tx.WithinTx(save, func(ctx context.Context) error {
		return r.service.Repo.AddUsage(ctx, r.owner, r.scan.ID, usage)
	})
}

// withoutNUL은 PostgreSQL의 text와 jsonb에 저장할 수 없는 문자 U+0000을 지운다.
func withoutNUL(raw json.RawMessage) (json.RawMessage, error) {
	if !bytes.Contains(raw, []byte(`\u0000`)) {
		return raw, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	var clean func(any) any
	clean = func(value any) any {
		switch value := value.(type) {
		case string:
			return strings.ReplaceAll(value, "\x00", "")
		case []any:
			for i := range value {
				value[i] = clean(value[i])
			}
		case map[string]any:
			for key := range value {
				value[key] = clean(value[key])
			}
		}
		return value
	}
	return json.Marshal(clean(value))
}

// originalPages는 모델이 답한 조각 번호를 스캔의 쪽 번호로 바꾼다. 번호가 없거나 잘못되었으면 보낸 쪽을 모두 넣는다.
func originalPages(numbers []int, parts []part) []int {
	var pages []int
	for _, number := range numbers {
		if number >= 1 && number <= len(parts) {
			pages = append(pages, parts[number-1].page)
		}
	}
	if len(pages) == 0 {
		for _, part := range parts {
			pages = append(pages, part.page)
		}
	}
	slices.Sort(pages)
	return slices.Compact(pages)
}

// recheck는 계산이 맞지 않으면 틀린 식과 차이를 알려 주고 한 번 더 인식한다. 다시 읽은 답이 더 나쁘면 앞의 답을 쓴다.
func (r *recognition) recheck(ctx context.Context, parts []part, document receipt.ParsedDocument) receipt.ParsedDocument {
	note, failures := checkDocument(document)
	if failures == 0 || r.deadline.Sub(r.service.now()) < callTimeout {
		return document
	}
	again, err := r.call(ctx, r.model, EffortMedium, parts, note)
	if err != nil || len(again.Receipts) == 0 {
		return document
	}
	if _, left := checkDocument(again); left > failures {
		return document
	}
	return again
}

// checkDocument는 영수증마다 실패한 식을 모은다. 숫자를 읽을 수 없는 영수증은 실패 하나로 센다.
func checkDocument(document receipt.ParsedDocument) (note string, failures int) {
	var notes strings.Builder
	for i, parsed := range document.Receipts {
		exponent := exponentOf(parsed)
		report, err := receipt.RunChecks(parsed, exponent)
		if err != nil {
			fmt.Fprintf(&notes, "receipts[%d]: some numbers are not plain decimals.\n", i)
			failures++
			continue
		}
		if text := report.RetryNote(exponent); text != "" {
			fmt.Fprintf(&notes, "receipts[%d]\n%s", i, text)
			failures += len(report.Failures())
		}
	}
	return notes.String(), failures
}

// joinDocuments는 나눠서 읽은 두 답을 합친다. 경계에 걸친 영수증 한 장이 둘로 나뉘었으면 다시 한 장으로 잇는다.
func joinDocuments(left, right receipt.ParsedDocument) receipt.ParsedDocument {
	joined := receipt.ParsedDocument{DocType: left.DocType, Receipts: slices.Clone(left.Receipts)}
	if len(left.Receipts) == 0 && len(right.Receipts) > 0 {
		joined.DocType = right.DocType
	}
	rest := right.Receipts
	if last := len(joined.Receipts) - 1; last >= 0 && len(rest) > 0 && continues(joined.Receipts[last], rest[0]) {
		joined.Receipts[last] = joinReceipts(joined.Receipts[last], rest[0])
		rest = rest[1:]
	}
	joined.Receipts = append(joined.Receipts, rest...)
	return joined
}

// continues는 앞쪽에 합계가 없고 뒤쪽에 가게와 날짜가 없으면 한 장이 잘린 것으로 본다.
func continues(top, bottom receipt.ParsedReceipt) bool {
	return top.Total == nil && bottom.Merchant == nil && (bottom.IssuedDate == nil || top.IssuedDate == nil || *top.IssuedDate == *bottom.IssuedDate)
}

func joinReceipts(top, bottom receipt.ParsedReceipt) receipt.ParsedReceipt {
	joined := top
	joined.Pages = slices.Compact(slices.Sorted(slices.Values(slices.Concat(top.Pages, bottom.Pages))))
	skipped := overlapping(top.Items, bottom.Items)
	joined.Items = slices.Concat(top.Items, bottom.Items[skipped:])
	joined.Discounts = slices.Concat(top.Discounts, bottom.Discounts)
	joined.Taxes = slices.Concat(top.Taxes, bottom.Taxes)
	joined.Payments = slices.Concat(top.Payments, bottom.Payments)
	fill(&joined.Branch, bottom.Branch)
	fill(&joined.Tel, bottom.Tel)
	fill(&joined.Address, bottom.Address)
	fill(&joined.RegNo, bottom.RegNo)
	fill(&joined.IssuedDate, bottom.IssuedDate)
	fill(&joined.IssuedTime, bottom.IssuedTime)
	fill(&joined.Currency, bottom.Currency)
	fill(&joined.Subtotal, bottom.Subtotal)
	fill(&joined.TaxTotal, bottom.TaxTotal)
	fill(&joined.Total, bottom.Total)
	fill(&joined.PointsUsed, bottom.PointsUsed)
	fill(&joined.PointsEarned, bottom.PointsEarned)
	fill(&joined.ReceiptNo, bottom.ReceiptNo)
	fill(&joined.ApprovalNo, bottom.ApprovalNo)
	fill(&joined.People, bottom.People)
	if joined.TaxMode == receipt.TaxUnknown || joined.TaxMode == receipt.TaxNone {
		joined.TaxMode = bottom.TaxMode
	}
	joined.Handwritten = top.Handwritten || bottom.Handwritten
	joined.CutOff = false // 조각의 끝에서 잘린 것은 실제 영수증의 잘림이 아니다
	joined.Unsure = slices.Clone(top.Unsure)
	for _, path := range bottom.Unsure {
		path = localPath(path)
		var index int
		var field string
		if count, _ := fmt.Sscanf(path, "items[%d]%s", &index, &field); count >= 1 {
			if index < skipped {
				continue
			}
			path = fmt.Sprintf("items[%d]%s", index-skipped+len(top.Items), field)
		}
		joined.Unsure = append(joined.Unsure, path)
	}
	return joined
}

func fill[T any](target **T, value *T) {
	if *target == nil {
		*target = value
	}
}

// overlapping은 겹친 부분에서 두 번 읽은 줄의 수이다.
func overlapping(top, bottom []receipt.ParsedItem) int {
	for count := min(len(top), len(bottom)); count > 0; count-- {
		if slices.EqualFunc(top[len(top)-count:], bottom[:count], func(a, b receipt.ParsedItem) bool {
			return money.NormalizeMerchant(a.Raw) == money.NormalizeMerchant(b.Raw) && sameValue(a.Amount, b.Amount)
		}) {
			return count
		}
	}
	return 0
}

// audience는 인식하는 동안 스캔을 지웠거나 개인으로 바꿨는지 다시 확인한다. 예약이 아니거나 지운 스캔이면 exists가 거짓이다.
func (r *recognition) audience(ctx context.Context, booking bool) (exists, shared bool, err error) {
	if !booking {
		return false, false, nil
	}
	scan, err := r.service.Repo.Scan(ctx, r.owner, r.scan.ID)
	if errors.Is(err, domain.ErrNotFound) {
		return false, false, nil
	}
	return err == nil, scan.Visibility == ledger.VisibilityShared && r.scan.Visibility == ledger.VisibilityShared, err
}

// parseBooking은 첫 쪽만 예약표 인식에 넘긴다. 사진은 EXIF를 지운 JPEG으로 바꿔 보낸다.
// 여행을 넘기면 원본이 두 사람이 함께 보는 여행 사진이 된다. 비공개 스캔이면 여행을 넘기지 않아 원본이 스캔에만 남는다.
func (r *recognition) parseBooking(ctx context.Context, shared bool) (*domain.VoucherDraft, error) {
	left := r.deadline.Sub(r.service.now()) - saveReserve
	if left < minCallTime {
		return nil, failBooking
	}
	limited, cancel := context.WithTimeout(ctx, left)
	defer cancel()
	file := r.scan.Files[0]
	data, err := r.service.loadFile(limited, file)
	if err != nil {
		return nil, err
	}
	mimeType := file.MIMEType
	if mimeType != mimePDF {
		if data, err = plainJPEG(limited, data); err != nil {
			return nil, err
		}
		mimeType = mimeJPEG
	}
	var tripID domain.ID
	if r.trip != nil && shared { // 휴지통으로 옮긴 여행에는 저장하지 않는다
		tripID = *r.scan.TripID
	}
	draft, err := r.service.Bookings.ParseBooking(limited, r.owner, tripID, ports.Document{MIMEType: mimeType, Body: bytes.NewReader(data)})
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		r.service.log().Warn("booking draft failed", "scan_id", r.scan.ID.String())
		return nil, failBooking
	}
	return &draft, nil
}

// save는 스캔, 영수증, 자동 확정한 거래, 다음 작업을 한 트랜잭션으로 저장한다.
// 자동 확정에 실패하면 거래 없이 다시 저장해 사람이 확인하게 한다.
func (r *recognition) save(ctx context.Context, document receipt.ParsedDocument, booking *domain.VoucherDraft) error {
	raw, err := json.Marshal(document)
	if err != nil {
		return err
	}
	drafts, err := r.drafts(ctx, document)
	if err != nil {
		return modelFailure(err)
	}
	store := func(confirm bool) error {
		return r.service.finish(ctx, r, func(ctx context.Context, scan Scan) error {
			scan.State, scan.FailureCode, scan.DocType = ScanDone, nil, &document.DocType
			scan.RawResult = raw
			if err := r.service.openBooking(ctx, r.owner, &scan, booking, false); err != nil {
				return err
			}
			r.describe(&scan)
			scan, err := r.service.Repo.SaveScan(ctx, r.owner, scan, scan.Version)
			if err != nil {
				return err
			}
			receipts := make([]Receipt, len(drafts))
			for i, draft := range drafts {
				receipts[i] = draft.receipt
				receipts[i].Visibility = scan.Visibility // 인식하는 동안 바뀔 수 있다
			}
			saved, err := r.service.Repo.ReplaceReceipts(ctx, r.owner, scan.ID, receipts)
			if err != nil {
				return err
			}
			var confirmed []ledger.Transaction
			for _, receipt := range saved {
				if confirm && drafts[receipt.Seq-1].auto {
					result, err := r.service.confirm(ctx, r.owner, receipt, ConfirmInput{SplitByItem: true}, true)
					if err != nil {
						return fmt.Errorf("%w: %w", errAutoConfirm, err)
					}
					receipt = result.Receipt
					confirmed = append(confirmed, result.Transaction)
				}
				if receipt.ReviewState == ReviewDuplicate {
					continue
				}
				if _, err := r.service.Jobs.EnqueueJob(ctx, kit.Job{Type: MatchJob, DedupKey: MatchKey(receipt.ID, receipt.Version),
					Payload: MatchPayload{ReceiptID: receipt.ID, Version: receipt.Version}, OwnerSub: &receipt.OwnerSub}); err != nil {
					return err
				}
			}
			return r.service.notifyConfirmed(ctx, r.owner, confirmed) // 다른 행을 모두 저장한 뒤에 부른다
		})
	}
	if err := store(true); !errors.Is(err, errAutoConfirm) {
		return err
	}
	r.service.log().Warn("receipt auto confirm failed", "scan_id", r.scan.ID.String())
	return store(false)
}

// notifyConfirmed는 사람의 확인 없이 저장한 거래를 알린다.
func (s *Service) notifyConfirmed(ctx context.Context, userSub string, transactions []ledger.Transaction) error {
	if s.Notifier == nil {
		return nil
	}
	for _, transaction := range transactions {
		if _, err := s.Notifier.Notify(ctx, ledger.AutoConfirmedNotice(userSub, transaction)); err != nil {
			return err
		}
	}
	return nil
}

var errAutoConfirm = errors.New("receipt auto confirm failed")

// draftReceipt의 auto가 참이면 사람이 확인하지 않고 거래로 저장한다.
type draftReceipt struct {
	receipt Receipt
	auto    bool
}

// drafts는 모델의 답을 저장할 값으로 바꾸고 가게, 분류, 계정, 중복, 자동 확정 여부를 정한다.
func (r *recognition) drafts(ctx context.Context, document receipt.ParsedDocument) ([]draftReceipt, error) {
	s := r.service
	if len(document.Receipts) == 0 {
		return nil, nil
	}
	stats, err := s.Repo.ReviewStats(ctx, r.owner)
	if err != nil {
		return nil, err
	}
	limit := 100
	accounts, err := s.Ledger.ListAccounts(ctx, r.owner, ledger.AccountQuery{PageRequest: ports.PageRequest{Limit: &limit}})
	if err != nil {
		return nil, err
	}
	drafts := make([]draftReceipt, 0, len(document.Receipts))
	for i, parsed := range document.Receipts {
		current, report, err := r.build(ctx, i+1, parsed, accounts.Items)
		if err != nil {
			return nil, err
		}
		issues, err := r.dateIssues(parsed, current)
		if err != nil {
			return nil, err
		}
		if len(issues) > 0 {
			current.Unsure = addPath(current.Unsure, "issued_date")
		}
		duplicate := receipt.NotDuplicate
		found, err := FindDuplicate(ctx, s.Repo, r.owner, current, r.scan.Files)
		if err != nil {
			return nil, err
		}
		if found != nil {
			duplicate, current.DuplicateOf = found.Reason, &found.ReceiptID
			original, err := s.Repo.Receipt(ctx, r.owner, found.ReceiptID)
			if err != nil && !errors.Is(err, domain.ErrNotFound) {
				return nil, err
			}
			// 공개 범위가 다르면 상대에게 보이는 자료가 달라지므로 사람이 정한다.
			if err == nil && found.Certain && original.Visibility == current.Visibility {
				current.ReviewState, current.TransactionID = ReviewDuplicate, found.TransactionID
			}
		}
		// 메일의 영수증은 본인이 확인하며 공개 여부를 정해야 하므로 자동으로 확정하지 않는다.
		draft := draftReceipt{receipt: current, auto: r.scan.Source != SourceEmail && receipt.ShouldAutoConfirm(receipt.AutoConfirmInput{
			Enabled: receipt.AutoConfirmEnabled(stats.Reviewed, stats.TrialWrong, stats.RecentWrong),
			Receipt: parsed, Report: report, DateIssues: issues, Duplicate: duplicate,
		})}
		if draft.auto {
			if err := s.prepareRates(ctx, current); err != nil {
				draft.auto = false // 환율을 받지 못하면 사람이 확인한다
			}
		}
		drafts = append(drafts, draft)
	}
	return drafts, nil
}

func (s *Service) prepareRates(ctx context.Context, current Receipt) error {
	if current.Currency == nil || *current.Currency == money.BaseCurrency || current.IssuedOn == nil {
		return nil
	}
	return s.Ledger.PrepareRates(ctx, *current.IssuedOn, *current.Currency)
}

func (r *recognition) dateIssues(parsed receipt.ParsedReceipt, current Receipt) ([]receipt.DateIssue, error) {
	zone, err := loadZone(*current.IssuedTZ)
	if err != nil {
		return nil, err
	}
	input := receipt.DateContext{Now: r.service.now(), Location: zone}
	if r.scan.CapturedAt != nil {
		input.CapturedAt = *r.scan.CapturedAt
	}
	if r.trip != nil {
		input.TripStart, input.TripEnd = string(r.trip.Start), string(r.trip.End)
	}
	return receipt.CheckDate(parsed.IssuedDate, parsed.IssuedTime, input)
}

// zoneOf는 영수증 시각의 시간대이다. 통화를 알면 그 나라를, 모르면 촬영한 곳과 여행지를 쓴다.
func (r *recognition) zoneOf(parsed receipt.ParsedReceipt) string {
	switch {
	case parsed.Currency != nil && *parsed.Currency == "JPY":
		return "Asia/Tokyo"
	case parsed.Currency != nil && *parsed.Currency == "KRW":
		return "Asia/Seoul"
	}
	names := []*string{r.scan.CapturedTZ}
	if r.trip != nil {
		names = append(names, &r.trip.Timezone)
	}
	for _, name := range names {
		if name != nil {
			if _, err := loadZone(*name); err == nil {
				return *name
			}
		}
	}
	return "Asia/Tokyo"
}

// build는 옮긴 값을 통화의 최소 단위 정수로 바꾼다. 바꿀 수 없는 값은 비우고 그 칸을 Unsure에 넣는다.
func (r *recognition) build(ctx context.Context, seq int, parsed receipt.ParsedReceipt, accounts []ledger.Account) (Receipt, receipt.CheckReport, error) {
	exponent := exponentOf(parsed)
	report, err := receipt.RunChecks(parsed, exponent)
	if err != nil {
		return Receipt{}, report, err
	}
	id, err := newID()
	if err != nil {
		return Receipt{}, report, err
	}
	current := Receipt{ID: id, ScanID: r.scan.ID, Seq: seq, Pages: parsed.Pages, Kind: parsed.Kind, Lang: filled(&parsed.Lang),
		MerchantName: filled(parsed.Merchant), MerchantKo: filled(parsed.MerchantKo), Branch: filled(parsed.Branch), Phone: digits(parsed.Tel),
		Address: filled(parsed.Address), ReceiptNo: filled(parsed.ReceiptNo), ApprovalNo: filled(parsed.ApprovalNo), Handwritten: parsed.Handwritten,
		CutOff: parsed.CutOff, TaxMode: &report.TaxMode, Checks: report.Checks, ReviewState: ReviewNeeded, Visibility: r.scan.Visibility,
		OwnerSub: r.scan.OwnerSub, IssuedTZ: pointer(r.zoneOf(parsed))}
	for _, path := range parsed.Unsure {
		current.Unsure = addPath(current.Unsure, localPath(path))
	}
	reader := minorReader{exponent: exponent, unsure: &current.Unsure}
	if parsed.Currency != nil {
		if _, err := money.CurrencyExponent(*parsed.Currency); err == nil {
			current.Currency = parsed.Currency
		}
	}
	if current.Currency == nil {
		current.Unsure = addPath(current.Unsure, "currency")
	}
	if parsed.RegNo != nil {
		number, country := receipt.NormalizeRegNo(*parsed.RegNo)
		current.RegNo = filled(&number)
		if country == "JP" && !receipt.VerifyJPCorporateNo(number) || country == "KR" && !receipt.VerifyKRBusinessNo(number) || country == "" {
			current.Unsure = addPath(current.Unsure, "reg_no")
		}
	}
	if parsed.People != nil && *parsed.People > 0 && *parsed.People < 1000 {
		current.People = parsed.People
	}
	issue(&current, parsed)

	current.SubtotalMinor = reader.read(parsed.Subtotal, "subtotal")
	current.TaxMinor = reader.read(parsed.TaxTotal, "tax_total")
	current.TotalMinor = reader.read(parsed.Total, "total")
	current.PointsUsedMinor = reader.read(parsed.PointsUsed, "points_used")
	current.PointsEarned = fixed(parsed.PointsEarned, 10, 2)
	for i, discount := range parsed.Discounts {
		if amount := reader.read(&discount.Amount, fmt.Sprintf("discounts[%d].amount", i)); amount != nil {
			current.Discounts = append(current.Discounts, ReceiptDiscount{Name: discount.Raw, AmountMinor: *amount})
		}
	}
	for i, tax := range parsed.Taxes {
		rate := fixed(&tax.Rate, 3, 2)
		if rate == nil {
			current.Unsure = addPath(current.Unsure, fmt.Sprintf("taxes[%d].rate", i))
			continue
		}
		current.Taxes = append(current.Taxes, ReceiptTax{Rate: *rate, BaseMinor: reader.read(tax.Base, fmt.Sprintf("taxes[%d].base", i)),
			TaxMinor: reader.read(tax.Tax, fmt.Sprintf("taxes[%d].tax", i)), Included: tax.BaseIncludesTax})
	}
	for i, paid := range parsed.Payments {
		payment := ReceiptPayment{Method: paid.Method, Brand: filled(paid.Brand), Last4: paid.Last4,
			AmountMinor: reader.read(paid.Amount, fmt.Sprintf("payments[%d].amount", i))}
		if paid.ForeignAmount != nil && paid.ForeignCurrency != nil {
			if places, err := money.CurrencyExponent(*paid.ForeignCurrency); err == nil {
				if minor, err := receipt.MinorUnits(*paid.ForeignAmount, places); err == nil {
					payment.Foreign = &money.Money{Minor: minor, Currency: *paid.ForeignCurrency}
				}
			}
		}
		payment.AccountID = findAccount(accounts, r.owner, payment, current.Currency)
		current.Payments = append(current.Payments, payment)
	}
	if current.MerchantID, err = r.service.findMerchant(ctx, r.owner, current); err != nil {
		return Receipt{}, report, err
	}
	if err := r.items(ctx, &current, parsed, reader); err != nil {
		return Receipt{}, report, err
	}
	return current, report, nil
}

func (r *recognition) items(ctx context.Context, current *Receipt, parsed receipt.ParsedReceipt, reader minorReader) error {
	for i, item := range parsed.Items {
		id, err := newID()
		if err != nil {
			return err
		}
		path := fmt.Sprintf("items[%d]", i)
		line := ReceiptItem{ID: id, Line: i + 1, NameRaw: item.Raw, NameKo: filled(item.Ko), Quantity: fixed(item.Qty, 9, 3),
			TaxRate: fixed(item.Rate, 3, 2)}
		line.NameNorm, line.SizeValue, line.SizeUnit = itemName(item.Raw)
		// 무게로 파는 품목은 단가에 소수가 있다. 저장할 수 없으면 비우되 읽기 어려운 칸으로 보지는 않는다.
		if item.UnitPrice != nil {
			if minor, err := receipt.MinorUnits(*item.UnitPrice, reader.exponent); err == nil {
				line.UnitPriceMinor = &minor
			}
		}
		// amount_minor는 비울 수 없으므로 0으로 저장하고 읽기 어려운 칸으로 표시한다.
		if amount := reader.read(item.Amount, path+".amount"); amount != nil {
			line.AmountMinor = *amount
		} else {
			current.Unsure = addPath(current.Unsure, path+".amount")
		}
		if discount := reader.read(item.Discount, path+".discount"); discount != nil {
			line.DiscountMinor = *discount
		}
		code := item.Category
		if code == "same" || code == "" {
			code = parsed.Category
		}
		input := ledger.ClassifyInput{MerchantID: current.MerchantID, ItemName: item.Raw, ModelCode: code}
		if current.MerchantName != nil {
			input.MerchantName = *current.MerchantName
		}
		if current.RegNo != nil {
			input.RegNo = *current.RegNo
		}
		class, err := r.service.Ledger.Classify(ctx, r.owner, input)
		if err != nil {
			return err
		}
		line.CategoryID = &class.CategoryID
		if class.Source != "" {
			line.CategorySource = &class.Source
		}
		current.Items = append(current.Items, line)
	}
	return nil
}

// issue는 인쇄된 날짜와 시각을 저장할 값으로 바꾼다. 시각을 모르면 IssuedAt을 비운다.
func issue(current *Receipt, parsed receipt.ParsedReceipt) {
	if parsed.IssuedDate == nil {
		return
	}
	day, err := time.Parse(time.DateOnly, *parsed.IssuedDate)
	if err != nil {
		return // CheckDate가 확인할 칸으로 표시한다
	}
	current.IssuedOn = pointer(domain.Date(day.Format(time.DateOnly)))
	if parsed.IssuedTime == nil {
		return
	}
	clock, err := time.Parse("15:04", *parsed.IssuedTime)
	zone, zoneErr := loadZone(*current.IssuedTZ)
	if err != nil || zoneErr != nil {
		return
	}
	at := time.Date(day.Year(), day.Month(), day.Day(), clock.Hour(), clock.Minute(), 0, 0, zone)
	current.IssuedAt, current.TimeKnown = &at, true
}

// exponentOf는 통화의 소수 자리 수이다. 통화를 모르면 엔과 원처럼 0으로 보고, 소수가 있는 합계이면 2로 본다.
func exponentOf(parsed receipt.ParsedReceipt) int {
	if parsed.Currency != nil {
		if exponent, err := money.CurrencyExponent(*parsed.Currency); err == nil {
			return exponent
		}
	}
	if parsed.Total != nil {
		if _, err := receipt.MinorUnits(*parsed.Total, 0); err != nil {
			return 2
		}
	}
	return 0
}

type minorReader struct {
	exponent int
	unsure   *[]string
}

func (r minorReader) read(number *json.Number, path string) *int64 {
	if number == nil {
		return nil
	}
	minor, err := receipt.MinorUnits(*number, r.exponent)
	if err != nil {
		*r.unsure = addPath(*r.unsure, path)
		return nil
	}
	return &minor
}

var plainNumber = regexp.MustCompile(`^-?[0-9]{1,15}(\.[0-9]{1,10})?$`)

// fixed는 numeric 열에 맞게 소수 자리를 줄인다. 정수부가 열보다 길거나 숫자가 아니면 nil이다.
func fixed(number *json.Number, integers, digits int) *string {
	if number == nil || !plainNumber.MatchString(number.String()) {
		return nil
	}
	value, ok := new(big.Rat).SetString(number.String())
	if !ok {
		return nil
	}
	text := decimal(value, digits)
	whole, _, _ := strings.Cut(strings.TrimPrefix(text, "-"), ".")
	if len(whole) > integers {
		return nil
	}
	return &text
}

func filled(value *string) *string {
	if value == nil || strings.TrimSpace(*value) == "" {
		return nil
	}
	return pointer(strings.TrimSpace(*value))
}

// digits는 전화번호에서 숫자만 남긴다. merchants.phone_norm과 같은 형식이다.
func digits(value *string) *string {
	if value == nil {
		return nil
	}
	number := strings.Map(func(char rune) rune {
		if char >= '０' && char <= '９' {
			char -= '０' - '0'
		}
		if char < '0' || char > '9' {
			return -1
		}
		return char
	}, *value)
	return filled(&number)
}

var receiptPath = regexp.MustCompile(`^receipts\[[0-9]+\]\.`)

// localPath는 모델이 붙인 receipts[0]. 을 떼어 영수증 안의 경로로 바꾼다.
func localPath(path string) string {
	return receiptPath.ReplaceAllString(strings.TrimSpace(path), "")
}

func addPath(paths []string, path string) []string {
	if path == "" || slices.Contains(paths, path) {
		return paths
	}
	return append(paths, path)
}

// itemName은 비교할 이름과 이름에 적힌 용량이다.
func itemName(raw string) (norm string, value, unit *string) {
	size, ok := money.ExtractSize(raw)
	if !ok {
		return money.NormalizeMerchant(raw), nil, nil
	}
	return money.NormalizeMerchant(size.Name), pointer(decimal(size.Value, 3)), &size.Unit
}

// findMerchant는 등록번호, 전화번호, 별칭이 같거나 이름 유사도가 0.9 이상인 가게만 쓴다.
func (s *Service) findMerchant(ctx context.Context, userSub string, current Receipt) (*domain.ID, error) {
	lookup := ledger.MerchantLookup{RegNo: trimmed(current.RegNo), PhoneNorm: trimmed(current.Phone), NameNorm: money.NormalizeMerchant(trimmed(current.MerchantName))}
	if lookup == (ledger.MerchantLookup{}) {
		return nil, nil
	}
	found, err := s.Merchants.FindMerchants(ctx, userSub, lookup)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	first := found[0]
	exact := lookup.RegNo != "" && trimmed(first.RegNo) == lookup.RegNo || lookup.PhoneNorm != "" && trimmed(first.PhoneNorm) == lookup.PhoneNorm ||
		lookup.NameNorm != "" && (slices.Contains(first.Aliases, lookup.NameNorm) || money.Similarity(first.NameNorm, lookup.NameNorm).Cmp(big.NewRat(9, 10)) >= 0)
	if !exact {
		return nil, nil
	}
	return &first.ID, nil
}

var paymentAccounts = map[receipt.PaymentMethod][]ledger.AccountKind{
	receipt.PaymentCash:      {ledger.AccountCash},
	receipt.PaymentCredit:    {ledger.AccountCreditCard, ledger.AccountDebitCard},
	receipt.PaymentDebit:     {ledger.AccountDebitCard, ledger.AccountCreditCard},
	receipt.PaymentTransitIC: {ledger.AccountTransitCard},
	receipt.PaymentEMoney:    {ledger.AccountEMoney},
	receipt.PaymentQR:        {ledger.AccountEMoney},
	receipt.PaymentPoints:    {ledger.AccountPoints},
}

// findAccount는 카드 끝 4자리가 같은 계정을 찾고, 번호가 없으면 결제 수단에 맞는 내 계정이나 공동 계정이 하나뿐일 때만 고른다.
func findAccount(accounts []ledger.Account, owner string, payment ReceiptPayment, currency *string) *domain.ID {
	kinds := paymentAccounts[payment.Method]
	var found []domain.ID
	for _, account := range accounts {
		if account.ClosedAt != nil || !slices.Contains(kinds, account.Kind) {
			continue
		}
		if payment.Last4 != nil {
			if sameValue(account.Mask, payment.Last4) {
				found = append(found, account.ID)
			}
			continue
		}
		mine := account.OwnerSub == nil || *account.OwnerSub == owner
		// 현금은 통화가 다른 지갑에서 낼 수 없다.
		if mine && (account.Kind != ledger.AccountCash || currency != nil && account.Currency == *currency) {
			found = append(found, account.ID)
		}
	}
	if len(found) != 1 {
		return nil
	}
	return &found[0]
}
