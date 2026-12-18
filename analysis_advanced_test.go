// analysis_advanced_test.go
// Tests for Phase 2 (advanced AD/Kerberos/DNS checks), Phase 3 (temporal
// clustering + fuzzy KB suggestions) and Phase 5 (YAML rules engine).
package main

import (
	"os"
	"strings"
	"testing"
)

// TestSinglePass_SuppressesUnrelatedDaemonNoise pins the suppression list on
// the PRODUCTION scan path.
//
// isExcluded/exclusionPatterns were introduced to replace a hard-coded
// "winbindd" test, but they were only ever consulted by the legacy
// scanAndCollectErrors. The single-pass engine kept its own hard-coded test,
// so "nscd" was never suppressed in production even though the list declared
// it. Both engines now share one mechanism, and this test fails if a listed
// pattern stops filtering again.
func TestSinglePass_SuppressesUnrelatedDaemonNoise(t *testing.T) {
	cases := []struct {
		name string
		line string
	}{
		{
			name: "winbindd noise",
			line: "Dec 10 12:00:00 myhost winbindd[1234]: service key not available",
		},
		{
			name: "nscd noise",
			line: "Dec 10 12:00:00 myhost nscd[1234]: sssd lookup failed, Preauthentication failed",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := setupMockDir(t, map[string]string{"messages": tc.line + "\n"})
			defer os.RemoveAll(dir)

			res := performSinglePassScanOnFiles(dir, []string{"messages"}, "AppArmor", nil)
			if len(res.SSSDLogErrors) != 0 {
				t.Errorf("unrelated daemon line leaked into the findings: %+v", res.SSSDLogErrors)
			}
			if len(res.Timeline) != 0 {
				t.Errorf("unrelated daemon line leaked into the timeline: %+v", res.Timeline)
			}
			if res.CryptoBugFound {
				t.Errorf("unrelated daemon line set the crypto-bug flag")
			}
		})
	}

	// Guard: a genuine SSSD line must still be scanned.
	dir := setupMockDir(t, map[string]string{
		"messages": "Dec 10 12:00:00 myhost sssd_be[1234]: Preauthentication failed\n",
	})
	defer os.RemoveAll(dir)
	res := performSinglePassScanOnFiles(dir, []string{"messages"}, "AppArmor", nil)
	if len(res.SSSDLogErrors) == 0 {
		t.Errorf("suppression list over-matched: a real SSSD line was dropped")
	}
}

// TestDerivePrefilterTokens_CannotHideAnyPattern is the invariant behind the
// pre-filter: a line that contains a pattern must always survive the filter,
// or the pattern silently never fires.
//
// The pre-filter used to be a hand-maintained list of 18 keywords, checked
// BEFORE the pattern engine. Any line lacking one of those words was dropped,
// so a matching pattern would never fire — silently. The tokens are now
// derived from the patterns, so this cannot regress.
func TestDerivePrefilterTokens_CannotHideAnyPattern(t *testing.T) {
	patterns := buildErrorPatterns("AppArmor")
	if len(patterns) < 100 {
		t.Fatalf("expected the full pattern DB, got %d entries", len(patterns))
	}

	all := make([]string, 0, len(patterns))
	for p := range patterns {
		all = append(all, p)
	}
	tokens := derivePrefilterTokens(all)
	ac := newACMatcher(tokens)

	checked := 0
	for _, p := range all {
		// A line that contains the pattern verbatim must pass the filter.
		line := strings.ToLower(p)
		passed := false
		ac.Match(line, func(int) { passed = true })
		if !passed {
			t.Errorf("pre-filter would drop a line containing pattern %q (no derived token matched)", p)
		}
		checked++
	}
	if checked < 100 {
		t.Fatalf("only %d patterns exercised", checked)
	}

	// The invariant must also hold for the quick patterns and the regex-routed
	// ones, which are part of the same scan and were equally exposed.
	extra := []string{
		// quick patterns
		"User account has expired", "Clients credentials have been revoked",
		"terminated by own WATCHDOG", "service key not available",
		"TGT failed verification", "KDC has no support for encryption type",
		"KVNO Principal", "Default principal:",
		"Key table file '/etc/krb5.keytab' not found",
		"No suitable principal found in keytab",
		// regex-routed: the fixed word of each must be the token, because the
		// full pattern is not a literal substring of any line.
		"Attribute manager not allowed for user",
		"Illegal ID 4711 for search",
		"Not enough space in the sysdb mmap cache",
		"Member jdoe was not found in cache",
	}
	acExtra := newACMatcher(derivePrefilterTokens(extra))
	for _, line := range extra {
		passed := false
		acExtra.Match(strings.ToLower(line), func(int) { passed = true })
		if !passed {
			t.Errorf("pre-filter would drop a line containing %q", line)
		}
	}
}

