package receipts

import (
	"context"
	"encoding/json"
	"errors"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/receipt"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const (
	maxItems      = 500
	maxTextLength = 200
	refundDays    = 60 // 환불의 원래 거래를 찾는 기간
)

// PatchReceipt는 사람이 고친 값을 저장하고 계산 검사를 다시 한다. 연결된 거래의 금액은 ConfirmReceipt를 다시 부를 때 바뀐다.
func (s *Service) PatchReceipt(ctx context.Context, userSub string, id domain.ID, in ReceiptPatch) (Receipt, error) {
	var saved Receipt
	err := s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		before, err := s.Repo.LockReceipt(ctx, userSub, id)
		if err != nil {
			return err
		}
		if err := kit.CheckVersion(before.Version, in.Version); err != nil {
			return err
		}
		if in.Visibility != nil {
			if *in.Visibility != ledger.VisibilityShared && *in.Visibility != ledger.VisibilityPrivate {
				return invalid("공개 범위")
			}
			if *in.Visibility != before.Visibility && before.OwnerSub != userSub {
				return domain.ErrForbidden
			}
		}
		after, err := s.apply(ctx, userSub, before, in)
		if err != nil {
			return err
		}
		corrections, err := correct(before, &after)
		if err != nil {
			return err
		}
		if saved, err = s.Repo.SaveReceipt(ctx, userSub, after, before.Version); err != nil {
			return err
		}
		if err := s.Repo.AddCorrections(ctx, userSub, id, corrections); err != nil {
			return err
		}
		if in.MerchantID.Value != nil && after.Visibility == ledger.VisibilityShared && (in.Visibility == nil || *in.Visibility == ledger.VisibilityShared) {
			// 사람이 연결한 이름은 다음 영수증부터 바로 찾는다. 개인 영수증의 이름은 상대에게 보이는 별칭에 넣지 않는다.
			if name := money.NormalizeMerchant(trimmed(after.MerchantName)); name != "" {
				if err := s.Merchants.AddAlias(ctx, userSub, *in.MerchantID.Value, name, ledger.AliasUser); err != nil {
					return err
				}
			}
		}
		if in.Visibility == nil || *in.Visibility == before.Visibility {
			return nil
		}
		if err := s.share(ctx, userSub, before.ScanID, *in.Visibility); err != nil {
			return err
		}
		saved, err = s.Repo.Receipt(ctx, userSub, id)
		return err
	})
	if err != nil {
		return Receipt{}, err
	}
	return s.present(ctx, userSub, saved)
}

