package main

// rules_regex_invalid_test.go
//
// A pattern_type: regex rule is user input compiled by RE2. A pattern that does
// not compile used to reach regexp.MustCompile during the scan, and one typo in
// rules.yaml ended the process — the CLI, and the GUI with it. These tests pin
// both halves of the fix: the loader rejects the rule with a diagnostic, and a
// rule that never passed through the loader is skipped instead of compiled.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseRulesDocumentRejectsInvalidUserRegex(t *testing.T) {
	doc := []byte(`rules:
  - name: broken-regex
    severity: warning
    category: custom
    patterns: ["[unclosed"]
    pattern_type: regex
    message: never fires
  - name: valid-regex
    severity: warning
    category: custom
    patterns: ["domain\\s*="]
    pattern_type: regex
    message: fires
`)

	infos, diags := parseRulesDocument(doc, "rules.yaml")

	if len(infos) != 1 || infos[0].Rule.Name != "valid-regex" {
		t.Fatalf("only the compilable rule may load, got %+v", infos)
	}
	found := false
	for _, d := range diags {
		if strings.Contains(d.Message, "broken-regex") && strings.Contains(d.Message, "invalid regular expression") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected a diagnostic naming the invalid regex, got %+v", diags)
	}
}

// A rule built by hand, not through the loader, must not take the process down
// either: the scan drops it before compiling anything.
func TestApplyAnalysisRulesSkipsInvalidRegexInsteadOfPanicking(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "sssd.conf"), []byte("[sssd]\nservices = nss, pam\ndomains = example.test\n"), 0o644); err != nil {
		t.Fatalf("cannot write the fixture: %v", err)
	}

	var report ReportData
	applyAnalysisRules(dir, &report, []AnalysisRule{{
		Name:        "broken",
		Severity:    "warning",
		Category:    "custom",
		Patterns:    []string{"["},
		PatternType: "regex",
		Message:     "must not fire",
	}})

	if len(report.ConfigFindings) != 0 {
		t.Fatalf("an invalid regex must produce no finding, got %+v", report.ConfigFindings)
	}
}

// The valid rule in the same document still runs: skipping the broken one must
// not shift the pattern indexes of the others.
func TestApplyAnalysisRulesKeepsTheCompilableRules(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "sssd.conf"), []byte("[sssd]\nservices = nss, pam\n"), 0o644); err != nil {
		t.Fatalf("cannot write the fixture: %v", err)
	}

	var report ReportData
	applyAnalysisRules(dir, &report, []AnalysisRule{
		{
			Name:        "broken",
			Severity:    "warning",
			Category:    "custom",
			Patterns:    []string{"[", "also["},
			PatternType: "regex",
			Message:     "must not fire",
		},
		{
			Name:        "good",
			Severity:    "warning",
			Category:    "custom",
			Patterns:    []string{"services\\s*=\\s*nss"},
			PatternType: "regex",
			Message:     "the compiled rule still fires",
		},
	})

	if len(report.ConfigFindings) != 1 || report.ConfigFindings[0].RuleID != "rule:good" {
		t.Fatalf("expected the compilable rule to fire once, got %+v", report.ConfigFindings)
	}
}