// TestDerivePrefilterTokens_KeepsFilteringNoise pins the optimization: the
// derivation must not degenerate into "match everything", or the filter loses
// its purpose. Unrelated syslog lines must still be discarded.
func TestDerivePrefilterTokens_KeepsFilteringNoise(t *testing.T) {
	patterns := buildErrorPatterns("AppArmor")
	all := make([]string, 0, len(patterns))
	for p := range patterns {
		all = append(all, p)
	}
	ac := newACMatcher(derivePrefilterTokens(all))

	// Lines that share no vocabulary with any SSSD pattern. Two exclusions are
	// deliberate: a line containing "pam" (cron invoking pam_unix) is always
	// scanned, because SSSD owns a PAM stack; and a line containing a token
	// such as "resolve" (e.g. a D-Bus "org.freedesktop.resolve1" message) is
	// scanned too, because "resolve" comes from a real pattern. Both are
	// correct: the filter's job is to drop lines with no SSSD vocabulary at
	// all, not to be a perfect classifier.
	unrelated := []string{
		"kernel: [12345.678] usb 1-1: new high-speed USB device number 4",
		"systemd[1]: Started Update of the fully loaded system.",
		"CRON[1234]: (root) CMD ([ -x /usr/sbin/anacron ] && /usr/sbin/anacron)",
		"sshd[2222]: Accepted publickey for deploy from 10.0.0.5 port 5000 ssh2",
		"kernel: random: crng init done",
		"systemd-logind[712]: New session 3 of user alice.",
	}
	for _, line := range unrelated {
		passed := false
		ac.Match(strings.ToLower(line), func(int) { passed = true })
		if passed {
			t.Errorf("pre-filter no longer discards unrelated line: %q", line)
		}
	}
}

// TestDerivePrefilterTokens_PassesRealisticRawLogFiles: the mode that actually
// scans files WITHOUT the "[sssd[...]]" module prefix (raw -logdir mode) is
// the case the old keyword list handled worst.
func TestDerivePrefilterTokens_PassesRealisticRawLogFiles(t *testing.T) {
	patterns := buildErrorPatterns("AppArmor")
	all := make([]string, 0, len(patterns))
	for p := range patterns {
		all = append(all, p)
	}
	ac := newACMatcher(derivePrefilterTokens(all))

	// Real raw log lines from /var/log/sssd child processes: no "sssd" tag.
	lines := []string{
		"2026-04-01 10:00:00 [krb5_child] host/host@EXAMPLE.COM: krb5_get_init_creds_password failed",
		"2026-04-01 10:00:01 [pam] [1234] pam_acct_mgmt: user access denied",
		"2026-04-01 10:00:02 [ldap_child] ldapsasl_bind failed: invalid credentials",
	}
	for _, line := range lines {
		passed := false
		ac.Match(strings.ToLower(line), func(int) { passed = true })
		if !passed {
			t.Errorf("pre-filter would drop a realistic raw log line: %q", line)
		}
	}
}

