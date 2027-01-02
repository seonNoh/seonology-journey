package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http/gen"
)

// secretFixture는 앨리스의 개인 자료와, 밥의 응답에 나오면 안 되는 값이다.
type secretFixture struct {
	*bookFixture
	trip                     string
	cash, hidden, masked     gen.Account // 공동, 비공개, 잔액만 공개
	wallet                   gen.Account // 밥의 공개 계정
	open                     gen.Transaction
	secret, trashed, tripped gen.Transaction
	receipt                  gen.Receipt
	scan, failed, booking    gen.ID
	shop                     gen.SavedPlace // 두 사람이 함께 쓰는 장소
	visit                    gen.Visit
	album                    gen.Album
	photo                    gen.ID            // 공동 거래와 앨리스의 개인 거래에 함께 붙인 사진
	words                    map[string]string // 값의 설명 → 값
}

const (
	secretShop = "ひみつの店"
	secretItem = "ひみつの品"
)

// publicPaths는 사용자 자료가 아니거나 공유 링크로만 여는 경로이다.
var publicPaths = []string{"/healthz", "/readyz", "/metrics", "/ws/v1/trips/{tripId}", "/api/v1/public/shares/{token}", "/api/v1/public/downloads/{token}"}

// readPaths는 openapi.yaml의 모든 조회 경로이다. 조회가 추가되면 이 시험도 함께 확인한다.
func readPaths(t *testing.T) []string {
	t.Helper()
	spec, err := os.ReadFile("../../../../packages/api-schema/openapi.yaml")
	must(t, err)
	var paths []string
	current := ""
	path, get := regexp.MustCompile(`^  (/\S+):\s*$`), regexp.MustCompile(`^    get:\s*$`)
	for line := range strings.Lines(string(spec)) {
		if found := path.FindStringSubmatch(line); found != nil {
			current = found[1]
		} else if get.MatchString(line) && !slices.Contains(publicPaths, current) {
			paths = append(paths, current)
		}
	}
	return paths
}

// urls는 조회마다 부를 주소이다. 검색어와 조건을 바꿔 부르는 조회는 여러 개이다.
func (f *secretFixture) urls(t *testing.T) []string {
	t.Helper()
	shop, item := url.QueryEscape(secretShop), url.QueryEscape(secretItem)
	from, to := f.now.AddDate(0, 0, -3).Format(time.DateOnly), f.now.AddDate(0, 0, 3).Format(time.DateOnly)
	month, period := f.now.Format("2006-01"), "from="+from+"&to="+to
	queries := map[string][]string{
		"/api/v1/ledger/transactions": {"limit=100", "q=" + shop, "q=" + item, "q=" + url.QueryEscape("비밀"), "account=" + f.cash.Id.String(), "account=" + f.hidden.Id.String(),
			"account=" + f.masked.Id.String(), "deleted=true", "trip=" + f.trip, "payer=admin-1", "payer=shared", "category=" + f.categories["food"], "review=needs_review",
			"type=income", "min_minor_jpy=1000000", "has_warranty=true", period},
		"/api/v1/ledger/merchants":              {"limit=100", "q=" + shop},
		"/api/v1/ledger/accounts":               {"limit=100", "include_closed=true&limit=100"},
		"/api/v1/ledger/categories":             {"limit=100"},
		"/api/v1/ledger/rules":                  {"limit=100"},
		"/api/v1/ledger/summary":                {"month=" + month},
		"/api/v1/ledger/budgets":                {"month=" + month + "-01", "trip_id=" + f.trip, "limit=100"},
		"/api/v1/ledger/settlement":             {period},
		"/api/v1/ledger/fx":                     {"base=JPY&quotes=USD&date=" + f.today()},
		"/api/v1/receipts":                      {"limit=100", "state=needs_review", "state=confirmed", "state=total_only", "trip=" + f.trip, period},
		"/api/v1/receipt-items":                 {"q=" + item, "q=" + url.QueryEscape("品")},
		"/api/v1/review":                        {"limit=100", "mine=true", "kind=receipt", "kind=receipt_failed", "kind=booking", "kind=capture", "kind=transaction", "kind=visit", "kind=card_place"},
		"/api/v1/search":                        {"q=" + shop, "q=" + item},
		"/api/v1/sync/changes":                  {"limit=500"},
		"/api/v1/today":                         {"tz=Asia/Tokyo"},
		"/api/v1/media":                         {"tripId=" + f.trip, "limit=100", "albumId=" + f.album.Id.String(), "visitId=" + f.visit.Id.String(), period, "deleted=true", "needs_playback=true"},
		"/api/v1/media/dates":                   {"", "tripId=" + f.trip, "albumId=" + f.album.Id.String(), period, "deleted=true"},
		"/api/v1/media/map":                     {"bbox=-180,-85,180,85&zoom=2", "bbox=120,20,150,50&zoom=5&trip=" + f.trip, "bbox=120,20,150,50&zoom=5&" + period},
		"/api/v1/media/cleanup":                 {"limit=100", "trip=" + f.trip},
		"/api/v1/albums":                        {"limit=100", "trip=" + f.trip},
		"/api/v1/household/overview":            {"month=" + month},
		"/api/v1/household/benchmarks/{source}": {"month=" + month},
		"/api/v1/areas/visited":                 {"country=JP"},
		"/api/v1/places": {"status=all&limit=100", "status=visited&sort=stars", "status=wished", "status=all&sort=visits", "status=all&sort=name", "status=all&q=" + shop,
			"status=all&trip=" + f.trip, "status=all&sort=distance&lat=43.05&lng=141.05"},
		"/api/v1/visits":                                 {"limit=100", "place=" + f.shop.Id.String(), "trip=" + f.trip, "state=confirmed", "state=suggested", period},
		"/api/v1/wishes":                                 {"limit=100", "trip=" + f.trip, "archived=true"},
		"/api/v1/private-zones":                          {""},
		"/api/v1/discover/weekend":                       {"nights=0", "nights=1"},
		"/api/v1/discover/revisit":                       {"limit=100"},
		"/api/v1/comments":                               {"entity=transaction&entity_id=" + f.secret.Id.String()},
		"/api/v1/trips/{tripId}/context/here":            {"lat=35.5&lng=139.5"},
		"/api/v1/integrations/places:search":             {"q=" + shop},
		"/api/v1/integrations/lodging:search":            {"q=" + shop},
		"/api/v1/integrations/transit/stations":          {"q=" + shop},
		"/api/v1/integrations/google-calendar/calendars": {""},
	}
	ids := map[string][]gen.ID{
		"/api/v1/ledger/transactions/{id}": {f.secret.Id, f.trashed.Id, f.tripped.Id},
		"/api/v1/receipts/{id}":            {f.receipt.Id},
		"/api/v1/receipt-scans/{id}":       {f.scan, f.failed, f.booking},
		"/api/v1/places/{id}":              {f.shop.Id},
		"/api/v1/media/{mediaId}":          {f.photo},
	}
	var urls []string
	for _, path := range readPaths(t) {
		targets := ids[path]
		if targets == nil {
			targets = []gen.ID{f.secret.Id}
		}
		if !strings.Contains(path, "{id}") && !strings.Contains(path, "{mediaId}") {
			targets = targets[:1]
		}
		variants := queries[path]
		delete(queries, path)
		if variants == nil {
			variants = []string{""}
		}
		for _, id := range targets {
			filled := strings.NewReplacer("{tripId}", f.trip, "{id}", id.String(), "{dayId}", id.String(), "{mediaId}", id.String(),
				"{year}", f.now.Format("2006"), "{month}", month, "{date}", f.today(), "{source}", "estat").Replace(path)
			for _, query := range variants {
				urls = append(urls, strings.TrimSuffix(filled+"?"+query, "?"))
			}
		}
	}
	if len(queries) != 0 {
		t.Errorf("openapi.yaml에 없는 경로 %v", slices.Collect(maps.Keys(queries)))
	}
	return urls
}

