// samba_assessment_test.go
//
// Regression tests for the Samba/winbind section: the smb.conf reader, the
// winbind wiring, and the ID-map verdicts against the matching SSSD domain.
package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sssd-inspector/config"
	"sssd-inspector/constants"
)

// sambaSSSDConf is an AD domain with a bounded uid/gid interval, so the Samba
// ranges can be compared with it.
const sambaSSSDConf = `[sssd]
services = nss, pam
domains = example.test

[domain/example.test]
id_provider = ad
ad_domain = example.test
krb5_realm = EXAMPLE.TEST
ldap_id_mapping = true
min_id = 10000
max_id = 60000
`

// sambaWinbindRunning is the systemctl block for a running winbindd.
const sambaWinbindRunning = "#==[ Command ]==#\n# systemctl status winbind.service\n" +
	"● winbind.service - Samba Winbind Daemon\n" +
	"     Loaded: loaded (/usr/lib/systemd/system/winbind.service; enabled)\n" +
	"     Active: active (running) since Wed 2026-09-18 09:50:00 UTC; 13min ago\n"

// writeSambaFixture writes the bundle and clears the file cache, so a previous
// test's reads cannot answer for this directory.
func writeSambaFixture(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	globalFileCache.Clear()
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	return dir
}

// smbConf wraps smb.conf the way supportconfig writes it into samba.txt.
func smbConf(header, extra string) string {
	return "#==[ Configuration File ]===========================#\n" +
		"# /etc/samba/smb.conf\n" +
		"[global]\n" +
		"    workgroup = EXAMPLE\n" +
		"    realm = EXAMPLE.TEST\n" +
		"    " + header + "\n" +
		"    server role = member server\n" +
		extra
}

// sambaFinding returns the finding with the given rule ID, or nil.
func sambaFinding(report ReportData, ruleID string) *ConfigFinding {
	for i := range report.ConfigFindings {
		if report.ConfigFindings[i].RuleID == ruleID {
			return &report.ConfigFindings[i]
		}
	}
	return nil
}

// countSambaFindings counts the findings of this section by rule prefix.
func countSambaFindings(report ReportData) int {
	count := 0
	for _, f := range report.ConfigFindings {
		if strings.HasPrefix(f.RuleID, "assessment:winbind:") || strings.HasPrefix(f.RuleID, "assessment:idmap:") {
			count++
		}
	}
	return count
}

func TestSambaSectionFlagsADivergentIDMapBackend(t *testing.T) {
	dir := writeSambaFixture(t, map[string]string{
		"samba.txt": smbConf("security = ads",
			"    idmap config EXAMPLE : backend = rid\n"+
				"    idmap config EXAMPLE : range = 100000-199999\n"),
		"systemd.txt":   sambaWinbindRunning,
		"rpm.txt":       "samba-winbind-4.19.6-150600.3.1.x86_64\n",
		"nsswitch.conf": "passwd: files sss\ngroup: files sss\n",
	})

	var report ReportData
	analyzeSamba(dir, parseSssdConfig(sambaSSSDConf), &report)

	if report.Samba == nil {
		t.Fatal("the Samba section was not built")
	}
	if report.Samba.Status != sambaConfigured {
		t.Errorf("status = %q, want %q", report.Samba.Status, sambaConfigured)
	}
	if report.Samba.IDMap.Verdict != idMapDivergent {
		t.Fatalf("verdict = %q, want %q (summary: %s)", report.Samba.IDMap.Verdict, idMapDivergent, report.Samba.IDMap.Summary)
	}
	// The header string and the section must agree: the legacy detector reads
	// the Active line on its own line and used to miss this unit.
	if report.WinbindService != "Running" {
		t.Errorf("winbind_service = %q, want Running", report.WinbindService)
	}
	f := sambaFinding(report, "assessment:idmap:backend-divergent")
	if f == nil {
		t.Fatalf("backend-divergent did not fire: %+v", report.ConfigFindings)
	}
	if f.Severity != SevError {
		t.Errorf("severity = %v, want SevError", f.Severity)
	}
	if !strings.Contains(f.Evidence, "sssd.conf") {
		t.Errorf("evidence must name the SSSD interval, got %q", f.Evidence)
	}
}

