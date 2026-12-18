package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeNextStepsFile(t *testing.T, dir, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, NextStepsFileName), []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", NextStepsFileName, err)
	}
}

// A YAML entry adds a rule and overrides a built-in one; placeholders are
// substituted through the same path as the built-in catalog.
func TestNextStepsYAMLAddsAndOverridesCatalog(t *testing.T) {
	root := t.TempDir()
	setUserDefinitionsRoot(t, root)
	setSystemDefinitionsRoot(t, t.TempDir())
	writeNextStepsFile(t, root, `next_steps:
  - rule_id: "custom:yaml-rule"
    steps:
      - title: "Resolve the domain"
        command: "resolvectl query <domain>"
        risk: "read-only"
        expected: "the domain resolves"
  - rule_id: "log:sssd-conf-permissions"
    steps:
      - title: "Custom permissions check"
        command: "stat /etc/sssd/sssd.conf"
        risk: "read-only"
        expected: "root:root 600"
`)

	r := &ReportData{
		AdDomain: "corp.test",
		ConfigFindings: []ConfigFinding{
			{RuleID: "custom:yaml-rule"},
			{RuleID: "log:sssd-conf-permissions"},
			{RuleID: "not-in-any-catalog"},
		},
	}
	attachNextSteps(r)
	if len(r.Diagnostics) != 0 {
		t.Fatalf("valid next_steps file produced diagnostics: %+v", r.Diagnostics)
	}

	custom := r.ConfigFindings[0].NextSteps
	if len(custom) != 1 || custom[0].Command != "resolvectl query corp.test" {
		t.Errorf("custom YAML entry = %+v, want command with the report domain", custom)
	}
	override := r.ConfigFindings[1].NextSteps
	if len(override) != 1 || override[0].Title != "Custom permissions check" {
		t.Errorf("built-in rule was not overridden by YAML: %+v", override)
	}
	fallback := r.ConfigFindings[2].NextSteps
	if len(fallback) != len(genericNextSteps) {
		t.Errorf("unknown rule lost the generic fallback: %+v", fallback)
	}
}

// The safe-value check still applies to YAML commands: an unsafe value keeps
// the placeholder instead of entering the shell command.
func TestNextStepsYAMLUnsafeValueKeepsPlaceholder(t *testing.T) {
	root := t.TempDir()
	setUserDefinitionsRoot(t, root)
	setSystemDefinitionsRoot(t, t.TempDir())
	writeNextStepsFile(t, root, `next_steps:
  - rule_id: "custom:unsafe"
    steps:
      - title: "Resolve the domain"
        command: "resolvectl query <domain>"
        risk: "read-only"
        expected: "the domain resolves"
`)
	r := &ReportData{
		AdDomain:       "corp.test; reboot",
		ConfigFindings: []ConfigFinding{{RuleID: "custom:unsafe"}},
	}
	attachNextSteps(r)
	steps := r.ConfigFindings[0].NextSteps
	if len(steps) != 1 || steps[0].Command != "resolvectl query <domain>" {
		t.Errorf("unsafe domain reached a YAML next-step command: %+v", steps)
	}
}

// Invalid entries are skipped with diagnostics; a valid built-in entry remains
// in use, and the loader keeps going after a bad entry.
func TestNextStepsYAMLRejectsInvalidEntries(t *testing.T) {
	root := t.TempDir()
	setUserDefinitionsRoot(t, root)
	setSystemDefinitionsRoot(t, t.TempDir())
	writeNextStepsFile(t, root, `next_steps:
  - rule_id: ""
    steps:
      - title: "Missing rule id"
        command: "true"
        risk: "read-only"
        expected: "exit status 0"
  - rule_id: "custom:no-steps"
    steps: []
  - rule_id: "custom:missing-expected"
    steps:
      - title: "No expected output"
        command: "true"
        risk: "read-only"
        expected: ""
  - rule_id: "custom:bad-risk"
    steps:
      - title: "Bad risk"
        command: "true"
        risk: "danger"
        expected: "exit status 0"
  - rule_id: "custom:bad-placeholder"
    steps:
      - title: "Unknown placeholder"
        command: "echo <password>"
        risk: "read-only"
        expected: "the value"
  - rule_id: "log:sssd-conf-permissions"
    steps:
      - title: "Incomplete override"
        command: "stat /etc/sssd/sssd.conf"
        risk: "read-only"
        expected: ""
  - rule_id: "custom:valid"
    steps:
      - title: "Valid entry"
        command: "true"
        risk: "read-only"
        expected: "exit status 0"
`)
	r := &ReportData{ConfigFindings: []ConfigFinding{
		{RuleID: "custom:valid"},
		{RuleID: "custom:bad-risk"},
		{RuleID: "log:sssd-conf-permissions"},
	}}
	attachNextSteps(r)

	if len(r.Diagnostics) != 6 {
		t.Fatalf("diagnostics = %d, want 6: %+v", len(r.Diagnostics), r.Diagnostics)
	}
	for _, d := range r.Diagnostics {
		if d.Line == 0 || !strings.Contains(d.Message, "skipped") {
			t.Errorf("diagnostic lacks line or skip reason: %+v", d)
		}
	}
	if steps := r.ConfigFindings[0].NextSteps; len(steps) != 1 || steps[0].Title != "Valid entry" {
		t.Errorf("valid entry after invalid ones was not loaded: %+v", steps)
	}
	if steps := r.ConfigFindings[1].NextSteps; len(steps) != len(genericNextSteps) {
		t.Errorf("invalid entry did not fall back to generic checks: %+v", steps)
	}
	builtin := r.ConfigFindings[2].NextSteps
	if len(builtin) == 0 || !strings.Contains(builtin[0].Command, "sssd.conf") {
		t.Errorf("invalid override replaced the built-in entry: %+v", builtin)
	}
}

