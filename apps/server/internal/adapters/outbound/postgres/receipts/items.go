package receipts

import (
	"context"

	"github.com/jackc/pgx/v5"

	pgkit "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/receipts"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// putItems는 품목의 ID를 유지한 채 저장한다. 분류 줄과 방문 메뉴가 품목을 가리키므로 모두 지우고 다시 넣지 않는다.
// 줄 순서가 바뀌어도 (receipt_id, line) 유일 제약에 걸리지 않게 먼저 음수로 옮긴다.
func putItems(batch *pgx.Batch, receipt app.Receipt) {
	ids := make([]domain.ID, 0, len(receipt.Items))
	for _, item := range receipt.Items {
		ids = append(ids, item.ID)
	}
	batch.Queue(`DELETE FROM receipt_items WHERE receipt_id=$1 AND NOT id=ANY($2)`, receipt.ID, ids)
	batch.Queue(`UPDATE receipt_items SET line=-line-1 WHERE receipt_id=$1`, receipt.ID)
	for _, item := range receipt.Items {
		batch.Queue(`INSERT INTO receipt_items (id,receipt_id,line,name_raw,name_norm,name_ko,quantity,unit_price_minor,amount_minor,discount_minor,
				tax_rate,size_value,size_unit,category_id,category_source)
			VALUES ($1,$2,$3,$4,$5,$6,$7::text::numeric,$8,$9,$10,$11::text::numeric,$12::text::numeric,$13,$14,$15)
			ON CONFLICT (id) DO UPDATE SET line=EXCLUDED.line,name_raw=EXCLUDED.name_raw,name_norm=EXCLUDED.name_norm,name_ko=EXCLUDED.name_ko,
				quantity=EXCLUDED.quantity,unit_price_minor=EXCLUDED.unit_price_minor,amount_minor=EXCLUDED.amount_minor,discount_minor=EXCLUDED.discount_minor,
				tax_rate=EXCLUDED.tax_rate,size_value=EXCLUDED.size_value,size_unit=EXCLUDED.size_unit,category_id=EXCLUDED.category_id,
				category_source=EXCLUDED.category_source
			WHERE receipt_items.receipt_id=EXCLUDED.receipt_id`,
			item.ID, receipt.ID, item.Line, item.NameRaw, item.NameNorm, item.NameKo, item.Quantity, item.UnitPriceMinor, item.AmountMinor, item.DiscountMinor,
			item.TaxRate, item.SizeValue, item.SizeUnit, item.CategoryID, item.CategorySource)
	}
}

// sampleColumns는 p가 품목, b가 그 영수증이다. fx는 산 날에 쓸 환율이며 엔이면 비어 있다.
const (
	sampleColumns = `p.name_raw,p.name_norm,p.quantity::text,p.amount_minor,p.discount_minor,p.size_value::text,p.size_unit,
		b.id,b.issued_on::text,b.merchant_name,b.currency,fx.rate_date::text,fx.source,fx.rate::text`
	// 가격 이력은 확정된 공동 영수증만 쓴다. 조건이 공개 범위보다 좁으므로 내 비공개 영수증도 들어가지 않는다.
	priced = `b.visible_to IS NULL AND b.deleted_at IS NULL AND b.review_state IN ('confirmed','auto_confirmed') AND b.kind='sale'
		AND b.issued_on IS NOT NULL AND b.currency IS NOT NULL AND p.name_norm<>'' AND p.amount_minor-p.discount_minor>0`
	rateOn = `LEFT JOIN LATERAL (SELECT f.rate_date,f.source,f.rate FROM fx_rates f WHERE f.base='JPY' AND f.quote=b.currency AND f.rate_date<=b.issued_on
		ORDER BY f.rate_date DESC LIMIT 1) fx ON true`
)

// lastPriceSQL은 품목마다 그보다 먼저 산 같은 품목의 마지막 가격이다. 이름 유사도 0.7 이상이고 용량 단위가 같아야 한다.
var lastPriceSQL = `SELECT ` + sampleColumns + `,i.id
	FROM receipts r JOIN receipt_items i ON i.receipt_id=r.id AND i.name_norm<>''
	JOIN LATERAL (SELECT p.id,b.id AS receipt_id FROM receipt_items p JOIN receipts b ON b.id=p.receipt_id
		WHERE ` + priced + ` AND b.id<>r.id AND (r.issued_on IS NULL OR b.issued_on<=r.issued_on) AND p.size_unit IS NOT DISTINCT FROM i.size_unit
			AND (p.name_norm=i.name_norm OR (i.name_norm<%(p.name_norm||' '||coalesce(p.name_ko,'')) AND similarity(p.name_norm,i.name_norm)>=0.7::real))
		ORDER BY b.issued_on DESC,b.id DESC LIMIT 1) found ON true
	JOIN receipt_items p ON p.id=found.id JOIN receipts b ON b.id=found.receipt_id ` + rateOn + `
	WHERE r.id=$1 AND r.deleted_at IS NULL AND ` + pgkit.VisibleClause("r", 2)

const maxPriceSamples = 1000

// Prices는 이름에 검색어가 들어 있거나 비슷한 품목을 최근 것부터 읽어 같은 품목끼리 묶는다.
func (s Store) Prices(ctx context.Context, _ string, query app.PriceQuery) (ports.Page[app.PriceHistory], error) {
	limit, cursor, err := pgkit.CursorParams[pgkit.TextCursor](query.PageRequest)
	if err != nil {
		return ports.Page[app.PriceHistory]{}, err
	}
	rows, err := s.DB(ctx).Query(ctx, `SELECT `+sampleColumns+` FROM receipt_items p JOIN receipts b ON b.id=p.receipt_id `+rateOn+`
		WHERE `+priced+` AND (strpos(p.name_norm,$1)>0 OR strpos(replace(lower(coalesce(p.name_ko,'')),' ',''),$1)>0
			OR $1<%(p.name_norm||' '||coalesce(p.name_ko,'')))
		ORDER BY b.issued_on DESC,p.id DESC LIMIT $2`, query.Q, maxPriceSamples)
	if err != nil {
		return ports.Page[app.PriceHistory]{}, pgkit.DatabaseError(err)
	}
	samples, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (app.PriceSample, error) { return scanSample(row) })
	if err != nil {
		return ports.Page[app.PriceHistory]{}, pgkit.DatabaseError(err)
	}
	groups := app.GroupPrices(samples)
	position := func(group app.PriceHistory) pgkit.TextCursor {
		return pgkit.TextCursor{Text: group.Name, ID: group.Points[0].ReceiptID}
	}
	if cursor != nil {
		for len(groups) > 0 {
			at := position(groups[0])
			if at.Text > cursor.Text || at.Text == cursor.Text && at.ID.String() > cursor.ID.String() {
				break
			}
			groups = groups[1:]
		}
	}
	return pgkit.MakeCursorPage(groups, limit, position)
}

func scanSample(row pgx.Row, extra ...any) (app.PriceSample, error) {
	var v app.PriceSample
	var rateOn *domain.Date
	var source, rate *string
	targets := append([]any{&v.NameRaw, &v.NameNorm, &v.Quantity, &v.AmountMinor, &v.DiscountMinor, &v.SizeValue, &v.SizeUnit,
		&v.ReceiptID, &v.BoughtOn, &v.MerchantName, &v.Currency, &rateOn, &source, &rate}, extra...)
	if err := row.Scan(targets...); err != nil {
		return v, err
	}
	if rateOn != nil && source != nil && rate != nil {
		v.Rate = &ledger.DatedRate{Currency: v.Currency, Date: *rateOn, Source: *source, PerJPY: *rate}
	}
	return v, nil
}
