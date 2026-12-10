package main

// rule_coverage_test.go
//
// Every rule the code can emit must be expected by at least one scenario.
//
// The golden scenarios prove what they claim to prove, but they said nothing
// about the rules they never mention: a rule with no scenario behind it left
// the suite green, because no manifest named it. The corpus is the only place
// where a rule meets a real input, so a rule without a scenario rests on unit
// cases — or on nothing.
//
// The scan reads the rule IDs that appear as string literals in the package
// sources. A rule ID reaches its finding as a literal today, so a new rule
// passes through the scan; one assembled by concatenation would escape it.
// Every rule needs a scenario: there is no exception list, so a covered rule is
// covered by the corpus and by nothing else.

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// ruleIDLiteral matches the shape of a rule ID: a lower-case prefix, a colon,
// then the hyphenated name ("log:kb-suggestion", "catalog:unknown-section").
var ruleIDLiteral = regexp.MustCompile(`"([a-z0-9][a-z0-9._-]*:[a-z0-9:._-]+)"`)

// notRules lists the ID-shaped literals that are not rule IDs: examples in
// comments, the key shapes of caches, and the labels the graph gives its nodes.
var notRules = map[string]bool{
	"entity:domain:example.com": true, // an example graph node ID in types.go
	"source:sssd.conf:42":       true, // an example graph source ID in types.go
	"file:line":                 true, // the shape diagnosticLocation prints
	"path:sha256":               true, // the key shape of catalogOverrideCache
	"rule:...":                  true, // a comment on the severity of YAML rules
}

// TestEveryRuleHasAScenario fails when the code can emit a rule that no
// scenario expects to fire.
func TestEveryRuleHasAScenario(t *testing.T) {
	sources := sourceRuleIDs(t)
	corpus := corpusRuleIDs(t)
	if len(sources) == 0 || len(corpus) == 0 {
		t.Fatalf("the coverage guard found no rule (%d in the sources, %d in the corpus)", len(sources), len(corpus))
	}

	for id, file := range sources {
		// A timeline finding keeps its evidence in a source key such as
		// "sequence:tls"; the rule it reports is the correlate:* one.
		if notRules[id] || strings.HasPrefix(id, "sequence:") || corpus[id] {
			continue
		}
		t.Errorf("%s (%s): the code can emit this rule but no scenario expects it — add an input that triggers it",
			id, file)
	}

	t.Logf("%d rule(s) in the sources, %d in the corpus", len(sources), len(corpus))
}

// sourceRuleIDs collects the rule IDs that appear as string literals in the
// package's own sources, each with the file it was found in.
//
// The test files are skipped on purpose: a rule named only by a unit test is
// exactly what this guard is about. Sub-packages are skipped too — they supply
// types and helpers, and every rule is written in package main.
func sourceRuleIDs(t *testing.T) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read the package directory: %v", err)
	}
	ids := map[string]string{}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		for _, m := range ruleIDLiteral.FindAllSubmatch(data, -1) {
			id := string(m[1])
			if _, seen := ids[id]; !seen {
				ids[id] = name
			}
		}
	}
	return ids
}

// corpusRuleIDs collects the rules the scenarios expect to FIRE, from both
// sections: a log rule lives in the graph and cannot appear under `findings`.
// A rule named only in must_not_fire does not count: the scenario proved that
// it stays quiet, not that it works.
func corpusRuleIDs(t *testing.T) map[string]bool {
	t.Helper()
	ids := map[string]bool{}
	for _, id := range discoverScenarios(t) {
		exp, err := loadScenarioExpect(filepath.Join(scenariosRoot, id, "expect.yaml"))
		if err != nil {
			t.Fatalf("%v", err)
		}
		for _, f := range exp.Findings {
			ids[f.RuleID] = true
		}
		for _, f := range exp.GraphFindings {
			ids[f.RuleID] = true
		}
	}
	return ids
}