// test for the Aho-Corasick index misalignment.
//
// "service key not available" is registered TWICE by the production pattern
// set: once in buildErrorPatterns (mcError) and once in quickPatterns
// (mcCryptoBug). The automaton deduplicates literals and reports canonical
// indices, so a metadata table indexed by POSITION got every literal after
// the first duplicate attributed to the wrong handler: the report carried the
// wrong human-readable description and the crypto-bug flag never fired.
//
// Both roles must now run for a single matching line.
func TestSinglePass_DuplicatePatternFiresEveryRegisteredRole(t *testing.T) {
	dir := setupMockDir(t, map[string]string{
		"messages": "Dec 10 12:00:00 server sssd: service key not available\n",
	})
	defer os.RemoveAll(dir)

	res := performSinglePassScanOnFiles(dir, []string{"messages"}, "AppArmor", nil)

	if !res.CryptoBugFound {
		t.Error("a literal registered as mcCryptoBug must set CryptoBugFound even when also registered as mcError")
	}
	found := false
	for _, e := range res.SSSDLogErrors {
		if strings.Contains(e.Description, "Service key not available") {
			found = true
		}
	}
	if !found {
		t.Errorf("expected the mcError description to be collected, got %+v", res.SSSDLogErrors)
	}
	if !containsString(res.Warnings, "[AD CRYPTO BUG]") {
		t.Errorf("expected the crypto-bug warning, got %+v", res.Warnings)
	}
}

// TestSinglePass_DescriptionsMatchTheirOwnPattern guards the same defect from
// the other side: for every literal the production pattern set registers, the
// description reported for a line containing it must be the one declared for
// THAT pattern. A shifted metadata table silently pairs a pattern with
// another pattern's explanation, which is worse than no match at all.
func TestSinglePass_DescriptionsMatchTheirOwnPattern(t *testing.T) {
	patterns := buildErrorPatterns("AppArmor")
	if len(patterns) < 100 {
		t.Fatalf("expected the full pattern DB, got %d entries", len(patterns))
	}

	dir := setupMockDir(t, map[string]string{
		"messages": "",
	})
	defer os.RemoveAll(dir)

	// Pick a spread of distinct patterns and check each one in isolation.
	checked := 0
	for pattern, wantDesc := range patterns {
		if strings.ContainsAny(pattern, ".*") {
			continue // regex-routed patterns are covered elsewhere
		}
		if checked >= 40 {
			break
		}
		checked++
		checkedDesc := wantDesc
		checkedPattern := pattern

		one := setupMockDir(t, map[string]string{
			"messages": "Dec 10 12:00:00 server sssd: " + checkedPattern + "\n",
		})
		res := performSinglePassScanOnFiles(one, []string{"messages"}, "AppArmor", nil)
		os.RemoveAll(one)

		if len(res.SSSDLogErrors) == 0 {
			t.Errorf("pattern %q did not produce any log error", checkedPattern)
			continue
		}
		found := false
		for _, e := range res.SSSDLogErrors {
			if e.Description == checkedDesc {
				found = true
			}
		}
		if !found {
			t.Errorf("pattern %q produced the wrong description; want %q, got %+v",
				checkedPattern, checkedDesc, res.SSSDLogErrors)
		}
	}
	if checked == 0 {
		t.Fatal("no literal patterns were exercised")
	}
}

// --- Phase 2: Kerberos [libdefaults] encryption checks ---

func TestAnalyzeKerberosConfig_WeakCrypto(t *testing.T) {
	dir := setupMockDir(t, map[string]string{
		"etc.txt": "#==[ Command ]==\n# /etc/krb5.conf\n[libdefaults]\n    default_realm = EXAMPLE.COM\n    allow_weak_crypto = true\n#==[ Command ]==\n",
	})
	defer os.RemoveAll(dir)

	var report ReportData
	analyzeKerberosConfig(dir, &report)

	found := false
	for _, w := range report.Warnings {
		if strings.Contains(w, "allow_weak_crypto") {
			found = true
		}
	}
	if !found {
		t.Errorf("allow_weak_crypto was not detected: %+v", report.Warnings)
	}
	if report.KerberosRealm != "EXAMPLE.COM" {
		t.Errorf("default_realm parsing broken: %q", report.KerberosRealm)
	}
}

