package main

// redundancy_guard_test.go
//
// One defect, one finding. The corpus is where double reporting shows up, and
// it is invisible to the other guards: every rule_id matches, every count is
// honest, and the report still says the same thing twice — once from a config
// rule and once from the correlation lane, at two different severities.
//
// expect.yaml carries a known_redundancies list for exactly this. It was parsed
// and never read, so the debt it was meant to track could grow unnoticed. This
// guard reads it: a scenario that reports one defect twice fails unless the
// duplicate rule is listed there with a reason.
//
// Two shapes count as the same defect:
//   - the same rule, the same place, the same message (a finding emitted twice);
//   - two different rules pointing at the same source line.

import (
	"path/filepath"
	"testing"
)

// TestScenariosReportEachDefectOnce walks every scenario and checks both
// shapes. A rule named in known_redundancies is tolerated, not hidden: the
// suite prints what it tolerated, so the list stays visible in the log.
func TestScenariosReportEachDefectOnce(t *testing.T) {
	scenarios := discoverScenarios(t)
	for _, id := range scenarios {
		t.Run(id, func(t *testing.T) {
			exp, err := loadScenarioExpect(filepath.Join(scenariosRoot, id, "expect.yaml"))
			if err != nil {
				t.Fatalf("%v", err)
			}
			tolerated := map[string]bool{}
			for _, gap := range exp.KnownRedundancies {
				tolerated[gap.RuleID] = true
				t.Logf("tolerated redundancy: %s — %s", gap.RuleID, gap.Reason)
			}

			rep := runScenario(t, id)

			// Shape 1: the same finding twice.
			type identity struct {
				rule, path, key, message string
				line                     int
			}
			seen := map[identity]bool{}
			for _, f := range rep.ConfigFindings {
				finding := identity{f.RuleID, f.SourcePath, f.SourceKey, f.Message, f.SourceLine}
				if seen[finding] && !tolerated[f.RuleID] {
					t.Errorf("%s is reported twice for %s.%s", f.RuleID, f.SourcePath, f.SourceKey)
				}
				seen[finding] = true
			}

			// Shape 2: two rules on one source line.
			owners := map[string][]string{}
			for _, f := range rep.ConfigFindings {
				if f.SourceKey == "" {
					continue
				}
				place := f.SourcePath + "|" + f.SourceKey
				owners[place] = append(owners[place], f.RuleID)
			}
			for place, rules := range owners {
				if len(rules) < 2 {
					continue
				}
				allTolerated := true
				for _, rule := range rules {
					if !tolerated[rule] {
						allTolerated = false
					}
				}
				if !allTolerated {
					t.Errorf("%s is reported by %v — one defect, one finding (list the duplicate in known_redundancies with a reason)", place, rules)
				}
			}
		})
	}
}
