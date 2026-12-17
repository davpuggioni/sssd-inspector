// analysis_scoring.go
// Executive-summary engine: aggregates every diagnostic signal produced by
// the analysis pipeline (structured config findings, log errors, problems,
// warnings) into a weighted health score plus a dominant root-cause
// inference. The score is a linear penalty model: each severity class has a
// fixed weight calibrated so that a single critical misconfiguration (e.g. a
// broken krb5_realm) can never be hidden by many benign tuning hints.
package main

import (
	"fmt"
	"strings"
)

// Severity penalties used by computeExecutiveSummary.
const (
	penaltyCritical = 25
	penaltyError    = 12
	penaltyProblem  = 4
	penaltyWarning  = 2
	penaltyLogError = 3
)

// categoryHeadlines maps a dominant finding category to a triage headline
// plus the first remediation command to try.
var categoryHeadlines = map[string]string{
	"krb5_realm":      "Kerberos realm misconfiguration: authentication against AD will fail until the realm is corrected.",
	"join":            "The host appears not to be joined to Active Directory (no default_realm / keytab).",
	"dns":             "DNS resolution does not match the AD domain: service-location (SRV) lookups will fail.",
	"hostname":        "Hostname/FQDN is inconsistent with the AD domain: the join and SPNs are unreliable.",
	"ad_server":       "AD Domain Controller configuration issue: GSSAPI/Kerberos requires hostnames, not IPs.",
	"access":          "Access-control configuration is inconsistent: simple_allow_* rules are being ignored.",
	"ldap_sasl_mech":  "LDAP SASL mechanism is incompatible with the AD provider (GSSAPI required).",
	"ldap_id_mapping": "ID mapping disabled without RFC2307 attributes: logins will fail silently.",
	"case_sensitive":  "case_sensitive = True on an AD domain causes spurious user-not-found errors.",
	"krb5_validate":   "Kerberos ticket validation is disabled: security risk (KDC spoofing).",
	"duplicate":       "Duplicate parameters in sssd.conf make SSSD behaviour order-dependent.",
	"ad_crypto":       "Encryption-type mismatch between AD and the local crypto policy (RC4 issue).",
}

// computeExecutiveSummary aggregates all diagnostic signals of a completed
// analysis into the report summary. It must be called after all findings
// have been collected and deduplicated (i.e. at the end of analyzeData).
func computeExecutiveSummary(r *ReportData) {
	s := &r.Summary

	for _, f := range r.ConfigFindings {
		switch f.Severity {
		case SevCritical:
			s.CriticalCount++
		case SevError:
			s.ErrorCount++
		case SevWarning:
			s.WarningCount++
		}
	}
	s.WarningCount += len(r.Warnings)
	s.ProblemCount = len(r.Problems)
	s.LogErrorCount = len(r.SSSDLogErrors)

	// Weight log-error *categories* into the dominant root-cause so a burst of,
	// say, DNS/SRV failover failures is surfaced as the dominant category, not
	// drowned out by a long tail of config hints.
	logCat := logCategoryHistogram(r)
	weightedLog := make(map[string]int)
	for cat, n := range logCat {
		if sev, ok := logCategorySeverity[cat]; ok {
			weightedLog[cat] = n * sev
		} else {
			weightedLog[cat] = n
		}
	}

	// A config finding is copied into Problems/Warnings as well, so the plain
	// text sections and the report template show it without a second pass. The
	// score must charge it once, or one misconfiguration costs both the finding
	// penalty and the list penalty — a warning finding would cost 2 + 2, and an
	// error finding 12 + 4. Only the entries no finding carries are charged
	// here; the counts keep the length of each list, because that is what the
	// report shows next to it.
	mirrored := make(map[string]bool, len(r.ConfigFindings))
	for _, f := range r.ConfigFindings {
		mirrored[f.Message] = true
	}
	mirroredProblems, mirroredWarnings := 0, 0
	for _, p := range r.Problems {
		if mirrored[p] {
			mirroredProblems++
		}
	}
	for _, w := range r.Warnings {
		if mirrored[w] {
			mirroredWarnings++
		}
	}

	// Weighted linear penalty model, floored at 0.
	logPatterns := chargeableLogErrors(r)
	score := 100
	score -= penaltyCritical * s.CriticalCount
	score -= penaltyError * s.ErrorCount
	score -= penaltyProblem * (s.ProblemCount - mirroredProblems)
	score -= penaltyWarning * (s.WarningCount - mirroredWarnings)
	score -= penaltyLogError * logPatterns
	if score < 0 {
		score = 0
	}
	s.HealthScore = score

	s.TopCategory, s.TopCategoryHits = dominantCategory(r, weightedLog)
	s.Headline = buildHeadline(r, s, weightedLog)
}

// chargeableLogErrors counts the log patterns that still cost points: the ones
// that did not become a finding. A fatal line is charged once, as the critical
// finding it raised, and keeps its row in the log list as the evidence.
func chargeableLogErrors(r *ReportData) int {
	promoted := 0
	for _, f := range r.ConfigFindings {
		if isFatalLogRule(f.RuleID) {
			promoted++
		}
	}
	if promoted > len(r.SSSDLogErrors) {
		promoted = len(r.SSSDLogErrors)
	}
	return len(r.SSSDLogErrors) - promoted
}