type reply struct {
	status int
	body   []byte
}

func (f *secretFixture) readAll(t *testing.T, api apiClient) map[string]reply {
	t.Helper()
	replies := map[string]reply{}
	for _, path := range f.urls(t) {
		status, body := api.send(t, http.MethodGet, path, nil, http.Header{})
		replies[path] = reply{status, body}
	}
	return replies
}

// comparable은 앨리스의 개인 자료가 바꿔도 되는 칸을 뺀 응답이다.
// 오류의 추적 번호, 서명 주소, 상대의 접속 시각, 계산하지 않은 주말 추천의 시각은 요청마다 다르다. 제외 건수는 그대로 보여 주고, 공동 계정과 잔액만 공개한 계정의 잔액은 개인 거래를 포함한다(D1).
func comparable(t *testing.T, body []byte) any {
	t.Helper()
	var decoded any
	if json.Unmarshal(body, &decoded) != nil {
		return string(body)
	}
	var clean func(any) any
	clean = func(node any) any {
		switch node := node.(type) {
		case []any:
			for i := range node {
				node[i] = clean(node[i])
			}
		case map[string]any:
			for _, key := range []string{"hidden_count", "balance_minor", "nextCursor", "traceId", "partner", "computed_at", "url", "original_url", "image_url", "thumb_sm_url", "thumb_lg_url", "thumb_url", "cover_url"} {
				delete(node, key)
			}
			for key := range node {
				node[key] = clean(node[key])
			}
		}
		return node
	}
	return clean(decoded)
}

// withoutBalances는 가계 현황에서 계정의 잔액으로 계산한 값을 뺀 응답이다. 잔액은 개인 거래를 포함하므로(D1) checkNetWorth가 따로 확인한다.
func withoutBalances(node any) any {
	switch node := node.(type) {
	case []any:
		for _, item := range node {
			withoutBalances(item)
		}
	case map[string]any:
		for _, key := range []string{"assets", "debts", "net_worth_minor_jpy", "net_worth_change_minor_jpy", "month_end_cash_minor_jpy", "cash_minor_jpy"} {
			delete(node, key)
		}
		if node["code"] == "net_worth" {
			delete(node, "params")
		}
		for _, item := range node {
			withoutBalances(item)
		}
	}
	return node
}

// checkNetWorth는 밥의 순자산이 밥의 계정 화면에 나오는 잔액의 합계와 같은지 확인한다. 같으면 계정 화면에 없는 금액이 섞이지 않았다.
func checkNetWorth(t *testing.T, f *secretFixture, replies map[string]reply) {
	t.Helper()
	var accounts struct{ Items []gen.Account }
	var overview gen.HouseholdOverview
	must(t, json.Unmarshal(replies["/api/v1/ledger/accounts?limit=100"].body, &accounts))
	must(t, json.Unmarshal(replies["/api/v1/household/overview?month="+f.now.Format("2006-01")].body, &overview))
	var total int64
	for _, account := range accounts.Items {
		if account.Currency != "JPY" {
			t.Errorf("엔으로 바꿔야 비교할 수 있는 계정 %s", account.Currency)
		}
		if account.InNetWorth {
			total += account.BalanceMinor
		}
	}
	if len(accounts.Items) == 0 || overview.NetWorthMinorJpy != total || overview.HiddenAccounts != 1 {
		t.Errorf("계정 %d개의 잔액 합계 %d, 순자산 %d, 제외한 계정 %d개", len(accounts.Items), total, overview.NetWorthMinorJpy, overview.HiddenAccounts)
	}
}

func (f *secretFixture) leaks(body []byte) (found []string) {
	for name, word := range f.words {
		if bytes.Contains(body, []byte(word)) {
			found = append(found, name)
		}
	}
	slices.Sort(found)
	return found
}

func TestVisibilityIntegration(t *testing.T) {
	f := &secretFixture{bookFixture: newBookFixture(t), words: map[string]string{}}
	f.shareBooks(t)
	before := f.readAll(t, f.bob)
	_, cursor := syncAll(f.bob, "")
	f.hideBooks(t)
	// 앨리스의 자료를 모두 만든 뒤에 아래 시험이 차례로 실행된다.
	for _, check := range []struct {
		name string
		run  func(*testing.T, *secretFixture)
	}{
		{"모든 조회", func(t *testing.T, f *secretFixture) { checkEveryRead(t, f, before) }},
		{"동기화", func(t *testing.T, f *secretFixture) { checkPartnerSync(t, f, cursor) }},
		{"제외 건수와 잔액", checkHiddenCounts},
		{"장소의 지출", checkPlaceSpending},
		{"사진에 붙은 거래", checkPhotoTransactions},
		{"사진의 삭제와 복원", checkPhotoRestore},
		{"상대 자료의 변경", checkPartnerWrites},
		{"잔액만 공개한 계정", checkBalanceOnly},
		{"중복과 연결 후보", checkPartnerDuplicates},
		{"공개 범위 전환", checkSwitchToPrivate},
		{"결정 사항", checkAudienceRules},
	} {
		t.Run(check.name, func(t *testing.T) {
			copied := *f
			copied.bookFixture = f.with(t)
			check.run(t, &copied)
		})
	}
	f.checkBooks(t, 15)
}

