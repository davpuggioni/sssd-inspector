// report_first_steps_links_test.go — every First Step in the HTML report links
// to the anchor of the finding it belongs to, so a long report does not need a
// manual ID search.
package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteHTMLReportFile_LinksFirstStepsToFindings(t *testing.T) {
	dir := t.TempDir()
	fname := filepath.Join(dir, "report.html")
	r := ReportData{
		AppVersion: "test",
		ConfigFindings: []ConfigFinding{
			{Severity: SevCritical, Category: "sssd", Message: "First finding", FindingID: "id-first", Priority: 90},
			{Severity: SevWarning, Category: "dns", Message: "Second finding", FindingID: "id-second", Priority: 40},
		},
		FirstSteps: []PriorityStep{
			{FindingID: "id-first", Message: "First finding", Priority: 90, Title: "Check first", Command: "cmd-first", Risk: "read-only"},
			{FindingID: "id-second", Message: "Second finding", Priority: 40, Title: "Check second", Command: "cmd-second", Risk: "read-only"},
		},
	}
	writeHTMLReportFile(r, fname)
	data, err := os.ReadFile(fname)
	if err != nil {
		t.Fatalf("read generated HTML: %v", err)
	}
	html := string(data)

	if got := strings.Count(html, `class="first-step-link"`); got != 2 {
		t.Errorf("first-step links = %d, want 2", got)
	}
	for _, id := range []string{"id-first", "id-second"} {
		href := `href="#finding-` + id + `"`
		if !strings.Contains(html, href) {
			t.Errorf("HTML missing First Step link %s", href)
		}
		anchor := `id="finding-` + id + `"`
		if !strings.Contains(html, anchor) {
			t.Errorf("HTML missing finding anchor %s", anchor)
		}
	}
}
