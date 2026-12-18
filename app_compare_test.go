//go:build !cli

// app_compare_test.go — the GUI's differential analysis (-compare).
//
// The terminal had it, the window did not. The risk of adding it is drift: a
// second resolution/analysis path that accepts different inputs or produces a
// different diff. These tests therefore compare the binding against the CLI's
// own functions — resolveComparePath + CompareConfigsAnonymized — on the same
// fixtures, and against the CLI's error messages.
package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"sssd-inspector/constants"
)

// compareFixturePaths returns two real supportconfig inputs from the corpus,
// which is what a user compares in practice.
func compareFixturePaths(t *testing.T) (string, string) {
	t.Helper()
	return filepath.Join(scenariosRoot, "ad-domain-is-ip", "input"),
		filepath.Join(scenariosRoot, "ad-server-is-ip", "input")
}

// TestCompareMatchesTheCLIPipeline is the parity guard: the binding must call
// the same pipeline the CLI calls, so the diff the window shows is the diff the
// terminal prints.
func TestCompareMatchesTheCLIPipeline(t *testing.T) {
	pathA, pathB := compareFixturePaths(t)

	dirA, extractedA, _, err := resolveComparePath(pathA, nil)
	if err != nil {
		t.Fatalf("resolve A: %v", err)
	}
	defer func() {
		if extractedA {
			os.RemoveAll(dirA)
		}
	}()
	dirB, extractedB, _, err := resolveComparePath(pathB, nil)
	if err != nil {
		t.Fatalf("resolve B: %v", err)
	}
	defer func() {
		if extractedB {
			os.RemoveAll(dirB)
		}
	}()
	want := CompareConfigsAnonymized(dirA, dirB, false, nil)

	app := &App{}
	got, err := app.Compare(pathA, pathB, false)
	if err != nil {
		t.Fatalf("Compare: %v", err)
	}

	if got.ScoreDelta != want.ScoreDelta {
		t.Errorf("score delta: gui=%d cli=%d", got.ScoreDelta, want.ScoreDelta)
	}
	if got.A.Summary.HealthScore != want.A.Summary.HealthScore || got.B.Summary.HealthScore != want.B.Summary.HealthScore {
		t.Errorf("health scores: gui(%d,%d) cli(%d,%d)",
			got.A.Summary.HealthScore, got.B.Summary.HealthScore,
			want.A.Summary.HealthScore, want.B.Summary.HealthScore)
	}
	for _, group := range []struct {
		name     string
		gui, cli []string
	}{
		{"common", got.Common, want.Common},
		{"only in A", got.OnlyInA, want.OnlyInA},
		{"only in B", got.OnlyInB, want.OnlyInB},
	} {
		a, b := append([]string(nil), group.gui...), append([]string(nil), group.cli...)
		sort.Strings(a)
		sort.Strings(b)
		if strings.Join(a, "\n") != strings.Join(b, "\n") {
			t.Errorf("%s differs:\ngui: %v\ncli: %v", group.name, a, b)
		}
	}
}

// TestCompareRejectsWhatTheCLIRejects: two inputs mean two ways to be wrong,
// and the window must say which side failed with the CLI's own wording.
func TestCompareRejectsWhatTheCLIRejects(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "nope.txz")
	valid, _ := compareFixturePaths(t)

	cases := []struct {
		name string
		a, b string
		want string
	}{
		{"missing A", missing, valid, "failed to resolve A"},
		{"missing B", valid, missing, "failed to resolve B"},
	}
	app := &App{}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := app.Compare(tc.a, tc.b, false)
			if err == nil {
				t.Fatalf("Compare accepted %s", tc.name)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %q, want it to name the failing side (%q)", err, tc.want)
			}
			// The CLI wraps the same resolution error, so the inner message
			// must match: the GUI adds the side, not a different diagnosis.
			cliErr := runCompare(tc.a, tc.b, false, false)
			if cliErr == nil {
				t.Fatalf("the CLI accepted %s", tc.name)
			}
			if cliErr.Error() != err.Error() {
				t.Errorf("the GUI and the CLI disagree:\ngui: %v\ncli: %v", err, cliErr)
			}
		})
	}
}

func TestCompareRequiresTwoPaths(t *testing.T) {
	valid, _ := compareFixturePaths(t)
	app := &App{}

	for _, tc := range []struct{ name, a, b string }{
		{"empty A", "", valid},
		{"empty B", valid, ""},
		{"blank B", valid, "   "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := app.Compare(tc.a, tc.b, false); err == nil ||
				!strings.Contains(err.Error(), "two supportconfig paths") {
				t.Fatalf("Compare(%q, %q) error = %v, want a request for two paths", tc.a, tc.b, err)
			}
		})
	}
}

