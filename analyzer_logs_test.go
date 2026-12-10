// analyzer_logs_test.go
package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestNormalizeTimestampSyslogYear: a syslog stamp has no year, and a stamp
// that is still in the future cannot come from a log. "Dec 31" read on 5
// January belongs to the previous year; "Mar 3" read on 1 March two days later
// is a line from last year, while "Mar 1 12:00" two hours ahead is ordinary
// clock drift and stays in this year.
func TestNormalizeTimestampSyslogYear(t *testing.T) {
	cases := []struct {
		name string
		now  time.Time
		in   string
		want string
	}{
		{
			name: "new year just passed",
			now:  time.Date(2027, 1, 5, 10, 0, 0, 0, time.Local),
			in:   "Dec 31 23:00:00",
			want: "2026-12-31 23:00:00",
		},
		{
			name: "last day seen from the next one",
			now:  time.Date(2027, 12, 30, 10, 0, 0, 0, time.Local),
			in:   "Dec 29 09:00:00",
			want: "2027-12-29 09:00:00",
		},
		{
			name: "two hours of clock drift stay in this year",
			now:  time.Date(2027, 3, 1, 10, 0, 0, 0, time.Local),
			in:   "Mar  1 12:00:00",
			want: "2027-03-01 12:00:00",
		},
		{
			name: "two days ahead is last year",
			now:  time.Date(2027, 3, 1, 10, 0, 0, 0, time.Local),
			in:   "Mar  3 09:00:00",
			want: "2026-03-03 09:00:00",
		},
		{
			name: "stamp with a year is taken as written",
			now:  time.Date(2027, 1, 5, 10, 0, 0, 0, time.Local),
			in:   "Jan  2 15:04:05 2024",
			want: "2024-01-02 15:04:05",
		},
		{
			name: "native format is untouched",
			now:  time.Date(2027, 1, 5, 10, 0, 0, 0, time.Local),
			in:   "2026-10-01 09:00:00",
			want: "2026-10-01 09:00:00",
		},
		{
			name: "ISO format is untouched",
			now:  time.Date(2027, 1, 5, 10, 0, 0, 0, time.Local),
			in:   "2026-10-01T10:00:00Z",
			want: "2026-10-01 10:00:00",
		},
		{
			name: "unparsable stamp stays empty",
			now:  time.Date(2027, 1, 5, 10, 0, 0, 0, time.Local),
			in:   "Unknown Time",
			want: "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := normalizeTimestampAt(tc.in, tc.now); got != tc.want {
				t.Errorf("normalizeTimestampAt(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

// Test: Verify the RC4 Downgrade bug is reported in Tuning
//
// Runs through the single-pass scanner, the engine analyzeData actually uses.
// (The test used to call analyzeSSSDConfigAndLogs, the legacy scanner that
// nothing reaches since the single-pass rewrite.)
func TestAnalyzeKerberos_RC4DowngradeBug(t *testing.T) {
	dir := setupMockDir(t, map[string]string{
		"messages": "Dec 10 12:00:00 server sssd: service key not available\n",
	})
	defer os.RemoveAll(dir)

	result := performSinglePassScan(dir, "AppArmor", nil)

	if !containsString(result.Warnings, "[AD CRYPTO BUG]") {
		t.Errorf("Failed to detect RC4 downgrade bug in streamed logs")
	}
	if !result.CryptoBugFound {
		t.Errorf("CryptoBugFound must be set by the single-pass scanner")
	}
}

// Test: Verify deprecated 'enumerate = true' is caught
//
// Exercises the typed validator that analyzeData runs (parseSssdConfig +
// validateADConfig) rather than the legacy scanner wrapper.
func TestAnalyzeConfig_EnumerateTrue(t *testing.T) {
	dir := setupMockDir(t, map[string]string{
		"sssd.conf": "[domain/ad]\nid_provider = ad\nenumerate = true\n",
	})
	defer os.RemoveAll(dir)

	var report ReportData
	cfg := parseSssdConfig(readFileSafe(dir, "sssd.conf"))
	validateADConfig(cfg, &report)

	if !containsString(report.Warnings, "[DEPRECATION] 'enumerate = true' is set") {
		t.Errorf("Failed to detect deprecated enumerate=true setting")
	}
}

// Test: Verify SELinux Log Warnings are suppressed on AppArmor
//
// The MAC type is decided by analyzeMACStatus and then handed to the
// single-pass scanner as macType, exactly as analyzeData does.
func TestAnalyzeSSSDConfigAndLogs_SELinuxSuppression(t *testing.T) {
	dir := setupMockDir(t, map[string]string{
		"security-apparmor.txt": "apparmor module is loaded.\n",
		// Real SSSD lines carry the "[sssd[...]]" module prefix, which is
		// what the pre-filter keys on. Without it the line never reaches the
		// pattern engine at all, and this test would pass vacuously.
		"sssd.txt": "(2026-01-01 10:00:00) [sssd[selinux_child[123]]] SELINUX_getpeercon failed\n",
	})
	defer os.RemoveAll(dir)

	var report ReportData
	analyzeMACStatus(dir, &report)
	result := performSinglePassScan(dir, report.MACType, nil)

	// Precondition: the same line IS matched when SELinux is the MAC module,
	// so the suppression assertion below is meaningful rather than vacuous.
	if len(performSinglePassScan(dir, "SELinux", nil).SSSDLogErrors) == 0 {
		t.Fatalf("fixture is not scanned at all: the suppression check would prove nothing")
	}

	foundError := false
	for _, err := range result.SSSDLogErrors {
		if strings.Contains(err.Description, "SELinux Warning") {
			foundError = true
			break
		}
	}

	if foundError {
		t.Errorf("Expected strict SELinux warnings to be suppressed when AppArmor is active.")
	}
}

// Test: Verify SELinux Log Warnings are preserved on SELinux
func TestAnalyzeSSSDConfigAndLogs_SELinuxActive(t *testing.T) {
	dir := setupMockDir(t, map[string]string{
		"security-selinux.txt": "SELinux status:                 enabled\n",
		"sssd.txt":             "(2026-01-01 10:00:00) [sssd[selinux_child[123]]] SELINUX_getpeercon failed\n",
	})
	defer os.RemoveAll(dir)

	var report ReportData
	analyzeMACStatus(dir, &report)
	result := performSinglePassScan(dir, report.MACType, nil)

	foundError := false
	for _, err := range result.SSSDLogErrors {
		if strings.Contains(err.Description, "SELinux Warning") {
			foundError = true
			break
		}
	}

	if !foundError {
		t.Errorf("Expected SELinux warnings to be preserved when SELinux is active.")
	}
}

// Test: Verify KB Article Matching Engine
func TestMatchKBArticles_Success(t *testing.T) {
	// 1. Setup a temporary directory for the mock logs
	dir := setupMockDir(t, map[string]string{
		"messages": "Dec 10 12:00:00 server sssd: Failed to initialize credentials using keytab [MEMORY:/etc/krb5.keytab]: Preauthentication failed\n",
	})
	defer os.RemoveAll(dir)

	// 2. Setup a temporary directory for the mock KB JSON files
	exePath, _ := os.Executable()
	mockKBDir := filepath.Join(filepath.Dir(exePath), "kb_articles")
	os.MkdirAll(mockKBDir, 0755)
	defer os.RemoveAll(mockKBDir) // Clean up mock KB dir after test

	// Create a mock KB Article matching TID-000020793
	mockArticle := TIDArticle{
		TIDID:       "TID-TEST-01",
		Title:       "SSSD MEMORY Keytab Error",
		Description: "Keytab is corrupted.",
		LogPatterns: []string{"Failed to initialize credentials using keytab [MEMORY:/etc/krb5.keytab]"},
	}
	articleBytes, _ := json.Marshal(mockArticle)
	os.WriteFile(filepath.Join(mockKBDir, "test_article.json"), articleBytes, 0644)

	var report ReportData
	matchKBArticles(dir, &report)

	if len(report.MatchedTIDs) == 0 {
		t.Fatalf("Failed to match mock KB article against log evidence")
	}

	// The corpus is the union of the embedded articles and the external
	// drop-zone, so the custom article must be *present* (not necessarily
	// first: the embedded TID-000020793 covers the same log pattern).
	var matched *TIDArticle
	for i := range report.MatchedTIDs {
		if report.MatchedTIDs[i].TIDID == "TID-TEST-01" {
			matched = &report.MatchedTIDs[i]
			break
		}
	}
	if matched == nil {
		ids := make([]string, 0, len(report.MatchedTIDs))
		for _, a := range report.MatchedTIDs {
			ids = append(ids, a.TIDID)
		}
		t.Fatalf("Expected TID-TEST-01 among the matches, got %v", ids)
	}

	if len(matched.Evidence) == 0 {
		t.Errorf("Failed to extract log evidence for matched KB article")
	}
}

// Test: Verify KB Article AppArmor Suppression Logic
func TestMatchKBArticles_AppArmorSuppression(t *testing.T) {
	dir := setupMockDir(t, map[string]string{
		"messages": "sssd: SELinux context evaluation failed\n",
	})
	defer os.RemoveAll(dir)

	exePath, _ := os.Executable()
	mockKBDir := filepath.Join(filepath.Dir(exePath), "kb_articles")
	os.MkdirAll(mockKBDir, 0755)
	defer os.RemoveAll(mockKBDir)

	// Create a mock SELinux KB Article
	mockArticle := TIDArticle{
		TIDID:       "TID-SELINUX-TEST",
		Title:       "SELinux mapping failed",
		Description: "SELinux maps were recently updated",
		LogPatterns: []string{"SELinux context evaluation failed"},
	}
	articleBytes, _ := json.Marshal(mockArticle)
	os.WriteFile(filepath.Join(mockKBDir, "test_selinux.json"), articleBytes, 0644)

	var report ReportData
	// Simulate an AppArmor environment
	report.MACType = "AppArmor"

	matchKBArticles(dir, &report)

	// The engine should explicitly ignore SELinux TIDs when AppArmor is active
	if len(report.MatchedTIDs) > 0 {
		t.Fatalf("KB Matching Engine failed to suppress SELinux article in an AppArmor environment")
	}
}

// Test: Verify extractSection accurately pulls the sssd.conf block via streaming
func TestExtractSection_Streaming(t *testing.T) {
	dir := setupMockDir(t, map[string]string{
		"sssd.txt": `Some junk data
# /etc/sssd/sssd.conf
[domain/ad]
id_provider = ad
enumerate = false
#==[ Command ]======================================
More junk data`,
	})
	defer os.RemoveAll(dir)

	extracted := extractSection(dir, "sssd.txt", "# /etc/sssd/sssd.conf")

	if !strings.Contains(extracted, "id_provider = ad") {
		t.Errorf("Failed to extract 'id_provider = ad' from sssd.txt")
	}

	if strings.Contains(extracted, "More junk data") {
		t.Errorf("extractSection leaked data past the boundary marker (#==[)")
	}
}

// Test: Verify Chronological Timeline Extraction and Sorting
func TestAnalyzeSSSDConfigAndLogs_TimelineExtraction(t *testing.T) {
	// Create mock files with mixed timestamps out of chronological order
	dir := setupMockDir(t, map[string]string{
		"sssd.txt": `(2026-04-01 12:00:00) [sssd] [krb5_child] service key not available
(2026-04-01 10:00:00) [sssd] [watchdog] terminated by own WATCHDOG
(2026-04-01 11:00:00) [sssd] [sysdb] database disk image is malformed
`,
		"messages": "Dec 10 12:05:00 server sssd: Preauthentication failed\n",
	})
	defer os.RemoveAll(dir)

	timeline := performSinglePassScan(dir, "AppArmor", nil).Timeline

	if len(timeline) != 4 {
		t.Fatalf("Expected 4 timeline events, got %d", len(timeline))
	}

	// Verify sorting applied correctly (lexicographical check)
	// Expected Order:
	// 1. "2026-04-01 10:00:00"
	// 2. "2026-04-01 11:00:00"
	// 3. "2026-04-01 12:00:00"
	// 4. "Dec 10 12:05:00"
	want := []string{
		"2026-04-01 10:00:00",
		"2026-04-01 11:00:00",
		"2026-04-01 12:00:00",
		"Dec 10 12:05:00",
	}
	for i, w := range want {
		if timeline[i].Timestamp != w {
			t.Errorf("Timeline row %d: expected %q, got %q", i, w, timeline[i].Timestamp)
		}
	}
}

// A timestamp with a "T" and no offset is common in journald JSON and in
// syslog-ng templates. It used to be unparsable, so the line kept no instant and
// the timeline lost it.
func TestNormalizeTimestampAcceptsZonelessISO(t *testing.T) {
	cases := map[string]string{
		"2026-01-02T09:20:00":           "2026-01-02 09:20:00",
		"2026-01-02T09:20:00.123":       "2026-01-02 09:20:00",
		"2026-01-02T09:20:00.123456789": "2026-01-02 09:20:00",
		"2026-01-02T09:20:00Z":          "2026-01-02 09:20:00",
	}
	for in, want := range cases {
		if got := normalizeTimestamp(in); got != want {
			t.Errorf("normalizeTimestamp(%q) = %q, want %q", in, got, want)
		}
	}
}
