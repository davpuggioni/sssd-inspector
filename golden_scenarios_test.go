// golden_scenarios_test.go
//
// The golden-scenario corpus (Percorso A).
//
// Unlike the unit tests, which assert that a function does what its author
// believed, these scenarios assert that the ANALYSIS reports what a human says
// is actually wrong with a host. That makes the false-positive rate measurable
// — the number that decides whether a support engineer trusts the tool — and it
// catches the class of bug unit tests structurally cannot: a detector that
// fires when it should not, or stops firing on a real-shaped configuration.
//
// Authoring workflow:
//
//  1. create testdata/scenarios/<id>/input/ with the supportconfig-shaped files
//     of a host you actually diagnosed, injecting ONE known defect;
//  2. go test -run TestGoldenScenarios -update-golden
//  3. REVIEW THE DIFF. This step is the real work: you are deciding whether
//     each reported finding is genuinely justified. Blindly accepting the
//     generated manifest would encode today's bugs as "expected".
//
// Run with -v to print the corpus-wide precision/recall table.
package main

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// goldenUpdateFlag implements -update-golden[=<scenario>].
//
// The bare form regenerates every manifest; the valued form regenerates one.
// That distinction matters because the manifest holds hand-written ground
// truth (title, notes, must_not_fire): rewriting all 48 files to review the one
// scenario you are working on is how an intended change hides inside noise.
// It implements IsBoolFlag so `-update-golden` keeps working with no value.
type goldenUpdateFlag struct {
	enabled bool
	slug    string
}

func (f *goldenUpdateFlag) String() string {
	if f == nil || !f.enabled {
		return "false"
	}
	if f.slug == "" {
		return "true"
	}
	return f.slug
}

// IsBoolFlag makes the bare `-update-golden` form valid.
func (f *goldenUpdateFlag) IsBoolFlag() bool { return true }

func (f *goldenUpdateFlag) Set(value string) error {
	switch value {
	case "true", "":
		f.enabled, f.slug = true, ""
	case "false":
		f.enabled, f.slug = false, ""
	default:
		f.enabled, f.slug = true, value
	}
	return nil
}

// wants reports whether the manifest of this scenario must be regenerated.
func (f *goldenUpdateFlag) wants(id string) bool {
	return f != nil && f.enabled && (f.slug == "" || f.slug == id)
}

var updateGolden = &goldenUpdateFlag{}

func init() {
	flag.Var(updateGolden, "update-golden",
		"regenerate the generated sections of a scenario's expect.yaml; -update-golden=<id> regenerates only that scenario")
}

// scenariosRoot is where the corpus lives.
const scenariosRoot = "testdata/scenarios"

// discoverScenarios takes testing.TB so the benchmarks measure the same corpus
// the golden test uses instead of a copy of the list.
func discoverScenarios(t testing.TB) []string {
	t.Helper()
	entries, err := os.ReadDir(scenariosRoot)
	if err != nil {
		t.Fatalf("no scenario corpus at %s: %v", scenariosRoot, err)
	}
	var dirs []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if _, err := os.Stat(filepath.Join(scenariosRoot, e.Name(), "expect.yaml")); err != nil {
			continue
		}
		dirs = append(dirs, e.Name())
	}
	sort.Strings(dirs)
	if len(dirs) == 0 {
		t.Fatalf("no scenarios found under %s", scenariosRoot)
	}
	return dirs
}

// runScenario analyses one scenario input and returns the report.
func runScenario(t *testing.T, id string) ReportData {
	t.Helper()
	input := filepath.Join(scenariosRoot, id, "input")
	if _, err := os.Stat(input); err != nil {
		t.Fatalf("scenario %s has no input/ directory: %v", id, err)
	}
	globalFileCache.Clear()
	return analyzeData(context.Background(), input, false, nil)
}