// dominantCategory returns the most weighted finding category, breaking ties in
// favour of the higher severity. The weightedLog histogram (from log-error
// categories) is merged into the config-finding weights so the dominant root
// cause reflects both config and symptom signals.
func dominantCategory(r *ReportData, weightedLog map[string]int) (string, int) {
	hits := make(map[string]int)
	weight := make(map[string]int)
	for _, f := range r.ConfigFindings {
		hits[f.Category]++
		switch f.Severity {
		case SevCritical:
			weight[f.Category] += 3
		case SevError:
			weight[f.Category] += 2
		default:
			weight[f.Category]++
		}
	}
	for cat, w := range weightedLog {
		weight[cat] += w
		hits[cat] += w
	}
	// Deterministic tie-break: map iteration order is randomized in Go, so
	// two categories with the same weight used to produce a different
	// TopCategory (and therefore a different headline and graph highlight)
	// from one run to the next — which also made -compare report phantom
	// deltas. Equal weights now resolve to the lexicographically smaller
	// category, so the whole report is reproducible.
	best, bestW := "", -1
	for cat, w := range weight {
		if w > bestW || (w == bestW && cat < best) {
			best, bestW = cat, w
		}
	}
	return best, hits[best]
}

// buildHeadline produces the one-line triage statement shown at the top of
// the report. It prefers an explicit root cause from the category map, then
// falls back to symptom-driven headlines. The optional rootCauseLabel (e.g. from
// a detected sequence) is appended when present to explain the dominant cause.
func buildHeadline(r *ReportData, s *ExecutiveSummary, weightedLog map[string]int) string {
	// A detected sequence finding overrides the generic headline so the triage
	// immediately explains the cause->effect chain. rootCauseHeadline gives
	// the short summary for the categories it knows; anything else (a new
	// emitter, or an unknown category) falls back to the finding message so
	// the headline is never empty.
	for _, f := range r.ConfigFindings {
		if !strings.HasPrefix(f.Message, "[CORRELATED ROOT CAUSE]") {
			continue
		}
		if h, ok := rootCauseHeadline[f.Category]; ok {
			return "[ROOT CAUSE] " + h
		}
		return "[ROOT CAUSE] " + strings.TrimPrefix(f.Message, "[CORRELATED ROOT CAUSE] ")
	}
	if s.CriticalCount > 0 {
		if h, ok := categoryHeadlines[s.TopCategory]; ok {
			return "[CRITICAL] " + h
		}
		return "[CRITICAL] One or more critical AD-integration misconfigurations were detected; authentication is expected to fail."
	}
	if s.ErrorCount > 0 {
		if h, ok := categoryHeadlines[s.TopCategory]; ok {
			return "[ERROR] " + h
		}
		return "[ERROR] Configuration errors detected: review the findings below before deeper log analysis."
	}
	if len(r.Problems) > 0 {
		return "[PROBLEMS] The SSSD service or its environment shows faults; see the problem list for details."
	}
	if s.WarningCount > 0 || len(r.Warnings) > 0 {
		return "[HEALTHY-WITH-HINTS] No blocking misconfiguration detected; tuning and diagnostic hints are listed below."
	}
	return "[HEALTHY] No SSSD/AD misconfiguration or related log errors were detected."
}

// healthScoreClass returns a CSS class for the score badge.
func healthScoreClass(score int) string {
	switch {
	case score >= 80:
		return "success"
	case score >= 50:
		return "warn"
	default:
		return "fail"
	}
}

// summaryLines renders the executive summary for the plain-text report.
func summaryLines(r ReportData) []string {
	s := r.Summary
	lines := []string{
		fmt.Sprintf(" Health Score:        %d/100 (%s)", s.HealthScore, healthScoreClass(s.HealthScore)),
		fmt.Sprintf(" Critical Findings:   %d", s.CriticalCount),
		fmt.Sprintf(" Error Findings:      %d", s.ErrorCount),
		fmt.Sprintf(" Warnings/Hints:      %d", s.WarningCount),
		fmt.Sprintf(" Log Error Patterns:  %d", s.LogErrorCount),
	}
	if s.TopCategory != "" {
		lines = append(lines, fmt.Sprintf(" Dominant Category:   %s (%d findings)", s.TopCategory, s.TopCategoryHits))
	}
	if s.TopPriority != "" {
		lines = append(lines, fmt.Sprintf(" Top Priority:        %s (priority %d)", truncateText(s.TopPriority, 120), s.TopPriorityScore))
	}
	if s.Headline != "" {
		lines = append(lines, " Triage:              "+strings.TrimSpace(s.Headline))
	}
	return lines
}

// logCategorySeverity assigns an ordinal "severity credit" to each coarse log
// category so the dominant root-cause selection weights severe classes higher.
var logCategorySeverity = map[string]int{
	"offline": 3, "krb5": 3, "tls": 3, "keytab": 3, "crypto": 3,
	"dns": 2, "srv": 2, "net": 2, "gpo": 2, "idmap": 2, "access": 2,
	"join": 3,
}

// logCategoryHistogram buckets every detected SSSD log error into its coarse
// category (dns/net/time/...). Used by computeExecutiveSummary to bias the
// dominant-category toward the root cause behind the symptom cluster.
func logCategoryHistogram(r *ReportData) map[string]int {
	out := make(map[string]int)
	for _, e := range r.SSSDLogErrors {
		out[categoryFor(e.Description)]++
	}
	// Temporal-cluster descriptions also carry a category signal.
	for _, c := range r.TemporalClusters {
		out[categoryFor(c.Description)]++
	}
	return out
}