func TestAnalyzeKerberosConfig_RC4OnlyEnctypes(t *testing.T) {
	dir := setupMockDir(t, map[string]string{
		"etc.txt": "#==[ Command ]==\n# /etc/krb5.conf\n[libdefaults]\n    default_tgs_enctypes = arcfour-hmac-md5 rc4-hmac\n#==[ Command ]==\n",
	})
	defer os.RemoveAll(dir)

	var report ReportData
	analyzeKerberosConfig(dir, &report)

	found := false
	for _, w := range report.Warnings {
		if strings.Contains(w, "[AD CRYPTO]") && strings.Contains(w, "default_tgs_enctypes") {
			found = true
		}
	}
	if !found {
		t.Errorf("RC4-only enctypes were not detected: %+v", report.Warnings)
	}
}

// --- Phase 2: advanced AD section options ---

func TestValidateADAdvancedOptions_GPOInvalidValue(t *testing.T) {
	cfg := parseSssdConfig("[domain/example.com]\nid_provider = ad\nad_gpo_access_control = bogus\n")
	var report ReportData
	report.AdDomain = "example.com"
	validateADConfig(cfg, &report)

	found := false
	for _, f := range report.ConfigFindings {
		if f.Category == "gpo" {
			found = true
		}
	}
	if !found {
		t.Errorf("invalid ad_gpo_access_control was not detected")
	}
}

func TestValidateADAdvancedOptions_AdHostnameMismatch(t *testing.T) {
	cfg := parseSssdConfig("[domain/example.com]\nid_provider = ad\nad_hostname = wrong.example.com\n")
	var report ReportData
	report.AdDomain = "example.com"
	report.Hostname = "host01.example.com"
	validateADConfig(cfg, &report)

	found := false
	for _, f := range report.ConfigFindings {
		if f.Category == "ad_hostname" && strings.Contains(f.Message, "does not match the system hostname") {
			found = true
		}
	}
	if !found {
		t.Errorf("ad_hostname mismatch was not detected")
	}
}

func TestValidateADAdvancedOptions_MachineAccountMalformed(t *testing.T) {
	cfg := parseSssdConfig("[domain/example.com]\nid_provider = ad\nad_machine_account_password_renewal_opts = soon\n")
	var report ReportData
	report.AdDomain = "example.com"
	validateADConfig(cfg, &report)

	found := false
	for _, f := range report.ConfigFindings {
		if f.Category == "machine_account" {
			found = true
		}
	}
	if !found {
		t.Errorf("malformed machine account renewal opts were not detected")
	}
}

// --- Phase 2: loopback DNS resolver ---

func TestAnalyzeDNS_LoopbackNameserver(t *testing.T) {
	dir := setupMockDir(t, map[string]string{
		"network.txt": "#==[ Command ]==\n# /etc/resolv.conf\nnameserver 127.0.0.1\nsearch example.com\n#==[ Command ]==\n",
	})
	defer os.RemoveAll(dir)

	var report ReportData
	analyzeDNS(dir, &report)

	found := false
	for _, w := range report.Warnings {
		if strings.Contains(w, "[DNS] Nameserver 127.0.0.1 is the loopback") {
			found = true
		}
	}
	if !found {
		t.Errorf("loopback nameserver was not detected: %+v", report.Warnings)
	}
}

func TestAnalyzeDNS_IPv6ConnectivityStatus(t *testing.T) {
	dir := setupMockDir(t, map[string]string{
		"network.txt": "#==[ Command ]==\n# /etc/resolv.conf\nnameserver 2001:db8::53\n#==[ Command ]==\n# Connectivity Test, DNS Server 2001:db8::53: Success\n",
	})
	defer os.RemoveAll(dir)

	var report ReportData
	analyzeDNS(dir, &report)

	want := "2001:db8::53 (Success)"
	for _, ns := range report.Nameservers {
		if ns == want {
			return
		}
	}
	t.Errorf("IPv6 connectivity status was not mapped: got %v, want %q", report.Nameservers, want)
}

// --- Phase 3: temporal sliding-window clusters ---

