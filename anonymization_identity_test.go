// anonymization_identity_test.go
//
// What must never leave the host, and what the report keeps on purpose:
//   - the bind password, in the snippet, even without -anonymize;
//   - the value of an sssd.conf option that names a person (bind DN, search
//     base, SASL principal);
//   - a distinguished name that reaches the report without its option name;
//   - a domain token that is a prefix of a longer one.
//
// docs/anonymization.md in realmaudit is the reference for what stays visible:
// option names, group names, paths, counts and timestamps.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sssd-inspector/constants"
)

func TestMaskSSSDSecretsHidesTheBindPassword(t *testing.T) {
	conf := "[domain/corp.internal]\n" +
		"  ldap_default_authtok = s3cr3t-pw\n" +
		"  ldap_default_authtok_type = password\n"

	got := maskSSSDSecrets(conf)

	if strings.Contains(got, "s3cr3t-pw") {
		t.Fatalf("the bind password survived: %q", got)
	}
	if !strings.Contains(got, "ldap_default_authtok = ***") {
		t.Errorf("the option name must stay next to the placeholder: %q", got)
	}
	// authtok_type is an enum, not a credential.
	if !strings.Contains(got, "ldap_default_authtok_type = password") {
		t.Errorf("authtok_type must keep its value: %q", got)
	}
}

// The password is hidden at the moment the snippet is stored, so a report
// shared without -anonymize cannot carry it. The bind DN is an identity, not a
// secret: without the toggle it stays readable.
func TestAnalyzeHidesTheBindPasswordWithoutAnonymize(t *testing.T) {
	dir := t.TempDir()
	globalFileCache.Clear()
	files := map[string]string{
		"sssd.conf": "[sssd]\nservices = nss, pam\ndomains = corp.internal\n\n" +
			"[domain/corp.internal]\nid_provider = ad\nad_domain = corp.internal\n" +
			"ldap_default_bind_dn = cn=svc-ldap,ou=apps,o=corp\n" +
			"ldap_default_authtok = s3cr3t-pw\n",
		"basic-environment.txt": "#==[ Supportconfig ]==#\nHostname: testhost01.example.test\n",
		"nsswitch.conf":         "passwd: files sss\ngroup: files sss\n",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}

	report := analyzeData(context.Background(), dir, false, nil)

	if strings.Contains(report.SSSDConfigSnippet, "s3cr3t-pw") {
		t.Fatalf("the bind password reached the snippet: %q", report.SSSDConfigSnippet)
	}
	if !strings.Contains(report.SSSDConfigSnippet, "ldap_default_authtok = ***") {
		t.Errorf("the snippet does not show the hidden password: %q", report.SSSDConfigSnippet)
	}
	if !strings.Contains(report.SSSDConfigSnippet, "cn=svc-ldap") {
		t.Errorf("without anonymization the bind DN must stay readable: %q", report.SSSDConfigSnippet)
	}
}

func TestAnonymizeReport_RedactsSSSDIdentityValues(t *testing.T) {
	report := ReportData{
		AdDomain: "corp.internal",
		SSSDConfigSnippet: "[domain/corp.internal]\n" +
			"id_provider = ad\n" +
			"ldap_default_bind_dn = cn=svc,ou=apps,o=corp\n" +
			"ldap_search_base = dc=corp,dc=internal\n" +
			"ldap_sasl_authid = host/testhost01.example.test@CORP.INTERNAL\n" +
			"ldap_group_nesting_level = 2\n",
	}

	anonymizeReport(&report, "")
	got := report.SSSDConfigSnippet

	for _, leaked := range []string{"cn=svc", "ou=apps", "dc=corp", "testhost01", "CORP.INTERNAL"} {
		if strings.Contains(got, leaked) {
			t.Errorf("the snippet still carries %q: %q", leaked, got)
		}
	}
	for _, kept := range []string{
		"ldap_default_bind_dn = [REDACTED]",
		"ldap_search_base = [REDACTED]",
		"ldap_sasl_authid = [REDACTED]",
		"id_provider = ad",
		"ldap_group_nesting_level = 2",
	} {
		if !strings.Contains(got, kept) {
			t.Errorf("the snippet lost %q: %q", kept, got)
		}
	}
}

func TestAnonymizeReport_RedactsABareDistinguishedName(t *testing.T) {
	report := ReportData{
		AdDomain: "corp.internal",
		Problems: []string{"the server certificate subject is CN=host,OU=Workstations,O=Organization"},
	}

	anonymizeReport(&report, "")

	got := report.Problems[0]
	if strings.Contains(got, "Workstations") || strings.Contains(got, "Organization") {
		t.Fatalf("a bare DN survived: %q", got)
	}
	if !strings.Contains(got, constants.RedactedMarker) {
		t.Errorf("the DN must become the placeholder, got %q", got)
	}
}

func TestAnonymizeReport_KeepsTheAnonymizedDomainDN(t *testing.T) {
	report := ReportData{
		AdDomain: "corp.internal",
		// The DN ends the line: an unquoted DN followed by prose takes the
		// prose with it, so only a bare DN proves the placeholder is kept.
		Problems: []string{"the search base is dc=corp,dc=internal"},
	}

	anonymizeReport(&report, "")

	got := report.Problems[0]
	if strings.Contains(strings.ToLower(got), "dc=corp") {
		t.Fatalf("the domain's DN survived: %q", got)
	}
	if !strings.Contains(got, "dc=example,dc=com") {
		t.Errorf("the DN must keep its placeholder spelling, got %q", got)
	}
	if strings.Contains(got, constants.RedactedMarker) {
		t.Errorf("the anonymized domain's own DN must stay readable, got %q", got)
	}
}

