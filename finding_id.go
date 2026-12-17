// finding_id.go
//
// A ticket system needs one code per finding that survives a re-run of the same
// supportconfig. The message is not that code: it gets reworded, the line number
// moves with every edit, and two files can carry the same text. The code is
// built from what identifies the fault instead — its category, the file it comes
// from, the key inside that file and the message — so the same fault on the same
// host keeps one code across runs, and two files with the same sentence get two.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// findingCodeBytes is how much of the hash the code keeps: 8 bytes, printed as
// 16 hex characters.
const findingCodeBytes = 8

// normalizeFindingMessage collapses whitespace so a re-wrapped message keeps
// the same code.
func normalizeFindingMessage(message string) string {
	return strings.Join(strings.Fields(message), " ")
}

// findingCode returns the stable code of one finding.
//
// Severity and line number are left out on purpose: a finding that becomes an
// error is still the same item in the ticket, and an edit above it moves the
// line without moving the fault.
func findingCode(f ConfigFinding) string {
	sum := sha256.Sum256([]byte(strings.Join([]string{
		strings.TrimSpace(f.Category),
		strings.TrimSpace(f.SourcePath),
		strings.TrimSpace(f.SourceKey),
		normalizeFindingMessage(f.Message),
	}, "\x00")))
	return hex.EncodeToString(sum[:findingCodeBytes])
}

// assignFindingIDs sets FindingID on every finding of the report.
func assignFindingIDs(r *ReportData) {
	for i := range r.ConfigFindings {
		r.ConfigFindings[i].FindingID = findingCode(r.ConfigFindings[i])
	}
}

// compareFindingKey is the differential key of a finding: the category and
// message a reader sees, plus the stable finding ID that decides whether two
// runs carry the same finding.
func compareFindingKey(f ConfigFinding) string {
	id := f.FindingID
	if id == "" {
		id = findingCode(f)
	}
	return f.Category + "||" + f.Message + "||" + id
}
