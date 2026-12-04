// rules_documents_test.go
//
// The data-driven rules are an artefact the repository ships: rules/example.yaml
// is the documented template a user copies. Nothing in the suite looked at the
// shipped directory as a whole — the engine tests build rules in memory — so a
// document that stopped parsing, or two documents declaring the same rule name,
// reached a user before it reached CI.
//
// Two guards, both of which run on every `go test`:
//   - every shipped rules document is validated through the same loader the
//     analysis, the GUI Studio and -validate-rules use;
//   - a rules.yaml dropped into a definition root is discovered, parsed and
//     applied end to end, and the finding reaches the report.
//
// What is deliberately NOT here: an "every declared rule fires on the corpus"
// test. The shipped document is the template and declares `rules: []`, so such
// a test could only skip or verify rules invented inside the test itself.
package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// shippedRulesRoot is the rules directory of the repository, relative to this
// package's directory.
const shippedRulesRoot = "rules"

// TestShippedRuleDocumentsAreValid fails on any diagnostic from the loader:
// a rule that is silently skipped is a detector the user believes is running.
func TestShippedRuleDocumentsAreValid(t *testing.T) {
	if _, err := os.Stat(shippedRulesRoot); err != nil {
		t.Fatalf("the shipped rules directory is gone: %v", err)
	}

	infos, diags := loadRulesAt(shippedRulesRoot)
	for _, diag := range diags {
		t.Errorf("%s: %s (line %d)", diag.File, diag.Message, diag.Line)
	}

	// A rule name must be unique across the whole shipped corpus: two rules
	// with the same name produce findings that cannot be told apart.
	origin := map[string]string{}
	for _, info := range infos {
		if prev, ok := origin[info.Rule.Name]; ok && prev != info.File {
			t.Errorf("rule %q is declared in both %s and %s", info.Rule.Name, prev, info.File)
			continue
		}
		origin[info.Rule.Name] = info.File
		if len(info.Rule.Patterns) == 0 {
			t.Errorf("%s: rule %q has no patterns, so it can never fire", info.File, info.Rule.Name)
		}
		if info.Rule.Message == "" {
			t.Errorf("%s: rule %q has no message, so its finding would be empty", info.File, info.Rule.Name)
		}
	}
	t.Logf("validated %d active rule(s) under %s", len(origin), shippedRulesRoot)
}

// TestDroppedRuleFileIsDiscoveredAndFires is the promise behind the feature:
// drop rules.yaml in a definition root, and the analysis runs it. Every layer
// (candidate paths, parse, compile, match, finding) is exercised, which is the
// part a document-only validation cannot see.
func TestDroppedRuleFileIsDiscoveredAndFires(t *testing.T) {
	root := t.TempDir()

	input := filepath.Join(root, "supportconfig")
	if err := os.MkdirAll(input, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(input, "sssd.conf"),
		[]byte("[domain/example.test]\nid_provider = ad\nkrb5_realm = EXAMPLE.TEST\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	definitions := filepath.Join(root, "definitions")
	if err := os.MkdirAll(definitions, 0o755); err != nil {
		t.Fatal(err)
	}
	document := `rules:
  - name: "guard-ad-provider"
    severity: "critical"
    category: "guard"
    files: ["sssd.conf"]
    message: "guard rule fired"
    patterns: ["id_provider = ad"]
`
	if err := os.WriteFile(filepath.Join(definitions, "rules.yaml"), []byte(document), 0o644); err != nil {
		t.Fatal(err)
	}

	prev := userDefinitionsRoot
	userDefinitionsRoot = func() string { return definitions }
	t.Cleanup(func() { userDefinitionsRoot = prev })

	globalFileCache.Clear()
	rep := analyzeData(context.Background(), input, false, nil)

	if got := countRule(&rep, "rule:guard-ad-provider"); got == 0 {
		t.Fatalf("a rules.yaml in the user definition root was not applied (diagnostics: %+v)", rep.Diagnostics)
	}
	for _, f := range rep.ConfigFindings {
		if f.RuleID == "rule:guard-ad-provider" {
			if f.Severity != SevCritical {
				t.Errorf("finding severity = %v, want critical (the rule declares it)", f.Severity)
			}
			if f.SourcePath == "" {
				t.Error("the finding has no source_path: provenance is lost")
			}
		}
	}
}