// share는 스캔, 그 스캔의 모든 영수증, 연결된 거래의 공개 범위를 함께 바꾼다. 하나라도 바꿀 수 없으면 모두 취소된다.
func (s *Service) share(ctx context.Context, userSub string, scanID domain.ID, visibility ledger.Visibility) error {
	if err := s.Repo.SetScanVisibility(ctx, userSub, scanID, visibility); err != nil {
		return err
	}
	scan, err := s.Repo.Scan(ctx, userSub, scanID)
	if err != nil {
		return err
	}
	done := make(map[domain.ID]bool)
	for _, id := range scan.ReceiptIDs {
		current, err := s.Repo.Receipt(ctx, userSub, id)
		if err != nil {
			return err
		}
		if err := queueVisit(ctx, s.Jobs, current); err != nil {
			return err
		}
		// 중복 영수증의 거래는 원본 영수증의 것이므로 이 스캔의 공개 범위를 따르지 않는다.
		if current.TransactionID == nil || current.ReviewState == ReviewDuplicate || done[*current.TransactionID] {
			continue
		}
		done[*current.TransactionID] = true
		linked, err := s.Ledger.GetTransaction(ctx, userSub, *current.TransactionID)
		if err != nil {
			return err
		}
		if linked.Visibility != visibility {
			if _, err := s.Ledger.Patch(ctx, userSub, linked.ID, ledger.TransactionPatch{Version: linked.Version, Visibility: &visibility}); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Service) apply(ctx context.Context, userSub string, before Receipt, in ReceiptPatch) (Receipt, error) {
	after := before
	for _, field := range []struct {
		target **string
		patch  ports.PatchField[string]
	}{{&after.MerchantName, in.MerchantName}, {&after.Branch, in.Branch}, {&after.Phone, in.Phone}} {
		if err := validText(field.patch.Value); err != nil {
			return after, err
		}
		if field.patch.Set {
			*field.target = filled(field.patch.Value)
		}
	}
	after.Phone = digits(after.Phone)
	if in.Kind != nil {
		if !slices.Contains([]receipt.Kind{receipt.KindSale, receipt.KindRefund, receipt.KindVoid, receipt.KindDeposit}, *in.Kind) {
			return after, invalid("영수증 종류")
		}
		after.Kind = *in.Kind
	}
	if in.TaxMode != nil {
		if !slices.Contains([]receipt.TaxMode{receipt.TaxIncluded, receipt.TaxExcluded, receipt.TaxMixed, receipt.TaxNone, receipt.TaxUnknown}, *in.TaxMode) {
			return after, invalid("세금 표시 방식")
		}
		after.TaxMode = in.TaxMode
	}
	if in.Currency != nil {
		if _, err := money.CurrencyExponent(*in.Currency); err != nil {
			return after, invalid("통화")
		}
		after.Currency = in.Currency
	}
	if in.TotalMinor != nil {
		after.TotalMinor = in.TotalMinor
	}
	setPatch(&after.PointsUsedMinor, in.PointsUsedMinor)
	setPatch(&after.People, in.People)
	if after.PointsUsedMinor != nil && *after.PointsUsedMinor < 0 || in.People.Value != nil && (*in.People.Value < 1 || *in.People.Value > 1000) {
		return after, invalid("포인트 또는 인원")
	}
	if err := applyTime(&after, in); err != nil {
		return after, err
	}
	setPatch(&after.MerchantID, in.MerchantID)
	if in.MerchantName.Set && !in.MerchantID.Set {
		// 이름을 고쳤으면 잘못 읽은 이름으로 찾은 가게를 쓰지 않는다. 번호도 함께 잘못 읽었을 수 있어 이름으로만 찾는다.
		found, err := s.findMerchant(ctx, userSub, Receipt{MerchantName: after.MerchantName})
		if err != nil {
			return after, err
		}
		after.MerchantID = found
	}
	if in.Items != nil {
		items, err := applyItems(before.Items, *in.Items)
		if err != nil {
			return after, err
		}
		after.Items = items
	}
	return after, nil
}

func validText(value *string) error {
	if value != nil && (utf8.RuneCountInString(*value) > maxTextLength || strings.ContainsRune(*value, 0)) {
		return invalid("글자 수")
	}
	return nil
}

// applyTime은 날짜와 시각을 맞춘다. 시각만 고치면 날짜를 다시 구하고, 날짜만 고치면 시각은 그대로 둔다.
func applyTime(after *Receipt, in ReceiptPatch) error {
	name := "Asia/Tokyo"
	if after.IssuedTZ != nil {
		name = *after.IssuedTZ
	}
	previous, err := loadZone(name)
	if err != nil {
		return err
	}
	zone := previous
	if in.IssuedTZ != nil {
		if zone, err = loadZone(*in.IssuedTZ); err != nil {
			return err
		}
		// 인쇄된 시각은 그대로이고 그 시각이 속한 시간대만 바뀐다.
		if after.IssuedAt != nil && !in.IssuedAt.Set {
			local := after.IssuedAt.In(previous)
			after.IssuedAt = pointer(time.Date(local.Year(), local.Month(), local.Day(), local.Hour(), local.Minute(), local.Second(), 0, zone))
		}
		name = *in.IssuedTZ
	}
	after.IssuedTZ = &name
	if in.IssuedAt.Set {
		after.IssuedAt, after.TimeKnown = in.IssuedAt.Value, in.IssuedAt.Value != nil
		if in.IssuedAt.Value != nil {
			after.IssuedOn = pointer(domain.Date(in.IssuedAt.Value.In(zone).Format(time.DateOnly)))
		}
	}
	if in.IssuedOn == nil {
		return nil
	}
	day, err := time.Parse(time.DateOnly, string(*in.IssuedOn))
	if err != nil {
		return invalid("날짜")
	}
	if in.IssuedAt.Value != nil && *after.IssuedOn != *in.IssuedOn {
		return invalid("날짜와 시각")
	}
	after.IssuedOn = in.IssuedOn
	if after.IssuedAt != nil {
		local := after.IssuedAt.In(zone)
		after.IssuedAt = pointer(time.Date(day.Year(), day.Month(), day.Day(), local.Hour(), local.Minute(), local.Second(), 0, zone))
	}
	return nil
}

func applyItems(before []ReceiptItem, inputs []ReceiptItemInput) ([]ReceiptItem, error) {
	if len(inputs) > maxItems {
		return nil, invalid("품목 수")
	}
	items := make([]ReceiptItem, 0, len(inputs))
	used := make(map[domain.ID]bool, len(inputs))
	for i, input := range inputs {
		var item ReceiptItem
		if input.ID != nil {
			at := slices.IndexFunc(before, func(item ReceiptItem) bool { return item.ID == *input.ID })
			if at < 0 || used[*input.ID] {
				return nil, invalid("품목 식별자")
			}
			used[*input.ID] = true
			item = before[at]
		} else {
			id, err := newID()
			if err != nil {
				return nil, err
			}
			item.ID = id
		}
		if strings.TrimSpace(input.NameRaw) == "" || validText(&input.NameRaw) != nil || validText(input.NameKo) != nil {
			return nil, invalid("품목 이름")
		}
		quantity, rate := number(input.Quantity, 9, 3), number(input.TaxRate, 3, 2)
		if input.Quantity != nil && quantity == nil || input.TaxRate != nil && rate == nil {
			return nil, invalid("수량 또는 세율")
		}
		if item.NameRaw != input.NameRaw {
			item.NameRaw = input.NameRaw
			item.NameNorm, item.SizeValue, item.SizeUnit = itemName(input.NameRaw)
		}
		if !sameValue(item.CategoryID, input.CategoryID) {
			item.CategoryID, item.CategorySource = input.CategoryID, nil
			if input.CategoryID != nil {
				item.CategorySource = pointer(ledger.ClassifiedByUser)
			}
		}
		item.Line, item.NameKo, item.Quantity, item.TaxRate = i+1, filled(input.NameKo), quantity, rate
		item.UnitPriceMinor, item.AmountMinor, item.DiscountMinor, item.LastPrice = input.UnitPriceMinor, input.AmountMinor, input.DiscountMinor, nil
		items = append(items, item)
	}
	return items, nil
}

func number(value *string, integers, digits int) *string {
	if value == nil {
		return nil
	}
	return fixed(pointer(json.Number(*value)), integers, digits)
}

// correct는 바뀐 칸의 앞뒤 값을 모으고, 사람이 본 칸을 Unsure에서 빼고, 계산 검사를 다시 한다.
// Field는 API의 칸 이름이다. 자동 확정 조건은 total_minor, issued_on, currency를 센다.
func correct(before Receipt, after *Receipt) ([]Correction, error) {
	var corrections []Correction
	for _, field := range []struct {
		name, path string
		value      func(Receipt) *string
	}{
		{"kind", "kind", func(r Receipt) *string { return pointer(string(r.Kind)) }},
		{"merchant_name", "merchant", func(r Receipt) *string { return r.MerchantName }},
		{"branch", "branch", func(r Receipt) *string { return r.Branch }},
		{"merchant_id", "", func(r Receipt) *string { return textOf(r.MerchantID, domain.ID.String) }},
		{"phone", "tel", func(r Receipt) *string { return r.Phone }},
		{"issued_at", "issued_time", func(r Receipt) *string {
			return textOf(r.IssuedAt, func(at time.Time) string { return at.UTC().Format(time.RFC3339) })
		}},
		{"issued_on", "issued_date", func(r Receipt) *string { return textOf(r.IssuedOn, func(on domain.Date) string { return string(on) }) }},
		{"currency", "currency", func(r Receipt) *string { return r.Currency }},
		{"total_minor", "total", func(r Receipt) *string { return textOf(r.TotalMinor, minorText) }},
		{"tax_mode", "tax_mode", func(r Receipt) *string {
			return textOf(r.TaxMode, func(mode receipt.TaxMode) string { return string(mode) })
		}},
		{"points_used_minor", "points_used", func(r Receipt) *string { return textOf(r.PointsUsedMinor, minorText) }},
		{"people", "people", func(r Receipt) *string { return textOf(r.People, strconv.Itoa) }},
		{"items", "items", itemsText},
	} {
		old, current := field.value(before), field.value(*after)
		if sameValue(old, current) {
			continue
		}
		corrections = append(corrections, Correction{Field: field.name, Before: old, After: current})
		after.Unsure = slices.DeleteFunc(slices.Clone(after.Unsure), func(path string) bool {
			return path == field.path || field.path == "items" && strings.HasPrefix(path, "items[")
		})
	}
	if len(corrections) == 0 {
		return nil, nil
	}
	mode := after.TaxMode
	report, err := receipt.RunChecks(printed(*after))
	if err != nil {
		return nil, invalid("금액")
	}
	after.Checks, after.TaxMode = report.Checks, &report.TaxMode
	if !sameValue(before.TaxMode, mode) {
		after.TaxMode = mode // 사람이 고른 값을 계산 결과로 바꾸지 않는다
	}
	return corrections, nil
}

func textOf[T any](value *T, format func(T) string) *string {
	if value == nil {
		return nil
	}
	return pointer(format(*value))
}

func minorText(minor int64) string { return strconv.FormatInt(minor, 10) }

// itemsText는 인식 정확도에 쓰는 품목의 이름과 금액이다.
func itemsText(current Receipt) *string {
	type row struct {
		Name     string     `json:"name"`
		Amount   int64      `json:"amount"`
		Discount int64      `json:"discount,omitempty"`
		Quantity *string    `json:"quantity,omitempty"`
		Unit     *int64     `json:"unit_price,omitempty"`
		Rate     *string    `json:"rate,omitempty"`
		Category *domain.ID `json:"category,omitempty"`
	}
	rows := make([]row, 0, len(current.Items))
	for _, item := range current.Items {
		rows = append(rows, row{item.NameRaw, item.AmountMinor, item.DiscountMinor, item.Quantity, item.UnitPriceMinor, item.TaxRate, item.CategoryID})
	}
	data, err := json.Marshal(rows)
	if err != nil {
		return nil
	}
	return pointer(string(data))
}

// printed는 저장한 영수증을 계산 검사에 넣는 형식으로 되돌린다. 금액이 없어서 0으로 저장한 품목은 다시 비운다.
func printed(current Receipt) (receipt.ParsedReceipt, int) {
	exponent := 0
	if current.Currency != nil {
		exponent, _ = money.CurrencyExponent(*current.Currency)
	}
	amount := func(minor *int64) *json.Number {
		if minor == nil {
			return nil
		}
		value := new(big.Rat).SetInt64(*minor)
		return pointer(json.Number(value.Quo(value, minorUnit(exponent)).FloatString(exponent)))
	}
	text := func(value *string) *json.Number {
		if value == nil {
			return nil
		}
		return pointer(json.Number(*value))
	}
	parsed := receipt.ParsedReceipt{Lang: trimmed(current.Lang), Kind: current.Kind, Currency: current.Currency, Subtotal: amount(current.SubtotalMinor),
		TaxTotal: amount(current.TaxMinor), Total: amount(current.TotalMinor), PointsUsed: amount(current.PointsUsedMinor), TaxMode: receipt.TaxUnknown}
	if current.TaxMode != nil {
		parsed.TaxMode = *current.TaxMode
	}
	for i, item := range current.Items {
		line := receipt.ParsedItem{Raw: item.NameRaw, Qty: text(item.Quantity), UnitPrice: amount(item.UnitPriceMinor), Amount: amount(&item.AmountMinor),
			Discount: amount(&item.DiscountMinor), Rate: text(item.TaxRate)}
		if item.AmountMinor == 0 && slices.Contains(current.Unsure, "items["+strconv.Itoa(i)+"].amount") {
			line.Amount = nil
		}
		parsed.Items = append(parsed.Items, line)
	}
	for _, discount := range current.Discounts {
		parsed.Discounts = append(parsed.Discounts, receipt.ParsedDiscount{Raw: discount.Name, Amount: *amount(&discount.AmountMinor)})
	}
	for _, tax := range current.Taxes {
		parsed.Taxes = append(parsed.Taxes, receipt.ParsedTax{Rate: json.Number(tax.Rate), Base: amount(tax.BaseMinor), Tax: amount(tax.TaxMinor), BaseIncludesTax: tax.Included})
	}
	for _, payment := range current.Payments {
		parsed.Payments = append(parsed.Payments, receipt.ParsedPayment{Method: payment.Method, Amount: amount(payment.AmountMinor)})
	}
	return parsed, exponent
}

// PrepareConfirm은 외화 영수증을 확정하기 전에 그날의 환율을 받아 둔다. 트랜잭션 안에서 외부를 부르지 않도록 따로 부른다.
func (s *Service) PrepareConfirm(ctx context.Context, userSub string, id domain.ID) error {
	current, err := s.Repo.Receipt(ctx, userSub, id)
	if err != nil {
		return err
	}
	return s.prepareRates(ctx, current)
}

func (s *Service) ConfirmReceipt(ctx context.Context, userSub string, id domain.ID, in ConfirmInput) (ConfirmResult, error) {
	var result ConfirmResult
	err := s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		current, err := s.Repo.LockReceipt(ctx, userSub, id)
		if err != nil {
			return err
		}
		if err := kit.CheckVersion(current.Version, in.Version); err != nil {
			return err
		}
		result, err = s.confirm(ctx, userSub, current, in, false)
		return err
	})
	if err != nil {
		return ConfirmResult{}, err
	}
	result.Receipt, err = s.present(ctx, userSub, result.Receipt)
	return result, err
}