func TestSambaSectionFlagsAnOverlappingIDMapRange(t *testing.T) {
	dir := writeSambaFixture(t, map[string]string{
		"samba.txt": smbConf("security = ads",
			"    kerberos method = secrets and keytab\n"+
				"    idmap config * : backend = tdb\n"+
				"    idmap config * : range = 3000-7999\n"+
				"    idmap config EXAMPLE : backend = tdb\n"+
				"    idmap config EXAMPLE : range = 15000-30000\n"),
		"systemd.txt":   sambaWinbindRunning,
		"rpm.txt":       "samba-winbind-4.19.6-150600.3.1.x86_64\n",
		"nsswitch.conf": "passwd: files sss\ngroup: files sss\n",
	})

	var report ReportData
	analyzeSamba(dir, parseSssdConfig(sambaSSSDConf), &report)

	if report.Samba == nil {
		t.Fatal("the Samba section was not built")
	}
	if report.Samba.IDMap.Verdict != idMapRangeOverlap {
		t.Fatalf("verdict = %q, want %q (summary: %s)", report.Samba.IDMap.Verdict, idMapRangeOverlap, report.Samba.IDMap.Summary)
	}
	if len(report.Samba.IDMap.Overlaps) != 1 {
		t.Errorf("overlaps = %v, want one", report.Samba.IDMap.Overlaps)
	}
	if f := sambaFinding(report, "assessment:idmap:range-overlap"); f == nil || f.Severity != SevError {
		t.Fatalf("range-overlap did not fire at error severity: %+v", report.ConfigFindings)
	}
	// A tdb range is not judged as a divergent backend: the overlap is the
	// defect the scenario proves.
	if sambaFinding(report, "assessment:idmap:backend-divergent") != nil {
		t.Error("backend-divergent must not fire for a tdb range alone")
	}
}

func TestSambaSectionFlagsDualResolution(t *testing.T) {
	dir := writeSambaFixture(t, map[string]string{
		"nsswitch.conf": "passwd: files sss winbind\ngroup: files sss winbind\n",
		"rpm.txt":       "samba-winbind-4.19.6-150600.3.1.x86_64\n",
	})

	var report ReportData
	analyzeSamba(dir, parseSssdConfig(sambaSSSDConf), &report)

	if report.Samba == nil {
		t.Fatal("winbind in NSS must build the section even without smb.conf")
	}
	if !report.Samba.Winbind.DualResolution {
		t.Fatal("sss and winbind on one nsswitch database is dual resolution")
	}
	if report.Samba.Status != sambaNotCollected {
		t.Errorf("status = %q, want %q", report.Samba.Status, sambaNotCollected)
	}
	if report.Samba.IDMap.Verdict != idMapUnknown {
		t.Errorf("verdict = %q, want %q without smb.conf", report.Samba.IDMap.Verdict, idMapUnknown)
	}
	f := sambaFinding(report, "assessment:winbind:dual-resolution")
	if f == nil || f.Severity != SevError {
		t.Fatalf("dual-resolution did not fire at error severity: %+v", report.ConfigFindings)
	}
}

func TestSambaSectionFlagsAMissingIDMapSSSPackage(t *testing.T) {
	dir := writeSambaFixture(t, map[string]string{
		"samba.txt": smbConf("security = ads",
			"    idmap config EXAMPLE : backend = sss\n"+
				"    idmap config EXAMPLE : range = 200000-2000200000\n"),
		"systemd.txt":   sambaWinbindRunning,
		"rpm.txt":       "samba-winbind-4.19.6-150600.3.1.x86_64\n",
		"nsswitch.conf": "passwd: files sss\ngroup: files sss\n",
	})

	var report ReportData
	analyzeSamba(dir, parseSssdConfig(sambaSSSDConf), &report)

	if report.Samba == nil {
		t.Fatal("the Samba section was not built")
	}
	if report.Samba.IDMap.IDMapSSSPackage != idMapPackageMissing {
		t.Fatalf("idmap_sss package = %q, want %q", report.Samba.IDMap.IDMapSSSPackage, idMapPackageMissing)
	}
	if report.Samba.IDMap.Verdict != idMapUnknown {
		t.Errorf("verdict = %q, want %q: the backend cannot load", report.Samba.IDMap.Verdict, idMapUnknown)
	}
	if f := sambaFinding(report, "assessment:idmap:sss-package-missing"); f == nil || f.Severity != SevError {
		t.Fatalf("sss-package-missing did not fire at error severity: %+v", report.ConfigFindings)
	}
}