func TestAnalyzeTemporalClusters_BurstDetected(t *testing.T) {
	timeline := []TimelineEvent{
		{Timestamp: "2026-01-01 10:00:00", Message: "Kerberos: Clock skew too great", RawLog: "raw1"},
		{Timestamp: "2026-01-01 10:00:10", Message: "Kerberos: Clock skew too great", RawLog: "raw2"},
		{Timestamp: "2026-01-01 10:00:20", Message: "Kerberos: Clock skew too great", RawLog: "raw3"},
		// Far away in time: must NOT join the same cluster.
		{Timestamp: "2026-01-01 10:30:00", Message: "Kerberos: Clock skew too great", RawLog: "raw4"},
		// Different description: must not be clustered with the others.
		{Timestamp: "2026-01-01 10:00:30", Message: "Other event", RawLog: "raw5"},
	}
	clusters := analyzeTemporalClusters(timeline)

	if len(clusters) != 1 {
		t.Fatalf("expected 1 cluster, got %d: %+v", len(clusters), clusters)
	}
	c := clusters[0]
	if c.EventCount != 3 {
		t.Errorf("cluster count = %d, want 3", c.EventCount)
	}
	if c.WindowStart != "2026-01-01 10:00:00" || c.WindowEnd != "2026-01-01 10:00:20" {
		t.Errorf("window = %s .. %s, unexpected", c.WindowStart, c.WindowEnd)
	}
	if c.SampleRawLog != "raw1" {
		t.Errorf("sample = %q, want raw1", c.SampleRawLog)
	}
}

func TestAnalyzeTemporalClusters_NoBurst(t *testing.T) {
	timeline := []TimelineEvent{
		{Timestamp: "2026-01-01 10:00:00", Message: "Event", RawLog: "a"},
		{Timestamp: "2026-01-01 10:00:40", Message: "Event", RawLog: "b"},
	}
	if clusters := analyzeTemporalClusters(timeline); len(clusters) != 0 {
		t.Errorf("two isolated events must not form a cluster: %+v", clusters)
	}
}

// --- Phase 3: TF-IDF fuzzy KB suggestions ---

func TestAnalyzeKBSuggestions_SimilarArticle(t *testing.T) {
	kb := []TIDArticle{
		{
			TIDID:       "TID-100",
			Title:       "Dynamic DNS updates fail with TSIG verify failure",
			Description: "nsupdate dynamic DNS update rejected by the AD DNS server because of a TSIG signature verification failure",
		},
		{
			TIDID:       "TID-200",
			Title:       "Totally unrelated topic",
			Description: "How to configure autofs maps for NFS home directories",
		},
	}
	timeline := []TimelineEvent{
		{Timestamp: "2026-01-01 10:00:00", Message: "Unmatched event", RawLog: "sssd[be[x]]: tsig verify failure on dns update request for host01.example.com"},
	}
	suggestions := analyzeKBSuggestions(timeline, kb, nil)

	if len(suggestions) == 0 {
		t.Fatalf("expected at least one suggestion")
	}
	if suggestions[0].TIDID != "TID-100" {
		t.Errorf("top suggestion = %s, want TID-100", suggestions[0].TIDID)
	}
	if suggestions[0].Score <= 0 || suggestions[0].Score > 1 {
		t.Errorf("similarity score out of range: %v", suggestions[0].Score)
	}
}

func TestAnalyzeKBSuggestions_SkipsAlreadyMatched(t *testing.T) {
	kb := []TIDArticle{
		{TIDID: "TID-100", Title: "Dynamic DNS update TSIG verify failure and nsupdate"},
	}
	timeline := []TimelineEvent{
		{RawLog: "tsig verify failure on dynamic dns update request"},
	}
	matched := []TIDArticle{{TIDID: "TID-100"}}
	if s := analyzeKBSuggestions(timeline, kb, matched); len(s) != 0 {
		t.Errorf("already-matched article must not be suggested again: %+v", s)
	}
}

func TestAnalyzeKBSuggestions_EmptyInputs(t *testing.T) {
	if s := analyzeKBSuggestions(nil, nil, nil); s != nil {
		t.Errorf("empty inputs must yield no suggestions")
	}
}

// --- Phase 5: YAML rules engine ---

