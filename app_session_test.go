//go:build !cli

// app_session_test.go
//
// The GUI gained two bindings the CLI already had in another form: the HTML
// export (the CLI writes it with -html) and the last-analysis store (the CLI
// has no UI to restart, so nothing to remember). Both are tested here against
// the same report the analysis actually produces.
package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sssd-inspector/constants"
)

// TestSaveHTMLWritesTheReportWithTheGraph closes the parity gap with the CLI:
// the GUI export must contain the same sections the CLI writes, including the
// correlation graph.
func TestSaveHTMLWritesTheReportWithTheGraph(t *testing.T) {
	app, report := analyzedApp(t, true)
	out := filepath.Join(t.TempDir(), "report.html")
	withSaveDialog(t, out)

	saved, err := app.SaveHTML(report)
	if err != nil {
		t.Fatalf("SaveHTML: %v", err)
	}
	if saved != out {
		t.Errorf("SaveHTML returned %q, want %q", saved, out)
	}

	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	html := string(data)
	if !strings.Contains(html, "<html") {
		t.Fatal("SaveHTML wrote something that is not an HTML document")
	}
	if !strings.Contains(html, `id="correlation-graph"`) {
		t.Error("the HTML export has no correlation graph section")
	}
}

func TestSaveHTMLHonoursTheCancelledDialog(t *testing.T) {
	app, report := analyzedApp(t, true)
	withSaveDialog(t, "")

	saved, err := app.SaveHTML(report)
	if err != nil {
		t.Fatalf("SaveHTML: %v", err)
	}
	if saved != constants.ErrCancelled {
		t.Errorf("SaveHTML returned %q on cancel, want %q", saved, constants.ErrCancelled)
	}
}

// TestSaveLastSessionRefusesUnscrubbedReports is the security rule of the
// store: a report the user did NOT anonymize is never written to disk, because
// the file outlives the window.
func TestSaveLastSessionRefusesUnscrubbedReports(t *testing.T) {
	path := withSessionFile(t)
	app, report := analyzedApp(t, false)

	saved, err := app.SaveLastSession(report, false)
	if err != nil {
		t.Fatalf("SaveLastSession: %v", err)
	}
	if saved != "" {
		t.Errorf("SaveLastSession wrote %q for an unscrubbed report", saved)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("an unscrubbed report reached the disk (stat err = %v)", err)
	}
}

func TestSaveAndLoadLastSessionRoundTrip(t *testing.T) {
	path := withSessionFile(t)
	app, report := analyzedApp(t, true)

	saved, err := app.SaveLastSession(report, true)
	if err != nil {
		t.Fatalf("SaveLastSession: %v", err)
	}
	if saved != path {
		t.Errorf("SaveLastSession returned %q, want %q", saved, path)
	}

	state, err := app.LoadLastSession()
	if err != nil {
		t.Fatalf("LoadLastSession: %v", err)
	}
	if state.SavedAt == "" || state.Report.Timestamp == "" {
		t.Fatalf("the restored session is empty: %+v", state)
	}
	if state.Report.Timestamp != report.Timestamp {
		t.Errorf("restored timestamp = %q, want %q", state.Report.Timestamp, report.Timestamp)
	}
	if state.Report.Summary.HealthScore != report.Summary.HealthScore {
		t.Errorf("restored health score = %d, want %d", state.Report.Summary.HealthScore, report.Summary.HealthScore)
	}
}

func TestLoadLastSessionColdStartIsNotAnError(t *testing.T) {
	withSessionFile(t)
	app := NewApp()

	state, err := app.LoadLastSession()
	if err != nil {
		t.Fatalf("a missing session must not be an error: %v", err)
	}
	if state.Report.Timestamp != "" {
		t.Errorf("cold start returned a report: %+v", state)
	}
}

func TestLoadLastSessionReportsCorruptFiles(t *testing.T) {
	path := withSessionFile(t)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("garbage"), 0o600); err != nil {
		t.Fatal(err)
	}

	app := NewApp()
	if _, err := app.LoadLastSession(); err == nil {
		t.Fatal("a corrupt session must be reported, so the GUI can say it was ignored")
	}
}
