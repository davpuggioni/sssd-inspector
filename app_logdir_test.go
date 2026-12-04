//go:build !cli

// app_logdir_test.go — the GUI's raw-log mode (-logdir).
//
// The CLI has had this path for a while; the window did not, so a user with a
// directory of SSSD logs had to drop to the terminal. The risk of adding it is
// drift: a second copy of the scanning/validation logic that accepts different
// inputs or produces a different report. These tests therefore compare the
// binding against the CLI's own functions rather than against expectations
// written twice.
package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"sssd-inspector/constants"
)

// TestAnalyzeLogDirMatchesTheCLIPipeline is the parity guard: the binding and
// runLogDirAnalyze feed analyzeLogsOnly through the same collectLogFiles call,
// so every count the window shows must equal the one the terminal prints.
func TestAnalyzeLogDirMatchesTheCLIPipeline(t *testing.T) {
	dir := writeRawLogFixture(t)

	dirPath, logFiles, err := collectLogFiles(dir)
	if err != nil {
		t.Fatalf("collectLogFiles: %v", err)
	}
	want := analyzeLogsOnly(context.Background(), dirPath, logFiles, false, nil)

	app := &App{}
	got, err := app.AnalyzeLogDir(dir, false)
	if err != nil {
		t.Fatalf("AnalyzeLogDir: %v", err)
	}

	if got.SearchDomain != want.SearchDomain || got.KerberosRealm != want.KerberosRealm || got.Hostname != want.Hostname {
		t.Errorf("harvested identities differ: gui(%q/%q/%q) cli(%q/%q/%q)",
			got.SearchDomain, got.KerberosRealm, got.Hostname,
			want.SearchDomain, want.KerberosRealm, want.Hostname)
	}
	if strings.Join(got.Problems, "\n") != strings.Join(want.Problems, "\n") {
		t.Errorf("problems differ:\ngui: %v\ncli: %v", got.Problems, want.Problems)
	}
	if len(got.SSSDLogErrors) != len(want.SSSDLogErrors) {
		t.Errorf("log error groups: gui=%d cli=%d", len(got.SSSDLogErrors), len(want.SSSDLogErrors))
	}
	if len(got.TemporalClusters) != len(want.TemporalClusters) {
		t.Errorf("temporal clusters: gui=%d cli=%d", len(got.TemporalClusters), len(want.TemporalClusters))
	}
	if len(got.Graph.Edges) != len(want.Graph.Edges) || len(got.Graph.Findings) != len(want.Graph.Findings) {
		t.Errorf("graph: gui(%d edges, %d findings) cli(%d edges, %d findings)",
			len(got.Graph.Edges), len(got.Graph.Findings), len(want.Graph.Edges), len(want.Graph.Findings))
	}
	if got.Summary.LogErrorCount != want.Summary.LogErrorCount {
		t.Errorf("summary log errors: gui=%d cli=%d", got.Summary.LogErrorCount, want.Summary.LogErrorCount)
	}

	// Raw mode must never present an unknown system field as a real value.
	if got.SssdService != constants.RawLogModeNA || got.Hostname == "" {
		t.Errorf("raw-log markers missing: sssd_service=%q hostname=%q", got.SssdService, got.Hostname)
	}
	if got.Timestamp == "" {
		t.Error("the report carries no timestamp, which the GUI uses to know it has a report")
	}
}

// TestAnalyzeLogDirRejectsWhatTheCLIRejects: the window must fail with the same
// message the terminal prints, not with a generic "analysis failed".
func TestAnalyzeLogDirRejectsWhatTheCLIRejects(t *testing.T) {
	txtFile := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(txtFile, []byte("not a log\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	emptyDir := t.TempDir()

	cases := []struct {
		name string
		path string
	}{
		{"missing path", filepath.Join(t.TempDir(), "does-not-exist")},
		{"not a log file", txtFile},
		{"no logs in the directory", emptyDir},
	}

	app := &App{}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			report, err := app.AnalyzeLogDir(tc.path, false)
			if err == nil {
				t.Fatalf("AnalyzeLogDir accepted %s (report timestamp %q)", tc.path, report.Timestamp)
			}
			_, _, cliErr := collectLogFiles(tc.path)
			if cliErr == nil {
				t.Fatalf("collectLogFiles accepted %s: the test fixture is wrong", tc.path)
			}
			if err.Error() != cliErr.Error() {
				t.Errorf("the GUI and the CLI disagree:\ngui: %v\ncli: %v", err, cliErr)
			}
			if report.Timestamp != "" {
				t.Errorf("a failed analysis returned a report (%q)", report.Timestamp)
			}
		})
	}
}

