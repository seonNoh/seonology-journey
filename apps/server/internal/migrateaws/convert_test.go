package migrateaws

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

func TestMappedID(t *testing.T) {
	created := time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC)
	id := mappedID("days", "first-day", created)
	if _, err := domain.ParseID(id); err != nil {
		t.Fatal(err)
	}
	if id != mappedID("days", "first-day", created) || id == mappedID("trips", "first-day", created) {
		t.Fatal("ID must be stable and namespaced")
	}
	if mappedID("days", id, created) != id {
		t.Fatal("existing UUIDv7 changed")
	}
}

func TestConversionKeepsConflictingRowsOutOfWrites(t *testing.T) {
	s := snapshot{tables: map[string][]record{
		"trips": {{"id": "trip", "ownerId": "old", "title": "Trip", "startDate": "2025-01-02", "endDate": "2025-01-03", "status": "1"}},
		"days": {
			{"id": "day1", "tripId": "trip", "date": "2025-01-02", "dayNumber": "1"},
			{"id": "day2", "tripId": "trip", "date": "2025-01-02", "dayNumber": "2"},
		},
		"schedules": {{"id": "card", "dayId": "missing", "title": "Schedule", "category": "1"}},
	}}
	p := convert(s, nil, map[string]string{"old": "new"})
	if p.issues["duplicate trip/date"] != 1 || p.counts["schedules"].excluded != 1 {
		t.Fatalf("issues = %v", p.issues)
	}
	if p.counts["days"].input != 2 || p.counts["schedules"].output != 0 {
		t.Fatalf("counts = %v", p.counts)
	}
}

func TestExactAmount(t *testing.T) {
	for _, value := range []string{"1.001", "10000000000", "NaN", "1/2"} {
		if _, err := exactAmount(value); err == nil {
			t.Errorf("accepted %q", value)
		}
	}
	if got, err := exactAmount("12.30"); err != nil || got.RatString() != "123/10" {
		t.Fatalf("amount = %v, %v", got, err)
	}
}

func TestDynamoDBSnapshotCanonicalizesScanOrder(t *testing.T) {
	read := func(data string) []map[string]types.AttributeValue {
		t.Helper()
		file := filepath.Join(t.TempDir(), "sample.jsonl")
		if err := os.WriteFile(file, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		items, err := readTable(file)
		if err != nil {
			t.Fatal(err)
		}
		return items
	}
	const first = `{"id":{"S":"one"},"flags":{"SS":["a","b"]},"amount":{"N":"12.30"}}`
	const same = `{"flags":{"SS":["b","a"]},"amount":{"N":"12.30"},"id":{"S":"one"}}`
	const another = `{"id":{"S":"two"},"flag":{"BOOL":true}}`
	const table = "seonology-journey-sample"
	a, b := newSnapshot(), newSnapshot()
	if err := a.addTable(table, read(first+"\n"+another+"\n")); err != nil {
		t.Fatal(err)
	}
	if err := b.addTable(table, read(another+"\n"+same+"\n")); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a.jsonl[table], b.jsonl[table]) {
		t.Fatalf("snapshots differ: %s, %s", a.jsonl[table], b.jsonl[table])
	}
	if got := a.tables["sample"][0].text("amount"); got != "12.30" {
		t.Fatalf("amount %q", got)
	}
}

func TestApprovedLegacyConflicts(t *testing.T) {
	s, inventory := legacyConflictFixture()
	p := convert(s, inventory, nil)
	if len(p.issues) != 0 {
		t.Fatalf("unresolved conflicts: %v", p.issues)
	}
	if len(p.rows["trip_days"]) != 1 || len(p.rows["plan_cards"]) != 1 {
		t.Fatalf("days=%d cards=%d", len(p.rows["trip_days"]), len(p.rows["plan_cards"]))
	}
	if p.rows["expenses"][0]["receipt_media_id"] != p.rows["media_items"][0]["id"] {
		t.Fatal("receipt does not refer to migrated media")
	}
	var planOut bytes.Buffer
	if err := printPlan(&planOut, p); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"empty-day", "missing-schedule", "missing-meal"} {
		if !bytes.Contains(planOut.Bytes(), []byte(id)) {
			t.Errorf("missing excluded item %q", id)
		}
	}
}

func TestAmbiguousReceiptIsBlocked(t *testing.T) {
	s, inventory := legacyConflictFixture()
	s.tables["media"] = append(s.tables["media"], record{
		"id": "another-receipt", "tripId": "trip", "scheduleId": "expense", "s3Key": "second.jpg",
	})
	inventory = append(inventory, object{Bucket: mediaBucket, Key: "second.jpg", Size: 3})
	p := convert(s, inventory, nil)
	if p.issues["media: expense has multiple receipt images"] != 1 {
		t.Fatalf("issues = %v", p.issues)
	}
}

func TestReferencedDuplicateDayIsBlocked(t *testing.T) {
	s, inventory := legacyConflictFixture()
	s.tables["media"][0]["dayId"] = "empty-day"
	p := convert(s, inventory, nil)
	if p.issues["duplicate trip/date"] != 1 {
		t.Fatalf("issues = %v", p.issues)
	}
}