// renderGolden rewrites the generated sections from the actual report, keeping
// the hand-written parts (title, notes, must_not_fire, known_gaps,
// known_redundancies) and any severity the author already pinned deliberately.
func renderGolden(exp *ScenarioExpect, rep *ReportData) *ScenarioExpect {
	prior := map[string]string{}
	for _, f := range exp.Findings {
		prior[f.RuleID] = f.Severity
	}
	counts := map[string]int{}
	for i := range rep.ConfigFindings {
		counts[rep.ConfigFindings[i].RuleID]++
	}
	var order []string
	for id := range counts {
		order = append(order, id)
	}
	sort.Strings(order)

	out := &ScenarioExpect{
		ID:                exp.ID,
		Title:             exp.Title,
		Notes:             exp.Notes,
		Problems:          exp.Problems,
		Warnings:          exp.Warnings,
		MustNotFire:       exp.MustNotFire,
		KnownGaps:         exp.KnownGaps,
		KnownRedundancies: exp.KnownRedundancies,
	}
	for _, id := range order {
		sev := ""
		for i := range rep.ConfigFindings {
			if rep.ConfigFindings[i].RuleID == id {
				sev = severityName(rep.ConfigFindings[i].Severity)
				break
			}
		}
		if p, ok := prior[id]; ok && p != "" {
			sev = p
		}
		out.Findings = append(out.Findings, ExpectedFinding{
			RuleID: id, Severity: sev, MinCount: counts[id],
		})
	}
	// The rules the graph alone carries: a config finding is already in the
	// findings section, and repeating it here would not add a check.
	configRule := make(map[string]bool, len(out.Findings))
	for _, f := range out.Findings {
		configRule[f.RuleID] = true
	}
	graphCounts := map[string]int{}
	graphSev := map[string]Severity{}
	for i := range rep.Graph.Findings {
		f := &rep.Graph.Findings[i]
		if f.RuleID == "" || configRule[f.RuleID] {
			continue
		}
		graphCounts[f.RuleID]++
		if cur, ok := graphSev[f.RuleID]; !ok || f.Severity > cur {
			graphSev[f.RuleID] = f.Severity
		}
	}
	var graphOrder []string
	for id := range graphCounts {
		graphOrder = append(graphOrder, id)
	}
	sort.Strings(graphOrder)
	for _, id := range graphOrder {
		out.GraphFindings = append(out.GraphFindings, ExpectedFinding{
			RuleID: id, Severity: severityName(graphSev[id]), MinCount: graphCounts[id],
		})
	}

	out.GraphNodeKinds, out.GraphEdgeShapes = graphFingerprint(rep.Graph)
	return out
}

// writeScenarioExpect writes the regenerated manifest, and reports whether the
// file changed.
//
// Two guards run before the write:
//   - the marshalled manifest must parse back into exactly the value being
//     written, so a field the encoder drops cannot erase ground truth from the
//     corpus without anyone noticing;
//   - an unchanged manifest is not rewritten at all, so `-update-golden` on a
//     clean corpus leaves every file byte-identical (a no-op you can verify
//     instead of a 48-file diff you have to read).
func writeScenarioExpect(path string, rendered *ScenarioExpect) (bool, error) {
	// The corpus' own 2-space indentation: yaml.Marshal defaults to 4 for
	// nested sequences and would reformat every file it touches.
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(rendered); err != nil {
		return false, err
	}
	if err := enc.Close(); err != nil {
		return false, err
	}
	data := buf.Bytes()
	var back ScenarioExpect
	if err := yaml.Unmarshal(data, &back); err != nil {
		return false, fmt.Errorf("regenerated manifest for %q does not parse back: %w", rendered.ID, err)
	}
	if !reflect.DeepEqual(&back, rendered) {
		return false, fmt.Errorf("regenerated manifest for %q loses information on a round-trip (refusing to write it)", rendered.ID)
	}
	current, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}
	if bytes.Equal(current, data) {
		return false, nil
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return false, err
	}
	return true, nil
}

// scenarioScore accumulates the corpus-wide confusion counts.
//
// Counting is per EXPECTATION, not per finding instance: a per-domain rule that
// legitimately fires three times is one expectation, not two false positives.
// A false positive is a whole RULE the scenario never asked for, which is the
// failure that actually erodes trust.
type scenarioScore struct {
	tp, fp, fn int
	byKind     map[string]int
	gaps       []string
	debt       []string
}

func newScenarioScore() *scenarioScore {
	return &scenarioScore{byKind: map[string]int{}}
}

func (s *scenarioScore) add(m scenarioMismatch) {
	s.byKind[m.Kind]++
	switch m.Kind {
	case "false_positive", "forbidden_fired", "contract_violation":
		s.fp++
	case "false_negative":
		s.fn++
	}
}

func (s *scenarioScore) precision() float64 {
	if s.tp+s.fp == 0 {
		return 1
	}
	return float64(s.tp) / float64(s.tp+s.fp)
}

func (s *scenarioScore) recall() float64 {
	if s.tp+s.fn == 0 {
		return 1
	}
	return float64(s.tp) / float64(s.tp+s.fn)
}