func TestSambaSectionFlagsAnUnsyncedMachineAccount(t *testing.T) {
	dir := writeSambaFixture(t, map[string]string{
		"samba.txt": smbConf("security = ads",
			"    idmap config EXAMPLE : backend = sss\n"+
				"    idmap config EXAMPLE : range = 200000-2000200000\n"),
		"systemd.txt":   sambaWinbindRunning,
		"rpm.txt":       "samba-winbind-4.19.6-150600.3.1.x86_64\nsssd-winbind-idmap-2.9.5-150500.4.3.1.x86_64\n",
		"nsswitch.conf": "passwd: files sss\ngroup: files sss\n",
	})

	var report ReportData
	analyzeSamba(dir, parseSssdConfig(sambaSSSDConf), &report)

	if report.Samba == nil {
		t.Fatal("the Samba section was not built")
	}
	if report.Samba.Winbind.MachineAccountSync != machineAccountSyncNone {
		t.Fatalf("machine account sync = %q, want %q", report.Samba.Winbind.MachineAccountSync, machineAccountSyncNone)
	}
	f := sambaFinding(report, "assessment:winbind:machine-password-rotation")
	if f == nil {
		t.Fatalf("machine-password-rotation did not fire: %+v", report.ConfigFindings)
	}
	if f.Severity != SevWarning {
		t.Errorf("severity = %v, want SevWarning", f.Severity)
	}
}

func TestSambaSectionFlagsSMBDWithoutWinbind(t *testing.T) {
	dir := writeSambaFixture(t, map[string]string{
		"samba.txt":     smbConf("security = ads", ""),
		"rpm.txt":       "samba-4.19.6-150600.3.1.x86_64\n",
		"nsswitch.conf": "passwd: files sss\ngroup: files sss\n",
	})

	var report ReportData
	analyzeSamba(dir, parseSssdConfig(sambaSSSDConf), &report)

	f := sambaFinding(report, "assessment:winbind:smbd-without-winbind")
	if f == nil {
		t.Fatalf("smbd-without-winbind did not fire: %+v", report.ConfigFindings)
	}
	if f.Severity != SevWarning {
		t.Errorf("severity = %v, want SevWarning", f.Severity)
	}
}

func TestSambaSectionLeavesAPlainSambaServerAlone(t *testing.T) {
	dir := writeSambaFixture(t, map[string]string{
		"samba.txt": smbConf("security = user", "    [share]\n    path = /srv/share\n"),
		"rpm.txt":   "samba-4.19.6-150600.3.1.x86_64\n",
	})

	var report ReportData
	analyzeSamba(dir, parseSssdConfig(sambaSSSDConf), &report)

	if report.Samba == nil {
		t.Fatal("smb.conf was collected, so the section must exist")
	}
	if report.Samba.Status != sambaNotConfigured {
		t.Errorf("status = %q, want %q", report.Samba.Status, sambaNotConfigured)
	}
	if got := countSambaFindings(report); got != 0 {
		t.Fatalf("a standalone Samba server produced %d Samba findings: %+v", got, report.ConfigFindings)
	}
}

func TestSambaSectionStaysAbsentOnAPureSSSDHost(t *testing.T) {
	dir := writeSambaFixture(t, map[string]string{
		"nsswitch.conf": "passwd: files sss\ngroup: files sss\n",
		"rpm.txt":       "sssd-2.9.5-150500.4.3.1.x86_64\nsssd-ad-2.9.5-150500.4.3.1.x86_64\n",
	})

	var report ReportData
	analyzeSamba(dir, parseSssdConfig(sambaSSSDConf), &report)

	if report.Samba != nil {
		t.Fatalf("a pure SSSD host must not gain the Samba section: %+v", report.Samba)
	}
	if got := countSambaFindings(report); got != 0 {
		t.Fatalf("a pure SSSD host produced %d Samba findings", got)
	}
}

