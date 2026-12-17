// warn_syslog_test.go
//
// rsyslog writes /var/log/warn next to /var/log/messages on SLES, and
// supportconfig stores it as warn.txt. The two files do not hold the same
// lines: warn.txt keeps the warning-level ones, so a bundle can carry the
// clock-skew or preauthentication line of a failed login in warn.txt alone.
// Reading only sssd.txt and messages.txt reported such a host as healthy.
package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sssd-inspector/constants"
)

// warnFixture is one failed AD login as rsyslog writes it into warn.txt.
const warnFixture = `2026-09-18T09:59:57.100000+00:00 testhost01 sssd[be[example.test]][2210]: krb5_auth: Clock skew too great
2026-09-18T09:59:58.100000+00:00 testhost01 sssd[be[example.test]][2210]: krb5_auth: Preauthentication failed
`

// writeWarnBundle writes warn.txt, and nothing else, into a temporary bundle.
func writeWarnBundle(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, constants.WarnTXT), []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", constants.WarnTXT, err)
	}
	return dir
}

// TestWarnTXTIsInEveryFileList: the extraction filter, the scanned log set and
// the default file set of a rule must all name the file.
func TestWarnTXTIsInEveryFileList(t *testing.T) {
	if !isRelevantFile(constants.WarnTXT) {
		t.Fatalf("%s is not a relevant file, so extraction drops it", constants.WarnTXT)
	}
	for name, files := range map[string][]string{
		"SupportconfigLogFiles": constants.SupportconfigLogFiles(),
		"RelevantFiles":         constants.RelevantFiles(),
		"defaultRuleFiles":      defaultRuleFiles,
	} {
		found := false
		for _, file := range files {
			if file == constants.WarnTXT {
				found = true
			}
		}
		if !found {
			t.Errorf("%s does not name %s", name, constants.WarnTXT)
		}
	}
}

// TestWarnTXTFeedsErrorsAndTimeline: a bundle with only warn.txt must still
// produce the findings and the timeline rows with their syslog timestamps.
func TestWarnTXTFeedsErrorsAndTimeline(t *testing.T) {
	dir := writeWarnBundle(t, warnFixture)
	result := performSinglePassScan(dir, "AppArmor", nil)

	const clockSkew = "Kerberos: Clock skew too great (Time synchronization failure with DC)"
	foundError := false
	for _, entry := range result.SSSDLogErrors {
		if entry.Description == clockSkew {
			foundError = true
		}
	}
	if !foundError {
		t.Fatalf("the syslog line in warn.txt did not reach the log errors: %+v", result.SSSDLogErrors)
	}

	foundTimeline := false
	for _, ev := range result.Timeline {
		if ev.Message == clockSkew && strings.HasPrefix(ev.Timestamp, "2026-09-18T09:59:57") {
			foundTimeline = true
		}
	}
	if !foundTimeline {
		t.Fatalf("no timeline row carries the warn.txt timestamp: %+v", result.Timeline)
	}
}

// TestSyslogLineInTwoFilesCountsOnce: supportconfig stores /var/log/messages
// and /var/log/warn, and rsyslog writes a warning line to both. The copy is one
// event and must not count again. The same line repeated inside one file is a
// second event: a retry loop writes it again.
func TestSyslogLineInTwoFilesCountsOnce(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{
		constants.MessagesTXT: warnFixture + warnFixture,
		constants.WarnTXT:     warnFixture,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	result := performSinglePassScan(dir, "AppArmor", nil)

	if len(result.Timeline) == 0 {
		t.Fatal("no timeline row from the same lines in two files")
	}
	for _, ev := range result.Timeline {
		if ev.Occurrences != 2 {
			t.Errorf("%q: %d occurrences, want 2 (two inside messages.txt, the warn.txt copy dropped): %s",
				ev.Message, ev.Occurrences, ev.RawLog)
		}
	}
}
