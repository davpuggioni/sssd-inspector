// analysis_actions.go
//
// Next steps for findings: the commands a support engineer would run after
// reading the diagnosis. They are deterministic suggestions, never executed by
// the application, and ordered read-only first.
//
// The catalog holds only checks specific to a rule and runnable as written.
// A command can name a value known only to the report with a placeholder
// (<domain>, <realm>, <hostname>): attachNextSteps replaces it with the value
// from the report and leaves the placeholder in place when the value is
// missing. Everything else falls back to genericNextSteps. Every step states
// the output that confirms it: a command without an expected result is a
// suggestion to guess, not a check.
package main

import (
	"fmt"
	"sort"
	"strings"

	"sssd-inspector/constants"
)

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
		{Title: "Resolve the AD domain", Command: "resolvectl query <domain>", Risk: "read-only", Expected: "the AD domain resolves to a Domain Controller address"},
	},
	"correlate:krb5-clock-skew": {
		{Title: "Compare the host clock", Command: "chronyc tracking", Risk: "read-only", Expected: "System time offset inside the KDC tolerance (5 minutes)"},
	},
	"correlate:krb5-no-realm": {
		{Title: "Show the Kerberos ticket", Command: "klist -e", Risk: "read-only", Expected: "a krbtgt ticket for the realm behind the domain"},
	},
	"correlate:krb5-realm-mismatch": {
		{Title: "Show the Kerberos ticket", Command: "klist -e", Risk: "read-only", Expected: "the ticket realm equals the realm sssd.conf sets"},
		{Title: "Request a ticket for the configured realm", Command: "kinit -V \"$USER\"@<realm>", Risk: "mutating", Expected: "kinit succeeds against the realm sssd.conf sets"},
	},
	"correlate:hostname-not-fqdn": {
		{Title: "Check the host name", Command: "hostname -f", Risk: "read-only", Expected: "<host>.<domain>, not the short name"},
		{Title: "Resolve the configured host name", Command: "getent hosts <hostname>", Risk: "read-only", Expected: "the host name resolves to its address"},
	},
	"log:case-sensitive-on-ad": {
		{Title: "Show the case sensitivity option", Command: "grep -i '^case_sensitive' /etc/sssd/sssd.conf", Risk: "read-only", Expected: "case_sensitive = false, or not set"},
	},
	"log:krb5-validate-disabled": {
		{Title: "Show the ticket validation option", Command: "grep -E '^krb5_validate' /etc/sssd/sssd.conf", Risk: "read-only", Expected: "krb5_validate = true, or not set"},
	},
	"log:manual-id-mapping": {
		{Title: "Show the id mapping options", Command: "grep -E 'ldap_id_mapping|ldap_user_uid_number' /etc/sssd/sssd.conf", Risk: "read-only", Expected: "the mapping matches the directory attributes"},
		{Title: "Resolve an account in the domain", Command: "getent passwd \"$USER\"@<domain>", Risk: "read-only", Expected: "the account resolves with the UID from the directory"},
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

// nextStepPlaceholders lists the placeholders a catalog command can use, in
// replacement order.
var nextStepPlaceholders = []string{"<domain>", "<realm>", "<hostname>"}

// nextStepValue returns a report value when it is usable in a command. Empty
// strings, status sentinels and values with characters outside letters, digits,
// dot and hyphen are treated as missing, so the placeholder stays and the
// command cannot gain a shell metacharacter.
func nextStepValue(value string) string {
	value = strings.TrimSpace(value)
	switch value {
	case "", constants.StatusNotConfigured, constants.StatusUnknown, constants.RawLogModeNA:
		return ""
	}
	for i := 0; i < len(value); i++ {
		c := value[i]
		safe := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') ||
			(c >= '0' && c <= '9') || c == '.' || c == '-'
		if !safe {
			return ""
		}
	}
	return value
}

// nextStepValues maps each placeholder to the value known in the report.
// <domain> prefers the AD domain from sssd.conf and falls back to the resolver
// search domain when the report has no AD domain.
func nextStepValues(r ReportData) map[string]string {
	domain := nextStepValue(r.AdDomain)
	if domain == "" {
		domain = nextStepValue(r.SearchDomain)
	}
	return map[string]string{
		"<domain>":   domain,
		"<realm>":    nextStepValue(r.KerberosRealm),
		"<hostname>": nextStepValue(r.Hostname),
	}
}

// fillNextSteps replaces the placeholders in a command with report values.
// A placeholder with no known value stays in the command.
func fillNextSteps(command string, values map[string]string) string {
	for _, placeholder := range nextStepPlaceholders {
		if value := values[placeholder]; value != "" {
			command = strings.ReplaceAll(command, placeholder, value)
		}
	}
	return command
}

// maxFirstSteps bounds the top-of-report plan: one first step from each of the
// highest-priority findings.
const maxFirstSteps = 5

// recordFirstSteps builds the unified summary at the top of the report: the
// first next step of the highest-priority findings, ordered by finding
// priority. It runs after anonymization, ID assignment and prioritization, so
// the copied text is already scrubbed and every entry carries its finding ID.
func recordFirstSteps(r *ReportData) {
	r.FirstSteps = nil
	order := append([]ConfigFinding(nil), r.ConfigFindings...)
	sort.SliceStable(order, func(i, j int) bool { return order[i].Priority > order[j].Priority })
	for _, f := range order {
		if len(f.NextSteps) == 0 {
			continue
		}
		step := f.NextSteps[0]
		r.FirstSteps = append(r.FirstSteps, PriorityStep{
			FindingID: f.FindingID,
			Message:   f.Message,
			Priority:  f.Priority,
			Title:     step.Title,
			Command:   step.Command,
			Risk:      step.Risk,
			Expected:  step.Expected,
		})
		if len(r.FirstSteps) == maxFirstSteps {
			break
		}
	}
}

// firstStepsLines renders the top-of-report plan for the plain-text report.
func firstStepsLines(r ReportData) []string {
	var lines []string
	for i, step := range r.FirstSteps {
		id := step.FindingID
		if id == "" {
			id = "n/a"
		}
		lines = append(lines, fmt.Sprintf(" %d. [%s] %s (priority %d)", i+1, id, step.Message, step.Priority))
		lines = append(lines, fmt.Sprintf("    %s: %s (%s)", step.Title, step.Command, step.Risk))
		if step.Expected != "" {
			lines = append(lines, fmt.Sprintf("    Expected: %s", step.Expected))
		}
	}
	return lines
}

// attachNextSteps fills NextSteps for findings that do not already have them
// and substitutes the placeholders in every command with report values. A
// known rule wins; otherwise the finding gets the generic checks. Entries
// loaded from next_steps.yaml add to or override the built-in catalog, and
// loader problems become report diagnostics.
func attachNextSteps(report *ReportData) {
	yamlSteps, diags := loadNextStepCatalog()
	report.AddDiagnostics(diags)
	catalog := remediationCatalog
	if len(yamlSteps) > 0 {
		merged := make(map[string][]RemediationStep, len(remediationCatalog)+len(yamlSteps))
		for ruleID, steps := range remediationCatalog {
			merged[ruleID] = steps
		}
		for ruleID, steps := range yamlSteps {
			merged[ruleID] = steps
		}
		catalog = merged
	}
	values := nextStepValues(*report)
	for i := range report.ConfigFindings {
		f := &report.ConfigFindings[i]
		if len(f.NextSteps) == 0 {
			if steps, ok := catalog[f.RuleID]; ok {
				f.NextSteps = append([]RemediationStep(nil), steps...)
			} else {
				f.NextSteps = append([]RemediationStep(nil), genericNextSteps...)
			}
		}
		for j := range f.NextSteps {
			f.NextSteps[j].Command = fillNextSteps(f.NextSteps[j].Command, values)
		}
	}
}