// shareBooks는 두 사람이 함께 보는 자료와 계정이다.
func (f *secretFixture) shareBooks(t *testing.T) {
	f.trip = f.defectFixture.trip(f.today(), f.today()).Trip.ID
	f.cash = f.account(f.alice, "공동 현금", "cash", "JPY")
	f.hidden = f.account(f.alice, "비밀 통장", "bank", "JPY", object{"visibility": "private", "issuer": "비밀 은행"})
	f.masked = f.account(f.alice, "잔액 통장", "bank", "JPY", object{"visibility": "balance_only", "issuer": "숨긴 은행", "mask": "7391", "payment_day": 27,
		"fx_fee_bps": 123, "settle_account_id": f.hidden.Id})
	f.wallet = f.account(f.bob, "밥 지갑", "cash", "JPY", object{"owner_sub": "admin-2"})
	f.open = create(f.alice, f.expense(t, f.cash.Id, "food.grocery", 1200, "JPY", object{"merchant_name": "열린 가게", "trip_id": f.trip}))
	create(f.bob, f.expense(t, f.wallet.Id, "food.eatout", 800, "JPY", object{"merchant_name": "열린 식당"}))
	shared := f.scanned(f.alice, 20, f.printedReceipt("公開商店", 430, object{"items": []any{printedItem("公開の品", 430, "same")}}))
	f.confirm(f.alice, shared, object{"account_id": f.cash.Id})
	f.scanned(f.alice, 21, f.printedReceipt("公開商店二", 440, object{"items": []any{printedItem("公開の品二", 440, "same")}}))
	f.alice.request("PUT", "/api/v1/ledger/budgets", object{"month": f.now.Format("2006-01") + "-01", "budgets": []object{{"amount": amount(200000, "JPY")}}}, 200, nil)
	f.model.taken(t)
	// 장소, 방문, 찜은 함께 보지만 여기에 연결한 개인 지출은 상대에게 보이지 않아야 한다.
	f.exec(t, `INSERT INTO areas (code,country_code,name,prefecture,centroid,revision)
		VALUES ('01101','JP','札幌市中央区','北海道',ST_SetSRID(ST_MakePoint(141.05,43.05),4326)::geography,'test')`)
	f.exec(t, "INSERT INTO area_parts (code,part,geom) VALUES ('01101',1,ST_MakeEnvelope(141,43,141.1,43.1,4326))")
	f.alice.request("POST", "/api/v1/places", object{"id": newFixtureID(t), "name": "함께 간 식당", "category": "restaurant", "country_code": "JP",
		"geom": object{"lat": 43.05, "lng": 141.05}}, 201, &f.shop)
	f.alice.request("POST", "/api/v1/visits", object{"id": newFixtureID(t), "source": "manual", "arrived_at": f.now.AddDate(0, 0, -1), "timezone": "Asia/Tokyo",
		"place_id": f.shop.Id, "trip_id": f.trip, "visitors": []string{"admin-1", "admin-2"}}, 201, &f.visit)
	f.bob.request("POST", "/api/v1/wishes", object{"id": newFixtureID(t), "place_id": f.shop.Id, "trip_id": f.trip}, 201, nil)
	create(f.alice, f.expense(t, f.cash.Id, "food.eatout", 1500, "JPY", object{"place_id": f.shop.Id, "visit_id": f.visit.Id}))
	f.sharePhoto(t)
	f.words["비공개 계정의 이름"], f.words["비공개 계정의 ID"], f.words["비공개 계정의 은행"] = f.hidden.Name, f.hidden.Id.String(), "비밀 은행"
	f.words["잔액만 공개한 계정의 은행"] = "숨긴 은행"
}

// sharePhoto는 여행, 앨범, 방문, 지도, 정리할 사진에 모두 나오는 사진을 만들고 공동 거래에 붙인다.
func (f *secretFixture) sharePhoto(t *testing.T) {
	photo, pair := newFixtureID(t), newFixtureID(t)
	for i, id := range []string{photo, pair} {
		f.exec(t, `INSERT INTO media_items (id,trip_id,visit_id,uploader_sub,media_type,r2_original_key,r2_thumb_sm_key,sha256_hex,mime_type,byte_size,taken_at,taken_on,geom,dhash)
			VALUES ($1::uuid,$2,$3,'admin-1','photo','media/'||$1||'/original.jpg','media/'||$1||'/sm.webp',encode(sha256($1::text::bytea),'hex'),'image/jpeg',$4,
				$5,($5::timestamptz AT TIME ZONE 'Asia/Tokyo')::date,ST_SetSRID(ST_MakePoint(141.05,43.05),4326)::geography,0::bit(64))`, id, f.trip, f.visit.Id, 20-i, f.now)
	}
	f.alice.request("POST", "/api/v1/albums", object{"id": newFixtureID(t), "title": "함께 보는 앨범", "trip_id": f.trip, "media_ids": []string{photo, pair}}, 201, &f.album)
	f.photo = f.album.MediaIds[0]
	f.open = patch(f.alice, f.open, object{"media_ids": []string{photo}})
}

