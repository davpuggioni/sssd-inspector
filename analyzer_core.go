// analyzer_core.go
package main

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"sssd-inspector/constants"
)

// deduplicateProblems removes duplicate strings from a slice efficiently
func deduplicateProblems(problems []string) []string {
	seen := make(map[string]struct{})
	var result []string
	for _, p := range problems {
		if _, exists := seen[p]; !exists {
			seen[p] = struct{}{}
			result = append(result, p)
		}
	}
	return result
}

// getSSSDVersion safely extracts the major and minor version numbers from the SSSD rpm package string
func getSSSDVersion(packages []string) (int, int) {
	for _, pkg := range packages {
		parts := strings.Fields(pkg)
		for _, p := range parts {
			// FIXED S1017: Unconditional TrimPrefix
			p = strings.TrimPrefix(p, "sssd-")

			if len(p) > 0 && p[0] >= '0' && p[0] <= '9' && strings.Contains(p, ".") {
				vParts := strings.SplitN(p, ".", 3)
				if len(vParts) >= 2 {
					major, err1 := strconv.Atoi(vParts[0])
					minor, err2 := strconv.Atoi(vParts[1])
					if err1 == nil && err2 == nil {
						return major, minor
					}
				}
			}
		}
	}
	return 0, 0
}

// analyzeData is the main orchestrator. It routes the streaming directory path to specialized analyzers.
// Now uses Single-Pass scanning for log files to eliminate ~29 redundant scans.
// ctx supports cancellation/timeout: if the context is cancelled, analysis stops
// at the next phase boundary and returns the partial report built so far.
func analyzeData(ctx context.Context, dirPath string, anonymize bool, progressFunc func(string, int)) ReportData {
	// Clear file cache from previous analysis to ensure fresh data
	globalFileCache.Clear()

	if ctx.Err() != nil {
		return ReportData{}
	}

	var report ReportData
	report.Timestamp = time.Now().Format("02:01:2006 15:04:05")
	report.AppVersion = constants.AppVersion
	report.SssdService = "Not Running / Unknown"
	report.WinbindService = "Not Running / Unknown"
	report.NscdStatus = "Not Running / Unknown"
	report.TimeService = "Not Running / Unknown"
	report.KerberosRealm = "Not configured"
	report.HardwareManufacturer = "Unknown"
	report.HardwareModel = "Unknown"
	report.Hypervisor = "Unknown"
	report.VirtualIdentity = "Unknown"

	// ---- Phase 1: System analysis (no log scanning) ----
	if progressFunc != nil {
		progressFunc("Scanning Hardware & OS Data...", 5)
	}
	analyzeBasicHealth(dirPath, &report)
	analyzeOSAndHardware(dirPath, &report)
	analyzeHostnameAndFQDN(dirPath, &report)
	analyzeSCC(dirPath, &report)

	if ctx.Err() != nil {
		return report
	}

	if progressFunc != nil {
		progressFunc("Analyzing Network & Kerberos state...", 15)
	}
	analyzeDNS(dirPath, &report)
	analyzeTime(dirPath, &report)
	analyzePerformance(dirPath, &report)

	if ctx.Err() != nil {
		return report
	}

	// ---- Phase 2: Config analysis (also no log scanning) ----
	if progressFunc != nil {
		progressFunc("Evaluating SSSD Configurations...", 25)
	}
	analyzePAM(dirPath, &report)
	analyzeNSSwitch(dirPath, &report)
	analyzeHosts(dirPath, &report)
	analyzeNSCD(dirPath, &report)
	analyzePackages(dirPath, &report)
	analyzeSSSDVersionAge(&report)
	analyzeServices(dirPath, &report)
	analyzeMACStatus(dirPath, &report)
	analyzeSSSDFilePermissions(dirPath, &report)
	analyzeDiskSpace(dirPath, &report)

	if ctx.Err() != nil {
		return report
	}

	// ---- Phase 3: Single-Pass Log Scanning ----
	// ONE scan of all log files extracts ALL information simultaneously,
	// replacing ~29 separate scans that were previously performed.
	if progressFunc != nil {
		progressFunc("Single-pass scanning and parsing SSSD Logs...", 40)
	}

	// Load KB articles for combined pattern matching
	kbArticles, kbDiags := loadKBArticlesDiag(dirPath)
	report.AddDiagnostics(kbDiags)
	singlePassResult := performSinglePassScan(dirPath, report.MACType, kbArticles)

	if ctx.Err() != nil {
		return report
	}

	// Apply single-pass results to report
	report.SSSDLogErrors = singlePassResult.SSSDLogErrors
	report.Timeline = singlePassResult.Timeline
	report.Problems = append(report.Problems, singlePassResult.Problems...)
	report.Warnings = append(report.Warnings, singlePassResult.Warnings...)

	// Keytab results from single-pass
	if singlePassResult.KeytabFound {
		report.KeytabFound = true
	}

	// ---- Phase 4: Kerberos config analysis (krb5.conf only, no log scanning) ----
	if progressFunc != nil {
		progressFunc("Analyzing Kerberos configuration...", 55)
	}
	// Analyze krb5.conf without scanning logs (already done in single-pass)
	analyzeKerberosConfig(dirPath, &report)

	if !singlePassResult.KeytabFound && !singlePassResult.KeytabNotFound && !singlePassResult.NoKeytabPrincipal {
		report.Problems = append(report.Problems, "No Kerberos Keytab (Machine Account) principal found. AD join might be broken.")
	}

	if ctx.Err() != nil {
		return report
	}

	// ---- Phase 5: SSSD Config & remaining log-based analysis ----
	if progressFunc != nil {
		progressFunc("Evaluating SSSD Configurations...", 65)
	}
	// Read sssd.conf (uses file cache)
	sssdConfContent := readFileSafe(dirPath, "sssd.conf")
	if sssdConfContent == "" {
		sssdConfContent = extractSection(dirPath, "sssd.txt", "# /etc/sssd/sssd.conf")
	}
	// cfg is kept for the Samba/winbind section: it compares the idmap options
	// of smb.conf with the SSSD domain they must agree with.
	var cfg *ParsedConfig
	if sssdConfContent != "" {
		report.SssdConfigFound = true
		// A bind password is a secret, not personal data: it must not leave the
		// host in a report that is shared as-is, so it is hidden even when the
		// caller did not ask to anonymize.
		report.SSSDConfigSnippet = maskSSSDSecrets(sssdConfContent)
		// Phase A: real INI parser + typed AD option validator (replaces the fragile
		// substring-based legacy scanning in analyzeSSSDConfig.
		cfg = parseSssdConfig(sssdConfContent)
		validateDuplicateKeys(cfg, &report)        // duplicate keys apply to the whole config
		validateDomainStructure(cfg, &report)      // mandatory id_provider + no inherit_from in domains
		validateADConfig(cfg, &report)             // AD-specific typed-option checks
		validateConfigStructure(cfg, &report)      // Phase 2: domains + responders
		validateIDMapRanges(cfg, &report)          // Phase 2: idmap range overlaps
		validateConfigAgainstCatalog(cfg, &report) // Embedded catalog: unknown keys, bad types, bad enum values
		validateSectionHeaders(cfg, &report)       // Section kinds the catalog does not document: SSSD ignores them entirely
		validateConfigSemantics(cfg, &report)      // Provider-aware semantic rules: dead settings given the domain provider
	} else {
		report.Problems = append(report.Problems, "sssd.conf or SSSD configuration block not found in the supportconfig.")
	}

	// Samba and winbind on the same host: what smb.conf declares and whether its
	// idmap backend can disagree with SSSD about one AD identity. Runs without
	// sssd.conf too, because the winbind wiring is a host fact.
	analyzeSamba(dirPath, cfg, &report)

	if report.SssdService != "Running" {
		// Only report as a problem when systemd.txt was actually collected.
		// If the supportconfig doesn't include systemd.txt, the status is
		// genuinely unknown and should not be reported as a problem (avoids
		// false positives for archives that simply didn't capture systemd state).
		if _, err := os.Stat(filepath.Join(dirPath, "systemd.txt")); err == nil {
			report.Problems = append(report.Problems, "sssd.service is not actively running.")
		}
	}

	// Phase B: cross-source correlation/reconciliation. Runs after config, DNS,
	// Kerberos,and hostname analysis have populated the report (see runCorrelation).
	runCorrelation(dirPath, &report)

	// MAC denials (from security-*.txt files, not from log scanning)
	analyzeMACDenials(dirPath, &report)

	if ctx.Err() != nil {
		return report
	}

	// ---- Phase 6: KB Article matching (using single-pass evidence) ----
	if progressFunc != nil {
		progressFunc("Matching Knowledge Base Articles...", 80)
	}
	// Match KB using single-pass evidence and config-only patterns
	matchKBArticlesWithEvidence(dirPath, &report, kbArticles, singlePassResult.KBEvidence, true)

	if ctx.Err() != nil {
		return report
	}

	// ---- Phase 6b: Advanced correlation (temporal bursts + fuzzy KB) ----
	if progressFunc != nil {
		progressFunc("Running advanced correlation analysis...", 85)
	}
	// Sliding-window bursts: repeated occurrences of the same diagnostic
	// event within a bounded window (retry loops, timeouts, flapping).
	report.TemporalClusters = analyzeTemporalClusters(report.Timeline)
	// TF-IDF fuzzy suggestions for log lines the deterministic engines
	// could not classify, against the loaded KB corpus.
	report.KBSuggestions = analyzeKBSuggestions(report.Timeline, kbArticles, report.MatchedTIDs)

	if ctx.Err() != nil {
		return report
	}

	// ---- Phase 6c: data-driven YAML rules (optional, additive) ----
	// Loader problems (invalid severity, unreadable file, syntax error)
	// are diagnostics, not stdout noise: they must reach the report so the
	// GUI can tell the user their rule was skipped and why.
	customRules, ruleDiags := loadAnalysisRules()
	report.AddDiagnostics(ruleDiags)
	if len(customRules) > 0 {
		applyAnalysisRules(dirPath, &report, customRules)
	}

	if ctx.Err() != nil {
		return report
	}

	// ---- Phase 6d: Sequence-based root-cause correlation ----
	// Collapses characteristic cause->effect chains in the timeline (DNS/SRV
	// failover, Kerberos realm+clock skew, watchdog/overload, backend offline)
	// into consolidated root-cause ConfigFindings, so the report stops listing
	// N separate symptoms of M underlying failures.
	if progressFunc != nil {
		progressFunc("Correlating root-cause sequences...", 88)
	}
	correlateSequences(report.Timeline, &report)

	if ctx.Err() != nil {
		return report
	}

	// ---- Phase 7: Final checks ----
	// A fatal log line that proves SSSD cannot start becomes a critical
	// finding before the score and the headline are computed.
	attachFatalLogFindings(&report)

	// Clean up duplicate entries mapped during distributed analysis
	report.Problems = deduplicateProblems(report.Problems)
	report.Warnings = deduplicateProblems(report.Warnings)

	// Next steps: a known rule gets its own commands with the expected output;
	// every other finding gets the generic checks.
	attachNextSteps(&report)

	// Executive summary: aggregate all signals into a health score and a
	// dominant root-cause headline (computed after dedup so the counts are
	// final, and before anonymization so the headline can be scrubbed too).
	computeExecutiveSummary(&report)
	computeTriagePriorities(&report)

	// Final check: Validate if debug_level=9 was set during problems
	if len(report.Problems) > 0 || len(report.SSSDLogErrors) > 0 {
		hasDebug9 := false
		checkDebug := func(line string) {
			if hasDebug9 {
				return
			}
			if strings.Contains(line, "debug_level") && strings.Contains(line, "9") {
				trimmed := strings.ReplaceAll(line, " ", "")
				if strings.Contains(trimmed, "debug_level=9") {
					hasDebug9 = true
				}
			}
		}
		scanFiles(dirPath, []string{"sssd.conf", "sssd.txt"}, checkDebug)

		if report.SssdConfigFound && !hasDebug9 {
			report.Warnings = append(report.Warnings, "[DIAGNOSTIC HINT] SSSD debug level is low. To get better logs, set debug_level=9 in sssd.conf, restart sssd, reproduce the error, and generate a new supportconfig.")
		}
	}

	if ctx.Err() != nil {
		return report
	}

	// Graph + anonymization are shared with raw-log mode (-logdir) so the
	// PII-critical closing steps have exactly one implementation.
	finalizeReport(&report, dirPath, anonymize, progressFunc)

	return report
}