// TestCompareAcceptsArchivesAndCleansUp: -compare takes archives as well as
// directories, and the extraction must not leak a temp directory per side.
func TestCompareAcceptsArchivesAndCleansUp(t *testing.T) {
	dir := t.TempDir()
	archiveA := filepath.Join(dir, "a.tar.xz")
	archiveB := filepath.Join(dir, "b.tar.xz")
	common := []tarEntry{
		{name: "basic-environment.txt", content: "Hostname: cmp-a.example.test\n"},
		{name: "sssd.conf", content: "[sssd]\nservices = nss, pam\n\n[domain/example.test]\nid_provider = ldap\n"},
	}
	writeTXZ(t, archiveA, common)
	writeTXZ(t, archiveB, common)

	before := countTempDirs(t)
	app := &App{}
	report, err := app.Compare(archiveA, archiveB, false)
	if err != nil {
		t.Fatalf("Compare on archives: %v", err)
	}
	if report.A.Timestamp == "" || report.B.Timestamp == "" {
		t.Error("an archive side produced no report")
	}
	if after := countTempDirs(t); after > before {
		t.Errorf("compare left %d temporary director(ies) behind", after-before)
	}
}

// TestCompareCleansUpAWhenBFails: A is extracted before B is even looked at.
// When B cannot be resolved, A's extraction must still be removed — the goto
// cleanup used to be registered only after both sides had succeeded.
func TestCompareCleansUpAWhenBFails(t *testing.T) {
	// The count below must see only this test's extractions, not those of
	// another test running in the same temp directory.
	t.Setenv("TMPDIR", t.TempDir())

	dir := t.TempDir()
	archiveA := filepath.Join(dir, "a.tar.xz")
	writeTXZ(t, archiveA, []tarEntry{
		{name: "basic-environment.txt", content: "Hostname: cmp-a.example.test\n"},
		{name: "sssd.conf", content: "[sssd]\nservices = nss, pam\n"},
	})
	// A file that is not an archive makes the extraction fail on its own path,
	// which is the other way B can stop the comparison.
	corruptB := filepath.Join(dir, "b.tar.xz")
	if err := os.WriteFile(corruptB, []byte("not an xz archive"), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct{ name, b string }{
		{"B missing", filepath.Join(dir, "missing.tar.xz")},
		{"B is not an archive", corruptB},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := countTempDirs(t)
			if err := runCompare(archiveA, tc.b, false, false); err == nil {
				t.Fatal("compare with an unusable B must fail")
			}
			if after := countTempDirs(t); after > before {
				t.Errorf("A's extraction was left behind: %d temporary director(ies) after, %d before", after, before)
			}
		})
	}
}

// countTempDirs counts the extraction directories the analyser creates, so a
// leak shows up as a growing number instead of an invisible disk usage.
func countTempDirs(t *testing.T) int {
	t.Helper()
	entries, err := os.ReadDir(os.TempDir())
	if err != nil {
		t.Fatalf("read temp dir: %v", err)
	}
	count := 0
	for _, entry := range entries {
		if entry.IsDir() && strings.HasPrefix(entry.Name(), "sssd-inspector-") {
			count++
		}
	}
	return count
}

// TestSaveCompareJSONMatchesTheCLI: the export must be the file the CLI writes
// to compare_report.json, byte for byte, or a case attached from the window is
// not the file support already receives.
func TestSaveCompareJSONMatchesTheCLI(t *testing.T) {
	pathA, pathB := compareFixturePaths(t)
	app := &App{}
	report, err := app.Compare(pathA, pathB, false)
	if err != nil {
		t.Fatalf("Compare: %v", err)
	}

	out := filepath.Join(t.TempDir(), constants.DefaultCompareJSONName)
	withSaveDialog(t, out)
	saved, err := app.SaveCompareJSON(report)
	if err != nil {
		t.Fatalf("SaveCompareJSON: %v", err)
	}
	if saved != out {
		t.Errorf("saved to %q, want %q", saved, out)
	}

	gui, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("read export: %v", err)
	}

	// The CLI writes its file into the working directory: give it an empty
	// one and restore the test's own. No test in this package runs in
	// parallel, so the swap cannot be observed.
	originalDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	cliDir := t.TempDir()
	if err := os.Chdir(cliDir); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := os.Chdir(originalDir); err != nil {
			t.Errorf("restore the working directory: %v", err)
		}
	}()
	// The fixtures are named relative to the repository, so resolve them
	// against the directory this test started in, not the CLI's.
	if err := runCompare(filepath.Join(originalDir, pathA), filepath.Join(originalDir, pathB), false, true); err != nil {
		t.Fatalf("runCompare: %v", err)
	}
	cli, err := os.ReadFile(filepath.Join(cliDir, constants.DefaultCompareJSONName))
	if err != nil {
		t.Fatalf("read the CLI's file: %v", err)
	}

	if string(gui) != string(cli) {
		t.Errorf("the export differs from the CLI's compare_report.json:\ngui: %s\ncli: %s", gui, cli)
	}
}

func TestSaveCompareJSONHonoursTheCancelledDialog(t *testing.T) {
	withSaveDialog(t, "")

	saved, err := (&App{}).SaveCompareJSON(ComparisonReport{ScoreDelta: 7})
	if err != nil {
		t.Fatalf("SaveCompareJSON: %v", err)
	}
	if saved != constants.ErrCancelled {
		t.Errorf("saved = %q, want %q", saved, constants.ErrCancelled)
	}
}