// Without sssd.conf there is no domain to compare with, so no verdict about
// divergence is possible, and the section must not dereference the missing
// domain either.
func TestSambaSectionJudgesAMappingWithoutSSSDConfig(t *testing.T) {
	cases := []struct {
		name    string
		backend string
		verdict string
	}{
		{"backend that allocates its own ids", "rid", idMapUnknown},
		{"backend that reads AD attributes", "ad", idMapUnknown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := writeSambaFixture(t, map[string]string{
				"samba.txt": smbConf("security = ads",
					"    idmap config EXAMPLE : backend = "+tc.backend+"\n"+
						"    idmap config EXAMPLE : range = 100000-199999\n"),
				"systemd.txt": sambaWinbindRunning,
				"rpm.txt":     "samba-winbind-4.19.6-150600.3.1.x86_64\n",
			})

			var report ReportData
			analyzeSamba(dir, nil, &report)

			if report.Samba == nil {
				t.Fatal("the Samba section was not built")
			}
			if report.Samba.IDMap.Verdict != tc.verdict {
				t.Errorf("verdict = %q, want %q (summary: %s)",
					report.Samba.IDMap.Verdict, tc.verdict, report.Samba.IDMap.Summary)
			}
		})
	}
}

// idmap_sss has no algorithm of its own: it asks an SSSD domain. When that
// domain reads the POSIX attributes instead of hashing the SID, the delegation
// has no mapping to rely on, and only the populated attributes keep the users
// resolvable.
func TestSambaSectionFlagsSSSBackendWithoutSSSDMapping(t *testing.T) {
	conf := `[sssd]
services = nss, pam
domains = example.test

[domain/example.test]
id_provider = ad
ad_domain = example.test
krb5_realm = EXAMPLE.TEST
ldap_id_mapping = false
min_id = 10000
max_id = 60000
`
	dir := writeSambaFixture(t, map[string]string{
		"samba.txt": smbConf("security = ads",
			"    idmap config EXAMPLE : backend = sss\n"+
				"    idmap config EXAMPLE : range = 100000-199999\n"),
		"systemd.txt":   sambaWinbindRunning,
		"rpm.txt":       "samba-winbind-4.19.6-150600.3.1.x86_64\nsssd-winbind-idmap-2.10.0-150600.1.1.x86_64\n",
		"nsswitch.conf": "passwd: files sss\ngroup: files sss\n",
	})

	var report ReportData
	analyzeSamba(dir, parseSssdConfig(conf), &report)

	if report.Samba == nil {
		t.Fatal("the Samba section was not built")
	}
	if !report.Samba.IDMap.SSSWithoutMapping {
		t.Errorf("sss_backend_without_mapping = false, want true")
	}
	if report.Samba.IDMap.Verdict != idMapUnknown {
		t.Errorf("verdict = %q, want %q", report.Samba.IDMap.Verdict, idMapUnknown)
	}
	f := sambaFinding(report, "assessment:idmap:sss-backend-without-mapping")
	if f == nil {
		t.Fatalf("sss-backend-without-mapping did not fire: %+v", report.ConfigFindings)
	}
	if f.Severity != SevError {
		t.Errorf("severity = %v, want SevError", f.Severity)
	}
	if !strings.Contains(f.Evidence, "smb.conf") {
		t.Errorf("evidence must name the ranges, got %q", f.Evidence)
	}
}