// finalizeReport runs the closing steps every analysis mode shares: build the
// correlation graph, then scrub the report when anonymization is requested.
//
// The graph is built on the RAW (non-anonymized) report so that entity
// extraction can see the real domain/realm/hostname values; anonymizeReport
// then scrubs the graph's Label/Value/Evidence/LineText fields and re-keys the
// entity IDs.
//
// extraTokens carries identity values harvested from evidence: raw-log mode
// derives them from the log lines themselves, where no sssd.conf exists to
// populate the report fields (see logdir.go).
func finalizeReport(r *ReportData, dirPath string, anonymize bool, progressFunc func(string, int), extraTokens ...redactToken) {
	r.Graph = buildCorrelationGraph(r)

	if anonymize {
		if progressFunc != nil {
			progressFunc("Sanitizing PII data...", 95)
		}
		anonymizeReport(r, dirPath, extraTokens...)
	}

	// Last step, after the graph exists and the anonymizer has collapsed the
	// entities that now share an ID: impose a total order on everything the
	// analysis collected from a map, so the same input yields the same bytes.
	canonicalizeReport(r)

	// The finding code is a hash, not data: it survives redaction untouched,
	// and the top-priority line is read from the ordered, scrubbed report so
	// the summary and the first row of the list cannot disagree.
	assignFindingIDs(r)
	recordTopPriority(r)
	recordFirstSteps(r)
}

// redactToken is an identity value harvested from evidence (raw SSSD logs)
// together with the placeholder that must replace it. Raw-log mode derives
// them from the log lines themselves, because without an sssd.conf there is no
// parsed report field to snapshot.
type redactToken struct {
	Value       string
	Replacement string
}

