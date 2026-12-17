// analysis_actions.go
//
// Next steps for findings: the commands a support engineer would run after
// reading the diagnosis. They are deterministic suggestions, never executed by
// the application, and ordered read-only first.
//
// The catalog holds only checks specific to a rule and runnable as written
// (no host placeholder: this binary has no substitution pass). Everything else
// falls back to genericNextSteps. Every step states the output that confirms
// it: a command without an expected result is a suggestion to guess, not a
// check.
package main

// remediationCatalog maps a rule id to its follow-up steps.
var remediationCatalog = map[string][]RemediationStep{
	"catalog:unknown-option": {
		{Title: "Check the configuration for typos", Command: "sssctl config-check", Risk: "read-only", Expected: "no option reported as unknown, exit status 0"},
		{Title: "Confirm the option in your release", Command: "man 5 sssd.conf", Risk: "read-only", Expected: "the option name is documented under the section that sets it"},
	},
	"ad:enumerate-deprecated": {
		{Title: "Show the enumerate setting", Command: "grep -E '^enumerate' /etc/sssd/sssd.conf", Risk: "read-only", Expected: "enumerate is not set, or is false"},
	},
	"access:ldap-filter-ignored": {
		{Title: "Show the effective access provider", Command: "grep -E 'access_provider|ldap_access_filter|ad_access_filter' /etc/sssd/sssd.conf", Risk: "read-only", Expected: "access_provider = ad (or ldap) with the filter the host sets"},
		{Title: "Validate the configuration", Command: "sssctl config-check", Risk: "read-only", Expected: "no 'access filter ignored' error"},
	},
	"access:simple-allow-without-filter": {
		{Title: "Show the access rules", Command: "grep -E 'access_provider|simple_allow' /etc/sssd/sssd.conf", Risk: "read-only", Expected: "access_provider matches the allow list in use"},
	},
	"correlate:dns-search-mismatch": {
		{Title: "Check the resolver search domain", Command: "resolvectl status", Risk: "read-only", Expected: "DNS Domain contains the AD domain"},
	},
	"correlate:krb5-clock-skew": {
		{Title: "Compare the host clock", Command: "chronyc tracking", Risk: "read-only", Expected: "System time offset inside the KDC tolerance (5 minutes)"},
	},
	"correlate:krb5-no-realm": {
		{Title: "Show the Kerberos ticket", Command: "klist -e", Risk: "read-only", Expected: "a krbtgt ticket for the realm behind the domain"},
	},
	"correlate:krb5-realm-mismatch": {
		{Title: "Show the Kerberos ticket", Command: "klist -e", Risk: "read-only", Expected: "the ticket realm equals the realm sssd.conf sets"},
	},
	"correlate:hostname-not-fqdn": {
		{Title: "Check the host name", Command: "hostname -f", Risk: "read-only", Expected: "<host>.<domain>, not the short name"},
	},
	"log:case-sensitive-on-ad": {
		{Title: "Show the case sensitivity option", Command: "grep -i '^case_sensitive' /etc/sssd/sssd.conf", Risk: "read-only", Expected: "case_sensitive = false, or not set"},
	},
	"log:krb5-validate-disabled": {
		{Title: "Show the ticket validation option", Command: "grep -E '^krb5_validate' /etc/sssd/sssd.conf", Risk: "read-only", Expected: "krb5_validate = true, or not set"},
	},
	"log:manual-id-mapping": {
		{Title: "Show the id mapping options", Command: "grep -E 'ldap_id_mapping|ldap_user_uid_number' /etc/sssd/sssd.conf", Risk: "read-only", Expected: "the mapping matches the directory attributes"},
	},
	"log:sssd-conf-permissions": {
		{Title: "Show the owner, group and mode of sssd.conf", Command: "stat -c '%U:%G %a %n' /etc/sssd/sssd.conf", Risk: "read-only", Expected: "root:root with 600, or root:sssd with 640"},
		{Title: "Validate the configuration", Command: "sssctl config-check", Risk: "read-only", Expected: "no errors, exit status 0"},
	},
	"log:sssd-state-permissions": {
		{Title: "Show the state directory ownership", Command: "ls -ld /var/lib/sss /var/lib/sss/db", Risk: "read-only", Expected: "owned by the user and group SSSD expects"},
	},
	"log:sssd-root-group": {
		{Title: "Show the root group", Command: "id root", Risk: "read-only", Expected: "uid=0(root) gid=0(root) groups=0(root)"},
	},
	"log:sssd-nss-restart": {
		{Title: "Show the sssd system user", Command: "getent passwd sssd", Risk: "read-only", Expected: "the sssd service account resolves"},
	},
	"log:sssd-missing-library": {
		{Title: "Verify the sssd package files", Command: "rpm -V sssd", Risk: "read-only", Expected: "no missing file is reported"},
	},
	"semantic:ldap-uri-without-ldap-provider": {
		{Title: "Check the domain provider", Command: "grep -E 'id_provider|ldap_uri' /etc/sssd/sssd.conf", Risk: "read-only", Expected: "ldap_uri belongs to a domain whose provider uses LDAP"},
	},
	"structure:no-domains": {
		{Title: "Show the domains option", Command: "grep -E '^domains' /etc/sssd/sssd.conf", Risk: "read-only", Expected: "domains names at least one configured domain"},
	},
	"structure:services": {
		{Title: "Show the responder list", Command: "grep -E '^services' /etc/sssd/sssd.conf", Risk: "read-only", Expected: "services lists the responders the host uses, such as nss, pam"},
	},
}

// genericNextSteps is the fallback: safe checks that apply to any SSSD host.
var genericNextSteps = []RemediationStep{
	{Title: "Validate the configuration", Command: "sssctl config-check", Risk: "read-only", Expected: "no errors from the validators, exit status 0"},
	{Title: "Inspect recent SSSD logs", Command: "journalctl -u sssd -b --no-pager", Risk: "read-only", Expected: "the newest SSSD lines for the time of the failure"},
}

// attachNextSteps fills NextSteps for findings that do not already have them.
// A known rule wins; otherwise the finding still gets the generic checks.
func attachNextSteps(report *ReportData) {
	for i := range report.ConfigFindings {
		f := &report.ConfigFindings[i]
		if len(f.NextSteps) > 0 {
			continue
		}
		if steps, ok := remediationCatalog[f.RuleID]; ok {
			f.NextSteps = append([]RemediationStep(nil), steps...)
			continue
		}
		f.NextSteps = append([]RemediationStep(nil), genericNextSteps...)
	}
}
