// syslog_daemons_test.go
//
// gssproxy and sssd_kcm write to the syslog, not to /var/log/sssd, and no SSSD
// log line carries them. A failure there explains a service that breaks while a
// normal login still works, so it has to reach the report from the syslog.
package main

import (
	"strings"
	"testing"
)

const (
	gssproxyFailureLine = `2026-09-18T10:01:00.100000+00:00 testhost01 gssproxy[812]: gp_creds.c:108: gp_creds_acquire: Client [nfs/testhost01.example.test@EXAMPLE.TEST] does not have a valid credential cache`
	kcmFailureLine      = `2026-09-18T10:01:05.100000+00:00 testhost01 sssd_kcm[901]: Failed to add ccache to the database`
	gssproxyStartLine   = `2026-09-18T10:01:00.100000+00:00 testhost01 gssproxy[812]: gssproxy version 0.8.4 starting`
	kcmStartLine        = `2026-09-18T10:01:00.100000+00:00 testhost01 sssd_kcm[901]: KCM server started`
)

// hasLogErrorPrefix reports whether a diagnostic row starts with this prefix.
func hasLogErrorPrefix(result *SinglePassResult, prefix string) bool {
	for _, entry := range result.SSSDLogErrors {
		if strings.HasPrefix(entry.Description, prefix) {
			return true
		}
	}
	return false
}

// TestGssproxyFailureBecomesAReportRow: a gssproxy line naming only the daemon
// and the failure must produce a diagnostic row and a timeline row.
func TestGssproxyFailureBecomesAReportRow(t *testing.T) {
	result := performSinglePassScan(writeWarnBundle(t, gssproxyFailureLine), "AppArmor", nil)

	if !hasLogErrorPrefix(result, "GSSAPI Proxy Failure") {
		t.Fatalf("the gssproxy failure reached no diagnostic row: %+v", result.SSSDLogErrors)
	}
	found := false
	for _, ev := range result.Timeline {
		if strings.Contains(ev.RawLog, "does not have a valid credential cache") {
			found = true
		}
	}
	if !found {
		t.Errorf("the gssproxy failure is not on the timeline: %+v", result.Timeline)
	}
}

// TestKCMFailureBecomesAReportRow: same for the KCM daemon.
func TestKCMFailureBecomesAReportRow(t *testing.T) {
	result := performSinglePassScan(writeWarnBundle(t, kcmFailureLine), "AppArmor", nil)

	if !hasLogErrorPrefix(result, "KCM Credential Cache Failure") {
		t.Fatalf("the KCM failure reached no diagnostic row: %+v", result.SSSDLogErrors)
	}
}

// TestDaemonFailureLineIsChargedOnce: when a specific pattern already explains
// the line, the report names that cause and not also the daemon.
func TestDaemonFailureLineIsChargedOnce(t *testing.T) {
	line := `2026-09-18T10:01:10.100000+00:00 testhost01 gssproxy[812]: Preauthentication failed for nfs/testhost01.example.test@EXAMPLE.TEST`
	result := performSinglePassScan(writeWarnBundle(t, line), "AppArmor", nil)

	if len(result.SSSDLogErrors) != 1 {
		t.Fatalf("one line produced %d diagnostic rows: %+v", len(result.SSSDLogErrors), result.SSSDLogErrors)
	}
	if desc := result.SSSDLogErrors[0].Description; strings.HasPrefix(desc, "GSSAPI Proxy Failure") {
		t.Errorf("the daemon row hid the specific cause: %s", desc)
	}
}

// TestDaemonStartLinesAreNotFailures: these daemons log their whole life to the
// syslog. A start line is not a fault, and a report full of them would be noise.
func TestDaemonStartLinesAreNotFailures(t *testing.T) {
	result := performSinglePassScan(writeWarnBundle(t, gssproxyStartLine+"\n"+kcmStartLine+"\n"), "AppArmor", nil)

	if len(result.SSSDLogErrors) != 0 {
		t.Errorf("a daemon start line became a diagnostic row: %+v", result.SSSDLogErrors)
	}
	if len(result.Timeline) != 0 {
		t.Errorf("a daemon start line reached the timeline: %+v", result.Timeline)
	}
}