// GetConfirmed는 같은 멱등 키로 다시 온 확정 요청에 답할 지금의 영수증과 거래이다.
func (s *Service) GetConfirmed(ctx context.Context, userSub string, id domain.ID) (ConfirmResult, error) {
	current, err := s.GetReceipt(ctx, userSub, id)
	if err != nil {
		return ConfirmResult{}, err
	}
	if current.TransactionID == nil {
		return ConfirmResult{}, domain.ErrNotFound
	}
	transaction, err := s.Ledger.GetTransaction(ctx, userSub, *current.TransactionID)
	return ConfirmResult{Receipt: current, Transaction: transaction}, err
}

// confirm은 영수증을 거래로 저장한다. auto는 사람이 확인하지 않은 자동 확정이다. 트랜잭션 안에서 부른다.
//
//   - TransactionID가 있으면 그 거래에 붙인다. 이미 붙어 있던 거래이면 고친 금액도 반영한다.
//   - 없으면 새 거래를 만든다. 다른 결제와 합쳐진 거래에 붙어 있었으면 연결을 끊고, 그 거래는 남긴다.
//   - 이 영수증으로 만든 거래에 다른 자료가 붙어 있지 않으면 새로 만들지 않고 그 거래를 고친다. 새로 만들면 같은 결제를 두 번 센다.
func (s *Service) confirm(ctx context.Context, userSub string, current Receipt, in ConfirmInput, auto bool) (ConfirmResult, error) {
	previous, err := s.linked(ctx, userSub, current)
	if err != nil {
		return ConfirmResult{}, err
	}
	target := previous
	switch {
	case in.TransactionID != nil && (previous == nil || previous.ID != *in.TransactionID):
		found, err := s.Ledger.GetTransaction(ctx, userSub, *in.TransactionID)
		if err != nil {
			return ConfirmResult{}, err
		}
		target = &found
	case in.TransactionID == nil && previous != nil && !madeOnlyFrom(*previous, current):
		target = nil
	}

	var id domain.ID
	if target == nil {
		id, err = s.createTransaction(ctx, userSub, current, in, auto)
	} else {
		id, err = target.ID, s.updateTransaction(ctx, userSub, current, *target, in, previous != nil && previous.ID == target.ID)
	}
	if err != nil {
		return ConfirmResult{}, err
	}
	saved, err := s.Ledger.GetTransaction(ctx, userSub, id)
	if err != nil {
		return ConfirmResult{}, err
	}
	current.TransactionID, current.DuplicateOf = &id, nil
	if current.MerchantID == nil {
		current.MerchantID = saved.MerchantID
	}
	current.ConfirmedAt = pointer(s.now().UTC())
	current.ReviewState = ReviewAutoConfirmed
	if !auto {
		current.ReviewState, current.ConfirmedBy = ReviewConfirmed, &userSub
	}
	current, err = s.Repo.SaveReceipt(ctx, userSub, current, current.Version)
	if err != nil {
		return ConfirmResult{}, err
	}
	if err := queueVisit(ctx, s.Jobs, current); err != nil {
		return ConfirmResult{}, err
	}
	if previous != nil && previous.ID != id {
		if err := s.release(ctx, userSub, *previous); err != nil {
			return ConfirmResult{}, err
		}
	}
	// 거래의 영수증 목록은 영수증을 저장한 뒤에 바뀐다.
	saved, err = s.Ledger.GetTransaction(ctx, userSub, id)
	return ConfirmResult{Receipt: current, Transaction: saved}, err
}