// hideBooks는 앨리스의 개인 자료이다. 공동 계정과 비공개 계정, 여행, 휴지통, 영수증, 예산에 모두 넣는다.
func (f *secretFixture) hideBooks(t *testing.T) {
	private := object{"visibility": "private"}
	f.secret = create(f.alice, f.expense(t, f.cash.Id, "food.eatout", 7654321, "JPY", private, object{"merchant_name": secretShop, "note": "비밀 메모", "tags": []string{"비밀 태그"}}))
	f.tripped = create(f.alice, f.expense(t, f.hidden.Id, "travel.activity", 3456789, "JPY", object{"merchant_name": "ひみつの旅", "trip_id": f.trip}))
	if f.tripped.Visibility != "private" {
		t.Errorf("비공개 계정으로 낸 지출의 공개 범위 %s", f.tripped.Visibility)
	}
	income := create(f.alice, f.expense(t, f.masked.Id, "in.bonus", 9876543, "JPY", object{"type": "income", "merchant_name": "비밀 회사"}))
	create(f.alice, f.expense(t, f.masked.Id, "food.eatout", 1111, "JPY")) // 잔액이 수입 금액과 같지 않게 한다.
	refund := create(f.alice, f.expense(t, f.cash.Id, "food.eatout", 2345671, "JPY", object{"type": "refund", "refund_of": f.secret.Id, "note": "비밀 환불"}))
	review := create(f.alice, merged(f.expense(t, f.cash.Id, "", 4567891, "JPY", private, object{"merchant_name": "ひみつの確認"}), object{"category_id": f.categories["misc"]}))
	patch(f.alice, review, object{"reviewer_sub": "admin-1"})
	f.trashed = create(f.alice, f.expense(t, f.cash.Id, "food.eatout", 5678912, "JPY", private, object{"merchant_name": "ひみつのごみ箱"}))
	f.alice.request("DELETE", "/api/v1/ledger/transactions/"+f.trashed.Id.String(), nil, 204, nil)
	// 개인 거래의 분류를 고쳐도 상대에게 보이는 규칙은 만들지 않는다(D4).
	f.secret = patch(f.alice, f.secret, object{"category_id": f.categories["leisure"], "learn": true, "media_ids": []gen.ID{f.photo}})

	printed := f.printedReceipt("ひみつの領収書", 6789123, object{"items": []any{printedItem(secretItem, 6789123, "same")}})
	f.receipt = f.confirm(f.alice, f.scanned(f.alice, 30, printed, private), object{"account_id": f.cash.Id, "trip_id": f.trip}).Receipt
	f.scan = f.receipt.ScanId
	waiting := f.scanned(f.alice, 31, f.printedReceipt("ひみつの待ち", 7891234, object{"items": []any{printedItem("ひみつの待ち品", 7891234, "same")}}), private)
	f.model.expect(answer(t, "not_receipt"))
	f.failed = f.finished(f.alice, f.upload(f.alice, "image/jpeg", receiptPhoto(t, 32), private).Scan.Id).Id
	f.model.taken(t)

	// 개인 예약표의 초안은 본인에게만 보이고, 원본은 두 사람이 함께 보는 여행 사진으로 저장하지 않는다.
	voucher, err := json.Marshal(object{"category": "lodging", "title": "ひみつの宿", "booking_ref": "HIMITSU-7", "start_at": nil, "end_at": nil, "place_name": nil,
		"place_name_local": nil, "seat_info": nil, "room_type": nil, "cost_amount": nil, "cost_currency": nil})
	must(t, err)
	f.model.expect(answer(t, "booking"), modelAnswer{content: string(voucher)})
	booking := f.finished(f.alice, f.upload(f.alice, "image/jpeg", receiptPhoto(t, 33), private, object{"trip_id": f.trip}).Scan.Id)
	f.booking = booking.Id
	if draft := value(booking.Booking); booking.State != "done" || draft.Title != "ひみつの宿" || draft.State != "open" || value(draft.MediaId) != (gen.ID{}) || f.count(t, "media_items") != 2 {
		t.Errorf("개인 예약표 %s, 초안 %s, 여행 사진 %d건", booking.State, draft.State, f.count(t, "media_items"))
	}
	f.model.taken(t)

	var zone gen.PrivateZone
	f.alice.request("POST", "/api/v1/private-zones", object{"id": newFixtureID(t), "label": "비밀 구역", "geom": object{"lat": 43.0123456, "lng": 141.0345678}}, 201, &zone)
	dinner := create(f.alice, f.expense(t, f.cash.Id, "food.eatout", 6543217, "JPY", private, object{"merchant_name": "ひみつの食堂", "place_id": f.shop.Id, "visit_id": f.visit.Id}))

	me := "admin-1"
	var budgets struct{ Items []gen.Budget }
	f.alice.request("PUT", "/api/v1/ledger/budgets", object{"month": f.now.Format("2006-01") + "-01", "budgets": []object{{"amount": amount(200000, "JPY")},
		{"owner_sub": me, "amount": amount(8912345, "JPY")}}}, 200, &budgets)
	for _, budget := range budgets.Items {
		if value(budget.OwnerSub) == me {
			f.words["개인 예산의 ID"] = budget.Id.String()
		}
	}
	maps.Copy(f.words, map[string]string{"가게": secretShop, "메모": "비밀 메모", "태그": "비밀 태그", "품목": secretItem, "여행의 가게": "ひみつの旅", "수입의 가게": "비밀 회사",
		"환불의 메모": "비밀 환불", "확인할 거래": "ひみつの確認", "휴지통의 거래": "ひみつのごみ箱", "영수증의 가게": "ひみつの領収書", "확인할 영수증": "ひみつの待ち",
		"거래 ID": f.secret.Id.String(), "여행 거래 ID": f.tripped.Id.String(), "휴지통 거래 ID": f.trashed.Id.String(), "수입 ID": income.Id.String(), "환불 ID": refund.Id.String(),
		"확인할 거래 ID": review.Id.String(), "영수증 ID": f.receipt.Id.String(), "스캔 ID": f.scan.String(), "영수증 거래 ID": value(f.receipt.TransactionId).String(),
		"확인할 영수증 ID": waiting.Id.String(), "실패한 스캔 ID": f.failed.String(), "예약표 스캔 ID": f.booking.String(), "예약표의 이름": "ひみつの宿", "예약 번호": "HIMITSU-7",
		"거래 금액": "7654321", "여행 금액": "3456789", "수입 금액": "9876543", "환불 금액": "2345671", "확인할 금액": "4567891", "휴지통 금액": "5678912",
		"구역의 이름": "비밀 구역", "구역의 ID": zone.Id.String(), "구역의 위도": "43.0123456", "구역의 경도": "141.0345678",
		"장소의 거래 가게": "ひみつの食堂", "장소의 거래 ID": dinner.Id.String(), "장소의 거래 금액": "6543217",
		"영수증 금액": "6789123", "확인할 영수증 금액": "7891234", "개인 예산 금액": "8912345"})
}

// checkEveryRead는 밥의 모든 조회에 앨리스의 개인 자료가 없고, 그 자료를 만들기 전과 응답이 같은지 확인한다.
// 합계처럼 값이 섞이는 응답은 낱말로 찾을 수 없으므로 앞뒤 응답을 비교한다.
func checkEveryRead(t *testing.T, f *secretFixture, before map[string]reply) {
	mine, theirs := f.readAll(t, f.alice), f.readAll(t, f.bob)
	seen := map[string]bool{}
	for _, answer := range mine {
		for _, name := range f.leaks(answer.body) {
			seen[name] = true
		}
	}
	for name := range f.words {
		if !seen[name] {
			t.Errorf("앨리스의 조회에도 %s 값이 없어 누출을 찾을 수 없습니다", name)
		}
	}
	statuses := map[int]int{}
	pending := map[string]bool{}
	for path, answer := range theirs {
		statuses[answer.status]++
		if found := f.leaks(answer.body); len(found) != 0 {
			t.Errorf("밥의 GET %s에 앨리스의 개인 자료가 있습니다: %v", path, found)
		}
		switch {
		case answer.status == http.StatusNotImplemented:
			pending[strings.SplitN(path, "?", 2)[0]] = true
		case answer.status == 400, answer.status >= 500 && answer.status != http.StatusServiceUnavailable: // 503은 시험에 연결하지 않은 외부 서비스이다.
			t.Errorf("GET %s의 응답 %d: %s", path, answer.status, answer.body)
		}
		// 동기화는 커서를 나눠 아래에서 확인한다. 비공개 자료의 ID로 부른 주소는 만들기 전과 달라 비교하지 않는다.
		was, ok := before[path]
		if !ok || strings.HasPrefix(path, "/api/v1/sync/") {
			continue
		}
		one, two := comparable(t, was.body), comparable(t, answer.body)
		if strings.HasPrefix(path, "/api/v1/household/") {
			one, two = withoutBalances(one), withoutBalances(two)
		}
		if was.status != answer.status || !reflect.DeepEqual(one, two) {
			t.Errorf("밥의 GET %s가 앨리스의 개인 자료 때문에 달라졌습니다\n전 %v\n후 %v", path, one, two)
		}
	}
	checkNetWorth(t, f, before)
	checkNetWorth(t, f, theirs)
	for path, status := range map[string]int{"/api/v1/ledger/transactions/" + f.secret.Id.String(): 404, "/api/v1/receipts/" + f.receipt.Id.String(): 404,
		"/api/v1/receipt-scans/" + f.scan.String(): 404, "/api/v1/receipt-scans/" + f.booking.String(): 404} {
		if theirs[path].status != status || mine[path].status != 200 {
			t.Errorf("GET %s의 응답 %d, 앨리스 %d", path, theirs[path].status, mine[path].status)
		}
	}
	if t.Failed() {
		return
	}
	t.Logf("밥의 조회 %d건에서 앨리스의 개인 자료 %d종 0건. 상태별 %v, 아직 없는 기능 %v", len(theirs), len(f.words), statuses, slices.Sorted(maps.Keys(pending)))
}