// TestCompareAnonymizesBothSides: the diff carries both reports, so a single
// unscrubbed side would leak the customer's domain through the comparison.
// captureCompareStdout runs the CLI entry point with stdout redirected and
// returns what it printed. The CLI writes no file, so this is the only way to
// compare a saved export against it rather than against the helper twice.
func captureCompareStdout(t *testing.T, pathA, pathB string, anonymize bool) string {
	t.Helper()
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	original := os.Stdout
	os.Stdout = write
	done := make(chan string, 1)
	go func() {
		data, _ := io.ReadAll(read)
		done <- string(data)
	}()

	runErr := runCompare(pathA, pathB, anonymize, false)
	os.Stdout = original
	if closeErr := write.Close(); closeErr != nil {
		t.Fatalf("close the capture pipe: %v", closeErr)
	}
	if runErr != nil {
		t.Fatalf("runCompare: %v", runErr)
	}
	return <-done
}

// TestSaveCompareTXTMatchesTheCLI: the CLI prints the diff and writes no file,
// so the GUI's file must be that stdout, byte for byte, or the saved diff is
// not what support would have read in the terminal.
func TestSaveCompareTXTMatchesTheCLI(t *testing.T) {
	pathA, pathB := compareFixturePaths(t)
	app := &App{}
	report, err := app.Compare(pathA, pathB, false)
	if err != nil {
		t.Fatalf("Compare: %v", err)
	}

	out := filepath.Join(t.TempDir(), constants.DefaultCompareTXTName)
	withSaveDialog(t, out)
	saved, err := app.SaveCompareTXT(report, pathA, pathB)
	if err != nil {
		t.Fatalf("SaveCompareTXT: %v", err)
	}
	if saved != out {
		t.Errorf("saved to %q, want %q", saved, out)
	}

	printed := captureCompareStdout(t, pathA, pathB, false)
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("read export: %v", err)
	}
	if string(data) != printed {
		t.Errorf("the export differs from what the CLI prints:\ncli: %q\ngui: %q", printed, data)
	}
	// Byte equality alone would pass if the CLI printed nothing: the header
	// is what says the export carries the report at all.
	if !strings.Contains(string(data), "SUPPORTCONFIG SSSD COMPARISON REPORT") {
		t.Errorf("the export lost the report header: %q", data)
	}
}

func TestCompareAnonymizesBothSides(t *testing.T) {
	a := writeCompareFixture(t, "Hostname: host-a.example.test\n", "[domain/example.test]\nid_provider = ldap\n")
	b := writeCompareFixture(t, "Hostname: host-b.example.test\n", "[domain/example.test]\nid_provider = ad\n")

	app := &App{}
	report, err := app.Compare(a, b, true)
	if err != nil {
		t.Fatalf("Compare: %v", err)
	}
	payload, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if strings.Contains(strings.ToLower(string(payload)), "example.test") {
		t.Error("the anonymized comparison still contains the customer domain")
	}

	// And the unscrubbed run keeps it: the redaction must not be blanket.
	raw, err := app.Compare(a, b, false)
	if err != nil {
		t.Fatalf("Compare: %v", err)
	}
	if raw.A.Hostname != "host-a.example.test" || raw.B.Hostname != "host-b.example.test" {
		t.Errorf("unscrubbed hostnames = %q / %q", raw.A.Hostname, raw.B.Hostname)
	}
	// Both sides carry the redaction, not just the first one.
	if report.A.Hostname == raw.A.Hostname || report.B.Hostname == raw.B.Hostname {
		t.Error("the anonymized comparison kept an identity value: only one side was scrubbed")
	}
	if raw.ScoreDelta != report.ScoreDelta {
		t.Errorf("anonymization changed the diff: %d vs %d", report.ScoreDelta, raw.ScoreDelta)
	}
}

func TestRunCompareAnonymizedRedactsInputPaths(t *testing.T) {
	pathA := writeCompareFixture(t, "Hostname: host-a.example.test\n", "[domain/example.test]\nid_provider = ldap\n")
	pathB := writeCompareFixture(t, "Hostname: host-b.example.test\n", "[domain/example.test]\nid_provider = ad\n")

	printed := captureCompareStdout(t, pathA, pathB, true)

	if strings.Contains(printed, pathA) || strings.Contains(printed, pathB) {
		t.Errorf("anonymized comparison printed an input path:\n%s", printed)
	}
	if !strings.Contains(printed, "SUPPORTCONFIG SSSD COMPARISON REPORT") {
		t.Errorf("anonymized comparison lost the report header:\n%s", printed)
	}
}

// writeCompareFixture writes a minimal supportconfig directory holding just the
// two files the analysis needs to identify a host and a domain.
func writeCompareFixture(t *testing.T, basicEnv, sssdConf string) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{"basic-environment.txt": basicEnv, "sssd.conf": sssdConf}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}