// A malformed document is reported with its line, and the built-in catalog
// still works.
func TestNextStepsYAMLSyntaxErrorIsDiagnostic(t *testing.T) {
	root := t.TempDir()
	setUserDefinitionsRoot(t, root)
	setSystemDefinitionsRoot(t, t.TempDir())
	writeNextStepsFile(t, root, "next_steps:\n  - rule_id: [unclosed\n")

	r := &ReportData{ConfigFindings: []ConfigFinding{{RuleID: "log:sssd-conf-permissions"}}}
	attachNextSteps(r)
	if len(r.Diagnostics) == 0 || r.Diagnostics[0].File == "" {
		t.Fatalf("malformed next_steps file produced no diagnostic: %+v", r.Diagnostics)
	}
	if steps := r.ConfigFindings[0].NextSteps; len(steps) == 0 || !strings.Contains(steps[0].Command, "sssd.conf") {
		t.Errorf("built-in catalog stopped working after a malformed override: %+v", steps)
	}
}

// A missing or wrong top-level list is reported instead of silently loading
// zero entries, like an invalid rules document.
func TestNextStepsYAMLReportsStructuralMistakes(t *testing.T) {
	cases := []struct {
		name    string
		content string
		wantMsg string
	}{
		{
			name:    "header forgotten (top-level sequence)",
			content: "- rule_id: \"custom:x\"\n  steps: []\n",
			wantMsg: "top-level \"next_steps\" list",
		},
		{
			name:    "wrong top-level key",
			content: "steps:\n  - rule_id: \"custom:x\"\n",
			wantMsg: "no top-level \"next_steps\" list found (top-level keys: steps)",
		},
		{
			name:    "next_steps is a mapping",
			content: "next_steps:\n  rule_id: \"custom:x\"\n",
			wantMsg: "the top-level \"next_steps\" value must be a list, found a mapping",
		},
		{
			name:    "entry is a scalar",
			content: "next_steps:\n  - \"just text\"\n",
			wantMsg: "next step entry #1",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			entries, diags := parseNextStepsDocument([]byte(tc.content), "next_steps.yaml")
			if len(entries) != 0 {
				t.Errorf("entries = %+v, want none", entries)
			}
			if len(diags) != 1 || !strings.Contains(diags[0].Message, tc.wantMsg) {
				t.Errorf("diagnostics = %+v, want message containing %q", diags, tc.wantMsg)
			}
		})
	}
}

// Risk is case-insensitive and trimmed, like a rule severity, and an entry
// with the wrong field type reports a readable error instead of a Go type.
func TestNextStepsYAMLNormalizesRiskAndHidesGoTypes(t *testing.T) {
	entries, diags := parseNextStepsDocument([]byte(`next_steps:
  - rule_id: "custom:risk"
    steps:
      - title: "Check"
        command: "true"
        risk: "  READ-ONLY "
        expected: "exit status 0"
`), "next_steps.yaml")
	if len(diags) != 0 {
		t.Fatalf("valid uppercase risk produced diagnostics: %+v", diags)
	}
	if got := entries["custom:risk"][0].Risk; got != "read-only" {
		t.Errorf("normalized risk = %q, want read-only", got)
	}

	_, diags = parseNextStepsDocument([]byte("next_steps:\n  - rule_id: [unclosed\n"), "next_steps.yaml")
	if len(diags) == 0 || strings.Contains(diags[0].Message, "main.") {
		t.Errorf("syntax error leaks a Go type name: %+v", diags)
	}

	_, diags = parseNextStepsDocument([]byte("next_steps:\n  - rule_id: \"custom:x\"\n    steps: not-a-list\n"), "next_steps.yaml")
	if len(diags) == 0 || strings.Contains(diags[0].Message, "main.") {
		t.Errorf("type error leaks a Go type name: %+v", diags)
	}
}

// The shipped template must parse without diagnostics, so copying it is a
// valid starting point.
func TestShippedNextStepsExampleIsValid(t *testing.T) {
	path := filepath.Join("next_steps", "example.yaml")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("the shipped next_steps template is gone: %v", err)
	}
	if _, diags := parseNextStepsDocument(data, path); len(diags) != 0 {
		t.Errorf("shipped template produced diagnostics: %+v", diags)
	}
}