func checkPartnerSync(t *testing.T, f *secretFixture, cursor string) {
	mine, _ := syncAll(f.alice, cursor)
	body, err := json.Marshal(mine)
	must(t, err)
	if found := f.leaks(body); len(found) < 20 {
		t.Errorf("앨리스의 변경 목록에 있는 개인 자료 %v", found)
	}
	for name, start := range map[string]string{"처음 받기": "", "커서 뒤의 변경": cursor} {
		changes, _ := syncAll(f.bob, start)
		body, err := json.Marshal(changes)
		must(t, err)
		if found := f.leaks(body); len(found) != 0 {
			t.Errorf("%s에 앨리스의 개인 자료가 있습니다: %v", name, found)
			continue
		}
		t.Logf("%s: 변경 %d건, 개인 자료 0건", name, len(changes))
	}
}

func checkHiddenCounts(t *testing.T, f *secretFixture) {
	// 비공개 거래는 지출 4건, 수입, 환불, 확인할 거래, 영수증 거래이다. 휴지통에 한 건이 더 있다.
	for query, want := range map[string]int32{"": 8, "q=" + url.QueryEscape(secretShop): 8, "account=" + f.cash.Id.String(): 8, "trip=" + f.trip: 2, "deleted=true": 1,
		"from=2020-01-01&to=2020-01-31": 0} {
		if theirs, mine := f.list(f.bob, query).Totals.HiddenCount, f.list(f.alice, query).Totals.HiddenCount; theirs != want || mine != 0 {
			t.Errorf("%q의 제외 건수 %d, 원하는 값 %d. 앨리스 %d", query, theirs, want, mine)
		}
	}
	if found := f.list(f.bob, "q="+url.QueryEscape(secretShop)); len(found.Items) != 0 || found.Totals.Count != 0 || found.Totals.ExpenseMinorJpy != 0 {
		t.Errorf("상대의 가게 이름으로 찾은 결과 %+v", found.Totals)
	}
	var theirs, mine gen.LedgerSummary
	f.bob.request("GET", "/api/v1/ledger/summary?month="+f.now.Format("2006-01"), nil, 200, &theirs)
	f.alice.request("GET", "/api/v1/ledger/summary?month="+f.now.Format("2006-01"), nil, 200, &mine)
	if theirs.HiddenCount != 8 || mine.HiddenCount != 0 || theirs.IncomeMinorJpy != 0 || mine.IncomeMinorJpy != 9876543 {
		t.Errorf("월 요약의 제외 건수 %d, %d, 수입 %d, %d", theirs.HiddenCount, mine.HiddenCount, theirs.IncomeMinorJpy, mine.IncomeMinorJpy)
	}
	// 공동 계정의 잔액은 두 사람에게 같다(D1).
	if a, b := f.balance(f.alice, f.cash.Id), f.balance(f.bob, f.cash.Id); a != b || a > -7654321 {
		t.Errorf("공동 계정의 잔액 %d, %d", a, b)
	}
	var accounts struct{ Items []gen.Account }
	f.bob.request("GET", "/api/v1/ledger/accounts?limit=100", nil, 200, &accounts)
	at := slices.IndexFunc(accounts.Items, func(a gen.Account) bool { return a.Id == f.masked.Id })
	if at < 0 || slices.ContainsFunc(accounts.Items, func(a gen.Account) bool { return a.Id == f.hidden.Id }) {
		t.Fatalf("밥의 계정 목록 %+v", accounts.Items)
	}
	shown := accounts.Items[at]
	if shown.Name != "잔액 통장" || shown.BalanceMinor != 9876543-1111 || !shown.Issuer.IsNull() || !shown.Mask.IsNull() || !shown.PaymentDay.IsNull() ||
		!shown.SettleAccountId.IsNull() || shown.FxFeeBps != 0 {
		t.Errorf("잔액만 공개한 계정 %+v", shown)
	}
}

// checkPlaceSpending은 함께 보는 장소와 방문의 금액이 볼 수 있는 거래만 더한 값인지 확인한다.
func checkPlaceSpending(t *testing.T, f *secretFixture) {
	for _, viewer := range []struct {
		name  string
		api   apiClient
		spent int64
	}{{"밥", f.bob, 1500}, {"앨리스", f.alice, 1500 + 6543217}} {
		var detail gen.PlaceDetail
		viewer.api.request("GET", "/api/v1/places/"+f.shop.Id.String(), nil, 200, &detail)
		var visits gen.VisitPage
		viewer.api.request("GET", "/api/v1/visits?place="+f.shop.Id.String(), nil, 200, &visits)
		var areas gen.VisitedAreas
		viewer.api.request("GET", "/api/v1/areas/visited?country=JP", nil, 200, &areas)
		if len(detail.Visits) != 1 || len(visits.Items) != 1 || len(areas.Areas) != 1 {
			t.Fatalf("%s의 방문 %d건, %d건, 지역 %d곳", viewer.name, len(detail.Visits), len(visits.Items), len(areas.Areas))
		}
		for name, got := range map[string]int64{"장소": detail.Stats.SpentMinorJpy, "장소의 방문": value(detail.Visits[0].SpentMinorJpy),
			"방문": value(visits.Items[0].SpentMinorJpy), "지역": areas.Areas[0].SpentMinorJpy, "1인 금액의 두 배": value(detail.Stats.PerPersonMinorJpy) * 2} {
			if got < viewer.spent-1 || got > viewer.spent+1 {
				t.Errorf("%s가 보는 %s의 지출 %d, 원하는 값 %d", viewer.name, name, got, viewer.spent)
			}
		}
	}
}

