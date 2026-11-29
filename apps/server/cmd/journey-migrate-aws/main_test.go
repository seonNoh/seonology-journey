package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/migrateaws"
)

func TestDumpDryRunNeedsNoCredentials(t *testing.T) {
	dir := t.TempDir()
	for name, contents := range map[string]string{
		"seonology-journey-trips.jsonl":           `{"id":{"S":"sample"},"ownerId":{"S":"legacy-owner"},"title":{"S":"Trip"},"startDate":{"S":"2025-01-02"},"endDate":{"S":"2025-01-03"},"status":{"N":"1"}}` + "\n",
		"s3-seonology-journey-media.objects.json": "[]",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var stdout, stderr bytes.Buffer
	lookup := func(name string) string {
		t.Errorf("dry run looked up environment variable %s", name)
		return ""
	}
	args := []string{"migrate", "--dry-run", "--source", "dump=" + dir}
	if err := migrateaws.Run(context.Background(), args, lookup, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(strings.Fields(stdout.String()), " "); !strings.Contains(got, "trips trips 1 1 0") {
		t.Fatalf("unexpected plan output %q", got)
	}
	if stderr.Len() != 0 {
		t.Fatal(stderr.String())
	}
}

func TestConflictingUserMappingsFailBeforeSourceAccess(t *testing.T) {
	var stdout, stderr bytes.Buffer
	lookup := func(name string) string {
		t.Errorf("invalid arguments looked up environment variable %s", name)
		return ""
	}
	args := []string{"migrate", "--user-map", "old=first", "--user-map", "old=second"}
	if err := migrateaws.Run(context.Background(), args, lookup, &stdout, &stderr); err == nil {
		t.Fatal("accepted conflicting mappings")
	}
}