// isRedactableToken reports whether v is a real identity value usable as a
// redaction token. Unknown-value markers must NEVER be substituted: replacing
// constants.RawLogModeNA inside the report would corrupt every field that
// carries it (and the graph would label nodes "redacted-host" without having
// redacted anything).
func isRedactableToken(v string) bool {
	switch v {
	case "", "None", "Not configured", "Unknown", constants.RawLogModeNA:
		return false
	}
	return !strings.HasPrefix(v, "N/A")
}

// parentDomain returns the domain shared with a host name under it, e.g.
// "ad.corp.example" -> "corp.example". It exists because masking a domain as a
// plain substring only covers hosts that CONTAIN it: a report whose only known
// identity is ad_domain = "ad.corp.example" would otherwise ship every
// "dc01.corp.example" the logs mention.
//
// It returns "" unless the value has at least three labels. With only two
// ("corp.example") the full value already covers its subdomains as a substring,
// and going one label shorter would mask the bare word "corp" everywhere.
func parentDomain(v string) string {
	second := strings.LastIndex(v, ".")
	if second <= 0 {
		return ""
	}
	first := strings.LastIndex(v[:second], ".")
	if first < 0 {
		return "" // two labels: the full value is already the shared parent
	}
	return v[first+1:]
}

// sssdDomainSection and sssdDomainsLine extract the domains an sssd.conf
// declares: the "domains = a, b" list and every "[domain/<name>]" section
// header. They are the domains the report names but no ReportData field
// carries, so they need their own redaction list.
var (
	sssdDomainSection = regexp.MustCompile(`(?m)^[ \t]*\[domain/([^\]]+)\]`)
	sssdDomainsLine   = regexp.MustCompile(`(?m)^[ \t]*domains[ \t]*=[ \t]*(.+?)[ \t]*$`)
)

// sssdDomainsInConfig returns the distinct domains declared by an sssd.conf.
// Values that are not domain-shaped (an IP, a bare label, a placeholder) are
// ignored: replacing them would corrupt unrelated text without hiding an
// identity.
func sssdDomainsInConfig(conf string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(value string) {
		value = strings.TrimSpace(strings.Trim(value, `"'`))
		if !strings.Contains(value, ".") || strings.HasPrefix(value, "[") {
			return
		}
		if !isRedactableToken(value) || seen[value] {
			return
		}
		// An IP address is already handled by the IP rule; treating it as a
		// domain name would only produce a confusing placeholder.
		if strings.Trim(value, "0123456789.") == "" {
			return
		}
		seen[value] = true
		out = append(out, value)
	}
	for _, m := range sssdDomainSection.FindAllStringSubmatch(conf, -1) {
		add(strings.SplitN(m[1], "/", 2)[0])
	}
	for _, m := range sssdDomainsLine.FindAllStringSubmatch(conf, -1) {
		for _, part := range strings.Split(m[1], ",") {
			add(part)
		}
	}
	return out
}

// domainRedaction is one literal to replace and what replaces it. Case
// variants are separate entries because a realm is uppercase and a hostname
// lowercase, and the replacement has to keep the case it found.
type domainRedaction struct{ value, replacement string }

// sssdDomainRedactions expands the domains declared in sssd.conf into the
// literals maskString must replace: each domain, its uppercase form, and the
// parent domain (a host named "dc01.a.example.test" contains the parent, not
// the listed sub-domain).
//
// Built once per report, not per string: maskString runs over every field.
// Longer values come first so "a.example.test" is not half-replaced by the
// shorter "example.test" before its own rule applies.
func sssdDomainRedactions(domains []string) []domainRedaction {
	seen := map[string]bool{}
	var out []domainRedaction
	add := func(value, replacement string) {
		if value == "" || seen[value] {
			return
		}
		seen[value] = true
		out = append(out, domainRedaction{value, replacement})
	}
	// The LDAP spelling of the same domain ("dc=corp,dc=internal") is how a
	// search base and a log line write it, and it is longer than the dotted
	// form, so it is added first and the sort below keeps it there.
	addDN := func(domain string) {
		for _, sep := range []string{", ", ","} {
			if dn := dnForm(domain, sep); dn != "" {
				placeholder := dnForm(constants.DomainReplacement, sep)
				add(dn, placeholder)
				add(strings.ToUpper(dn), strings.ToUpper(placeholder))
			}
		}
	}
	for _, domain := range domains {
		// Only a real dotted domain becomes a token: an unknown-value marker
		// ("N/A (raw log mode)") or a placeholder must never be rewritten.
		if !isRedactableToken(domain) || !strings.Contains(domain, ".") {
			continue
		}
		addDN(domain)
		add(domain, constants.DomainReplacement)
		add(strings.ToUpper(domain), strings.ToUpper(constants.DomainReplacement))
		if parent := parentDomain(domain); parent != "" {
			addDN(parent)
			add(parent, constants.DomainReplacement)
			add(strings.ToUpper(parent), strings.ToUpper(constants.DomainReplacement))
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return len(out[i].value) > len(out[j].value) })
	return out
}

// applyRedactToken replaces value (and its case variants — realms are
// uppercase, syslog hosts lowercase) with placeholder. Values without a dot
// are matched on word boundaries so a short hostname never clobbers a longer
// token that merely starts with it (testhost01 must not alter testhost011).
func applyRedactToken(s, value, replacement string) string {
	if replacement == "" || !isRedactableToken(value) {
		return s
	}
	if strings.Contains(value, ".") {
		s = strings.ReplaceAll(s, value, replacement)
		s = strings.ReplaceAll(s, strings.ToLower(value), strings.ToLower(replacement))
		s = strings.ReplaceAll(s, strings.ToUpper(value), strings.ToUpper(replacement))
		return s
	}
	re, err := regexp.Compile(`(?i)\b` + regexp.QuoteMeta(value) + `\b`)
	if err != nil {
		return s
	}
	return re.ReplaceAllString(s, replacement)
}

// dnForm rewrites a dotted domain into its LDAP distinguished-name spelling
// ("corp.internal" -> "dc=corp,dc=internal"). sssd.conf's ldap_search_base and
// the log lines spell the domain that way, so masking only the dotted form
// leaves the customer domain in the config snippet and in the evidence.
func dnForm(domain, sep string) string {
	labels := strings.Split(domain, ".")
	if len(labels) < 2 {
		return ""
	}
	parts := make([]string, 0, len(labels))
	for _, label := range labels {
		if label == "" {
			return ""
		}
		parts = append(parts, "dc="+label)
	}
	return strings.Join(parts, sep)
}

// sssdCredentialValue matches the bind password line of sssd.conf.
var sssdCredentialValue = regexp.MustCompile(`(?im)^(\s*ldap_default_authtok\s*=\s*).*$`)

// maskSSSDSecrets hides the values that are credentials even in a report nobody
// asked to anonymize. The config findings already print the bind password as
// "***"; the snippet now agrees with them.
func maskSSSDSecrets(s string) string {
	return sssdCredentialValue.ReplaceAllString(s, "${1}***")
}