// checkPhotoTransactions는 함께 보는 사진의 상세에서 상대의 개인 거래만 빠지는지 확인한다.
func checkPhotoTransactions(t *testing.T, f *secretFixture) {
	for _, viewer := range []struct {
		name string
		api  apiClient
		want []gen.ID
	}{{"밥", f.bob, []gen.ID{f.open.Id}}, {"앨리스", f.alice, []gen.ID{f.open.Id, f.secret.Id}}} {
		var detail gen.MediaDetail
		viewer.api.request("GET", "/api/v1/media/"+f.photo.String(), nil, 200, &detail)
		if len(detail.TransactionIds) != len(viewer.want) || slices.ContainsFunc(viewer.want, func(id gen.ID) bool { return !slices.Contains(detail.TransactionIds, id) }) {
			t.Errorf("%s가 보는 사진의 거래 %v, want %v", viewer.name, detail.TransactionIds, viewer.want)
		}
		// 빈 응답이면 누출을 확인할 수 없으므로 사진이 모든 조회에 나오는지도 본다.
		for _, path := range []string{"/api/v1/media?tripId=" + f.trip, "/api/v1/media?albumId=" + f.album.Id.String(), "/api/v1/media/map?bbox=-180,-85,180,85&zoom=2",
			"/api/v1/media/cleanup?limit=100", "/api/v1/albums?limit=100"} {
			if status, body := viewer.api.send(t, http.MethodGet, path, nil, http.Header{}); status != 200 || !bytes.Contains(body, []byte(f.photo.String())) {
				t.Errorf("%s의 GET %s: %d %s", viewer.name, path, status, body)
			}
		}
		var dates gen.MediaDatePage
		viewer.api.request("GET", "/api/v1/media/dates?albumId="+f.album.Id.String(), nil, 200, &dates)
		if len(dates.Items) != 1 || dates.Items[0].Count != 2 {
			t.Errorf("%s가 보는 날짜별 사진 %+v", viewer.name, dates.Items)
		}
	}
}

// checkPhotoRestore는 상대가 사진을 지우고 되살려도 앨범과 거래의 연결이 그대로인지 확인한다.
func checkPhotoRestore(t *testing.T, f *secretFixture) {
	photo := "/api/v1/media/" + f.photo.String()
	var before, after gen.MediaDetail
	f.alice.request("GET", photo, nil, 200, &before)
	album := func() gen.Album {
		var page gen.AlbumPage
		f.alice.request("GET", "/api/v1/albums?limit=100", nil, 200, &page)
		return page.Items[slices.IndexFunc(page.Items, func(a gen.Album) bool { return a.Id == f.album.Id })]
	}
	var patched gen.MediaItem
	f.bob.request("PATCH", photo, object{"version": before.Media.Version, "is_favorite": true}, 200, &patched)
	if patched.Variants == nil || patched.OriginalState == nil || !patched.IsFavorite || patched.Version != before.Media.Version+1 {
		t.Errorf("수정한 사진의 응답 %+v", patched)
	}
	before.Media.Version = patched.Version
	shared := album()
	f.bob.request("DELETE", photo, nil, 204, nil)
	trashed := album()
	if slices.Contains(trashed.MediaIds, f.photo) || trashed.ItemCount != 1 {
		t.Errorf("지운 사진이 앨범에 남았습니다: %v", trashed.MediaIds)
	}
	body := object{"action": "restore", "items": []object{{"id": f.photo, "version": before.Media.Version + 1}}}
	key := http.Header{"Idempotency-Key": {newFixtureID(t)}}
	for range 2 { // 같은 키로 다시 보내면 첫 결과를 돌려준다.
		status, raw := f.bob.send(t, http.MethodPost, "/api/v1/media:batch", body, key)
		var result gen.BatchResult
		must(t, json.Unmarshal(raw, &result))
		if status != 200 || !slices.Equal(result.Succeeded, []gen.ID{f.photo}) {
			t.Errorf("복원 %d %s", status, raw)
		}
	}
	restored := album()
	if !slices.Equal(restored.MediaIds, shared.MediaIds) || restored.Version != trashed.Version+1 {
		t.Errorf("되살린 뒤의 앨범 %v, 버전 %d → %d", restored.MediaIds, trashed.Version, restored.Version)
	}
	f.alice.request("GET", photo, nil, 200, &after)
	if !slices.Equal(after.TransactionIds, before.TransactionIds) || len(after.TransactionIds) != 2 || after.Media.Version != before.Media.Version+2 {
		t.Errorf("되살린 뒤의 거래 %v, 버전 %d", after.TransactionIds, after.Media.Version)
	}
}