// linked는 영수증이 붙어 있는 거래이다. 휴지통에 있으면 없는 것으로 본다.
func (s *Service) linked(ctx context.Context, userSub string, current Receipt) (*ledger.Transaction, error) {
	if current.TransactionID == nil {
		return nil, nil
	}
	found, err := s.Ledger.GetTransaction(ctx, userSub, *current.TransactionID)
	if errors.Is(err, domain.ErrNotFound) || err == nil && found.DeletedAt != nil {
		return nil, nil
	}
	return &found, err
}

// release는 영수증을 뗀 거래의 버전을 올려 다른 기기가 영수증 목록을 다시 받게 한다.
func (s *Service) release(ctx context.Context, userSub string, transaction ledger.Transaction) error {
	_, err := s.Ledger.Patch(ctx, userSub, transaction.ID, ledger.TransactionPatch{Version: transaction.Version})
	return err
}

// transactionID는 영수증으로 만드는 거래의 ID이다. 마지막 바이트만 영수증과 다르므로 어느 영수증으로 만든 거래인지 알 수 있다.
func transactionID(current Receipt) domain.ID {
	id := current.ID
	id[len(id)-1] ^= byte(current.Version)
	return id
}

// madeOnlyFrom은 이 영수증으로 만들었고 다른 영수증이나 수집한 결제가 붙지 않은 거래인지 확인한다.
func madeOnlyFrom(transaction ledger.Transaction, current Receipt) bool {
	last := len(current.ID) - 1
	// 거래를 만들면 영수증의 버전이 오르므로, 만들 때의 버전은 지금보다 작다.
	made := int(transaction.ID[last] ^ current.ID[last])
	if made == 0 {
		made = 256
	}
	return slices.Equal(transaction.ID[:last], current.ID[:last]) && made < current.Version && len(transaction.CaptureIDs) == 0 &&
		!slices.ContainsFunc(transaction.ReceiptIDs, func(id domain.ID) bool { return id != current.ID })
}

