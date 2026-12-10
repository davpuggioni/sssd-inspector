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
// passes through the scan; one assembled by concatenation would escape it, and
// the two lists below are the only exceptions it knows.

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

// uncoveredRules lists the rules that no scenario expects, each with the reason
// it is not covered. Like the corpus' own known_gaps this is debt on show, not
// a waiver: an entry with no reason fails the test, and so does an entry that
// stopped being true, so the list cannot outlive the gap it describes.
var uncoveredRules = map[string]string{
	// The three log rules fire from the log sweep: they need a timeline the
	// scenarios do not build, because no bundle in the corpus carries the log
	// they read.
	"log:log-error":      "needs an SSSD log error the sweep recognises; no scenario bundle carries one",
	"log:temporal-burst": "needs the same diagnostic line repeated inside the burst window; no scenario bundle carries such a log",
	"log:kb-suggestion":  "needs an unmatched log line close enough to a knowledge-base article; no scenario bundle carries one",

	// The four Samba rules have unit cases but no scenario that makes them
	// fire: all four Samba scenarios pin them in must_not_fire.
	"assessment:winbind:dual-resolution":           "every Samba scenario pins it as silent; no bundle resolves one domain through sss and winbind at once",
	"assessment:idmap:sss-package-missing":         "every Samba scenario pins it as silent; no bundle maps a domain with the sss backend",
	"assessment:winbind:smbd-without-winbind":      "every Samba scenario pins it as silent; every bundle runs smbd and winbind together",
	"assessment:winbind:machine-password-rotation": "every Samba scenario pins it as silent; every bundle syncs the machine account with the system keytab",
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
		if notRules[id] || strings.HasPrefix(id, "sequence:") || corpus[id] || uncoveredRules[id] != "" {
			continue
		}
		t.Errorf("%s (%s): the code can emit this rule but no scenario expects it — add an input that triggers it, or list it in uncoveredRules with the reason",
			id, file)
	}

	// An entry that no longer describes reality hides the next gap: a moved
	// rule would be skipped, a covered one would hide that it is covered.
	for id, reason := range uncoveredRules {
		if strings.TrimSpace(reason) == "" {
			t.Errorf("uncoveredRules[%q] has no reason: an unexplained exemption is a silent waiver", id)
		}
		if _, ok := sources[id]; !ok {
			t.Errorf("uncoveredRules lists %q, which no source emits any more: remove the entry", id)
		}
		if corpus[id] {
			t.Errorf("uncoveredRules lists %q, which a scenario expects now: remove the entry", id)
		}
	}

	t.Logf("%d rule(s) in the sources, %d in the corpus, %d listed as uncovered",
		len(sources), len(corpus), len(uncoveredRules))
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

// corpusRuleIDs collects the rules the scenarios expect to FIRE. A rule named
// only in must_not_fire does not count: the scenario proved that it stays
// quiet, not that it works.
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
	}
	return ids
}
