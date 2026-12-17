// determinism.go
//
// The report is a document a support engineer diffs between two runs and
// attaches to a case: its bytes must depend on the input, not on the order in
// which Go happened to walk a map.
//
// Most lists are appended in a fixed order already, but not all: the catalog
// validation collects config findings while ranging the parsed sections and
// options, so `catalog-typo` used to report the same findings in a different
// order on every run (and the comparison lists are built by ranging two maps).
// This file is the single place that fixes the order, applied once at the end
// of the analysis (see finalizeReport), so the CLI, the GUI, the JSON export
// and the golden corpus all see the same bytes.
//
// Every comparator ends with a tie-breaker: two distinct elements never compare
// equal, so the order does not fall back on the input order either.
package main

import "sort"

// sortedMapKeys returns the keys of m in ascending order: the deterministic
// iteration primitive for anything that sums or accumulates while ranging.
func sortedMapKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// findingLess orders findings: severity first, then triage priority, then the
// fields that identify the finding.
func findingLess(a, b ConfigFinding) bool {
	if a.Severity != b.Severity {
		return a.Severity > b.Severity
	}
	if a.Priority != b.Priority {
		return a.Priority > b.Priority
	}
	if a.Category != b.Category {
		return a.Category < b.Category
	}
	if a.Message != b.Message {
		return a.Message < b.Message
	}
	if a.SourcePath != b.SourcePath {
		return a.SourcePath < b.SourcePath
	}
	if a.SourceLine != b.SourceLine {
		return a.SourceLine < b.SourceLine
	}
	if a.SourceKey != b.SourceKey {
		return a.SourceKey < b.SourceKey
	}
	return a.RuleID < b.RuleID
}

// canonicalizeReport imposes the order on the lists that are collected from
// maps. Lists whose producer is sequential and whose order carries meaning
// (problems, warnings, suggestions, matched articles) are left as they are.
func canonicalizeReport(r *ReportData) {
	sort.SliceStable(r.ConfigFindings, func(i, j int) bool {
		return findingLess(r.ConfigFindings[i], r.ConfigFindings[j])
	})

	// Problems and Warnings are deliberately NOT sorted: their order is the
	// analysis order, and that order is the priority. Each phase appends its
	// findings, the structural ones first (missing keytab, no time sync, no
	// nameservers, PAM without pam_sss) and the correlated root causes last, as
	// a chain ("DNS/SRV failed -> host resolve failed -> LDAP connect failed ->
	// backend offline"). Alphabetical order buries those chains under the
	// "[" prefix and separates the two lines of one sequence. The producers are
	// sequential (the single-pass scan has no goroutines), so the order is the
	// same on every run — checked by TestAnalysisProducesTheSameBytesTwice.

	// The timeline keeps the timestamp as the log line spelled it — SSSD native
	// ("2026-10-01 09:00:00"), ISO 8601 ("2026-10-01T09:00:00Z"), syslog
	// ("Oct  1 09:00:00") and the sentinel "Unknown Time" — so the order comes
	// from the parsed instant, not from the text: sorted as text, "Unknown"
	// would come first, ISO's "T" before a space and syslog's "O" after "2".
	// normalizeTimestamp is the parser the timeline builder uses too.
	sort.SliceStable(r.Timeline, func(i, j int) bool {
		a, b := r.Timeline[i], r.Timeline[j]
		ta, tb := normalizeTimestamp(a.Timestamp), normalizeTimestamp(b.Timestamp)
		if ta != tb {
			// A row without a parsable stamp sorts last: it is still shown, but
			// it cannot claim to be the earliest event of the incident.
			if ta == "" {
				return false
			}
			if tb == "" {
				return true
			}
			return ta < tb
		}
		if a.Message != b.Message {
			return a.Message < b.Message
		}
		if a.RawLog != b.RawLog {
			return a.RawLog < b.RawLog
		}
		return a.Occurrences < b.Occurrences
	})

	canonicalizeGraph(&r.Graph)
}

// canonicalizeGraph orders the graph by ID (edges by endpoints), so the
// renderer draws the same picture twice and the JSON bytes match.
func canonicalizeGraph(g *CorrelationGraph) {
	sort.SliceStable(g.Entities, func(i, j int) bool { return g.Entities[i].ID < g.Entities[j].ID })
	sort.SliceStable(g.Findings, func(i, j int) bool { return g.Findings[i].ID < g.Findings[j].ID })
	sort.SliceStable(g.Sources, func(i, j int) bool { return g.Sources[i].ID < g.Sources[j].ID })
	sort.SliceStable(g.Edges, func(i, j int) bool {
		a, b := g.Edges[i], g.Edges[j]
		if a.From != b.From {
			return a.From < b.From
		}
		if a.To != b.To {
			return a.To < b.To
		}
		return a.Kind < b.Kind
	})
}

// canonicalizeComparison orders the differential key lists, which are built by
// ranging over two maps.
func canonicalizeComparison(c *ComparisonReport) {
	sort.Strings(c.Common)
	sort.Strings(c.OnlyInA)
	sort.Strings(c.OnlyInB)
}