// idmap_rfc2307 reads uidNumber/gidNumber from the directory, so it is only
// safe when someone populated them. An algorithmic SSSD domain is evidence of
// the opposite, and nothing in the bundle shows the attributes exist.
func TestSambaSectionFlagsRFC2307WithoutPOSIXAttributes(t *testing.T) {
	dir := writeSambaFixture(t, map[string]string{
		"samba.txt": smbConf("security = ads",
			"    idmap config EXAMPLE : backend = rfc2307\n"+
				"    idmap config EXAMPLE : range = 100000-199999\n"+
				"    idmap config EXAMPLE : ldap_search_base = dc=example,dc=test\n"),
		"systemd.txt":   sambaWinbindRunning,
		"rpm.txt":       "samba-winbind-4.19.6-150600.3.1.x86_64\n",
		"nsswitch.conf": "passwd: files sss\ngroup: files sss\n",
	})

	var report ReportData
	analyzeSamba(dir, parseSssdConfig(sambaSSSDConf), &report)

	if report.Samba == nil {
		t.Fatal("the Samba section was not built")
	}
	if !report.Samba.IDMap.RFC2307WithoutAttrs {
		t.Errorf("rfc2307_without_attrs = false, want true")
	}
	if report.Samba.IDMap.Verdict != idMapUnknown {
		t.Errorf("verdict = %q, want %q", report.Samba.IDMap.Verdict, idMapUnknown)
	}
	f := sambaFinding(report, "assessment:idmap:rfc2307-without-attrs")
	if f == nil {
		t.Fatalf("rfc2307-without-attrs did not fire: %+v", report.ConfigFindings)
	}
	if f.Severity != SevError {
		t.Errorf("severity = %v, want SevError", f.Severity)
	}
}

// smb.conf can join a realm that no SSSD domain serves. Comparing it with the
// only AD domain in sssd.conf would judge a stack Samba does not use, and would
// report a divergence the host does not have.
func TestSambaSectionDoesNotCompareAnotherRealm(t *testing.T) {
	dir := writeSambaFixture(t, map[string]string{
		"samba.txt": smbConf("security = ads",
			"    realm = OTHER.TEST\n"+
				"    idmap config EXAMPLE : backend = rid\n"+
				"    idmap config EXAMPLE : range = 100000-199999\n"),
		"systemd.txt":   sambaWinbindRunning,
		"rpm.txt":       "samba-winbind-4.19.6-150600.3.1.x86_64\n",
		"nsswitch.conf": "passwd: files sss\ngroup: files sss\n",
	})

	var report ReportData
	analyzeSamba(dir, parseSssdConfig(sambaSSSDConf), &report)

	if report.Samba == nil {
		t.Fatal("the Samba section was not built")
	}
	if report.Samba.IDMap.SambaBackend != "rid" {
		t.Fatalf("backend = %q, want rid", report.Samba.IDMap.SambaBackend)
	}
	if report.Samba.IDMap.Verdict != idMapUnknown {
		t.Errorf("verdict = %q, want %q (summary: %s)",
			report.Samba.IDMap.Verdict, idMapUnknown, report.Samba.IDMap.Summary)
	}
	if f := sambaFinding(report, "assessment:idmap:backend-divergent"); f != nil {
		t.Errorf("a realm SSSD does not serve must not be reported as divergent: %+v", f)
	}
}

// The AD provider takes its domain name as ad_domain when the option is absent,
// so "[domain/example.test]" with only id_provider = ad joins EXAMPLE.TEST. The
// section was read as "no matching domain" and answered unknown.
func TestSambaSectionUsesTheImplicitAdDomain(t *testing.T) {
	conf := `[sssd]
services = nss, pam
domains = example.test

[domain/example.test]
id_provider = ad
`
	dir := writeSambaFixture(t, map[string]string{
		"samba.txt": smbConf("security = ads",
			"    idmap config EXAMPLE : backend = rid\n"+
				"    idmap config EXAMPLE : range = 100000-199999\n"),
		"systemd.txt":   sambaWinbindRunning,
		"rpm.txt":       "samba-winbind-4.19.6-150600.3.1.x86_64\n",
		"nsswitch.conf": "passwd: files sss\ngroup: files sss\n",
	})

	var report ReportData
	analyzeSamba(dir, parseSssdConfig(conf), &report)

	if report.Samba == nil {
		t.Fatal("the Samba section was not built")
	}
	if report.Samba.IDMap.Verdict != idMapDivergent {
		t.Errorf("verdict = %q, want %q (summary: %s)",
			report.Samba.IDMap.Verdict, idMapDivergent, report.Samba.IDMap.Summary)
	}
}