// countSatisfied returns how many expectation entries the report meets.
func countSatisfied(exp *ScenarioExpect, rep *ReportData) int {
	n := 0
	for _, f := range exp.Findings {
		want := f.MinCount
		if want == 0 {
			want = 1
		}
		if f.Severity == "" {
			if countRule(rep, f.RuleID) >= want {
				n++
			}
			continue
		}
		if countRuleAt(rep, f.RuleID, scenarioSeverityNames[strings.ToLower(f.Severity)]) >= want {
			n++
		}
	}
	return n
}

func TestGoldenScenarios(t *testing.T) {
	ids := discoverScenarios(t)
	score := newScenarioScore()
	failing := 0
	updated := 0

	if updateGolden.enabled && updateGolden.slug != "" && !slices.Contains(ids, updateGolden.slug) {
		t.Fatalf("no scenario %q under %s (available: %s)",
			updateGolden.slug, scenariosRoot, strings.Join(ids, ", "))
	}
	considered := 0
	for _, id := range ids {
		if updateGolden.wants(id) {
			considered++
		}
	}

	for _, id := range ids {
		id := id
		t.Run(id, func(t *testing.T) {
			if updateGolden.enabled && !updateGolden.wants(id) {
				return
			}
			expectPath := filepath.Join(scenariosRoot, id, "expect.yaml")
			exp, err := loadScenarioExpect(expectPath)
			if err != nil {
				t.Fatalf("%v", err)
			}
			rep := runScenario(t, id)

			if updateGolden.wants(id) {
				changed, err := writeScenarioExpect(expectPath, renderGolden(exp, &rep))
				if err != nil {
					t.Fatalf("%v", err)
				}
				if changed {
					updated++
					t.Logf("rewrote %s — REVIEW THE DIFF before committing", expectPath)
				}
				return
			}

			mismatches := compareScenario(exp, &rep)
			score.tp += countSatisfied(exp, &rep)
			for _, g := range exp.KnownGaps {
				score.gaps = append(score.gaps, fmt.Sprintf("%s/%s: %s", id, g.RuleID, g.Reason))
			}

			// A "redundant" mismatch is a rule that fires but only repeats
			// another one. The finding is not wrong, so it must not fail the
			// run: it is surfaced as debt, not as an error.
			var hard, soft []scenarioMismatch
			for _, m := range mismatches {
				if m.Kind == "redundant" {
					soft = append(soft, m)
					continue
				}
				hard = append(hard, m)
			}
			if len(soft) > 0 {
				for _, m := range soft {
					score.debt = append(score.debt, fmt.Sprintf("%s/%s", id, m.Finding))
				}
			}
			if len(hard) == 0 {
				return
			}

			failing++
			var b strings.Builder
			fmt.Fprintf(&b, "scenario %q — %s\n", exp.ID, exp.Title)
			if exp.Notes != "" {
				fmt.Fprintf(&b, "  injected cause: %s\n", exp.Notes)
			}
			for _, m := range hard {
				if m.Finding != "" {
					fmt.Fprintf(&b, "  [%s] %s: %s\n", m.Kind, m.Finding, m.Detail)
				} else {
					fmt.Fprintf(&b, "  [%s] %s\n", m.Kind, m.Detail)
				}
			}
			t.Error(b.String())
			for _, m := range hard {
				score.add(m)
			}
		})
	}

	if updateGolden.enabled {
		t.Logf("update-golden: %d of %d considered manifest(s) rewritten; the rest were already up to date",
			updated, considered)
		return
	}

	t.Logf("scenarios=%d satisfied=%d false_positives=%d false_negatives=%d "+
		"precision=%.3f recall=%.3f",
		len(ids), score.tp, score.fp, score.fn, score.precision(), score.recall())
	for kind, n := range score.byKind {
		t.Logf("  %s: %d", kind, n)
	}
	for _, g := range score.gaps {
		t.Logf("  KNOWN GAP %s", g)
	}
	for _, d := range score.debt {
		t.Logf("  REDUNDANT %s", d)
	}
	if failing > 0 {
		t.Errorf("%d scenario(s) diverged from their ground truth", failing)
	}
	if len(score.gaps) > 0 || len(score.debt) > 0 {
		t.Logf("%d known gap(s) and %d redundancy(ies) tolerated: they are tracked debt, not correctness",
			len(score.gaps), len(score.debt))
	}
}
