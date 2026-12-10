// determinism.go
//
// Report output must not depend on Go map iteration order.
//
// Findings, warnings, suggestions and graph nodes are collected while ranging
// over maps, so two runs of the same analysis listed the same items in a
// different order — and the KB suggestions even carried slightly different
// scores, because the TF-IDF and BM25 sums accumulated in map order and float
// addition is not associative. The report could not be diffed across runs, the
// golden corpus was unstable, and the CLI and the GUI could print unequal
// documents for no semantic reason.
//
// Everything here imposes a total order with explicit tie-breakers (two
// elements never compare equal) and runs once, at the end of an analysis, so
// every consumer — CLI, GUI, JSON export, golden corpus — sees the same bytes.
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

// canonicalizeReport sorts every slice the analysis fills from a map, so the
// same input yields the same report whatever order the runtime picks.
func canonicalizeReport(r *ReportData) {
	sort.SliceStable(r.ConfigFindings, func(i, j int) bool {
		a, b := r.ConfigFindings[i], r.ConfigFindings[j]
		if a.Severity != b.Severity {
			return a.Severity > b.Severity // critical first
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
	})

	sort.Strings(r.Problems)
	sort.Strings(r.Warnings)
	sort.Strings(r.HostsIssues)
	sort.Strings(r.MACDenialExamples)

	sort.SliceStable(r.SSSDLogErrors, func(i, j int) bool {
		if r.SSSDLogErrors[i].Description != r.SSSDLogErrors[j].Description {
			return r.SSSDLogErrors[i].Description < r.SSSDLogErrors[j].Description
		}
		return joinStrings(r.SSSDLogErrors[i].Examples) < joinStrings(r.SSSDLogErrors[j].Examples)
	})

	sort.SliceStable(r.MatchedTIDs, func(i, j int) bool {
		a, b := r.MatchedTIDs[i], r.MatchedTIDs[j]
		if a.TIDID != b.TIDID {
			return a.TIDID < b.TIDID
		}
		if a.Title != b.Title {
			return a.Title < b.Title
		}
		if a.URL != b.URL {
			return a.URL < b.URL
		}
		return joinStrings(a.Evidence) < joinStrings(b.Evidence)
	})

	sort.SliceStable(r.Timeline, func(i, j int) bool {
		a, b := r.Timeline[i], r.Timeline[j]
		// Compare the PARSED instants, not the raw strings: the timeline
		// carries the timestamp as the log line spelled it — SSSD native
		// ("2026-10-01 09:00:00"), ISO 8601 ("2026-10-01T09:00:00Z"), syslog
		// ("Oct  1 09:00:00") and the sentinel "Unknown Time" — and sorted as
		// text those interleave wrongly ("Unknown" before a date, "O" after
		// "2", ISO's "T" before a space). normalizeTimestamp is the same
		// parser the timeline builder sorts with, so the two agree.
		ta, tb := normalizeTimestamp(a.Timestamp), normalizeTimestamp(b.Timestamp)
		if ta != tb {
			// An unparseable timestamp sorts last: the row is still shown, but it
			// cannot claim to be the earliest event of the incident.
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

	sort.SliceStable(r.TemporalClusters, func(i, j int) bool {
		a, b := r.TemporalClusters[i], r.TemporalClusters[j]
		if a.EventCount != b.EventCount {
			return a.EventCount > b.EventCount
		}
		if a.Description != b.Description {
			return a.Description < b.Description
		}
		if a.WindowStart != b.WindowStart {
			return a.WindowStart < b.WindowStart
		}
		return a.SampleRawLog < b.SampleRawLog
	})

	sort.SliceStable(r.KBSuggestions, func(i, j int) bool {
		a, b := r.KBSuggestions[i], r.KBSuggestions[j]
		if a.Score != b.Score {
			return a.Score > b.Score
		}
		if a.TIDID != b.TIDID {
			return a.TIDID < b.TIDID
		}
		return a.SampleLine < b.SampleLine
	})

	sort.SliceStable(r.Diagnostics, func(i, j int) bool {
		a, b := r.Diagnostics[i], r.Diagnostics[j]
		if a.File != b.File {
			return a.File < b.File
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		return a.Message < b.Message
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

// joinStrings is a cheap, allocation-light comparison key for string slices.
func joinStrings(values []string) string {
	var b []byte
	for i, v := range values {
		if i > 0 {
			b = append(b, 0)
		}
		b = append(b, v...)
	}
	return string(b)
}
