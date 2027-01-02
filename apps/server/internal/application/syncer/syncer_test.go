package syncer

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/places"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/receipts"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const (
	me      = "sub-seon"
	partner = "sub-kkogu"
)

type row struct {
	key       Key
	version   int
	data      any
	visibleTo string
}

type logRow struct {
	LogEntry
	visibleTo string
}

// memory는 DB 트리거처럼 저장할 때마다 순번을 매기는 저장소이다.
type memory struct {
	rows  []row
	log   []logRow
	head  Head
	after func(call string) // 읽기가 끝날 때마다 부른다. 받는 도중의 저장을 흉내 낸다.
}

func newMemory() *memory { return &memory{head: Head{First: 1}} }

func visible(owner, sub string) bool { return owner == "" || owner == sub }

func (m *memory) save(key Key, visibleTo string) {
	version := 1
	if i := slices.IndexFunc(m.rows, func(r row) bool { return r.key == key }); i >= 0 {
		version = m.rows[i].version + 1
		m.rows[i].version, m.rows[i].visibleTo = version, visibleTo
	} else {
		var data any = domain.Trip{Title: key.ID}
		if key.Entity == Media {
			data = StoredMedia{}
		}
		m.rows = append(m.rows, row{key: key, version: version, data: data, visibleTo: visibleTo})
	}
	m.record(key, &version, visibleTo)
}

func (m *memory) remove(key Key) {
	m.rows = slices.DeleteFunc(m.rows, func(r row) bool { return r.key == key })
	m.record(key, nil, "")
}

func (m *memory) record(key Key, version *int, visibleTo string) {
	m.head.Last++
	m.log = append(m.log, logRow{LogEntry{Key: key, Seq: m.head.Last, Version: version}, visibleTo})
}

// purge는 seq까지의 순번을 지운다.
func (m *memory) purge(seq int64) {
	m.log = slices.DeleteFunc(m.log, func(r logRow) bool { return r.Seq <= seq })
	m.head.First = seq + 1
}

func (m *memory) done(call string) {
	if m.after != nil {
		m.after(call)
	}
}

func (m *memory) Head(context.Context) (Head, error) { return m.head, nil }

func (m *memory) Log(_ context.Context, sub string, after int64, limit int) (LogPage, error) {
	defer m.done("log")
	page := LogPage{Head: m.head}
	var raw []logRow
	for _, entry := range m.log {
		if entry.Seq > after && visible(entry.visibleTo, sub) {
			raw = append(raw, entry)
		}
	}
	if len(raw) > limit {
		raw, page.HasMore = raw[:limit], true
	}
	for i, entry := range raw {
		page.LastSeq = entry.Seq
		if !slices.ContainsFunc(raw[i+1:], func(later logRow) bool { return later.Key == entry.Key }) {
			page.Entries = append(page.Entries, entry.LogEntry)
		}
	}
	return page, nil
}

func (m *memory) Keys(_ context.Context, sub string, order []Entity, after string, limit int) (Head, []Key, error) {
	defer m.done("keys")
	var keys []Key
	for i, entity := range order {
		var ids []string
		for _, r := range m.rows {
			if r.key.Entity == entity && visible(r.visibleTo, sub) && (i > 0 || r.key.ID > after) {
				ids = append(ids, r.key.ID)
			}
		}
		slices.Sort(ids)
		for _, id := range ids {
			if len(keys) < limit {
				keys = append(keys, Key{entity, id})
			}
		}
	}
	return m.head, keys, nil
}

func (m *memory) Items(_ context.Context, sub string, keys []Key) (map[Key]Item, error) {
	items := map[Key]Item{}
	for _, r := range m.rows {
		if slices.Contains(keys, r.key) && visible(r.visibleTo, sub) {
			items[r.key] = Item{Version: r.version, Data: r.data}
		}
	}
	return items, nil
}

func id(n int) string { return fmt.Sprintf("01890000-0000-7000-8000-%012d", n) }