// TestAnalyzeLogDirAnonymizesRawLogIdentities: raw mode has no sssd.conf, so
// the only identity source is the log lines themselves; if the binding skipped
// the anonymization the GUI would leak them straight into the report view.
func TestAnalyzeLogDirAnonymizesRawLogIdentities(t *testing.T) {
	dir := writeRawLogFixture(t)

	app := &App{}
	report, err := app.AnalyzeLogDir(dir, true)
	if err != nil {
		t.Fatalf("AnalyzeLogDir: %v", err)
	}

	if report.SearchDomain != constants.DomainReplacement {
		t.Errorf("search domain is %q, want the redaction placeholder", report.SearchDomain)
	}
	payload, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	for _, leak := range []string{"example.test", "EXAMPLE.TEST", "testhost01", "dc01"} {
		if strings.Contains(strings.ToLower(string(payload)), strings.ToLower(leak)) {
			t.Errorf("the anonymized report still contains %q", leak)
		}
	}
}

// TestAnalyzeLogDirKeepsValuesWithoutAnonymize: the same fixture, unscrubbed,
// must keep the harvested identities — the redaction above must not be a
// blanket replacement that hides every domain.
func TestAnalyzeLogDirKeepsValuesWithoutAnonymize(t *testing.T) {
	dir := writeRawLogFixture(t)

	app := &App{}
	report, err := app.AnalyzeLogDir(dir, false)
	if err != nil {
		t.Fatalf("AnalyzeLogDir: %v", err)
	}
	if report.SearchDomain != "example.test" {
		t.Errorf("search domain is %q, want example.test", report.SearchDomain)
	}
	if report.KerberosRealm != "EXAMPLE.TEST" {
		t.Errorf("realm is %q, want EXAMPLE.TEST", report.KerberosRealm)
	}
	if report.Hostname != "testhost01" {
		t.Errorf("hostname is %q, want testhost01", report.Hostname)
	}
}

// TestAnalyzeLogDirSessionReopensInRawLogMode is the regression this field
// exists for: a raw-log report saved on disk must come back with its mode, or
// the window offers the archive picker for a directory of logs.
func TestAnalyzeLogDirSessionReopensInRawLogMode(t *testing.T) {
	withSessionFile(t)
	dir := writeRawLogFixture(t)

	app := &App{}
	report, err := app.AnalyzeLogDir(dir, true)
	if err != nil {
		t.Fatalf("AnalyzeLogDir: %v", err)
	}
	if _, err := app.SaveLastSession(report, true, constants.AnalysisModeLogDir); err != nil {
		t.Fatalf("SaveLastSession: %v", err)
	}

	state, err := app.LoadLastSession()
	if err != nil {
		t.Fatalf("LoadLastSession: %v", err)
	}
	if state.Mode != constants.AnalysisModeLogDir {
		t.Errorf("restored mode = %q, want %q", state.Mode, constants.AnalysisModeLogDir)
	}
	if state.Report.Timestamp == "" {
		t.Error("the restored session carries no report")
	}
}

// TestAnalyzeLogDirAcceptsASingleLogFile pins the second documented form of
// -logdir: one rotated file is a valid target, not only a directory.
func TestAnalyzeLogDirAcceptsASingleLogFile(t *testing.T) {
	dir := writeRawLogFixture(t)

	app := &App{}
	report, err := app.AnalyzeLogDir(filepath.Join(dir, "sssd_example.test.log.1"), false)
	if err != nil {
		t.Fatalf("AnalyzeLogDir on a single log file: %v", err)
	}
	if report.Timestamp == "" {
		t.Error("the single-file analysis produced no report")
	}
	// The file was not merely resolved: it was scanned.
	if len(report.SSSDLogErrors) == 0 {
		t.Error("the rotated log file was accepted but no error was detected in it")
	}
}

// TestOpenDirectoryBrowserUsesTheStubbedDialog: the binding must call the
// substitutable dialog hook (the real runtime helper terminates a test process)
// and hand back the selected directory.
func TestOpenDirectoryBrowserUsesTheStubbedDialog(t *testing.T) {
	prev := openDirectoryDialogFn
	t.Cleanup(func() { openDirectoryDialogFn = prev })

	var gotTitle string
	openDirectoryDialogFn = func(_ context.Context, options runtime.OpenDialogOptions) (string, error) {
		gotTitle = options.Title
		return "/var/log/sssd", nil
	}

	app := &App{}
	selected, err := app.OpenDirectoryBrowser()
	if err != nil {
		t.Fatalf("OpenDirectoryBrowser: %v", err)
	}
	if selected != "/var/log/sssd" {
		t.Errorf("selected %q, want the stubbed directory", selected)
	}
	if gotTitle != constants.TitleSelectLogDir {
		t.Errorf("dialog title is %q, want %q", gotTitle, constants.TitleSelectLogDir)
	}
}