func transactionType(kind receipt.Kind) (ledger.TransactionType, int64) {
	if refunded(kind) {
		return ledger.TypeRefund, -1
	}
	return ledger.TypeExpense, 1
}

// amount는 거래 금액이다. 우리 부담을 정했으면 그 금액이고, 환불은 인쇄된 부호와 관계없이 양수이다.
func (in ConfirmInput) amount(current Receipt) (money.Money, error) {
	if current.TotalMinor == nil || current.Currency == nil {
		return money.Money{}, invalid("합계 또는 통화")
	}
	total := *current.TotalMinor
	if refunded(current.Kind) {
		total = max(total, -total)
	}
	if total <= 0 {
		return money.Money{}, invalid("합계")
	}
	if in.OurShareMinor != nil {
		if *in.OurShareMinor <= 0 || *in.OurShareMinor > total {
			return money.Money{}, invalid("우리 부담")
		}
		total = *in.OurShareMinor
	}
	return money.Money{Minor: total, Currency: *current.Currency}, nil
}

func (s *Service) createTransaction(ctx context.Context, userSub string, current Receipt, in ConfirmInput, auto bool) (domain.ID, error) {
	total, err := in.amount(current)
	if err != nil {
		return domain.ID{}, err
	}
	if current.IssuedOn == nil {
		return domain.ID{}, invalid("날짜")
	}
	account, category := in.AccountID, in.CategoryID
	if account == nil {
		account = current.Suggested.AccountID
	}
	if category == nil {
		category = current.Suggested.CategoryID
	}
	scope := in.Scope
	if scope == nil && current.Suggested.Scope != "" {
		scope = &current.Suggested.Scope
	}
	trip := current.Suggested.TripID
	setPatch(&trip, in.TripID)
	occurredAt, zone, err := occurred(current)
	if err != nil {
		return domain.ID{}, err
	}
	kind, sign := transactionType(current.Kind)
	input := ledger.TransactionInput{ID: transactionID(current), Type: kind, OccurredAt: occurredAt, OccurredTZ: zone, MerchantName: current.MerchantName,
		MerchantID: current.MerchantID, TripID: trip, PlaceID: in.PlaceID.Value, VisitID: in.VisitID.Value, CardID: in.CardID.Value, Scope: scope,
		Visibility: &current.Visibility, AccountID: account}
	if auto {
		input.ReviewState = pointer(ledger.ReviewAuto)
	}
	if kind == ledger.TypeRefund {
		if input.RefundOf, err = s.refundOf(ctx, userSub, current, total); err != nil {
			return domain.ID{}, err
		}
	}
	if in.OurShareMinor == nil && kind == ledger.TypeExpense {
		if err := s.payWithPoints(ctx, userSub, current, &total, &input); err != nil {
			return domain.ID{}, err
		}
	}
	if input.AccountID == nil && len(input.Entries) == 0 {
		return domain.ID{}, invalid("계정")
	}
	input.Total = total
	if input.Splits, err = splits(current.Items, in.SplitByItem, category, sign*total.Minor); err != nil {
		return domain.ID{}, err
	}
	created, err := s.Ledger.CreateTransaction(ctx, userSub, input)
	return created.ID, err
}

