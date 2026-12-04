// session_store_test.go
//
// The store exists for convenience, but it writes a report to the user's home
// directory: the tests check the properties that make that acceptable —
// anonymized-only is enforced by the caller, permissions are private, the write
// is atomic, and anything unexpected is reported instead of half-applied.
package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// withSessionFile points the store at a temporary path for one test.
func withSessionFile(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "nested", "last-analysis.json")
	old := sessionFileFn
	sessionFileFn = func() (string, error) { return path, nil }
	t.Cleanup(func() { sessionFileFn = old })
	return path
}

// sessionState is a minimal, valid session for the store tests.
func sessionState() SessionState {
	return SessionState{
		Version: sessionCacheVersion,
		SavedAt: "2026-10-01T09:00:00Z",
		Report:  ReportData{Timestamp: "2026-10-01 09:00:00", Hostname: "redacted-host"},
	}
}

func TestSessionStoreRoundTrip(t *testing.T) {
	path := withSessionFile(t)

	if err := writeSessionFile(path, sessionState()); err != nil {
		t.Fatalf("writeSessionFile: %v", err)
	}
	state, err := readSessionFile(path)
	if err != nil {
		t.Fatalf("readSessionFile: %v", err)
	}
	if state.Version != sessionCacheVersion {
		t.Errorf("version = %d, want %d", state.Version, sessionCacheVersion)
	}
	if state.SavedAt == "" {
		t.Error("saved_at is empty: the GUI cannot tell the user how old the restored analysis is")
	}
	if state.Report.Timestamp != "2026-10-01 09:00:00" {
		t.Errorf("report timestamp = %q", state.Report.Timestamp)
	}
}

func TestSessionStoreUsesPrivatePermissions(t *testing.T) {
	path := withSessionFile(t)
	if err := writeSessionFile(path, sessionState()); err != nil {
		t.Fatalf("writeSessionFile: %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Errorf("session file mode = %o, want 600 (a report is private data)", got)
	}

	dirInfo, err := os.Stat(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if got := dirInfo.Mode().Perm(); got != 0o700 {
		t.Errorf("session directory mode = %o, want 700", got)
	}
}

func TestSessionStoreLeavesNoTemporaryFileBehind(t *testing.T) {
	path := withSessionFile(t)
	if err := writeSessionFile(path, sessionState()); err != nil {
		t.Fatalf("writeSessionFile: %v", err)
	}

	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("the store left %d file(s) in its directory: %v", len(entries), names)
	}
}

func TestSessionStoreRejectsAnotherVersion(t *testing.T) {
	path := withSessionFile(t)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(map[string]any{
		"version":  sessionCacheVersion + 1,
		"saved_at": "2026-01-01T00:00:00Z",
		"report":   ReportData{Timestamp: "2026-10-01 09:00:00"},
	})
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}

	_, err := readSessionFile(path)
	if err == nil {
		t.Fatal("a session written by another version must be refused, not loaded")
	}
	if !strings.Contains(err.Error(), "version") {
		t.Errorf("the error does not explain the version mismatch: %v", err)
	}
}

func TestSessionStoreReportsCorruptFiles(t *testing.T) {
	path := withSessionFile(t)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := readSessionFile(path); err == nil {
		t.Fatal("a corrupt session must be reported, not silently ignored")
	}
}

func TestSessionStoreMissingFileIsNotExist(t *testing.T) {
	path := withSessionFile(t)
	_, err := readSessionFile(path)
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a missing session must surface as os.ErrNotExist (cold start), got %v", err)
	}
}
