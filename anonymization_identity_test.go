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

// A log excerpt names the account after a failure verb, after a label, or with
// its domain in front of it. Those are the forms SSSD, PAM and Samba write, and
// the excerpt is the part of the report an engineer pastes into a ticket.
func TestAnonymizeReport_HidesTheNamesInLogExcerpts(t *testing.T) {
	report := ReportData{
		AdDomain: "corp.internal",
		SSSDLogErrors: []SSSDLogError{{
			Description: "authentication failed",
			Examples: []string{
				"Aug 18 10:00:02 testhost01 sssd[33888]: pam_sss authentication failed for user bob",
				"(2026-03-03 09:12:02): [sssd[pam]] PAM_AUTHINFO_UNAVAIL: user corp.internal\\alice denied",
				"(2026-03-03 09:12:03): [sssd[nss]] Input name: carol",
				"(2026-03-03 09:12:04): [sssd[be]] sAMAccountName=dave entry missing",
				"(2026-03-03 09:12:05): [sssd[pam]] access denied for user [erin]",
				"(2026-03-03 09:12:06): [sssd[be]] Authentication for user [frank] FAILED",
			},
		}},
	}

	anonymizeReport(&report, "")

	joined := strings.Join(report.SSSDLogErrors[0].Examples, "\n")
	for _, name := range []string{"alice", "bob", "carol", "dave", "erin", "frank"} {
		if strings.Contains(strings.ToLower(joined), name) {
			t.Errorf("the excerpt still names %q:\n%s", name, joined)
		}
	}
	if got := strings.Count(joined, "[REDACTED_USER]"); got != 6 {
		t.Errorf("want six redacted accounts, got %d:\n%s", got, joined)
	}
	// A bracketed name keeps one pair of brackets: the placeholder replaced
	// the pair, it did not sit inside it.
	if strings.Contains(joined, "[[REDACTED_USER]]") {
		t.Errorf("the brackets were doubled:\n%s", joined)
	}
	if !strings.Contains(joined, "denied for user [REDACTED_USER]") {
		t.Errorf("a bracketed name must keep its brackets:\n%s", joined)
	}
	// A qualified name keeps the domain it logs in to, which is a placeholder by
	// the time the name is replaced: the name is the identity here.
	if !strings.Contains(joined, "example.com\\[REDACTED_USER]") {
		t.Errorf("the qualified name must keep its domain placeholder:\n%s", joined)
	}
}

// simple_allow_users lists the people allowed to log in: an identity list like
// a search base, not an option with a setting.
func TestAnonymizeReport_HidesTheSimpleAllowUsersList(t *testing.T) {
	report := ReportData{SSSDConfigSnippet: "[domain/corp.internal]\n" +
		"access_provider = simple\n" +
		"simple_allow_users = alice, bob\n" +
		"simple_allow_groups = admins\n"}

	anonymizeReport(&report, "")

	for _, name := range []string{"alice", "bob"} {
		if strings.Contains(strings.ToLower(report.SSSDConfigSnippet), name) {
			t.Errorf("the allow list still names %q:\n%s", name, report.SSSDConfigSnippet)
		}
	}
	if !strings.Contains(report.SSSDConfigSnippet, "simple_allow_users = [REDACTED]") {
		t.Errorf("the option name must stay next to the placeholder: %q", report.SSSDConfigSnippet)
	}
	// Group names stay visible; docs/anonymization.md lists them as kept.
	if !strings.Contains(report.SSSDConfigSnippet, "simple_allow_groups = admins") {
		t.Errorf("a group list must keep its value: %q", report.SSSDConfigSnippet)
	}
}

// The domain-qualified rule must not take a path for an account: the part
// before the backslash has to look like a domain (a NetBIOS name in capitals, or
// a dotted realm).
func TestAnonymizeReport_LeavesPathsAloneWithTheDomainRule(t *testing.T) {
	const example = "the log is logs\\report.txt and the share is \\\\fileserver\\data (EXAMPLE\\alice signed in)"
	report := ReportData{Problems: []string{example}}

	anonymizeReport(&report, "")

	got := report.Problems[0]
	if !strings.Contains(got, `logs\report.txt`) {
		t.Errorf("a relative path lost its file name: %q", got)
	}
	if !strings.Contains(got, `\\fileserver\data`) {
		t.Errorf("a UNC share lost its name: %q", got)
	}
	if !strings.Contains(got, `EXAMPLE\[REDACTED_USER]`) {
		t.Errorf("a NetBIOS-qualified account must still be redacted: %q", got)
	}
}

// Without a label or a domain nothing in the text says the token is an account,
// and the same shape is the report's own prose. The page names this limit.
func TestAnonymizeReport_LeavesABareUserNameAlone(t *testing.T) {
	const example = "(2026-03-03 09:12:02): [sssd[nss]] Requesting info for [alice]"
	report := ReportData{SSSDLogErrors: []SSSDLogError{{
		Description: "lookup",
		Examples:    []string{example},
	}}}

	anonymizeReport(&report, "")

	if got := report.SSSDLogErrors[0].Examples[0]; got != example {
		t.Errorf("a bare bracketed name was rewritten: %q", got)
	}
}

// The top-of-report plan can be present before anonymization runs: it must be
// scrubbed like the finding it was copied from.
func TestAnonymizeReportScrubsFirstSteps(t *testing.T) {
	report := ReportData{
		AdDomain: "corp.internal",
		FirstSteps: []PriorityStep{{
			FindingID: "0123456789abcdef",
			Message:   "lookup failed for host.corp.internal",
			Title:     "Resolve corp.internal",
			Command:   "resolvectl query corp.internal",
			Risk:      "read-only",
			Expected:  "corp.internal resolves",
		}},
	}
	anonymizeReport(&report, "")
	step := report.FirstSteps[0]
	for _, bad := range []string{"corp.internal", "host.corp.internal"} {
		for _, field := range []string{step.Message, step.Title, step.Command, step.Expected} {
			if strings.Contains(field, bad) {
				t.Errorf("first step leaks %q: %+v", bad, step)
			}
		}
	}
	if step.FindingID != "0123456789abcdef" {
		t.Errorf("finding ID changed: %q", step.FindingID)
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
		SSSDLogErrors: []SSSDLogError{{
			Description: "authentication failed",
			Examples:    []string{"pam_sss authentication failed for user bob", "user=alice not found"},
		}},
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