// payWithPoints는 포인트로 낸 금액을 포인트 계정에서 뺀다. 포인트 계정을 모르면 실제로 낸 돈만 거래 금액으로 쓴다.
func (s *Service) payWithPoints(ctx context.Context, userSub string, current Receipt, total *money.Money, input *ledger.TransactionInput) error {
	if current.PointsUsedMinor == nil || *current.PointsUsedMinor <= 0 || *current.PointsUsedMinor > total.Minor {
		return nil
	}
	points := *current.PointsUsedMinor
	paid := total.Minor - points
	limit := 100
	accounts, err := s.Ledger.ListAccounts(ctx, userSub, ledger.AccountQuery{PageRequest: ports.PageRequest{Limit: &limit}})
	if err != nil {
		return err
	}
	find := func(id *domain.ID) *ledger.Account {
		for i := range accounts.Items {
			if id != nil && accounts.Items[i].ID == *id && accounts.Items[i].Currency == total.Currency {
				return &accounts.Items[i]
			}
		}
		return nil
	}
	var wallet *ledger.Account
	for _, payment := range current.Payments {
		if payment.Method == receipt.PaymentPoints && wallet == nil {
			wallet = find(payment.AccountID)
		}
	}
	// 1포인트가 1엔이 아니면 영수증의 금액으로 쓴 포인트 수를 알 수 없다.
	one := wallet != nil && total.Currency == money.BaseCurrency
	if one && wallet.PointRate != nil {
		rate, ok := new(big.Rat).SetString(*wallet.PointRate)
		one = ok && rate.Cmp(big.NewRat(1, 1)) == 0
	}
	card := find(input.AccountID)
	switch {
	case one && paid == 0:
		input.AccountID, input.Entries = nil, []ledger.EntryInput{{AccountID: wallet.ID, AmountMinor: -points}}
	case one && card != nil && card.ID != wallet.ID:
		input.AccountID = nil
		input.Entries = []ledger.EntryInput{{AccountID: card.ID, AmountMinor: -paid}, {AccountID: wallet.ID, AmountMinor: -points}}
	case paid > 0:
		total.Minor = paid
	}
	return nil
}