// Pinned limit, documented in docs/anonymization.md and docs/CHANGES.md: a DN
// matched by its shape does not stop at the last component, so the words that
// follow it are hidden with it. The rest of the line survives, and the DN is
// gone, which is the part that matters for sharing.
func TestAnonymizeReport_HidesTheWordsAfterABareDN(t *testing.T) {
	report := ReportData{
		AdDomain: "corp.internal",
		Problems: []string{"the search base dc=corp,dc=internal is never read"},
	}

	anonymizeReport(&report, "")

	got := report.Problems[0]
	if strings.Contains(strings.ToLower(got), "dc=corp") {
		t.Fatalf("the DN survived: %q", got)
	}
	if !strings.Contains(got, constants.RedactedMarker) {
		t.Errorf("the DN must become the placeholder, got %q", got)
	}
	if strings.Contains(got, "is never read") {
		t.Logf("the following words are no longer hidden: %q", got)
	}
	if !strings.HasPrefix(got, "the search base ") {
		t.Errorf("the text before the DN must survive, got %q", got)
	}
}

// A run that starts with a single-letter attribute is not a DN: "c=1,l=2" and
// "o=a,l=b" are short key pairs from metrics and logs, and hiding them would
// damage the report without hiding an identity. Those attributes still match
// inside a DN that starts with cn, ou, dc or st.
func TestAnonymizeReport_LeavesShortSingleLetterRunsAlone(t *testing.T) {
	const problem = "the exporter prints c=1,l=2 and o=a,l=b in the metric name"
	report := ReportData{Problems: []string{problem}}

	anonymizeReport(&report, "")

	if got := report.Problems[0]; got != problem {
		t.Errorf("a short attribute run was rewritten: %q", got)
	}
}

func TestAnonymizeReport_RedactsTheDomainDNSpelling(t *testing.T) {
	report := ReportData{
		AdDomain: "corp.internal",
		Problems: []string{"bind search base dc=corp, dc=internal"},
	}

	anonymizeReport(&report, "")

	got := report.Problems[0]
	if strings.Contains(strings.ToLower(got), "dc=corp") {
		t.Fatalf("the spaced DN spelling survived: %q", got)
	}
	if !strings.Contains(got, "dc=example, dc=com") {
		t.Errorf("the spaced DN must keep its placeholder spelling, got %q", got)
	}
}

// A shorter domain that is a prefix of a longer one must not rewrite the
// longer token first: corp.com inside corp.com.au would leave example.com.au.
func TestAnonymizeReport_LongerDomainWinsOverItsPrefix(t *testing.T) {
	report := ReportData{
		SearchDomain:      "corp.com",
		AdDomain:          "corp.com.au",
		SSSDConfigSnippet: "ad_domain = corp.com.au\n",
		Problems:          []string{"host dc01.corp.com.au cannot reach corp.com"},
	}

	anonymizeReport(&report, "")

	for name, value := range map[string]string{
		"search domain": report.SearchDomain,
		"ad domain":     report.AdDomain,
		"snippet":       report.SSSDConfigSnippet,
		"problem":       report.Problems[0],
	} {
		if strings.Contains(strings.ToLower(value), "corp.com") {
			t.Errorf("%s still carries the domain: %q", name, value)
		}
		if strings.Contains(value, "example.com.au") {
			t.Errorf("%s shows the prefix bug (example.com.au): %q", name, value)
		}
	}
}

// A realm without a dot is a word, not a domain. Replacing it would rewrite
// the text of every finding that happens to contain it, and would hide nothing
// an attacker could not also read in any log line spelled the same way.
func TestAnonymizeReport_DoesNotRedactASingleLabelRealm(t *testing.T) {
	const problem = "the EXAMPLE realm name is also an ordinary word"
	const warning = "workgroup EXAMPLE was assumed"
	report := ReportData{
		KerberosRealm: "EXAMPLE",
		Problems:      []string{problem},
		Warnings:      []string{warning},
	}

	anonymizeReport(&report, "")

	if report.Problems[0] != problem {
		t.Errorf("a single-label realm rewrote the finding: %q", report.Problems[0])
	}
	if report.Warnings[0] != warning {
		t.Errorf("a single-label realm rewrote the warning: %q", report.Warnings[0])
	}
	if report.KerberosRealm != "EXAMPLE" {
		t.Errorf("the realm value changed: %q", report.KerberosRealm)
	}
}

func TestAnonymizingTwiceChangesNothing(t *testing.T) {
	report := ReportData{
		AdDomain: "corp.internal",
		Hostname: "testhost01.corp.internal",
		SSSDConfigSnippet: "[domain/corp.internal]\n" +
			"ldap_default_bind_dn = cn=svc,ou=apps,o=corp\n" +
			"ldap_search_base = dc=corp,dc=internal\n",
		Problems: []string{"TLS subject CN=host,OU=Workstations,O=Organization on dc01.corp.internal"},
	}

	anonymizeReport(&report, "")
	first, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("marshal the first pass: %v", err)
	}
	anonymizeReport(&report, "")
	second, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("marshal the second pass: %v", err)
	}
	if !bytes.Equal(first, second) {
		t.Fatalf("anonymization is not a fixed point:\nfirst:  %s\nsecond: %s", first, second)
	}
}