// Samba allocates 3000000-4000000 for "*" when smb.conf sets no range. A stock
// member server runs that way, so an SSSD interval that reaches into the window
// collides with winbind without a single range line to compare.
func TestSambaSectionFlagsASSSDIntervalOverlappingTheDefaultRange(t *testing.T) {
	conf := `[sssd]
services = nss, pam
domains = example.test

[domain/example.test]
id_provider = ad
ad_domain = example.test
krb5_realm = EXAMPLE.TEST
ldap_id_mapping = false
min_id = 2000000
max_id = 4000000
`
	dir := writeSambaFixture(t, map[string]string{
		"samba.txt": smbConf("security = ads",
			"    idmap config EXAMPLE : backend = ad\n"),
		"systemd.txt":   sambaWinbindRunning,
		"rpm.txt":       "samba-winbind-4.19.6-150600.3.1.x86_64\n",
		"nsswitch.conf": "passwd: files sss\ngroup: files sss\n",
	})

	var report ReportData
	analyzeSamba(dir, parseSssdConfig(conf), &report)

	if report.Samba == nil {
		t.Fatal("the Samba section was not built")
	}
	if report.Samba.IDMap.Verdict != idMapRangeOverlap {
		t.Errorf("verdict = %q, want %q (summary: %s)",
			report.Samba.IDMap.Verdict, idMapRangeOverlap, report.Samba.IDMap.Summary)
	}
	f := sambaFinding(report, "assessment:idmap:range-overlap")
	if f == nil {
		t.Fatalf("the default * range did not overlap: %+v", report.ConfigFindings)
	}
	if !strings.Contains(f.Evidence, "3000000-4000000") {
		t.Errorf("evidence must name the default interval, got %q", f.Evidence)
	}
	// The interval is not in smb.conf: the report must not attribute it to the
	// file, or the engineer looks for a line that does not exist.
	if !strings.Contains(f.Evidence, sambaConfPath+" (default)") {
		t.Errorf("evidence must mark the interval as Samba's default, got %q", f.Evidence)
	}
}

// A range written in smb.conf replaces the default one: the section must not
// compare the host with both.
func TestSambaSectionKeepsAnExplicitDefaultRange(t *testing.T) {
	dir := writeSambaFixture(t, map[string]string{
		"samba.txt": smbConf("security = ads",
			"    idmap config * : backend = tdb\n"+
				"    idmap config * : range = 3000-7999\n"),
		"systemd.txt":   sambaWinbindRunning,
		"rpm.txt":       "samba-winbind-4.19.6-150600.3.1.x86_64\n",
		"nsswitch.conf": "passwd: files sss\ngroup: files sss\n",
	})

	var report ReportData
	analyzeSamba(dir, parseSssdConfig(sambaSSSDConf), &report)

	if report.Samba == nil {
		t.Fatal("the Samba section was not built")
	}
	for _, r := range report.Samba.IDMap.Ranges {
		if r.Minimum == sambaDefaultRangeMin {
			t.Errorf("the default range was added next to the declared one: %+v", r)
		}
	}
}

// The idmap block usually follows the DNS domain, which is not always the
// workgroup: looking the block up by workgroup alone reads a valid
// configuration as "no backend declared".
func TestSambaSectionFindsTheIdmapBlockByRealm(t *testing.T) {
	conf := "#==[ Configuration File ]===========================#\n" +
		"# /etc/samba/smb.conf\n" +
		"[global]\n" +
		"    workgroup = OTHER\n" +
		"    realm = EXAMPLE.TEST\n" +
		"    security = ads\n" +
		"    server role = member server\n" +
		"    kerberos method = secrets and keytab\n" +
		"    idmap config EXAMPLE : backend = rid\n" +
		"    idmap config EXAMPLE : range = 100000-199999\n" +
		"#==[ Next File ]=====================================#\n"
	dir := writeSambaFixture(t, map[string]string{
		"samba.txt":     conf,
		"systemd.txt":   sambaWinbindRunning,
		"rpm.txt":       "samba-winbind-4.19.6-150600.3.1.x86_64\n",
		"nsswitch.conf": "passwd: files sss\ngroup: files sss\n",
	})

	var report ReportData
	analyzeSamba(dir, parseSssdConfig(sambaSSSDConf), &report)

	if report.Samba == nil {
		t.Fatal("the Samba section was not built")
	}
	if report.Samba.IDMap.SambaBackend != "rid" {
		t.Fatalf("backend = %q, want rid from the EXAMPLE block", report.Samba.IDMap.SambaBackend)
	}
	if report.Samba.IDMap.Verdict != idMapDivergent {
		t.Errorf("verdict = %q, want %q", report.Samba.IDMap.Verdict, idMapDivergent)
	}
}