func checkPartnerWrites(t *testing.T, f *secretFixture) {
	id := f.secret.Id.String()
	before := f.count(t, "ledger_transactions")
	receipt := "/api/v1/receipts/" + f.receipt.Id.String()
	scan := "/api/v1/receipt-scans/" + f.scan.String()
	own := f.scanned(f.bob, 40, f.printedReceipt("밥의 가게", 350))
	for _, request := range []struct {
		method, path string
		body         any
		status       int
	}{
		{"PATCH", "/api/v1/ledger/transactions/" + id, object{"version": f.secret.Version, "note": "x"}, 404},
		{"DELETE", "/api/v1/ledger/transactions/" + id, nil, 404},
		{"PATCH", "/api/v1/expenses/" + f.tripped.Id.String(), object{"version": f.tripped.Version, "amount": 1}, 404},
		{"DELETE", "/api/v1/expenses/" + f.tripped.Id.String(), nil, 404},
		{"PATCH", receipt, object{"version": f.receipt.Version, "total_minor": 1}, 404},
		{"POST", receipt + "/confirm", object{"version": f.receipt.Version}, 404},
		{"POST", receipt + "/reject", object{"version": f.receipt.Version}, 404},
		{"POST", scan + "/submit", nil, 404},
		{"POST", scan + "/retry", nil, 404},
		{"DELETE", scan, nil, 404},
		{"PATCH", "/api/v1/ledger/accounts/" + f.hidden.Id.String(), object{"version": f.hidden.Version, "name": "x"}, 404},
		{"POST", "/api/v1/ledger/accounts/" + f.hidden.Id.String() + "/balance", object{"on_date": f.today(), "balance_minor": 1}, 404},
		{"PATCH", "/api/v1/ledger/accounts/" + f.masked.Id.String(), object{"version": f.masked.Version, "name": "x"}, 403},
		{"POST", "/api/v1/ledger/accounts/" + f.masked.Id.String() + "/balance", object{"on_date": f.today(), "balance_minor": 1}, 403},
		{"POST", "/api/v1/ledger/transactions", f.expense(t, f.hidden.Id, "food.eatout", 100, "JPY"), 400},
		{"POST", "/api/v1/ledger/transactions", f.expense(t, f.wallet.Id, "food.eatout", 100, "JPY", object{"type": "refund", "refund_of": id}), 400},
		{"POST", "/api/v1/receipts/" + own.Id.String() + "/confirm", object{"version": own.Version, "transaction_id": id}, 404},
		{"POST", "/api/v1/receipts/" + own.Id.String() + "/confirm", object{"version": own.Version, "account_id": f.hidden.Id}, 400},
		{"POST", "/api/v1/ledger/settlements", object{"id": newFixtureID(t), "from": f.today(), "to": f.today(), "from_account_id": f.hidden.Id, "to_account_id": f.wallet.Id}, 400},
		{"DELETE", "/api/v1/private-zones/" + f.words["구역의 ID"], nil, 404},
		{"PUT", "/api/v1/ledger/budgets", object{"month": f.now.Format("2006-01") + "-01", "budgets": []object{{"owner_sub": "admin-1", "amount": amount(1, "JPY")}}}, 400},
	} {
		status, body := f.bob.send(t, request.method, request.path, request.body, http.Header{})
		if status != request.status || len(f.leaks(body)) != 0 && !strings.Contains(request.path, "settlement") {
			t.Errorf("밥의 %s %s: %d, 원하는 값 %d. %s", request.method, request.path, status, request.status, body)
		}
	}
	for _, action := range []object{{"action": "confirm"}, {"action": "delete"}, {"action": "restore"}, {"action": "set_category", "category_id": f.categories["fee"]},
		{"action": "set_trip", "trip_id": nil}, {"action": "set_scope", "scope": "shared"}} {
		var result gen.BatchResult
		f.bob.request("POST", "/api/v1/ledger/transactions:batch", merged(action, object{"items": []object{{"id": id, "version": f.secret.Version},
			{"id": f.trashed.Id, "version": f.trashed.Version + 1}}}), 200, &result)
		if len(result.Missing) != 2 || len(result.Succeeded)+len(result.Conflicts) != 0 {
			t.Errorf("밥의 %v: %+v", action, result)
		}
	}
	// 밥이 그 달의 예산을 바꿔도 앨리스의 개인 예산은 남는다.
	f.bob.request("PUT", "/api/v1/ledger/budgets", object{"month": f.now.Format("2006-01") + "-01", "budgets": []object{{"amount": amount(200000, "JPY")}}}, 200, nil)
	var budgets struct{ Items []gen.Budget }
	f.alice.request("GET", "/api/v1/ledger/budgets?month="+f.now.Format("2006-01")+"-01", nil, 200, &budgets)
	if !slices.ContainsFunc(budgets.Items, func(b gen.Budget) bool { return b.Id.String() == f.words["개인 예산의 ID"] }) {
		t.Error("밥의 요청이 앨리스의 개인 예산을 지웠습니다")
	}
	var current gen.Transaction
	f.alice.request("GET", "/api/v1/ledger/transactions/"+id, nil, 200, &current)
	if current.Version != f.secret.Version || f.count(t, "ledger_transactions") != before {
		t.Errorf("밥의 요청이 거래를 바꿨습니다: 버전 %d", current.Version)
	}
}

// checkBalanceOnly는 밥이 앨리스의 잔액만 공개한 계정에서 돈을 뺄 수 있는 모든 저장 경로를 확인한다.
func checkBalanceOnly(t *testing.T, f *secretFixture) {
	shared := object{"visibility": "shared"}
	id := f.masked.Id
	yen := create(f.alice, f.expense(t, id, "food.eatout", 1000, "JPY", shared))
	dollars := create(f.alice, f.expense(t, id, "food.eatout", 1234, "USD", shared))
	own := create(f.bob, f.expense(t, f.wallet.Id, "food.eatout", 900, "JPY"))
	deposit := create(f.bob, f.expense(t, id, "in.other", 400, "JPY", shared, object{"type": "income"}))
	before := f.balance(f.alice, id)
	lines := func(values ...any) object {
		entries := []object{}
		for i := 0; i < len(values); i += 2 {
			entries = append(entries, object{"account_id": values[i], "amount_minor": values[i+1]})
		}
		return object{"account_id": nil, "entries": entries}
	}
	without := func(body object) object { delete(body, "account_id"); return body }
	post, one := "/api/v1/ledger/transactions", func(tx gen.Transaction) string { return "/api/v1/ledger/transactions/" + tx.Id.String() }
	receipt := f.scanned(f.bob, 41, f.printedReceipt("밥의 다른 가게", 360))
	for _, request := range []struct {
		name, method, path string
		body               object
	}{
		{"단일 계정", "POST", post, f.expense(t, id, "food.eatout", 100, "JPY")},
		{"단일 계정과 공개 거래", "POST", post, f.expense(t, id, "food.eatout", 100, "JPY", shared)},
		{"한 줄", "POST", post, without(f.expense(t, id, "food.eatout", 100, "JPY", lines(id, -100)))},
		{"여러 줄", "POST", post, without(f.expense(t, id, "food.eatout", 100, "JPY", lines(f.wallet.Id, -40, id, -60)))},
		{"이체", "POST", post, without(merged(f.expense(t, id, "", 100, "JPY", lines(id, -100, f.wallet.Id, 100)), object{"type": "transfer", "category_id": nil}))},
		{"조정", "POST", post, without(f.expense(t, id, "misc", 100, "JPY", lines(id, -100), object{"type": "adjustment"}))},
		{"계정 변경", "PATCH", one(own), object{"version": own.Version, "account_id": id}},
		{"줄 변경", "PATCH", one(own), object{"version": own.Version, "entries": []object{{"account_id": id, "amount_minor": -900}}}},
		{"금액 변경", "PATCH", one(yen), object{"version": yen.Version, "total": amount(2000, "JPY")}},
		{"외화 거래의 날짜 변경", "PATCH", one(dollars), object{"version": dollars.Version, "occurred_at": f.now.AddDate(0, 0, -1)}},
		{"입금을 지출로 변경", "PATCH", one(deposit), object{"version": deposit.Version, "type": "expense", "category_id": f.categories["misc"]}},
		{"영수증 확정", "POST", "/api/v1/receipts/" + receipt.Id.String() + "/confirm", object{"version": receipt.Version, "account_id": id}},
	} {
		if request.body["category_id"] == nil {
			delete(request.body, "category_id")
		}
		if status, body := f.bob.send(t, request.method, request.path, request.body, http.Header{}); status != 400 {
			t.Errorf("%s: %d %s", request.name, status, body)
		}
	}
	if got := f.balance(f.alice, id); got != before {
		t.Errorf("밥의 요청 뒤에 잔액이 %d에서 %d로 바뀌었습니다", before, got)
	}
	// 분류, 메모, 엔 거래의 날짜는 금액을 바꾸지 않으므로 밥도 고칠 수 있다.
	patch(f.bob, yen, object{"category_id": f.categories["misc"], "note": "함께 확인", "occurred_at": f.now.AddDate(0, 0, -1)})
	if got := f.balance(f.alice, id); got != before {
		t.Errorf("분류와 날짜를 고친 뒤의 잔액 %d", got)
	}
}