func list(t *testing.T, s *Service, cursor, from string, limit int) Page {
	t.Helper()
	page, err := s.ListChanges(t.Context(), me, cursor, from, &limit)
	if err != nil {
		t.Fatal(err)
	}
	return page
}

// device는 기기의 사본이다. 받은 순서대로 적용한다.
type device map[Key]int

func (d device) apply(page Page) {
	for _, change := range page.Changes {
		if change.Op == Delete {
			delete(d, change.Key)
		} else {
			d[change.Key] = *change.Version
		}
	}
}

func TestInitialKeepsChangesSavedMeanwhile(t *testing.T) {
	store := newMemory()
	for n := range 7 {
		store.save(Key{Trip, id(n)}, "")
	}
	for n := range 5 {
		store.save(Key{Media, id(n)}, "")
	}
	store.save(Key{UserSettings, me}, me)
	store.save(Key{UserSettings, partner}, partner)
	start := store.head.Last

	// 쪽을 읽을 때마다 이미 보낸 항목을 고치고, 지우고, 앞쪽에 새 항목을 넣는다.
	calls := 0
	store.after = func(call string) {
		if call != "keys" {
			return
		}
		calls++
		switch calls {
		case 1:
			store.save(Key{Trip, id(0)}, "")
			store.remove(Key{Trip, id(1)}) // 키를 읽은 직후에 지워져 본문이 없다.
		case 3:
			store.save(Key{PlanCard, id(0)}, "")
			store.remove(Key{Trip, id(2)})
			store.remove(Key{Media, id(4)})
		}
	}
	service, copied := &Service{Repository: store}, device{}
	page := list(t, service, "", "", 3)
	copied.apply(page)
	for page.HasMore {
		if len(page.Changes) > 3 {
			t.Fatalf("page has %d changes", len(page.Changes))
		}
		page = list(t, service, page.NextCursor, "", 3)
		copied.apply(page)
	}
	last, err := decodeCursor(page.NextCursor)
	if err != nil || last != (position{Mode: modeSeq, Seq: start}) {
		t.Fatalf("last cursor %+v %v, want the sequence %d at the start", last, err, start)
	}
	store.after = nil
	for more := true; more; more = page.HasMore {
		page = list(t, service, page.NextCursor, "", 3)
		copied.apply(page)
	}

	want := device{}
	for _, r := range store.rows {
		if visible(r.visibleTo, me) {
			want[r.key] = r.version
		}
	}
	if len(copied) != len(want) {
		t.Fatalf("device has %v, server has %v", copied, want)
	}
	for key, version := range want {
		if copied[key] != version {
			t.Errorf("%v version %d, want %d", key, copied[key], version)
		}
	}
}

func TestInitialExactPageHasNoExtraPage(t *testing.T) {
	store := newMemory()
	store.save(Key{Trip, id(1)}, "")
	store.save(Key{UserSettings, me}, me)
	page := list(t, &Service{Repository: store}, "", FromStart, 2)
	if page.HasMore || len(page.Changes) != 2 || page.Changes[1].ID != me {
		t.Fatalf("page %+v", page)
	}
	// user_settings의 키는 UUID가 아니어도 커서로 쓸 수 있다.
	store.save(Key{Notification, id(1)}, me)
	page = list(t, &Service{Repository: store}, "", "", 2)
	if !page.HasMore {
		t.Fatal("notification page is missing")
	}
	page = list(t, &Service{Repository: store}, page.NextCursor, "", 2)
	if page.HasMore || len(page.Changes) != 1 || page.Changes[0].Entity != Notification {
		t.Fatalf("page after settings %+v", page)
	}
}

func TestFromNowReturnsOnlyCursor(t *testing.T) {
	store := newMemory()
	store.save(Key{Trip, id(1)}, "")
	service := &Service{Repository: store}
	page := list(t, service, "", FromNow, 10)
	if len(page.Changes) != 0 || page.Changes == nil || page.HasMore {
		t.Fatalf("page %+v", page)
	}
	store.save(Key{Trip, id(2)}, "")
	page = list(t, service, page.NextCursor, "", 10)
	if len(page.Changes) != 1 || page.Changes[0].ID != id(2) {
		t.Fatalf("changes after now %+v", page.Changes)
	}
}

