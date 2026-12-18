// report_copy_test.go — the HTML report must expose a copy button for every
// next-step command, both in the top First Steps summary and in the finding
// action lists, so long commands never need manual selection.
package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteHTMLReportFile_CopyNextStepCommands(t *testing.T) {
	dir := t.TempDir()
	fname := filepath.Join(dir, "report.html")
	r := ReportData{
		AppVersion: "test",
		FirstSteps: []PriorityStep{{
			FindingID: "0123456789abcdef",
			Message:   "SSSD cannot read sssd.conf",
			Priority:  84,
			Title:     "Check permissions",
			Command:   "journalctl -u sssd --since today",
			Risk:      "read-only",
			Expected:  "recent SSSD entries",
		}},
		ConfigFindings: []ConfigFinding{{
			Severity: SevError,
			Category: "access",
			Message:  "SSSD cannot read sssd.conf",
			NextSteps: []RemediationStep{
				{
					Title:    "Check the SSSD domain state",
					Command:  "sssctl domain-status example.com",
					Risk:     "read-only",
					Expected: "Online status for example.com",
				},
				{
					Title:    "Check the SSSD service",
					Command:  "systemctl status sssd",
					Risk:     "read-only",
					Expected: "active (running)",
				},
			},
		}},
	}
	writeHTMLReportFile(r, fname)
	data, err := os.ReadFile(fname)
	if err != nil {
		t.Fatalf("read generated HTML: %v", err)
	}
	html := string(data)
	if got := strings.Count(html, `class="copy-command"`); got != 3 {
		t.Errorf("copy buttons = %d, want 3 (First Steps and every finding next step)", got)
	}
	for _, frag := range []string{
		`data-command="journalctl -u sssd --since today"`,
		`data-command="sssctl domain-status example.com"`,
		`data-command="systemctl status sssd"`,
		"navigator.clipboard",
		"execCommand",
		"Copy failed",
	} {
		if !strings.Contains(html, frag) {
			t.Errorf("generated HTML missing %q", frag)
		}
	}
}
