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
	"regexp"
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

// TestSaveLastSessionRefusesUnscrubbedReports is the security rule of the
// store: a report the user did NOT anonymize is never written to disk, because
// the file outlives the window.
func TestSaveLastSessionRefusesUnscrubbedReports(t *testing.T) {
	path := withSessionFile(t)
	app, report := analyzedApp(t, false)

	saved, err := app.SaveLastSession(report, false, constants.AnalysisModeSupportconfig)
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

	saved, err := app.SaveLastSession(report, true, constants.AnalysisModeSupportconfig)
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

var (
	analysisModesBlock = regexp.MustCompile(`(?s)ANALYSIS_MODES = \[(.*?)\] as const`)
	modeKeyRe          = regexp.MustCompile(`key:\s*'([^']+)'`)
)

// TestAnalysisModeConstantsMatchTheFrontendKeys pins the contract between the
// mode Go stores in the session and the ANALYSIS_MODES keys in ui.ts.
//
// Go keeps the literal strings because the frontend's union type cannot cross
// the Wails boundary as a value. If the two diverge — a key renamed, or a new
// one added on either side — a stored mode finds no option and the restored
// selector silently shows the default: exactly the failure the stored mode
// exists to prevent, and one neither language's own tests can see. A new
// frontend mode therefore fails here until someone decides whether the session
// must remember it.
func TestAnalysisModeConstantsMatchTheFrontendKeys(t *testing.T) {
	source, err := os.ReadFile(filepath.Join("frontend", "src", "config", "ui.ts"))
	if err != nil {
		t.Fatalf("read ui.ts: %v", err)
	}
	block := analysisModesBlock.FindStringSubmatch(string(source))
	if block == nil {
		t.Fatal("ui.ts carries no ANALYSIS_MODES export to compare against")
	}

	declared := map[string]bool{}
	for _, match := range modeKeyRe.FindAllStringSubmatch(block[1], -1) {
		declared[match[1]] = true
	}

	stored := map[string]bool{
		constants.AnalysisModeSupportconfig: true,
		constants.AnalysisModeLogDir:        true,
		// Compare produces a ComparisonReport, not a ReportData: there is
		// nothing for the session to restore, so it is never stored.
		"compare": true,
	}

	for mode := range stored {
		if !declared[mode] {
			t.Errorf("Go stores mode %q but ANALYSIS_MODES offers %v: the restored selector would fall back to the default", mode, declared)
		}
	}
	for mode := range declared {
		if !stored[mode] {
			t.Errorf("ANALYSIS_MODES offers %q but Go does not know it: a run in that mode would be restored as %q",
				mode, constants.AnalysisModeSupportconfig)
		}
	}
}
