// analysis_priority.go
//
// Triage ranking: two findings with the same severity are not equally urgent.
// A critical access rule confirmed by the API catalog outranks a heuristic
// warning with no evidence. Severity stays dominant so a warning can never jump
// ahead of an error; confidence, blast radius and evidence order findings
// inside the same severity bucket.
package main

const (
	priorityCritical = 70
	priorityError    = 45
	priorityWarning  = 15
)

// confidencePoints rewards findings backed by authoritative sources.
var confidencePoints = map[string]int{
	"api":       10,
	"man":       9,
	"curated":   8,
	"log":       7,
	"heuristic": 3,
}

// blastRadiusPoints rewards categories whose failure stops authentication or
// access for every user, not just one lookup. Only categories that findings
// actually carry are listed.
var blastRadiusPoints = map[string]int{
	"access":     10,
	"join":       10,
	"krb5_realm": 9,
	"keytab":     9,
	"sssd":       9,
	"gpo":        8,
	"ad_server":  7,
	"dns":        7,
	"krb5":       7,
	"tls":        7,
	"crypto":     6,
	"idmap":      6,
	"offline":    6,
}

func basePriority(sev Severity) int {
	switch sev {
	case SevCritical:
		return priorityCritical
	case SevError:
		return priorityError
	default:
		return priorityWarning
	}
}

// priorityScore computes the 0-94 rank of one finding.
func priorityScore(f ConfigFinding) int {
	score := basePriority(f.Severity)
	score += confidencePoints[f.Confidence]
	score += blastRadiusPoints[f.Category]
	if f.SourceLine > 0 {
		score++
	}
	if f.Evidence != "" {
		score += 2
	}
	if f.DocRef != "" {
		score++
	}
	return score
}

// computeTriagePriorities fills Priority on every finding.
func computeTriagePriorities(r *ReportData) {
	for i := range r.ConfigFindings {
		r.ConfigFindings[i].Priority = priorityScore(r.ConfigFindings[i])
	}
}

// recordTopPriority records the first finding after canonicalizeReport has
// ordered the report, so the summary and the visible list cannot disagree.
func recordTopPriority(r *ReportData) {
	top := topRankedFinding(r.ConfigFindings)
	if top == nil {
		return
	}
	r.Summary.TopPriority = top.Message
	r.Summary.TopPriorityScore = top.Priority
}

// topRankedFinding returns the finding the report lists first, or nil.
func topRankedFinding(findings []ConfigFinding) *ConfigFinding {
	if len(findings) == 0 {
		return nil
	}
	top := 0
	for i := 1; i < len(findings); i++ {
		if findingLess(findings[i], findings[top]) {
			top = i
		}
	}
	return &findings[top]
}
