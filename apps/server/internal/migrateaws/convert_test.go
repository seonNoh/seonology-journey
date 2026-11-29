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
	if p.issues["duplicate trip/date"] != 1 || p.issues["schedules: missing day"] != 1 {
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