func TestScheduleIdentityTakesPrecedenceOverExpense(t *testing.T) {
	s, inventory := legacyConflictFixture()
	s.tables["schedules"] = append(s.tables["schedules"], record{
		"id": "expense", "dayId": "day", "title": "Same ID schedule", "category": "1",
	})
	p := convert(s, inventory, nil)
	if p.rows["expenses"][0]["receipt_media_id"] != nil || p.rows["media_items"][0]["card_id"] == nil {
		t.Fatal("a matching schedule must keep a card link")
	}
}

func TestRepeatedUploadKeepsEarliestMedia(t *testing.T) {
	s, inventory := legacyConflictFixture()
	s.tables["media"][0]["createdAt"] = "2025-01-02T11:55:14Z"
	s.tables["media"] = append(s.tables["media"], record{
		"id": "photo-again", "tripId": "trip", "dayId": "day", "scheduleId": "expense",
		"s3Key": "again.jpg", "mediaType": "photo", "createdAt": "2025-01-02T14:37:12Z",
	})
	inventory[0].ETag = `"same-bytes"`
	inventory = append(inventory, object{Bucket: mediaBucket, Key: "again.jpg", Size: 5, ETag: `"same-bytes"`})
	p := convert(s, inventory, nil)
	if len(p.issues) != 0 {
		t.Fatalf("unresolved conflicts: %v", p.issues)
	}
	if len(p.rows["media_items"]) != 1 || p.rows["expenses"][0]["receipt_media_id"] != p.rows["media_items"][0]["id"] {
		t.Fatalf("media = %v", p.rows["media_items"])
	}
	if c := p.counts["media"]; c.output != 1 || c.excluded != 1 {
		t.Fatalf("media counts = %+v", c)
	}
	var backup bool
	for _, o := range p.objects {
		backup = backup || o.key == "_legacy_backup/s3-2026/"+mediaBucket+"/again.jpg"
	}
	if !backup {
		t.Fatal("the later upload's object is not kept in the backup prefix")
	}
	var planOut bytes.Buffer
	if err := printPlan(&planOut, p); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(planOut.Bytes(), []byte("excluded duplicate-media-upload: 1")) ||
		!bytes.Contains(planOut.Bytes(), []byte("photo-again")) {
		t.Fatalf("plan output:\n%s", planOut.String())
	}

	// A different size, card reference or cover flag keeps both items.
	for name, change := range map[string]func(){
		"size":  func() { inventory[1].Size = 6 },
		"card":  func() { s.tables["media"][1]["scheduleId"] = "schedule" },
		"cover": func() { s.tables["media"][1]["isCover"] = true },
	} {
		s, inventory = legacyConflictFixture()
		inventory[0].ETag = `"same-bytes"`
		s.tables["media"] = append(s.tables["media"], record{
			"id": "photo-again", "tripId": "trip", "dayId": "day", "scheduleId": "expense",
			"s3Key": "again.jpg", "mediaType": "photo",
		})
		inventory = append(inventory, object{Bucket: mediaBucket, Key: "again.jpg", Size: 5, ETag: `"same-bytes"`})
		change()
		if p := convert(s, inventory, nil); p.counts["media"].excluded != 0 {
			t.Errorf("%s: excluded = %d", name, p.counts["media"].excluded)
		}
	}
}

func TestVerifySourceCoverageDoesNotCancelTableMismatches(t *testing.T) {
	s, inventory := legacyConflictFixture()
	s.tables["shares"] = []record{{"id": "legacy-share"}}
	p := convert(s, inventory, nil)
	mismatches := make(mismatchCounts)
	verifySourceCoverage(s, p, mismatches)
	if mismatches.total() != 0 {
		t.Fatalf("source accounting = %v", mismatches)
	}
	days, schedules := p.counts["days"], p.counts["schedules"]
	days.output--
	schedules.output++
	p.counts["days"], p.counts["schedules"] = days, schedules
	verifySourceCoverage(s, p, mismatches)
	if mismatches["days source accounting"] != 1 || mismatches["schedules source accounting"] != 1 {
		t.Fatalf("source accounting = %v", mismatches)
	}
}

func legacyConflictFixture() (snapshot, []object) {
	return snapshot{tables: map[string][]record{
		"trips": {{"id": "trip", "ownerId": "old", "title": "Trip", "startDate": "2025-01-02", "endDate": "2025-01-03", "status": "1"}},
		"days": {
			{"id": "day", "tripId": "trip", "date": "2025-01-02", "dayNumber": "1", "title": "Existing day"},
			{"id": "empty-day", "tripId": "trip", "date": "2025-01-02", "dayNumber": "2", "accommodationCost": "0"},
		},
		"schedules": {
			{"id": "missing-schedule", "PK": "DAY#missing", "title": "Old schedule", "category": "1"},
			{"id": "schedule", "dayId": "day", "title": "Current schedule", "category": "1"},
		},
		"meals":    {{"id": "missing-meal", "day_id": "missing", "restaurantName": "Old meal"}},
		"expenses": {{"id": "expense", "tripId": "trip", "dayId": "day", "category": "food", "merchantName": "Shop", "amount": "42", "currency": "JPY"}},
		"media":    {{"id": "photo", "tripId": "trip", "dayId": "day", "scheduleId": "expense", "s3Key": "first.jpg", "mediaType": "photo"}},
	}}, []object{{Bucket: mediaBucket, Key: "first.jpg", Size: 5}}
}