// sssdIdentityKey matches an sssd.conf assignment whose value is an identity or
// a credential rather than a setting: every DN (ldap_default_bind_dn, and the
// pwdlockout DN that lives under the search base), every search base
// (ldap_search_base and the per-map ones), the SASL principal, the bind
// password, and the simple access provider's user lists. Those values are not
// the AD domain and usually share no label with it, so the domain tokens never
// reach them, and the snippet would keep the bind account, the people allowed to
// log in and the organization. ldap_default_authtok_type stays (an enum) and so
// does ldap_user_name (an attribute mapping, not an identity); the group lists
// stay too, because group names are kept.
var sssdIdentityKey = regexp.MustCompile(`(?i)\b(?:ldap_(?:[a-z0-9]+_)*(?:dn|search_base|sasl_authid|default_authtok)|simple_(?:allow|deny)_users)\s*=\s*`)

// sssdNextKey finds the assignment that follows a value on the same line. The
// pattern is case-sensitive and needs an underscore in the name: a DN value can
// hold a space and an RDN ("ou=Domain Controllers, dc=corp"), which is not
// another option, while every sssd option that follows one of the redacted ones
// is lowercase and underscored.
var sssdNextKey = regexp.MustCompile(`\s+[a-z][a-z0-9]*_[a-z0-9_]*\s*=`)

// redactSSSDIdentityValues replaces the value of each of those options and
// keeps everything else: the option name, a second assignment on the same line,
// and whatever follows a ";" separator. The option name is what makes the
// report readable, and the value is the only part that identifies anyone.
func redactSSSDIdentityValues(s string) string {
	matches := sssdIdentityKey.FindAllStringIndex(s, -1)
	if len(matches) == 0 {
		return s
	}
	var b strings.Builder
	last := 0
	for _, match := range matches {
		if match[0] < last {
			continue
		}
		password := strings.Contains(strings.ToLower(s[match[0]:match[1]]), "default_authtok")
		end := sssdValueEnd(s, match[1], password)
		b.WriteString(s[last:match[1]])
		b.WriteString(constants.RedactedMarker)
		last = end
	}
	b.WriteString(s[last:])
	return b.String()
}

// sssdValueEnd returns where the value starting at i ends: with the line, at a
// ";" separator, or before the next assignment on the same line, whichever
// comes first. The authtok is a password that may contain any character, so it
// always takes the rest of the line.
func sssdValueEnd(s string, i int, password bool) int {
	rest := s[i:]
	if nl := strings.IndexByte(rest, '\n'); nl >= 0 {
		rest = rest[:nl]
	}
	if password {
		return i + len(rest)
	}
	end := len(rest)
	if next := sssdNextKey.FindStringIndex(rest); next != nil {
		end = next[0]
	}
	if sep := strings.IndexByte(rest[:end], ';'); sep >= 0 {
		end = sep
	}
	return i + end
}

// dnStructuralAttr is the attribute a DN starts with when it reaches the report
// without its option name: cn, ou, dc or st. The other attributes (o, l, c, uid)
// still match inside a DN that starts structurally; a run that starts with a
// single-letter one is left alone, because "c=1,l=2" and similar short pairs
// are also ordinary text, not an identity.
const (
	dnStructuralAttrs = `cn|ou|dc|st`
	// dnAnyAttrs is every attribute a later component of a DN can carry.
	dnAnyAttrs = dnStructuralAttrs + `|o|l|c|uid`
)

// distinguishedNamePattern matches a distinguished name: two or more components
// of an attribute name and a value. The spaces around "=" are part of the
// match, because openssl's default subject spelling prints them: "CN = host,
// O = Organization". A value can hold a space ("OU=Domain Controllers"), so an
// unquoted DN followed by prose takes that prose with it; the DN still goes,
// which is the part that matters.
var distinguishedNamePattern = regexp.MustCompile(`(?i)\b(?:` + dnStructuralAttrs +
	`)\s*=\s*[^,;()"'=\n]+(?:\s*,\s*(?:` + dnAnyAttrs + `)\s*=\s*[^,;()"'=\n]+)+`)

// redactDistinguishedNames hides a DN that reaches the report without its option
// name — the subject of a certificate, the filter ldap_access_filter carries, a
// log line — where the option-key redaction cannot see it. Only the DN of the
// anonymized domain keeps its spelling: the domain tokens have already rewritten
// it into the placeholder, and it names no one.
func redactDistinguishedNames(s string) string {
	placeholder := dnForm(constants.DomainReplacement, ",")
	return distinguishedNamePattern.ReplaceAllStringFunc(s, func(dn string) string {
		if strings.EqualFold(strings.ReplaceAll(dn, " ", ""), placeholder) {
			return dn
		}
		return constants.RedactedMarker
	})
}

// redactedUserMarker is what a user name becomes. The e-mail rule writes the
// same marker in front of its domain; a bare account keeps no domain at all.
const redactedUserMarker = "[REDACTED_USER]"