// updateTransaction의 again은 이미 이 영수증이 붙어 있던 거래를 고치는 경우이다. 처음 붙이는 거래의 금액은 바꾸지 않는다.
// 명세서나 결제 알림으로 확정한 금액이 영수증보다 정확하기 때문이다.
func (s *Service) updateTransaction(ctx context.Context, userSub string, current Receipt, target ledger.Transaction, in ConfirmInput, again bool) error {
	kind, sign := transactionType(current.Kind)
	if target.DeletedAt != nil || target.Status == ledger.StatusVoided || target.Visibility != current.Visibility {
		return invalid("연결할 거래")
	}
	own := again && madeOnlyFrom(target, current)
	if target.Type != kind && !own {
		return invalid("거래 종류")
	}
	patch := ledger.TransactionPatch{Version: target.Version, ReviewState: pointer(ledger.ReviewConfirmed), Scope: in.Scope, AccountID: in.AccountID,
		TripID: in.TripID, PlaceID: in.PlaceID, VisitID: in.VisitID, CardID: in.CardID}
	total := target.Total
	if again {
		amount, err := in.amount(current)
		if err != nil {
			return err
		}
		if in.OurShareMinor == nil && kind == ledger.TypeExpense && current.PointsUsedMinor != nil && *current.PointsUsedMinor > 0 {
			account := in.AccountID
			if account == nil && len(target.Entries) > 0 {
				account = &target.Entries[0].AccountID
			}
			var input ledger.TransactionInput
			input.AccountID = account
			if err := s.payWithPoints(ctx, userSub, current, &amount, &input); err != nil {
				return err
			}
			if len(input.Entries) > 0 {
				patch.AccountID, patch.Entries = nil, &input.Entries
			}
		}
		if amount != total {
			total, patch.Total = amount, &amount
		}
		// 포인트로 나눴던 계정 줄은 한 줄로 되돌린다.
		if patch.Total != nil && patch.Entries == nil && patch.AccountID == nil && len(target.Entries) > 1 {
			patch.AccountID = &target.Entries[0].AccountID
		}
	}
	if own {
		occurredAt, zone, err := occurred(current)
		if err != nil {
			return err
		}
		if target.Type != kind {
			patch.Type = &kind
		}
		patch.OccurredAt, patch.OccurredTZ = &occurredAt, &zone
	}
	draft := false
	if !own && s.Matches != nil {
		var err error
		if draft, err = captureDraft(ctx, s.Matches, target, current.ID); err != nil {
			return err
		}
	}
	if draft {
		fillDraft(&patch, current, target)
	}
	if own || target.MerchantID == nil && target.MerchantName == nil {
		patch.MerchantName = ports.PatchField[string]{Set: current.MerchantName != nil, Value: current.MerchantName}
		patch.MerchantID = ports.PatchField[domain.ID]{Set: current.MerchantID != nil, Value: current.MerchantID}
	}
	category := in.CategoryID
	if category == nil && draft {
		category = current.Suggested.CategoryID // 결제만으로 정한 분류보다 영수증이 정확하다
	}
	if category == nil && len(target.Splits) > 0 && !in.SplitByItem {
		category = &target.Splits[0].CategoryID
	}
	if category == nil {
		category = current.Suggested.CategoryID
	}
	divided, err := splits(current.Items, in.SplitByItem, category, sign*total.Minor)
	if err != nil {
		return err
	}
	patch.Splits = &divided
	_, err = s.Ledger.Patch(ctx, userSub, target.ID, patch)
	return err
}