func TestExpiredCursorBoundary(t *testing.T) {
	store := newMemory()
	for n := range 10 {
		store.save(Key{Trip, id(n)}, "")
	}
	store.purge(4) // 5부터 남아 있다.
	service := &Service{Repository: store}
	for _, test := range []struct {
		position position
		expired  bool
	}{
		{position{Mode: modeSeq, Seq: 0}, true},
		{position{Mode: modeSeq, Seq: 3}, true},
		{position{Mode: modeSeq, Seq: 4}, false},
		{position{Mode: modeSeq, Seq: 5}, false},
		{position{Mode: modeSeq, Seq: 10}, false},
		{position{Mode: modeSeq, Seq: 11}, true}, // 백업에서 되돌린 DB
		{position{Mode: modeInitial, Seq: 3, LastID: id(0)}, true},
		{position{Mode: modeInitial, Seq: 4, LastID: id(0)}, false},
	} {
		_, err := service.ListChanges(t.Context(), me, test.position.encode(), "", nil)
		if errors.Is(err, domain.ErrCursorExpired) != test.expired || !test.expired && err != nil {
			t.Errorf("%+v: %v, want expired %v", test.position, err, test.expired)
		}
	}

	// 모두 지워도 마지막 순번까지 받은 기기는 이어서 받는다.
	store.purge(10)
	if _, err := service.ListChanges(t.Context(), me, position{Mode: modeSeq, Seq: 10}.encode(), "", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := service.ListChanges(t.Context(), me, position{Mode: modeSeq, Seq: 9}.encode(), "", nil); !errors.Is(err, domain.ErrCursorExpired) {
		t.Fatalf("cursor before the purge: %v", err)
	}
}

func TestChangesUseCurrentRow(t *testing.T) {
	store := newMemory()
	shared, hidden, removed := Key{Trip, id(1)}, Key{Notification, id(2)}, Key{PlanCard, id(3)}
	store.save(shared, "")
	store.save(shared, "")
	store.save(Key{"comment", id(9)}, "") // 읽기 함수가 없는 종류
	store.save(removed, "")
	store.remove(removed)
	store.save(hidden, "")
	// 공개에서 비공개로 바뀐 항목은 상대에게 삭제로 기록된다.
	store.rows[slices.IndexFunc(store.rows, func(r row) bool { return r.key == hidden })].visibleTo = partner
	store.record(hidden, nil, me)
	store.save(Key{UserSettings, partner}, partner)

	service := &Service{Repository: store}
	page := list(t, service, position{Mode: modeSeq}.encode(), "", 100)
	got := map[Key]string{}
	for _, change := range page.Changes {
		version := 0
		if change.Version != nil {
			version = *change.Version
		}
		if (change.Op == Delete) != (change.Data == nil) {
			t.Errorf("%v %s with data %v", change.Key, change.Op, change.Data)
		}
		got[change.Key] = fmt.Sprint(change.Op, version)
	}
	want := map[Key]string{shared: "upsert2", removed: "delete0", hidden: "delete0"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("changes %v, want %v", got, want)
	}
	// 상대만 보는 마지막 변경도 넘어가 보관 기간에 걸리지 않는다.
	if next, _ := decodeCursor(page.NextCursor); next.Seq != store.head.Last || page.HasMore {
		t.Fatalf("cursor %+v, head %+v", next, store.head)
	}
}

func TestCursorUsesRawRows(t *testing.T) {
	store := newMemory()
	store.save(Key{"comment", id(1)}, "")
	store.save(Key{"comment", id(2)}, "")
	store.save(Key{Trip, id(1)}, "")
	store.save(Key{Trip, id(1)}, "")
	store.save(Key{Trip, id(3)}, "")
	service := &Service{Repository: store}

	// 지원하지 않는 종류만 있는 쪽은 비어 있지만 커서는 넘어간다.
	page := list(t, service, position{Mode: modeSeq}.encode(), "", 2)
	if next, _ := decodeCursor(page.NextCursor); len(page.Changes) != 0 || !page.HasMore || next.Seq != 2 {
		t.Fatalf("unsupported page %+v next %+v", page, next)
	}
	// 같은 항목 두 줄이 하나로 합쳐져도 커서는 읽은 마지막 줄이다.
	page = list(t, service, page.NextCursor, "", 2)
	if next, _ := decodeCursor(page.NextCursor); len(page.Changes) != 1 || !page.HasMore || next.Seq != 4 {
		t.Fatalf("merged page %+v next %+v", page, next)
	}
	page = list(t, service, page.NextCursor, "", 2)
	if len(page.Changes) != 1 || page.HasMore || page.Changes[0].ID != id(3) {
		t.Fatalf("last page %+v", page)
	}
}

func TestInvalidRequests(t *testing.T) {
	encode := func(raw string) string { return base64.RawURLEncoding.EncodeToString([]byte(raw)) }
	service := &Service{Repository: newMemory()}
	for name, cursor := range map[string]string{
		"not base64":       "***",
		"not json":         encode("seq"),
		"uuid":             id(1),
		"unknown mode":     encode(`{"mode":"other","seq":1}`),
		"negative":         encode(`{"mode":"seq","seq":-1}`),
		"mixed":            encode(`{"mode":"seq","seq":1,"lastID":"a"}`),
		"entity too large": encode(`{"mode":"init","seq":1,"entityIdx":30,"lastID":"` + id(1) + `"}`),
		"entity negative":  encode(`{"mode":"init","seq":1,"entityIdx":-1,"lastID":"` + id(1) + `"}`),
		"no last id":       encode(`{"mode":"init","seq":1,"entityIdx":1}`),
		"bad last id":      encode(`{"mode":"init","seq":1,"entityIdx":1,"lastID":"1' OR 1=1"}`),
		"too long":         encode(`{"mode":"seq","seq":1,"x":"` + strings.Repeat("a", maxCursorLength) + `"}`),
	} {
		if _, err := service.ListChanges(t.Context(), me, cursor, "", nil); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, limit := range []int{-1, 0, MaxLimit + 1} {
		if _, err := service.ListChanges(t.Context(), me, "", "", &limit); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("limit %d: %v", limit, err)
		}
	}
	if _, err := service.ListChanges(t.Context(), me, "", "yesterday", nil); !errors.Is(err, domain.ErrValidation) {
		t.Errorf("from: %v", err)
	}
	if _, err := service.ListChanges(t.Context(), "", "", "", nil); !errors.Is(err, domain.ErrValidation) {
		t.Errorf("no user: %v", err)
	}
}

type fakeSigner struct {
	calls int
	err   error
}

func (f *fakeSigner) PresignDownload(_ context.Context, key string, _ time.Duration) (ports.SignedURL, error) {
	f.calls++
	return ports.SignedURL{URL: "https://storage.example/" + key}, f.err
}

func (f *fakeSigner) PresignObject(_ context.Context, request ports.ObjectDownload) (ports.SignedURL, error) {
	f.calls++
	address := "https://storage.example/" + request.Key
	if request.Stable { // 같은 시간대에는 같은 주소를 쓴다.
		address += "?stable"
	}
	return ports.SignedURL{URL: address}, f.err
}

// downloadOnly는 media.Signer를 구현하지 않은 저장소이다.
type downloadOnly struct{}

func (downloadOnly) PresignDownload(context.Context, string, time.Duration) (ports.SignedURL, error) {
	return ports.SignedURL{URL: "https://storage.example/old"}, nil
}

func TestMediaAddresses(t *testing.T) {
	store, thumb := newMemory(), "thumb"
	for n := range 3 {
		store.save(Key{Media, id(n)}, "")
		store.rows[n].data = StoredMedia{Item: domain.MediaItem{R2OriginalKey: "original", R2ThumbSMKey: &thumb, OriginalState: domain.OriginalStored, Version: 1},
			Variants: []domain.MediaVariant{{Kind: domain.VariantLarge, R2Key: "large"}, {Kind: domain.VariantShare, R2Key: "share"}}}
	}
	store.save(Key{Album, id(1)}, "")
	store.rows[3].data = media.Album{CoverKey: &thumb}
	signer := &fakeSigner{}
	page := list(t, &Service{Repository: store, Storage: signer}, "", "", 10)
	view, ok := page.Changes[0].Data.(ports.MediaView)
	if !ok || *view.OriginalURL != "https://storage.example/original" || *view.ThumbSMURL != "https://storage.example/thumb?stable" ||
		*view.ThumbLGURL != "https://storage.example/large?stable" || len(view.Variants) != 1 || view.Variants[0].Kind != domain.VariantLarge {
		t.Fatalf("media %+v", page.Changes[0].Data)
	}
	if album, ok := page.Changes[3].Data.(media.Album); !ok || album.CoverURL == nil || *album.CoverURL != "https://storage.example/thumb?stable" {
		t.Fatalf("album %+v", page.Changes[3].Data)
	}
	// 저장소를 쓸 수 없어도 변경은 보낸다.
	failing := &fakeSigner{err: domain.ErrProviderUnavailable}
	for name, storage := range map[string]Signer{"no storage": nil, "failing storage": failing, "old storage": downloadOnly{}} {
		page = list(t, &Service{Repository: store, Storage: storage}, "", "", 10)
		if len(page.Changes) != 4 {
			t.Fatalf("%s: %d changes", name, len(page.Changes))
		}
		view, ok = page.Changes[2].Data.(ports.MediaView)
		album, isAlbum := page.Changes[3].Data.(media.Album)
		if !ok || view.Value.R2OriginalKey != "original" || view.OriginalURL != nil || view.ThumbSMURL != nil || view.Variants != nil || !isAlbum || album.CoverURL != nil {
			t.Errorf("%s: %+v", name, page.Changes)
		}
	}
	if failing.calls != 1 {
		t.Errorf("failing storage was asked %d times", failing.calls)
	}
}

func TestReceiptImages(t *testing.T) {
	store := newMemory()
	store.save(Key{Trip, id(1)}, "")
	pages := []receipts.PageImage{{Page: 1, URL: "receipts/a"}, {Page: 2, URL: "receipts/b"}}
	for n := range 3 {
		store.save(Key{Receipt, id(n)}, "")
		store.rows[n+1].data = receipts.Receipt{Images: pages}
	}
	images := func(change Change) []receipts.PageImage {
		t.Helper()
		receipt, ok := change.Data.(receipts.Receipt)
		if !ok {
			t.Fatalf("receipt %T", change.Data)
		}
		return receipt.Images
	}
	page := list(t, &Service{Repository: store, Storage: &fakeSigner{}}, "", "", 10)
	for _, change := range page.Changes[1:] {
		if got := images(change); len(got) != 2 || got[0].URL != "https://storage.example/receipts/a" || got[1].URL != "https://storage.example/receipts/b" {
			t.Fatalf("images %+v", got)
		}
	}
	if pages[0].URL != "receipts/a" {
		t.Fatal("the stored row was changed")
	}
	// 주소를 만들지 못하면 R2 키 대신 빈 목록을 보내고 다른 변경은 그대로 보낸다.
	failing := &fakeSigner{err: domain.ErrProviderUnavailable}
	for name, service := range map[string]*Service{"no storage": {Repository: store}, "failing storage": {Repository: store, Storage: failing}} {
		page := list(t, service, "", "", 10)
		if len(page.Changes) != 4 {
			t.Fatalf("%s: %d changes", name, len(page.Changes))
		}
		for _, change := range page.Changes[1:] {
			if got := images(change); len(got) != 0 {
				t.Errorf("%s: images %+v", name, got)
			}
		}
	}
	if failing.calls != 1 {
		t.Errorf("failing storage was asked %d times", failing.calls)
	}
}

func TestPlaceCover(t *testing.T) {
	store, cover := newMemory(), "thumb"
	for n := range 3 {
		store.save(Key{Place, id(n)}, "")
		store.rows[n].data = places.SavedPlace{CoverKey: &cover}
	}
	store.rows[0].data = places.SavedPlace{}
	url := func(change Change) *string {
		t.Helper()
		place, ok := change.Data.(places.SavedPlace)
		if !ok {
			t.Fatalf("place %T", change.Data)
		}
		return place.CoverURL
	}
	page := list(t, &Service{Repository: store, Storage: &fakeSigner{}}, "", "", 10)
	if url(page.Changes[0]) != nil || *url(page.Changes[1]) != "https://storage.example/thumb" {
		t.Fatalf("covers %+v", page.Changes)
	}
	// 주소를 만들지 못해도 장소는 보낸다.
	failing := &fakeSigner{err: domain.ErrProviderUnavailable}
	for name, service := range map[string]*Service{"no storage": {Repository: store}, "failing storage": {Repository: store, Storage: failing}} {
		page := list(t, service, "", "", 10)
		if len(page.Changes) != 3 || url(page.Changes[1]) != nil || url(page.Changes[2]) != nil {
			t.Errorf("%s: %+v", name, page.Changes)
		}
	}
	if failing.calls != 1 {
		t.Errorf("failing storage was asked %d times", failing.calls)
	}
}

// 장소와 메모는 번호가 같아도 서로 다른 항목이고, 상대의 구역은 삭제로도 알리지 않는다.
func TestPlaceEntities(t *testing.T) {
	store := newMemory()
	store.save(Key{Place, id(1)}, "")
	store.save(Key{PlaceProfile, id(1)}, "")
	store.save(Key{PrivateZone, id(1)}, me)
	store.save(Key{PrivateZone, id(2)}, partner)
	for i, r := range store.rows {
		if r.key.Entity == Place {
			store.rows[i].data = places.SavedPlace{}
		}
	}
	service := &Service{Repository: store}
	want := []Key{{Place, id(1)}, {PlaceProfile, id(1)}, {PrivateZone, id(1)}}
	for name, cursor := range map[string]string{"initial": "", "changes": position{Mode: modeSeq}.encode()} {
		for limit := 1; limit <= 3; limit++ {
			var got []Key
			next := cursor
			for more := true; more; {
				page := list(t, service, next, "", limit)
				for _, change := range page.Changes {
					got = append(got, change.Key)
				}
				next, more = page.NextCursor, page.HasMore
			}
			if !slices.Equal(got, want) {
				t.Errorf("%s, limit %d: %v, want %v", name, limit, got, want)
			}
		}
	}
}

// 처음 받기의 커서가 번호를 담으므로 기존 종류의 순서가 바뀌면 안 된다.
func TestEntityOrder(t *testing.T) {
	want := []Entity{"trip", "trip_day", "plan_card", "checklist", "checklist_template", "media", "user_settings", "notification",
		"household_settings", "account", "category", "merchant", "category_rule", "budget", "transaction", "receipt_scan", "receipt",
		"place", "place_profile", "visit", "visit_dish", "wish_place", "private_zone", "album", "track",
		"recurring_rule", "card_statement", "capture", "capture_rule", "savings_goal"}
	if !slices.Equal(Entities(), want) {
		t.Fatalf("entities %v, want %v", Entities(), want)
	}
	if len(want) != 30 {
		t.Fatalf("%d entities", len(want))
	}
}

// 결제는 수집한 사람에게만 가고, 상대에게는 삭제로도 알리지 않는다. 25종의 커서는 그대로 이어서 쓴다.
func TestStage6Entities(t *testing.T) {
	store := newMemory()
	store.save(Key{Track, id(1)}, "")
	store.save(Key{SavingsGoal, id(1)}, "")
	store.save(Key{CaptureRule, id(1)}, "")
	store.save(Key{Capture, id(1)}, me)
	store.save(Key{Capture, id(2)}, partner)
	store.save(Key{CardStatement, id(1)}, "")
	store.save(Key{RecurringRule, id(1)}, partner)
	store.save(Key{RecurringRule, id(2)}, "")
	service := &Service{Repository: store}
	want := []Key{{RecurringRule, id(2)}, {CardStatement, id(1)}, {Capture, id(1)}, {CaptureRule, id(1)}, {SavingsGoal, id(1)}}
	track := slices.Index(Entities(), Track)
	if track != 24 {
		t.Fatalf("track index %d", track)
	}
	for limit := 1; limit <= 6; limit++ {
		var got []Key
		cursor := position{Mode: modeInitial, Seq: store.head.Last, EntityIndex: track, LastID: id(1)}.encode()
		for more := true; more; {
			page := list(t, service, cursor, "", limit)
			for _, change := range page.Changes {
				got = append(got, change.Key)
			}
			cursor, more = page.NextCursor, page.HasMore
		}
		if !slices.Equal(got, want) {
			t.Errorf("limit %d: %v, want %v", limit, got, want)
		}
	}
	for _, change := range list(t, service, position{Mode: modeSeq}.encode(), "", 100).Changes {
		if change.Key == (Key{Capture, id(2)}) || change.Key == (Key{RecurringRule, id(1)}) {
			t.Errorf("상대의 항목 %v %s", change.Key, change.Op)
		}
	}
}

// 가구 설정이 쪽의 마지막이어도 다음 쪽은 계정의 처음부터 이어진다.
func TestInitialContinuesAfterHouseholdSettings(t *testing.T) {
	store := newMemory()
	store.save(Key{Notification, id(1)}, me)
	store.save(Key{HouseholdSettings, "1"}, "")
	store.save(Key{Account, id(1)}, "")
	store.save(Key{Account, id(2)}, partner)
	store.save(Key{Category, id(1)}, "")
	service := &Service{Repository: store}
	for limit := 1; limit <= 4; limit++ {
		var got []Key
		cursor := ""
		for more := true; more; {
			page := list(t, service, cursor, "", limit)
			for _, change := range page.Changes {
				got = append(got, change.Key)
			}
			cursor, more = page.NextCursor, page.HasMore
		}
		if want := []Key{{Notification, id(1)}, {HouseholdSettings, "1"}, {Account, id(1)}, {Category, id(1)}}; !slices.Equal(got, want) {
			t.Errorf("limit %d: %v, want %v", limit, got, want)
		}
	}
}

type fakePhones struct {
	phones    map[domain.ID]Phone
	forgotten []string
}

func (f *fakePhones) PhoneIDs(context.Context) ([]domain.ID, error) {
	var ids []domain.ID
	for id := range f.phones {
		ids = append(ids, id)
	}
	return ids, nil
}

func (f *fakePhones) Phone(_ context.Context, id domain.ID, _ time.Time) (Phone, error) {
	phone, ok := f.phones[id]
	if !ok {
		return phone, domain.ErrNotFound
	}
	return phone, nil
}

func (f *fakePhones) ForgetPhone(_ context.Context, id domain.ID, token string) error {
	f.forgotten = append(f.forgotten, token)
	delete(f.phones, id)
	return nil
}

// fakeQueue는 같은 키의 작업을 한 번만 받는다.
type fakeQueue struct{ jobs map[string]kit.Job }

func (f *fakeQueue) EnqueueJob(_ context.Context, job kit.Job) (bool, error) {
	if _, ok := f.jobs[job.DedupKey]; ok {
		return false, nil
	}
	f.jobs[job.DedupKey] = job
	return true, nil
}

type fakeSender struct {
	disabled bool
	err      error
	sent     []string
}

func (f *fakeSender) SyncPushEnabled() bool { return !f.disabled }
func (f *fakeSender) SendSyncPush(_ context.Context, token string, seq int64) error {
	f.sent = append(f.sent, fmt.Sprint(token, "@", seq))
	return f.err
}

func TestPushIsQueuedOncePerWindowAcrossPods(t *testing.T) {
	phone, _ := domain.ParseID(id(1))
	phones, queue := &fakePhones{phones: map[domain.ID]Phone{phone: {Token: "token"}}}, &fakeQueue{jobs: map[string]kit.Job{}}
	clock := time.Date(2026, 12, 30, 12, 0, 10, 0, time.UTC)
	pod := func() *Service {
		return &Service{Phones: phones, Jobs: queue, Sender: &fakeSender{}, now: func() time.Time { return clock }}
	}
	one, two := pod(), pod()
	queueAll := func() {
		for _, service := range []*Service{one, two, one} {
			if err := service.QueuePush(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
	}
	queueAll()
	clock = clock.Add(49 * time.Second)
	queueAll()
	if len(queue.jobs) != 1 {
		t.Fatalf("one window queued %d jobs", len(queue.jobs))
	}
	for key, job := range queue.jobs {
		// 구간의 마지막 변경보다 뒤에 보내야 그 변경까지 받는다.
		if !job.RunAt.After(clock) || job.RunAt.Sub(clock) > pushWindow || job.Type != PushJob || !strings.HasPrefix(key, PushJob+":"+id(1)) {
			t.Fatalf("job %+v at %v", job, clock)
		}
	}
	clock = clock.Add(2 * time.Second)
	queueAll()
	if len(queue.jobs) != 2 {
		t.Fatalf("two windows queued %d jobs", len(queue.jobs))
	}

	disabled := pod()
	disabled.Sender = &fakeSender{disabled: true}
	clock = clock.Add(time.Hour)
	if err := disabled.QueuePush(t.Context()); err != nil || len(queue.jobs) != 2 {
		t.Fatalf("push without FCM: %v, %d jobs", err, len(queue.jobs))
	}
	if err := (&Service{}).QueuePush(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestRunPush(t *testing.T) {
	phone, _ := domain.ParseID(id(1))
	payload, _ := json.Marshal(pushPayload{DeviceID: phone})
	unavailable := errors.New("unavailable")
	for _, test := range []struct {
		name      string
		phones    map[domain.ID]Phone
		sendErr   error
		wantErr   error
		sent      int
		forgotten int
	}{
		{name: "disconnected", phones: map[domain.ID]Phone{phone: {Token: "token"}}, sent: 1},
		{name: "connected", phones: map[domain.ID]Phone{phone: {Token: "token", Connected: true}}},
		{name: "removed", phones: map[domain.ID]Phone{}},
		{name: "revoked token", phones: map[domain.ID]Phone{phone: {Token: "token"}}, sendErr: domain.ErrNotFound, sent: 1, forgotten: 1},
		{name: "retry", phones: map[domain.ID]Phone{phone: {Token: "token"}}, sendErr: unavailable, wantErr: unavailable, sent: 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			store := newMemory()
			store.save(Key{Trip, id(1)}, "")
			phones, sender := &fakePhones{phones: test.phones}, &fakeSender{err: test.sendErr}
			err := (&Service{Repository: store, Phones: phones, Sender: sender}).RunPush(t.Context(), domain.OutboxJob{Payload: payload})
			if !errors.Is(err, test.wantErr) || len(sender.sent) != test.sent || len(phones.forgotten) != test.forgotten {
				t.Fatalf("error %v, sent %v, forgotten %v", err, sender.sent, phones.forgotten)
			}
			if test.sent == 1 && sender.sent[0] != "token@1" {
				t.Fatalf("sent %v", sender.sent)
			}
		})
	}
}