// 밥이 앨리스의 개인 영수증과 같은 사진을 올려도 그 영수증과 거래가 있다는 사실을 알 수 없어야 한다.
func checkPartnerDuplicates(t *testing.T, f *secretFixture) {
	f.model.expect(answer(t, "receipt", f.printedReceipt("ひみつの領収書", 6789123, object{"items": []any{printedItem(secretItem, 6789123, "same")}})))
	created := f.upload(f.bob, "image/jpeg", receiptPhoto(t, 30))
	if len(created.DuplicateReceiptIds) != 0 {
		t.Errorf("등록할 때의 중복 %v", created.DuplicateReceiptIds)
	}
	receipt := f.settled(f.bob, f.finished(f.bob, created.Scan.Id))
	if receipt.ReviewState != "needs_review" || !receipt.DuplicateOf.IsNull() || !receipt.TransactionId.IsNull() || len(receipt.Suggested.Matches) != 0 {
		t.Errorf("밥의 영수증: 상태 %s, 중복 %v, 거래 %v, 후보 %d건", receipt.ReviewState, receipt.DuplicateOf, receipt.TransactionId, len(receipt.Suggested.Matches))
	}
	f.bob.request("DELETE", "/api/v1/receipt-scans/"+created.Scan.Id.String(), nil, 204, nil)
}

func checkSwitchToPrivate(t *testing.T, f *secretFixture) {
	for i, fromReceipt := range []bool{false, true} {
		shop := fmt.Sprintf("切替商店%d", i)
		receipt := f.scanned(f.alice, 50+i, f.printedReceipt(shop, 710+int64(i), object{"items": []any{printedItem("切替の品"+shop, 710+int64(i), "same")}}))
		result := f.confirm(f.alice, receipt, object{"account_id": f.cash.Id, "trip_id": f.trip})
		paths := map[string]string{"transaction": "/api/v1/ledger/transactions/" + result.Transaction.Id.String(), "receipt": "/api/v1/receipts/" + receipt.Id.String(),
			"receipt_scan": "/api/v1/receipt-scans/" + receipt.ScanId.String()}
		for _, path := range paths {
			f.bob.request("GET", path, nil, 200, nil)
		}
		_, cursor := syncAll(f.bob, "")
		// 상대가 만든 공동 거래와 영수증은 비공개로 바꿀 수 없다(D3).
		f.bob.request("PATCH", paths["transaction"], object{"version": result.Transaction.Version, "visibility": "private"}, 403, nil)
		f.bob.request("PATCH", paths["receipt"], object{"version": result.Receipt.Version, "visibility": "private"}, 403, nil)
		if fromReceipt {
			f.alice.request("PATCH", paths["receipt"], object{"version": result.Receipt.Version, "visibility": "private"}, 200, nil)
		} else {
			patch(f.alice, result.Transaction, object{"visibility": "private"})
		}
		for _, path := range paths {
			f.bob.request("GET", path, nil, 404, nil)
			f.alice.request("GET", path, nil, 200, nil)
		}
		changes, next := syncAll(f.bob, cursor)
		for _, change := range changes {
			if path, ok := paths[string(change.Entity)]; ok && strings.HasSuffix(path, change.Id) {
				if change.Op != "delete" || change.Data != nil {
					t.Errorf("%s의 변경 %s", change.Entity, change.Op)
				}
				delete(paths, string(change.Entity))
			}
			if change.Data != nil && strings.Contains(fmt.Sprint(*change.Data), shop) && change.Entity != "merchant" {
				t.Errorf("전환한 뒤의 %s 변경에 가게 이름이 있습니다", change.Entity)
			}
		}
		if len(paths) != 0 {
			t.Errorf("밥의 기기에서 지우지 않는 자료 %v", paths)
		}
		for _, path := range []string{"/api/v1/receipt-items?q=" + url.QueryEscape("切替の品"), "/api/v1/trips/" + f.trip + "/expenses", "/api/v1/receipts?limit=100",
			"/api/v1/ledger/transactions?q=" + url.QueryEscape(shop)} {
			if _, body := f.bob.send(t, http.MethodGet, path, nil, http.Header{}); bytes.Contains(body, []byte(shop)) {
				t.Errorf("전환한 뒤 밥의 GET %s에 가게 이름이 있습니다", path)
			}
		}
		// 개인으로 바꾼 뒤의 수정은 상대에게 전달되지 않는다.
		var current gen.Transaction
		f.alice.request("GET", "/api/v1/ledger/transactions/"+result.Transaction.Id.String(), nil, 200, &current)
		current = patch(f.alice, current, object{"note": "비밀 수정"})
		if changes, _ := syncAll(f.bob, next); slices.ContainsFunc(changes, func(c gen.SyncChange) bool { return c.Entity == "transaction" || c.Entity == "receipt" }) {
			t.Errorf("개인 거래의 수정이 밥에게 전달되었습니다: %+v", changes)
		}
		// 다시 공동으로 바꾸면 영수증까지 보인다.
		patch(f.alice, current, object{"visibility": "shared"})
		f.bob.request("GET", "/api/v1/ledger/transactions/"+current.Id.String(), nil, 200, nil)
		f.bob.request("GET", "/api/v1/receipts/"+receipt.Id.String(), nil, 200, nil)
	}
	f.model.taken(t)
}

func checkAudienceRules(t *testing.T, f *secretFixture) {
	// 상대를 위해 낸 지출을 비공개로 두면 상대가 볼 수 없는 금액이 정산에 들어간다(D2).
	f.alice.request("POST", "/api/v1/ledger/transactions", f.expense(t, f.cash.Id, "misc", 100, "JPY", object{"visibility": "private", "beneficiary_sub": "admin-2"}), 400, nil)
	if n := f.count(t, "category_rules WHERE value_norm LIKE '%ひみつ%'"); n != 0 {
		t.Errorf("개인 거래에서 만든 규칙 %d건", n)
	}
	if n := f.count(t, "merchants WHERE name LIKE '%ひみつ%' OR name LIKE '%비밀%'"); n != 0 {
		t.Errorf("개인 거래에서 만든 가게 %d건", n)
	}
	// 공동 거래를 비공개 계정으로 내면 계정의 식별자만 나가고, 밥은 그 금액을 고칠 수 없다.
	paid := create(f.alice, f.expense(t, f.hidden.Id, "food.eatout", 300, "JPY", object{"visibility": "shared"}))
	path := "/api/v1/ledger/transactions/" + paid.Id.String()
	if status, body := f.bob.send(t, http.MethodGet, path, nil, http.Header{}); status != 200 || bytes.Contains(body, []byte(f.hidden.Name)) {
		t.Errorf("비공개 계정으로 낸 공동 거래 %d", status)
	}
	f.bob.request("PATCH", path, object{"version": paid.Version, "total": amount(400, "JPY")}, 403, nil)
}
