package main

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestCleanTempFiles(t *testing.T) {
	dir := t.TempDir()
	write := func(name string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "journey-media-dir"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"journey-media-1", "journey-media-2", "journey-share-1",
		"journey-r2-1", "journey-media", "my-journey-media-1", "other", "journey-media-dir/journey-media-3"} {
		write(name)
	}
	if err := os.Symlink(filepath.Join(dir, "other"), filepath.Join(dir, "journey-share-link")); err != nil {
		t.Fatal(err)
	}

	var output bytes.Buffer
	cleanTempFiles(slog.New(slog.NewTextHandler(&output, nil)), dir)
	if text := output.String(); !strings.Contains(text, "count=3") || strings.Contains(text, "level=WARN") || strings.Contains(text, "journey-") {
		t.Errorf("로그 %s", text)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var left []string
	for _, entry := range entries {
		left = append(left, entry.Name())
	}
	want := []string{"journey-media", "journey-media-dir", "journey-r2-1", "journey-share-link", "my-journey-media-1", "other"}
	if !slices.Equal(left, want) {
		t.Errorf("남은 파일 %v, want %v", left, want)
	}
	if _, err := os.Stat(filepath.Join(dir, "journey-media-dir", "journey-media-3")); err != nil {
		t.Error(err)
	}
}

func TestCleanTempFilesFailure(t *testing.T) {
	var output bytes.Buffer
	cleanTempFiles(slog.New(slog.NewTextHandler(&output, nil)), filepath.Join(t.TempDir(), "missing"))
	if text := output.String(); !strings.Contains(text, "level=WARN") || !strings.Contains(text, "count=0") {
		t.Errorf("로그 %s", text)
	}
}