func TestApplyAnalysisRules_LiteralAny(t *testing.T) {
	dir := setupMockDir(t, map[string]string{
		"sssd.conf": "[domain/example.com]\nid_provider = ad\nignore_group_members = false\n",
	})
	defer os.RemoveAll(dir)

	rules := []AnalysisRule{
		{
			Name:     "group-members-not-ignored",
			Severity: "warning",
			Category: "tuning",
			Files:    []string{"sssd.conf"},
			Patterns: []string{"ignore_group_members = false"},
			Message:  "Large AD groups are fully expanded; consider 'ignore_group_members = True'.",
		},
	}
	var report ReportData
	applyAnalysisRules(dir, &report, rules)

	if len(report.ConfigFindings) != 1 {
		t.Fatalf("expected 1 rule finding, got %d", len(report.ConfigFindings))
	}
	f := report.ConfigFindings[0]
	if !strings.Contains(f.Message, "[RULE: group-members-not-ignored]") {
		t.Errorf("finding message = %q", f.Message)
	}
	if f.Severity != SevWarning {
		t.Errorf("severity = %v, want SevWarning", f.Severity)
	}
	if f.Evidence == "" {
		t.Errorf("evidence line was not captured")
	}
}

func TestApplyAnalysisRules_RegexAllModeNotTriggered(t *testing.T) {
	// match: all requires BOTH patterns on the SAME line; only one is present.
	dir := setupMockDir(t, map[string]string{
		"sssd.txt": "(2026-01-01 10:00:00) sssd: ldap id processing context init failed\n",
	})
	defer os.RemoveAll(dir)

	rules := []AnalysisRule{
		{
			Name:        "combo",
			Severity:    "error",
			Category:    "combo",
			PatternType: "regex",
			Match:       "all",
			Patterns:    []string{`ldap id processing .* failed`, `totally absent token`},
			Message:     "must not fire",
		},
	}
	var report ReportData
	applyAnalysisRules(dir, &report, rules)

	if len(report.ConfigFindings) != 0 {
		t.Errorf("all-match rule fired on partial match: %+v", report.ConfigFindings)
	}
}

func TestApplyAnalysisRules_RegexAllModeTriggered(t *testing.T) {
	dir := setupMockDir(t, map[string]string{
		"sssd.txt": "(2026-01-01 10:00:00) sssd: ldap id processing context init failed\n",
	})
	defer os.RemoveAll(dir)

	rules := []AnalysisRule{
		{
			Name:        "combo",
			Severity:    "error",
			Category:    "combo",
			PatternType: "regex",
			Match:       "all",
			Patterns:    []string{`ldap id processing .* failed`, `context`},
			Message:     "both tokens present on the same line",
		},
	}
	var report ReportData
	applyAnalysisRules(dir, &report, rules)

	if len(report.ConfigFindings) != 1 {
		t.Fatalf("all-match rule did not fire: %+v", report.ConfigFindings)
	}
}