// logUserNamePatterns match an account that a log line marks as one, with the
// account in the first submatch:
//   - "failed for user bob", "denied for user [alice]" — the denial lines;
//   - "Input name: alice" (the NSS responder) and "sAMAccountName=alice" (the
//     LDAP filter);
//   - "user=alice" — SSSD's own lines — and "user [alice]", which Samba writes
//     in "Authentication for user [alice] ... FAILED".
//
// The group takes the brackets with the name, so the placeholder replaces the
// pair and the text keeps one pair of brackets, not two.
//
// A bare name with no label and no domain is left alone. "For user
// authentication", "for user overrides" and "for user and group" are ordinary
// prose in the report's own text, so a rule that guessed would rewrite the text
// without hiding an identity. docs/anonymization.md lists that limit.
var logUserNamePatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\b(?:failed|denied)\s+for user\s+(\[?[A-Za-z0-9][A-Za-z0-9._@\\-]*\]?)`),
	regexp.MustCompile(`(?i)\b(?:input name|samaccountname)\s*[=:]\s*(\[?[A-Za-z0-9][A-Za-z0-9._@\\-]*\]?)`),
	regexp.MustCompile(`(?i)\buser\s*=\s*(\[?[A-Za-z0-9][A-Za-z0-9._@\\-]*\]?)`),
	regexp.MustCompile(`(?i)\buser\s+(\[[A-Za-z0-9][A-Za-z0-9._@\\-]*\])`),
}

// qualifiedUserNamePattern matches a name that carries its domain in front of
// it, the one form that needs no label. The part before the backslash must look
// like a domain: a NetBIOS name ("EXAMPLE", capitals, at most 15 characters) or
// a realm ("EXAMPLE.TEST", a dotted name). Without that, a path loses its file
// name: "logs\report.txt" and "\\server\share" are not accounts, and a
// leading backslash never starts a domain.
//
// Submatches: 1 is the character before the token (kept), 2 the whole qualified
// name ("CORP\alice") and 3 the account alone.
var qualifiedUserNamePattern = regexp.MustCompile(`(^|[^A-Za-z0-9.\\-])((?:[A-Z][A-Z0-9-]{1,14}|[A-Za-z0-9][A-Za-z0-9.-]*\.[A-Za-z0-9-]+)\\+([A-Za-z0-9][A-Za-z0-9._-]*))`)

// redactUserNames hides the accounts the log excerpts and the findings quote.
// A qualified name keeps its domain only when the domain rules already turned
// it into a placeholder: otherwise the domain in front of the account is an
// identity too, and it names the customer even when no Samba section was
// collected.
func redactUserNames(s string) string {
	for _, pattern := range logUserNamePatterns {
		s = replaceUserName(pattern, s, 1)
	}
	return redactQualifiedNames(s)
}

// redactQualifiedNames rewrites both halves of a qualified account
// ("CORP\\alice"): a dotted domain becomes the domain placeholder, a NetBIOS
// name the workgroup one, and the account becomes redactedUserMarker. The two
// halves are done in one pass, because the second pass would no longer see the
// domain: the account in front of which it sits has already lost its name. A
// placeholder already in place stays as it is, so anonymizing twice changes
// nothing.
func redactQualifiedNames(s string) string {
	return qualifiedUserNamePattern.ReplaceAllStringFunc(s, func(match string) string {
		parts := qualifiedUserNamePattern.FindStringSubmatch(match)
		if parts == nil {
			return match
		}
		// The domain is what comes before the last backslash of the token.
		domain, account := parts[2], parts[3]
		cut := strings.LastIndexByte(domain, '\\')
		if cut <= 0 {
			return match
		}
		domain = domain[:cut]
		placeholder := constants.WorkgroupReplacement
		if strings.Contains(domain, ".") {
			placeholder = constants.DomainReplacement
		}
		if !strings.EqualFold(domain, placeholder) && !strings.HasPrefix(strings.ToUpper(domain), "REDACTED") {
			domain = placeholder
		}
		if !strings.HasPrefix(strings.ToUpper(account), "REDACTED") {
			account = redactedUserMarker
		}
		// The token ends the match, so what precedes it is the kept prefix.
		return match[:len(match)-len(parts[2])] + domain + `\` + account
	})
}

// replaceUserName applies one pattern and replaces the text of one submatch, so
// the label ("failed for user ") and the domain ("example.com\") survive. A
// placeholder must come out of a second pass unchanged: anonymizing twice is a
// promise, and "user [REDACTED_USER]" must not become "user [[REDACTED_USER]".
func replaceUserName(pattern *regexp.Regexp, s string, group int) string {
	start, end := 2*group, 2*group+1
	return pattern.ReplaceAllStringFunc(s, func(match string) string {
		loc := pattern.FindStringSubmatchIndex(match)
		if loc == nil || loc[start] < 0 {
			return match
		}
		name := strings.Trim(match[loc[start]:loc[end]], "[]")
		if strings.HasPrefix(strings.ToUpper(name), "REDACTED") {
			return match
		}
		return match[:loc[start]] + redactedUserMarker + match[loc[end]:]
	})
}

// anonymizeReport heavily scrubs PII from the report to ensure safe sharing.
// dirPath is the analyzed supportconfig directory: it is used read-only as a
// last-resort source for the server short hostname (uname nodename) when the
// parsed report fields do not carry it.
// extraTokens are additional identity values to scrub (raw-log mode, see
// logdir.go).
func anonymizeReport(r *ReportData, dirPath string, extraTokens ...redactToken) {
	ipRegex := regexp.MustCompile(`\b(?:[0-9]{1,3}\.){3}[0-9]{1,3}\b`)
	macRegex := regexp.MustCompile(`(?i)\b(?:[0-9a-f]{2}[:-]){5}[0-9a-f]{2}\b`)
	ipv6Regex := regexp.MustCompile(`(?i)\b(?:[a-f0-9]{1,4}:){7}[a-f0-9]{1,4}\b|\b(?:[a-f0-9]{1,4}:){1,7}:|\b:(?::[a-f0-9]{1,4}){1,7}\b`)
	emailRegex := regexp.MustCompile(`(?i)\b[a-z0-9._%+-]+@[a-z0-9.-]+\.[a-z]{2,}\b`)

	// Snapshot the original domain/realm/AD-domain/hostname BEFORE any field
	// is overwritten with its placeholder, and BEFORE r.KernelVersion itself
	// is masked below. maskString must be able to match the real values even
	// after SearchDomain/KerberosRealm themselves are mutated below, otherwise
	// any string scrubbed later (SSSDConfigSnippet, Problems, Warnings, ...)
	// would no longer match the original domain.
	origDomain := r.SearchDomain
	origRealm := r.KerberosRealm
	origAdDomain := r.AdDomain
	origHostname := r.Hostname

	// Domains that exist only inside sssd.conf were never redacted: the
	// fields above are the DNS search domain and ad_domain, so a domain named
	// only by "[domain/<name>]" or by the "domains = a, b" list survived in
	// the config snippet, in finding messages, in provenance keys
	// ("domain/<name>.<key>") and in the graph entities. Collect them from the
	// raw config BEFORE any field is masked.
	origSSSDDomains := sssdDomainsInConfig(r.SSSDConfigSnippet)

	// One list of identity literals, longest first: a shorter domain that is a
	// prefix of a longer one ("corp.com" inside "corp.com.au") must not rewrite
	// the longer token before its own rule runs, or the report keeps
	// "example.com.au". Each domain also carries its LDAP DN spelling, so a
	// search base becomes "dc=example,dc=com" instead of staying raw.
	domainTokens := sssdDomainRedactions(append([]string{origDomain, origAdDomain}, origSSSDDomains...))
	// The realm follows the same rule as every other domain value: only a
	// dotted value is an identity. A single label (a short realm name such as
	// "EXAMPLE") is also an ordinary word, and replacing it would rewrite the
	// text of every finding and log line that contains it.
	if isRedactableToken(origRealm) && strings.Contains(origRealm, ".") {
		domainTokens = append(domainTokens,
			domainRedaction{origRealm, strings.ToUpper(constants.DomainReplacement)},
			domainRedaction{strings.ToLower(origRealm), constants.DomainReplacement})
		sort.SliceStable(domainTokens, func(i, j int) bool { return len(domainTokens[i].value) > len(domainTokens[j].value) })
	}

	// Hostname fallback chain: report.Hostname comes from "Hostname:" in
	// basic-environment.txt, but minimal or GDPR-restricted supportconfigs may
	// not have it. The uname line ("Linux <nodename> ...", with or without the
	// "Kernel:" prefix) then is the only record of the server name — and,
	// crucially, the nodename IS the bare short hostname that syslog prefixes
	// every log line with. Without this fallback the short hostname in SSSD
	// Error Log examples (and every other raw-log excerpt) survives
	// anonymization untouched.
	// NOTE: the nodename does not have to equal a "Hostname:" value seen
	// elsewhere: whatever token sits in the nodename slot is treated as the
	// short hostname.
	// The uname line may live either in the parsed r.KernelVersion field or,
	// when the supportconfig section has an unexpected shape, only in the raw
	// basic-environment.txt file — scan the file directly as a last resort so
	// a missing KernelVersion can never silently disable the redaction.
	// The scan is read-only and bounded (first 200 lines); failures are
	// ignored because redaction is best-effort.
	if origHostname == "" && dirPath != "" {
		candidates := []string{r.KernelVersion}
		if data, err := os.ReadFile(filepath.Join(dirPath, "basic-environment.txt")); err == nil {
			lines := strings.Split(string(data), "\n")
			if len(lines) > 200 {
				lines = lines[:200]
			}
			candidates = append(candidates, lines...)
		}
		for _, candidate := range candidates {
			fields := strings.Fields(candidate)
			// Accept "Linux <node> ...", "Kernel: Linux <node> ..." and the
			// short "Kernel: <node> ..." variant seen in supportconfigs.
			start := -1
			switch {
			case len(fields) >= 2 && fields[0] == "Linux":
				start = 1
			case len(fields) >= 3 && fields[0] == "Kernel:" && fields[1] == "Linux":
				start = 2
			case len(fields) >= 2 && fields[0] == "Kernel:" && fields[1] != "Linux":
				start = 1
			}
			if start > 0 {
				if node := fields[start]; node != "" && node != "Linux" {
					origHostname = node
					break
				}
			}
		}
	}

	// The syslog/rsyslog prefix in Examples/RawLog lines is the bare SHORT
	// hostname ("Aug 18 ... testhost01 ldap_child[1]: ..."): it matches neither
	// the FQDN nor "<short>.example.com" forms. Redact it with a word-boundary
	// regex so "testhost01" is replaced but longer tokens like "testhost011" or
	// "x-testhost01" are not. The match is case-insensitive because syslog
	// hostnames are conventionally lowercased even when the FQDN is not.
	// NOTE: unlike the exact-FQDN replacement, this fires on the SHORT name
	// alone — including when the FQDN was never known (fallback above).
	var shortHostRegex *regexp.Regexp
	if shortHost := strings.SplitN(origHostname, ".", 2)[0]; shortHost != "" &&
		len(shortHost) >= 4 {
		shortHostRegex = regexp.MustCompile(`(?i)\b` + regexp.QuoteMeta(shortHost) + `\b`)
	}

	// The workgroup is the NetBIOS name of the customer's AD domain: a single
	// label, so no domain rule sees it, and it is quoted by the samba section,
	// by the findings and by the log excerpts ("CORP\\jdoe" — the account is
	// redacted by redactUserNames, the domain in front of it was not). A word
	// boundary keeps it from rewriting a longer token, and the match ignores
	// case because syslog and smb.conf do not agree on it.
	// A report that is anonymized again carries the placeholder itself: rewriting
	// it would turn "example.com" into "EXAMPLE.com".
	var workgroupRegex *regexp.Regexp
	if r.Samba != nil && isRedactableToken(r.Samba.Workgroup) &&
		!strings.EqualFold(r.Samba.Workgroup, constants.WorkgroupReplacement) {
		workgroupRegex = regexp.MustCompile(`(?i)\b` + regexp.QuoteMeta(r.Samba.Workgroup) + `\b`)
	}

	maskString := func(s string) string {
		s = ipRegex.ReplaceAllString(s, "XXX.XXX.XXX.XXX")
		s = ipv6Regex.ReplaceAllString(s, "XXXX:XXXX::XXXX")
		s = macRegex.ReplaceAllString(s, "XX:XX:XX:XX:XX:XX")
		s = emailRegex.ReplaceAllString(s, redactedUserMarker+"@example.com")

		// Raw-log mode (extraTokens): scrub the harvested identity values
		// BEFORE the field-driven replacements below, so a FQDN host
		// (dc01.example.test) is replaced as a whole instead of losing only
		// its domain part and keeping the host label.
		for _, tok := range extraTokens {
			s = applyRedactToken(s, tok.Value, tok.Replacement)
		}

		// Domain-like identities: the search domain, the realm, ad_domain, every
		// domain the snippet declares, the shared parent of the AD domain, and
		// the DN spelling of each. The "[section].key" structure of a SourceKey
		// survives: "domain/corp.internal.key" -> "domain/example.com.key".
		for _, token := range domainTokens {
			s = strings.ReplaceAll(s, token.value, token.replacement)
		}
		if workgroupRegex != nil {
			s = workgroupRegex.ReplaceAllString(s, constants.WorkgroupReplacement)
		}
		if isRedactableToken(origHostname) {
			s = strings.ReplaceAll(s, origHostname, "redacted-host")
			// The hostname entity Value is scrubbed the same way: by the time
			// the graph lane runs below, the FQDN above has already collapsed
			// its domain ("testhost02.example.test" -> "testhost02.example.com"),
			// so the FQDN match no longer hits. Redact the short hostname too
			// so the server name is not recoverable ("testhost02.example.com"
			// -> "redacted-host"), while unrelated "example.com" values that
			// never referenced the host are left untouched.
			if short := strings.SplitN(origHostname, ".", 2)[0]; short != "" && short != origHostname {
				s = strings.ReplaceAll(s, short+"."+constants.DomainReplacement, "redacted-host")
			}
			if shortHostRegex != nil {
				s = shortHostRegex.ReplaceAllString(s, "redacted-host")
			}
		}
		// uname -a starts with "Linux <nodename> <release> <machine> ... <os>".
		// The nodename is often a SHORT name (e.g. "srv123") that differs from
		// report.Hostname (e.g. the FQDN "srv123.example.com"), so the exact
		// r.Hostname substitution above cannot match it. Redact the nodename
		// token directly (the second whitespace-separated field) to harden the
		// kernel version (and any copied uname line) against hostname leaks.
		if strings.HasPrefix(s, "Linux ") {
			parts := strings.Fields(s)
			if len(parts) > 2 {
				s = "Linux redacted-host " + strings.Join(parts[2:], " ")
			}
		}
		// Last, because it replaces a whole value rather than a token: an
		// identity the rules above rewrote inside it is gone with it.
		s = redactSSSDIdentityValues(s)
		s = redactUserNames(s)
		// A DN without an option name is only recognisable by its shape, so it
		// runs on what the rules above left: a redacted option value is already
		// [REDACTED], and a domain DN has become its placeholder.
		s = redactDistinguishedNames(s)
		return s
	}

	r.HardwareManufacturer = "[REDACTED]"
	r.HardwareModel = "[REDACTED]"
	r.VirtualIdentity = "[REDACTED]"
	r.SCCStatus = "[REDACTED]"

	// The kernel version is the uname -a line, which embeds the server's
	// hostname (e.g. "Linux prod-server-01 5.14.21-...#1 SMP ... x86_64").
	// maskString now redacts the hostname/domain/IP parts while preserving the
	// actual kernel-release information.
	// NOTE: this must run AFTER the hostname fallback above (which reads the
	// raw r.KernelVersion nodename): masking first would destroy the very
	// token the fallback needs.
	r.KernelVersion = maskString(r.KernelVersion)

	for i, ns := range r.Nameservers {
		r.Nameservers[i] = maskString(ns)
	}
	// Configuration findings embed the offending config lines (domains, IPs):
	// scrub message and evidence BEFORE r.SearchDomain is overwritten with
	// the placeholder, so the original domain can still be matched.
	for i := range r.ConfigFindings {
		r.ConfigFindings[i].Message = maskString(r.ConfigFindings[i].Message)
		r.ConfigFindings[i].Evidence = maskString(r.ConfigFindings[i].Evidence)
		for j := range r.ConfigFindings[i].NextSteps {
			r.ConfigFindings[i].NextSteps[j].Title = maskString(r.ConfigFindings[i].NextSteps[j].Title)
			r.ConfigFindings[i].NextSteps[j].Command = maskString(r.ConfigFindings[i].NextSteps[j].Command)
			r.ConfigFindings[i].NextSteps[j].Expected = maskString(r.ConfigFindings[i].NextSteps[j].Expected)
		}
		// SourceKey/SourcePath carry the raw domain in provenance strings
		// such as "domain/example.test.ldap_id_mapping" (the section name is
		// the domain in per-domain sssd.conf sections). They were never
		// scrubbed and leaked the domain even when Message/Evidence were
		// redacted.
		r.ConfigFindings[i].SourceKey = maskString(r.ConfigFindings[i].SourceKey)
		r.ConfigFindings[i].SourcePath = maskString(r.ConfigFindings[i].SourcePath)
	}
	// The top-of-report plan copies finding fields: scrub it too so a report
	// anonymized after recordFirstSteps cannot leak through this shortcut.
	for i := range r.FirstSteps {
		r.FirstSteps[i].Message = maskString(r.FirstSteps[i].Message)
		r.FirstSteps[i].Title = maskString(r.FirstSteps[i].Title)
		r.FirstSteps[i].Command = maskString(r.FirstSteps[i].Command)
		r.FirstSteps[i].Expected = maskString(r.FirstSteps[i].Expected)
	}

	// The Samba/winbind section names the realm, the workgroup and the idmap
	// domains. They are identities like the rest, so they are scrubbed with the
	// same masker before the top-level fields below are overwritten.
	if r.Samba != nil {
		r.Samba.Realm = maskString(r.Samba.Realm)
		r.Samba.Workgroup = maskString(r.Samba.Workgroup)
		r.Samba.Summary = maskString(r.Samba.Summary)
		r.Samba.IDMap.Summary = maskString(r.Samba.IDMap.Summary)
		for i := range r.Samba.IDMap.Ranges {
			r.Samba.IDMap.Ranges[i].Domain = maskString(r.Samba.IDMap.Ranges[i].Domain)
		}
		for i := range r.Samba.IDMap.Overlaps {
			r.Samba.IDMap.Overlaps[i] = maskString(r.Samba.IDMap.Overlaps[i])
		}
		for i := range r.Samba.IDMap.SambaOverlaps {
			r.Samba.IDMap.SambaOverlaps[i] = maskString(r.Samba.IDMap.SambaOverlaps[i])
		}
		for i := range r.Samba.Winbind.Evidence {
			r.Samba.Winbind.Evidence[i] = maskString(r.Samba.Winbind.Evidence[i])
		}
	}

	// Definition diagnostics embed local file paths (home directories, host
	// names in file names): scrub them like every other provenance field.
	for i := range r.Diagnostics {
		r.Diagnostics[i].File = maskString(r.Diagnostics[i].File)
		r.Diagnostics[i].Message = maskString(r.Diagnostics[i].Message)
	}

	// The executive-summary headline embeds finding text (domains, realms):
	// scrub it BEFORE r.SearchDomain is overwritten with the placeholder,
	// otherwise the original domain could no longer be matched.
	// (Same ordering constraint as the Problems/Warnings scrubbing above.)
	r.Summary.Headline = maskString(r.Summary.Headline)

	// Overwrite the top-level AD domain and FQDN with their placeholders
	// AFTER every embedding field has been scrubbed against the originals
	// (origAdDomain/origHostname were snapshotted at the top of this
	// function). This closes the leak where /ad_domain and /hostname
	// exposed the raw internal domain and server name.
	r.SearchDomain = maskString(r.SearchDomain)
	r.KerberosRealm = maskString(r.KerberosRealm)
	if isRedactableToken(origAdDomain) {
		r.AdDomain = constants.DomainReplacement
	}
	if isRedactableToken(origHostname) {
		r.Hostname = "redacted-host"
	}

	for i, p := range r.Problems {
		r.Problems[i] = maskString(p)
	}
	for i, w := range r.Warnings {
		r.Warnings[i] = maskString(w)
	}
	for i, mac := range r.MACDenialExamples {
		r.MACDenialExamples[i] = maskString(mac)
	}
	for i := range r.SSSDLogErrors {
		r.SSSDLogErrors[i].Description = maskString(r.SSSDLogErrors[i].Description)
		for j, ex := range r.SSSDLogErrors[i].Examples {
			r.SSSDLogErrors[i].Examples[j] = maskString(ex)
		}
	}
	for i := range r.MatchedTIDs {
		for j, ev := range r.MatchedTIDs[i].Evidence {
			r.MatchedTIDs[i].Evidence[j] = maskString(ev)
		}
	}
	r.SSSDConfigSnippet = maskString(r.SSSDConfigSnippet)

	// Timeline, temporal cluster and KB suggestion samples are raw-log
	// excerpts (syslog prefix + service tokens): they carry the same short
	// hostname, IPs and domains as SSSDLogErrors.Examples, so scrub them too.
	for i := range r.Timeline {
		r.Timeline[i].Message = maskString(r.Timeline[i].Message)
		r.Timeline[i].RawLog = maskString(r.Timeline[i].RawLog)
		for j, s := range r.Timeline[i].Samples {
			r.Timeline[i].Samples[j] = maskString(s)
		}
	}
	for i := range r.TemporalClusters {
		r.TemporalClusters[i].Description = maskString(r.TemporalClusters[i].Description)
		r.TemporalClusters[i].SampleRawLog = maskString(r.TemporalClusters[i].SampleRawLog)
	}
	for i := range r.KBSuggestions {
		r.KBSuggestions[i].SampleLine = maskString(r.KBSuggestions[i].SampleLine)
	}
	for i, h := range r.HostsIssues {
		r.HostsIssues[i] = maskString(h)
	}

	// Scrub the correlation graph's entity labels/values and source line text
	// so the frontend never sees raw PII (domains, IPs, hostnames).
	// AdDomain and Hostname are not covered by maskString (which only handles
	// SearchDomain/KerberosRealm), so we explicitly replace them here.
	for i := range r.Graph.Entities {
		r.Graph.Entities[i].Label = maskString(r.Graph.Entities[i].Label)
		r.Graph.Entities[i].Value = maskString(r.Graph.Entities[i].Value)
		if isRedactableToken(r.AdDomain) {
			r.Graph.Entities[i].Label = strings.ReplaceAll(r.Graph.Entities[i].Label, r.AdDomain, "example.com")
			r.Graph.Entities[i].Value = strings.ReplaceAll(r.Graph.Entities[i].Value, r.AdDomain, "example.com")
		}
		if isRedactableToken(r.Hostname) {
			r.Graph.Entities[i].Label = strings.ReplaceAll(r.Graph.Entities[i].Label, r.Hostname, "redacted-host")
			r.Graph.Entities[i].Value = strings.ReplaceAll(r.Graph.Entities[i].Value, r.Hostname, "redacted-host")
		}
		if isRedactableToken(origAdDomain) {
			r.Graph.Entities[i].Label = strings.ReplaceAll(r.Graph.Entities[i].Label, origAdDomain, "example.com")
			r.Graph.Entities[i].Value = strings.ReplaceAll(r.Graph.Entities[i].Value, origAdDomain, "example.com")
		}
		if isRedactableToken(origHostname) {
			r.Graph.Entities[i].Label = strings.ReplaceAll(r.Graph.Entities[i].Label, origHostname, "redacted-host")
			r.Graph.Entities[i].Value = strings.ReplaceAll(r.Graph.Entities[i].Value, origHostname, "redacted-host")
		}
	}
	for i := range r.Graph.Findings {
		r.Graph.Findings[i].Message = maskString(r.Graph.Findings[i].Message)
		r.Graph.Findings[i].Evidence = maskString(r.Graph.Findings[i].Evidence)
		// Like ConfigFindings, graph findings carry the raw domain in
		// SourceKey ("domain/<domain>.<key>"); scrub both provenance fields.
		r.Graph.Findings[i].SourceKey = maskString(r.Graph.Findings[i].SourceKey)
		r.Graph.Findings[i].SourcePath = maskString(r.Graph.Findings[i].SourcePath)
		if isRedactableToken(r.AdDomain) {
			r.Graph.Findings[i].Evidence = strings.ReplaceAll(r.Graph.Findings[i].Evidence, r.AdDomain, "example.com")
		}
		if isRedactableToken(r.Hostname) {
			r.Graph.Findings[i].Evidence = strings.ReplaceAll(r.Graph.Findings[i].Evidence, r.Hostname, "redacted-host")
		}
	}
	for i := range r.Graph.Sources {
		r.Graph.Sources[i].LineText = maskString(r.Graph.Sources[i].LineText)
		if isRedactableToken(r.AdDomain) {
			r.Graph.Sources[i].LineText = strings.ReplaceAll(r.Graph.Sources[i].LineText, r.AdDomain, "example.com")
		}
		if isRedactableToken(r.Hostname) {
			r.Graph.Sources[i].LineText = strings.ReplaceAll(r.Graph.Sources[i].LineText, r.Hostname, "redacted-host")
		}
	}
	// Re-key entity IDs so they no longer embed raw PII: the entity IDs are
	// content hashes of their (kind, value) and, unlike Labels/Values, were
	// never scrubbed. Recompute them from the scrubbed values and rewrite
	// every edge endpoint that referenced the old IDs; collapse entities
	// that now share the same ID (e.g. domain + search-domain both mapping
	// to example.com).
	idRemap := map[string]string{}
	scrubbedEntities := make([]GraphEntity, 0, len(r.Graph.Entities))
	scrubbedIndex := map[string]int{}
	for i := range r.Graph.Entities {
		e := r.Graph.Entities[i]
		oldID := e.ID
		e.ID = entityID(e.Kind, e.Value)
		newID := e.ID
		idRemap[oldID] = newID
		if idx, ok := scrubbedIndex[newID]; ok {
			if e.Severity > scrubbedEntities[idx].Severity {
				scrubbedEntities[idx].Severity = e.Severity
			}
			continue
		}
		scrubbedIndex[newID] = len(scrubbedEntities)
		scrubbedEntities = append(scrubbedEntities, e)
	}
	r.Graph.Entities = scrubbedEntities
	for i := range r.Graph.Edges {
		if to, ok := idRemap[r.Graph.Edges[i].From]; ok {
			r.Graph.Edges[i].From = to
		}
		if to, ok := idRemap[r.Graph.Edges[i].To]; ok {
			r.Graph.Edges[i].To = to
		}
	}
	dedupEdges := make([]GraphEdge, 0, len(r.Graph.Edges))
	seenEdges := map[GraphEdge]struct{}{}
	for _, e := range r.Graph.Edges {
		if _, ok := seenEdges[e]; ok {
			continue
		}
		seenEdges[e] = struct{}{}
		dedupEdges = append(dedupEdges, e)
	}
	r.Graph.Edges = dedupEdges
}

// CompareConfigs runs the full analysis pipeline on two supportconfig
// directories and returns a ComparisonReport describing the delta between
// them: which findings are common, which are unique to A or B, and the
// health-score difference (B − A). A positive delta means B is healthier.
//
// By default or when anonymize is true, both sides are analyzed with anonymization
// enabled so the caller can freely forward the report to a UI or external system.
func CompareConfigs(dirA, dirB string, progressFunc func(string, int)) ComparisonReport {
	return CompareConfigsAnonymized(dirA, dirB, true, progressFunc)
}

// CompareConfigsAnonymized runs the differential analysis pipeline with
// explicit anonymization control.
func CompareConfigsAnonymized(dirA, dirB string, anonymize bool, progressFunc func(string, int)) ComparisonReport {
	// progressFunc is optional here, exactly as in analyzeData/analyzeLogsOnly:
	// a GUI caller passing nil used to panic on the first progress report.
	if progressFunc == nil {
		progressFunc = func(string, int) {}
	}
	progressFunc(constants.MsgInitializing, constants.ProgressStart)

	progressFunc("Analyzing first supportconfig…", 10)
	reportA := analyzeData(context.Background(), dirA, anonymize, func(msg string, pct int) {
		// Map the sub-analysis progress 0..100 onto the global 10..45 band.
		scaled := 10 + int(float64(pct)*0.35)
		progressFunc(msg, scaled)
	})

	progressFunc("Analyzing second supportconfig…", 50)
	reportB := analyzeData(context.Background(), dirB, anonymize, func(msg string, pct int) {
		scaled := 50 + int(float64(pct)*0.35)
		progressFunc(msg, scaled)
	})

	progressFunc("Computing delta…", 90)

	keySet := func(r ReportData) map[string]struct{} {
		m := make(map[string]struct{})
		for _, f := range r.ConfigFindings {
			m[compareFindingKey(f)] = struct{}{}
		}
		for _, c := range r.TemporalClusters {
			m["cluster||"+c.Description] = struct{}{}
		}
		return m
	}

	setA := keySet(reportA)
	setB := keySet(reportB)

	var common, onlyInA, onlyInB []string
	for k := range setA {
		if _, ok := setB[k]; ok {
			common = append(common, k)
		} else {
			onlyInA = append(onlyInA, k)
		}
	}
	for k := range setB {
		if _, ok := setA[k]; !ok {
			onlyInB = append(onlyInB, k)
		}
	}

	progressFunc(constants.MsgAnalysisComplete, constants.ProgressComplete)

	comparison := ComparisonReport{
		A:          reportA,
		B:          reportB,
		Common:     common,
		OnlyInA:    onlyInA,
		OnlyInB:    onlyInB,
		ScoreDelta: reportB.Summary.HealthScore - reportA.Summary.HealthScore,
	}
	canonicalizeComparison(&comparison)
	return comparison
}
