package main

import (
	"strings"
	"testing"
)

// TestFatalLogPatternsBecomeCriticalFindings: a line that proves SSSD cannot
// read its config or start must outrank a tuning hint. Each signature yields
// one critical finding with the log line as evidence.
func TestFatalLogPatternsBecomeCriticalFindings(t *testing.T) {
	report := &ReportData{}
	for _, fatal := range fatalLogFindings {
		report.SSSDLogErrors = append(report.SSSDLogErrors, SSSDLogError{
			Description: fatal.description,
			Examples:    []string{"Sep 18 14:20:01 testhost01 sssd[8428]: Can't read config"},
		})
	}

	attachFatalLogFindings(report)

	if len(report.ConfigFindings) != len(fatalLogFindings) {
		t.Fatalf("findings = %d, want one per fatal signature (%d)", len(report.ConfigFindings), len(fatalLogFindings))
	}
	for i, finding := range report.ConfigFindings {
		want := fatalLogFindings[i]
		if finding.Severity != SevCritical {
			t.Errorf("%s severity = %v, want critical", want.ruleID, finding.Severity)
		}
		if finding.RuleID != want.ruleID || finding.Message != want.message {
			t.Errorf("finding %d = %+v, want rule %s and its message", i, finding, want.ruleID)
		}
		if finding.Evidence == "" || finding.Confidence != ConfidenceLog {
			t.Errorf("%s carries no log evidence: %+v", want.ruleID, finding)
		}
	}
}

// The promotion matches the dictionary text, not the log line. A reworded
// pattern would stop the promotion in silence, so every signature must still
// be one of the descriptions buildErrorPatterns produces.
func TestEveryFatalSignatureIsADictionaryPattern(t *testing.T) {
	described := make(map[string]bool)
	for _, description := range buildErrorPatterns("AppArmor") {
		described[description] = true
	}
	for _, fatal := range fatalLogFindings {
		if !described[fatal.description] {
			t.Errorf("%s: %q is not a pattern buildErrorPatterns produces", fatal.ruleID, fatal.description)
		}
	}
}

// TestFatalLogFindingsIgnoreOtherPatterns: the promotion must not turn every
// log pattern into a critical finding.
func TestFatalLogFindingsIgnoreOtherPatterns(t *testing.T) {
	report := &ReportData{SSSDLogErrors: []SSSDLogError{
		{Description: "Kerberos: Preauthentication failed (Bad keytab or password mismatch)", Examples: []string{"Preauthentication failed"}},
	}}
	attachFatalLogFindings(report)
	if len(report.ConfigFindings) != 0 {
		t.Fatalf("findings = %+v, want none for a non-fatal pattern", report.ConfigFindings)
	}
}

// The severity policy must not cap a fatal signature.
func TestEveryFatalSignatureKeepsItsCriticalSeverity(t *testing.T) {
	for _, fatal := range fatalLogFindings {
		if got := catalogSeverity(SevCritical, ConfidenceLog, fatal.ruleID); got != SevCritical {
			t.Errorf("%s: severity = %v, want critical", fatal.ruleID, got)
		}
	}
}

// A fatal pattern is not charged as a log pattern: it is already the critical
// finding it raised. The log row stays in the list.
func TestFatalPatternIsNotChargedAsLogPattern(t *testing.T) {
	r := &ReportData{
		SSSDLogErrors: []SSSDLogError{
			{Description: fatalLogFindings[0].description, Examples: []string{"sssd[8428]: Can't read config: 'File ownership and permissions check failed'"}},
			{Description: "DNS Resolution Error: SRV fallback failed."},
		},
	}
	attachFatalLogFindings(r)
	computeExecutiveSummary(r)

	if r.Summary.LogErrorCount != 2 || len(r.SSSDLogErrors) != 2 {
		t.Errorf("log patterns = %d of %d, want both rows kept", r.Summary.LogErrorCount, len(r.SSSDLogErrors))
	}
	// 100 - 25 for the critical finding - 3 for the other pattern. The finding
	// message copied into Problems is already named by the finding.
	if r.Summary.HealthScore != 72 {
		t.Errorf("health score = %d, want 72", r.Summary.HealthScore)
	}
	if !strings.HasPrefix(r.Summary.Headline, "[CRITICAL]") {
		t.Errorf("headline = %q, want a critical headline", r.Summary.Headline)
	}
}