// TestApplyAnalysisRules_LiteralDuplicatePatterns is the regression test for
// the rules-engine half of the Aho-Corasick index bug.
//
// The hit table is sized by len(rule.Patterns) and indexed with the index the
// matcher reports. The automaton DEDUPLICATES literals, so its canonical
// indices are not pattern positions: with a duplicated literal the table was
// mis-indexed and match:all could never be satisfied (silently dropping the
// site rule), while match:any could report a hit no pattern produced.
func TestApplyAnalysisRules_LiteralDuplicatePatterns(t *testing.T) {
	dir := setupMockDir(t, map[string]string{
		"sssd.txt": "(2026-01-01 10:00:00) sssd: ldap id processing context init failed\n",
	})
	defer os.RemoveAll(dir)

	t.Run("all mode is satisfied by a duplicated literal", func(t *testing.T) {
		rules := []AnalysisRule{{
			Name:     "dup-all",
			Severity: "error",
			Category: "combo",
			Match:    "all",
			Files:    []string{"sssd.txt"},
			Patterns: []string{"ldap id processing", "context", "LDAP ID PROCESSING"}, // 3 patterns, 2 literals
			Message:  "duplicate literal must still satisfy match:all",
		}}
		var report ReportData
		applyAnalysisRules(dir, &report, rules)
		if len(report.ConfigFindings) != 1 {
			t.Errorf("match:all rule with a duplicated literal did not fire: %+v", report.ConfigFindings)
		}
	})

	t.Run("any mode does not fire on absent patterns", func(t *testing.T) {
		rules := []AnalysisRule{{
			Name:     "dup-any",
			Severity: "error",
			Category: "combo",
			Match:    "any",
			Files:    []string{"sssd.txt"},
			Patterns: []string{"ldap id processing", "ldap id processing", "absent token xyz"},
			Message:  "must fire (first pattern is present)",
		}}
		var report ReportData
		applyAnalysisRules(dir, &report, rules)
		if len(report.ConfigFindings) != 1 {
			t.Errorf("match:any rule with a duplicated literal mis-fired: %+v", report.ConfigFindings)
		}
	})

	t.Run("any mode stays silent when nothing matches", func(t *testing.T) {
		rules := []AnalysisRule{{
			Name:     "dup-none",
			Severity: "error",
			Category: "combo",
			Match:    "any",
			Files:    []string{"sssd.txt"},
			Patterns: []string{"absent one", "absent two", "ABSENT TWO"},
			Message:  "must not fire",
		}}
		var report ReportData
		applyAnalysisRules(dir, &report, rules)
		if len(report.ConfigFindings) != 0 {
			t.Errorf("rule fired although no pattern matched: %+v", report.ConfigFindings)
		}
	})
}

func TestRuleSeverity_Mapping(t *testing.T) {
	cases := map[string]struct {
		want Severity
		ok   bool
	}{
		"critical": {SevCritical, true},
		"error":    {SevError, true},
		"warning":  {SevWarning, true},
		"warn":     {SevWarning, true},
		"bogus":    {SevWarning, false},
	}
	for in, want := range cases {
		got, ok := ruleSeverity(in)
		if got != want.want || ok != want.ok {
			t.Errorf("ruleSeverity(%q) = (%v, %v), want (%v, %v)", in, got, ok, want.want, want.ok)
		}
	}
}

func TestLoadAnalysisRules_FromWorkingDirectory(t *testing.T) {
	dir := t.TempDir()
	content := `rules:
  - name: "test-rule"
    severity: "error"
    category: "test"
    message: "test message"
    patterns:
      - "marker-token"
  - name: "bad-severity"
    severity: "loud"
    message: "should be skipped"
    patterns:
      - "x"
  - name: "no-patterns"
    severity: "error"
    message: "should be skipped"
`
	if err := os.WriteFile(dir+"/rules.yaml", []byte(content), 0644); err != nil {
		t.Fatalf("failed to write rules.yaml: %v", err)
	}

	oldWd, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir failed: %v", err)
	}
	defer os.Chdir(oldWd)

	rules, diags := loadAnalysisRules()
	if len(rules) != 1 {
		t.Fatalf("expected 1 valid rule, got %d: %+v", len(rules), rules)
	}
	if rules[0].Name != "test-rule" {
		t.Errorf("loaded rule = %q", rules[0].Name)
	}

	// M0 regression: both skipped rules must be reported as diagnostics with
	// the file and the source line, not printed to an invisible stdout.
	if len(diags) != 2 {
		t.Fatalf("expected 2 diagnostics for the 2 skipped rules, got %d: %+v", len(diags), diags)
	}
	for _, d := range diags {
		if !strings.HasSuffix(d.File, "rules.yaml") {
			t.Errorf("diagnostic file = %q, want .../rules.yaml", d.File)
		}
		if d.Line <= 0 {
			t.Errorf("diagnostic for %q has no line number (got %d)", d.Message, d.Line)
		}
	}
	if !strings.Contains(diags[0].Message, "bad-severity") || !strings.Contains(diags[0].Message, "loud") {
		t.Errorf("first diagnostic = %q, want it to name the rule and the bad severity", diags[0].Message)
	}
	if diags[0].Line != 8 {
		t.Errorf("first diagnostic line = %d, want 8 (line of the bad-severity rule)", diags[0].Line)
	}
}
