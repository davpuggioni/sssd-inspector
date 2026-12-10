// analyzer_core_test.go
package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sssd-inspector/constants"
)

// Shared Helper: Checks if a specific string exists in a slice
func containsString(slice []string, expected string) bool {
	for _, item := range slice {
		if strings.Contains(item, expected) {
			return true
		}
	}
	return false
}

// Shared Helper: Sets up a mock temporary directory to test the streaming engine
func setupMockDir(t *testing.T, fileMap map[string]string) string {
	dir, err := os.MkdirTemp("", "test-sssd-*")
	if err != nil {
		t.Fatal(err)
	}
	for name, content := range fileMap {
		err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0644)
		if err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// Test: Verify that SSSD version extraction works correctly
func TestGetSSSDVersion(t *testing.T) {
	packages := []string{"sssd-2.10.2-150700.9.17.1.x86_64", "sssd-ad-2.10.2"}
	major, minor := getSSSDVersion(packages)

	if major != 2 || minor != 10 {
		t.Errorf("Expected version 2.10, but got %d.%d", major, minor)
	}
}

// Test: Verify Deep PII Redaction (IPv6, MAC, Emails)
func TestAnonymizeReport_DeepPII(t *testing.T) {
	report := ReportData{
		SearchDomain:  "example.test",
		KerberosRealm: "EXAMPLE.TEST",
		SSSDLogErrors: []SSSDLogError{
			{
				Description: "Connection to AD failed for IPv6 2001:0db8:85a3:0000:0000:8a2e:0370:7334",
				Examples: []string{
					"Processing group user.name@example.test",
					"Hardware fault at MAC address 00:1B:44:11:3A:B7",
				},
			},
		},
	}

	anonymizeReport(&report, "")

	if strings.Contains(report.SSSDLogErrors[0].Description, "2001:0db8:85a3") {
		t.Errorf("Failed to redact IPv6 address")
	}
	if strings.Contains(report.SSSDLogErrors[0].Examples[0], "user.name@example.test") {
		t.Errorf("Failed to redact UPN/Email address")
	}
	if strings.Contains(report.SSSDLogErrors[0].Examples[1], "00:1B:44:11:3A:B7") {
		t.Errorf("Failed to redact MAC address")
	}
	if !strings.Contains(report.SSSDLogErrors[0].Examples[0], "example.com") {
		t.Errorf("Failed to mask internal domain to example.com")
	}
}

// The Samba workgroup is an identity like the realm: it is the NetBIOS name of
// the customer's AD domain and it appears in the section, in the summary and in
// finding messages. It used to pass through maskString, which knows the domain
// and the realm but not the workgroup, so "CORP" survived a report that called
// itself anonymized.
func TestAnonymizeReport_RedactsTheSambaWorkgroup(t *testing.T) {
	report := ReportData{
		SearchDomain:  "corp.test",
		KerberosRealm: "CORP.TEST",
		Samba: &SambaAssessment{
			Workgroup: "CORP",
			Realm:     "CORP.TEST",
			Summary:   "smb.conf joins workgroup CORP with realm CORP.TEST",
			Winbind:   WinbindAssessment{Evidence: []string{"lookup of CORP\\jdoe failed"}},
		},
		Warnings: []string{"[SAMBA] the workgroup CORP is configured but winbind is stopped"},
	}

	anonymizeReport(&report, "")

	data, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "CORP") {
		t.Fatalf("the workgroup survived anonymization:\n%s", data)
	}
	if report.Samba.Workgroup != constants.WorkgroupReplacement {
		t.Errorf("workgroup = %q, want %q", report.Samba.Workgroup, constants.WorkgroupReplacement)
	}

	// Anonymizing twice changes nothing: the placeholder is not a name to hide.
	anonymizeReport(&report, "")
	second, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	if string(second) != string(data) {
		t.Errorf("a second pass changed the report:\n%s\n%s", data, second)
	}
}

// A qualified account names its domain with no Samba section to learn it from.
// The account was already redacted; the domain in front of it was not, so the
// customer's AD domain survived in the log excerpt.
func TestAnonymizeReport_RedactsTheDomainOfAQualifiedAccount(t *testing.T) {
	report := ReportData{
		SSSDLogErrors: []SSSDLogError{{
			Description: "lookup of CORP\\jdoe failed",
			Examples:    []string{"example.test\\alice: permission denied"},
		}},
	}

	anonymizeReport(&report, "")

	got := report.SSSDLogErrors[0].Description + " " + report.SSSDLogErrors[0].Examples[0]
	for _, identity := range []string{"CORP", "jdoe", "example.test", "alice"} {
		if strings.Contains(got, identity) {
			t.Fatalf("%q survived anonymization: %q", identity, got)
		}
	}
	for _, want := range []string{"EXAMPLE\\[REDACTED_USER]", "example.com\\[REDACTED_USER]"} {
		if !strings.Contains(got, want) {
			t.Fatalf("%q missing from %q", want, got)
		}
	}
}

// Test: Verify the kernel version (uname -a) does not leak the server hostname.
// The uname nodename is a SHORT name that differs from report.Hostname (FQDN),
// so redaction must not rely on the exact r.Hostname substitution.
func TestAnonymizeReport_KernelVersionHostname(t *testing.T) {
	report := ReportData{
		KernelVersion: "Linux srv123 5.14.21-150400.24.44-default #1 SMP PREEMPT_DYNAMIC Tue Apr 23 09:44:02 UTC 2024 x86_64 x86_64 x86_64 GNU/Linux",
		SearchDomain:  "example.org",
		KerberosRealm: "EXAMPLE.ORG",
		Hostname:      "srv123.example.org",
	}

	anonymizeReport(&report, "")

	if strings.Contains(report.KernelVersion, "srv123") {
		t.Errorf("Kernel version still leaks the server hostname: %q", report.KernelVersion)
	}
	if !strings.Contains(report.KernelVersion, "5.14.21") {
		t.Errorf("Kernel release info was lost during redaction: %q", report.KernelVersion)
	}
	if !strings.Contains(report.KernelVersion, "redacted-host") {
		t.Errorf("Expected hostname to be replaced with redacted-host, got: %q", report.KernelVersion)
	}
}

// Test: Verify the sssd.conf snippet (and problems) redact the AD domain even
// though SearchDomain is overwritten with its placeholder during scrubbing.
func TestAnonymizeReport_SSSDConfigSnippetDomain(t *testing.T) {
	report := ReportData{
		SearchDomain:      "corp.example.org",
		KerberosRealm:     "CORP.EXAMPLE.ORG",
		AdDomain:          "corp.example.org",
		Hostname:          "domain-controller",
		SSSDConfigSnippet: "domains = corp.example.org\n[domain/corp.example.org]\nad_domain = corp.example.org\n",
		Problems:          []string{"[AD] Search domain corp.example.org did not match."},
	}

	anonymizeReport(&report, "")

	if strings.Contains(report.SSSDConfigSnippet, "corp.example.org") {
		t.Errorf("sssd.conf snippet still leaks the AD domain: %q", report.SSSDConfigSnippet)
	}
	if !strings.Contains(report.SSSDConfigSnippet, "example.com") {
		t.Errorf("Expected sssd.conf ad_domain to be replaced with example.com, got: %q", report.SSSDConfigSnippet)
	}
	if strings.Contains(report.Problems[0], "corp.example.org") {
		t.Errorf("Problem string still leaks the AD domain: %q", report.Problems[0])
	}
	if report.SearchDomain != "example.com" {
		t.Errorf("Expected SearchDomain redacted to example.com, got: %q", report.SearchDomain)
	}
}