// splits는 거래 금액을 품목 분류별로 나눈다. byItem이 거짓이거나 품목 금액이 없으면 분류 하나에 모두 넣는다.
// signed는 분류 줄의 부호를 가진 금액이다. 지출은 양수, 환불은 음수이다.
func splits(items []ReceiptItem, byItem bool, fallback *domain.ID, signed int64) ([]ledger.SplitInput, error) {
	single := func() ([]ledger.SplitInput, error) {
		if fallback == nil {
			return nil, invalid("분류")
		}
		return []ledger.SplitInput{{CategoryID: *fallback, AmountMinor: signed}}, nil
	}
	if !byItem || len(items) == 0 {
		return single()
	}
	parts := make([]money.CategoryAmount, 0, len(items))
	owners := make(map[string][]domain.ID)
	sum := new(big.Int)
	for _, item := range items {
		category := item.CategoryID
		if category == nil {
			category = fallback
		}
		if category == nil {
			return nil, invalid("분류")
		}
		net := new(big.Int).Sub(big.NewInt(item.AmountMinor), big.NewInt(item.DiscountMinor))
		if !net.IsInt64() {
			return nil, invalid("품목 금액")
		}
		sum.Add(sum, net)
		parts = append(parts, money.CategoryAmount{Category: category.String(), Minor: net.Int64()})
		owners[category.String()] = append(owners[category.String()], item.ID)
	}
	if sum.Sign() == 0 {
		return single()
	}
	divided, err := money.SplitByCategory(parts, signed)
	if err != nil {
		return nil, invalid("분류별 금액")
	}
	result := make([]ledger.SplitInput, 0, len(divided))
	for _, part := range divided {
		id, err := domain.ParseID(part.Category)
		if err != nil {
			return nil, err
		}
		split := ledger.SplitInput{CategoryID: id, AmountMinor: part.Minor}
		if own := owners[part.Category]; len(own) == 1 && len(divided) == len(owners) {
			split.ReceiptItemID = &own[0]
		}
		result = append(result, split)
	}
	return result, nil
}

// occurred는 거래의 시각이다. 시각을 모르면 그날 정오로 저장해 현지 날짜가 바뀌지 않게 한다.
func occurred(current Receipt) (time.Time, string, error) {
	name := "Asia/Tokyo"
	if current.IssuedTZ != nil {
		name = *current.IssuedTZ
	}
	zone, err := loadZone(name)
	if err != nil {
		return time.Time{}, "", err
	}
	if current.TimeKnown && current.IssuedAt != nil {
		return *current.IssuedAt, name, nil
	}
	if current.IssuedOn == nil {
		return time.Time{}, "", invalid("날짜")
	}
	day, err := time.ParseInLocation(time.DateOnly, string(*current.IssuedOn), zone)
	if err != nil {
		return time.Time{}, "", invalid("날짜")
	}
	return day.Add(12 * time.Hour), name, nil
}

// refundOf는 60일 안에 같은 가게에서 같은 금액을 낸 거래이다. 후보가 둘 이상이면 고르지 않는다.
func (s *Service) refundOf(ctx context.Context, userSub string, current Receipt, total money.Money) (*domain.ID, error) {
	if s.Matches == nil || current.IssuedOn == nil {
		return nil, nil
	}
	day, err := time.Parse(time.DateOnly, string(*current.IssuedOn))
	if err != nil {
		return nil, invalid("날짜")
	}
	targets, err := s.Matches.MatchTargets(ctx, userSub, MatchQuery{Total: total,
		From: domain.Date(day.AddDate(0, 0, -refundDays).Format(time.DateOnly)), To: *current.IssuedOn})
	if err != nil {
		return nil, err
	}
	targets = slices.DeleteFunc(targets, func(target MatchTarget) bool {
		similar := nameSimilarity(current, target.MerchantName)
		return similar == nil || similar.Cmp(big.NewRat(9, 10)) < 0
	})
	if len(targets) != 1 {
		return nil, nil
	}
	return &targets[0].TransactionID, nil
}

// RejectReceipt는 영수증을 가계부에서 뺀다. 이 영수증으로 만든 거래는 휴지통으로 옮기고, 다른 결제에 붙인 거래는 연결만 끊는다.
func (s *Service) RejectReceipt(ctx context.Context, userSub string, id domain.ID, version int) (Receipt, error) {
	var saved Receipt
	err := s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		current, err := s.Repo.LockReceipt(ctx, userSub, id)
		if err != nil {
			return err
		}
		if err := kit.CheckVersion(current.Version, version); err != nil {
			return err
		}
		previous, err := s.linked(ctx, userSub, current)
		if err != nil {
			return err
		}
		current.ReviewState, current.TransactionID, current.DuplicateOf = ReviewRejected, nil, nil
		if saved, err = s.Repo.SaveReceipt(ctx, userSub, current, current.Version); err != nil {
			return err
		}
		if err := queueVisit(ctx, s.Jobs, saved); err != nil || previous == nil {
			return err
		}
		if madeOnlyFrom(*previous, current) {
			return s.Ledger.Delete(ctx, userSub, previous.ID)
		}
		return s.release(ctx, userSub, *previous)
	})
	if err != nil {
		return Receipt{}, err
	}
	return s.present(ctx, userSub, saved)
}