func TestSambaSectionReadsSMBConfFromEtcTxt(t *testing.T) {
	dir := writeSambaFixture(t, map[string]string{
		"etc.txt": smbConf("security = ads",
			"    idmap config EXAMPLE : backend = rid\n"+
				"    idmap config EXAMPLE : range = 100000-199999\n"),
		"systemd.txt": sambaWinbindRunning,
		"rpm.txt":     "samba-winbind-4.19.6-150600.3.1.x86_64\n",
	})

	var report ReportData
	analyzeSamba(dir, parseSssdConfig(sambaSSSDConf), &report)

	if report.Samba == nil || !report.Samba.Collected {
		t.Fatal("smb.conf inside etc.txt was not read")
	}
	if report.Samba.Source != "etc.txt" {
		t.Errorf("source = %q, want etc.txt", report.Samba.Source)
	}
}

func TestSambaTXTIsARelevantFile(t *testing.T) {
	found := false
	for _, name := range constants.RelevantFiles() {
		if name == constants.SambaTXT {
			found = true
		}
	}
	if !found {
		t.Errorf("%s is not in constants.RelevantFiles()", constants.SambaTXT)
	}
	found = false
	for _, name := range config.DefaultConfig().Files.RelevantFiles {
		if name == constants.SambaTXT {
			found = true
		}
	}
	if !found {
		t.Errorf("%s is not in the default config relevant files", constants.SambaTXT)
	}
}

func TestSambaSectionAppearsInTheTextReport(t *testing.T) {
	dir := writeSambaFixture(t, map[string]string{
		"samba.txt":   smbConf("security = ads", ""),
		"systemd.txt": sambaWinbindRunning,
		"rpm.txt":     "samba-winbind-4.19.6-150600.3.1.x86_64\n",
	})

	var report ReportData
	analyzeSamba(dir, parseSssdConfig(sambaSSSDConf), &report)

	text := buildTextReport(report)
	if !strings.Contains(text, "SAMBA / WINBIND IDENTITY STACK") {
		t.Fatal("the TXT report does not name the Samba section")
	}
	if !strings.Contains(text, "ID map verdict:") {
		t.Fatal("the TXT report does not state the ID-map verdict")
	}
	// The section reads like the rest of the report: the stored identifiers
	// stay in the JSON, not in the page the engineer reads.
	for _, label := range []string{"Domain member", "Running", "Neither daemon keeps the other current", "Unknown"} {
		if !strings.Contains(text, label) {
			t.Errorf("the TXT report does not show %q:\n%s", label, text)
		}
	}
	if strings.Contains(text, "smb.conf:        configured") {
		t.Errorf("the TXT report prints the stored status identifier:\n%s", text)
	}

	path := filepath.Join(t.TempDir(), "report.html")
	if err := writeHTMLReportFile(report, path); err != nil {
		t.Fatalf("write the HTML report: %v", err)
	}
	html, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read the HTML report: %v", err)
	}
	for _, label := range []string{"Domain member", ">Running<", "Neither daemon keeps the other current"} {
		if !strings.Contains(string(html), label) {
			t.Errorf("the HTML report does not show %q", label)
		}
	}
	for _, raw := range []string{">configured<", ">running<"} {
		if strings.Contains(string(html), raw) {
			t.Errorf("the HTML report prints the stored identifier %q", raw)
		}
	}
}
