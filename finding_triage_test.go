package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sssd-inspector/constants"
)

// TestFindingCodeIsStable: the code ignores the line number, the severity and
// whitespace, so a moved or reworded line keeps the ticket item, while two
// files with the same sentence get two codes.
func TestFindingCodeIsStable(t *testing.T) {
	base := ConfigFinding{
		Severity:   SevError,
		Category:   "access",
		Message:    "ldap_access_filter is ignored by the ad provider",
		SourcePath: "sssd.conf",
		SourceKey:  "domain/example.test.ldap_access_filter",
		SourceLine: 12,
		RuleID:     "access:ldap-filter-ignored",
	}
	code := findingCode(base)

	moved := base
	moved.SourceLine = 99
	moved.Severity = SevWarning
	moved.Message = "ldap_access_filter  is\nignored by the ad provider"
	if got := findingCode(moved); got != code {
		t.Errorf("code changed after line, severity or whitespace: %s -> %s", code, got)
	}

	otherFile := base
	otherFile.SourcePath = "sssd.conf.bak"
	if got := findingCode(otherFile); got == code {
		t.Errorf("two files with the same message share the code %s", code)
	}
}

func TestAssignFindingIDsFillsEveryFinding(t *testing.T) {
	r := &ReportData{ConfigFindings: []ConfigFinding{
		{Category: "dns", Message: "first", SourcePath: "sssd.conf", SourceKey: "a"},
		{Category: "dns", Message: "second", SourcePath: "sssd.conf", SourceKey: "b"},
	}}
	assignFindingIDs(r)
	for i, f := range r.ConfigFindings {
		if len(f.FindingID) != findingCodeBytes*2 {
			t.Errorf("finding %d: ID = %q, want %d hex characters", i, f.FindingID, findingCodeBytes*2)
		}
	}
	if r.ConfigFindings[0].FindingID == r.ConfigFindings[1].FindingID {
		t.Error("two distinct findings share one ID")
	}
}

// TestPriorityRanksFindings: severity dominates; confidence, blast radius and
// evidence order findings inside a severity bucket.
func TestPriorityRanksFindings(t *testing.T) {
	api := ConfigFinding{Severity: SevError, Category: "access", Confidence: "api", SourceLine: 1, Evidence: "x", DocRef: "sssd-ad(5)"}
	heur := ConfigFinding{Severity: SevError, Category: "dns", Confidence: "heuristic"}
	warn := ConfigFinding{Severity: SevWarning, Category: "access", Confidence: "api", Evidence: "x"}
	if priorityScore(api) <= priorityScore(heur) {
		t.Errorf("api access finding (%d) does not outrank heuristic dns (%d)", priorityScore(api), priorityScore(heur))
	}
	if priorityScore(heur) <= priorityScore(warn) {
		t.Errorf("error (%d) does not outrank warning (%d)", priorityScore(heur), priorityScore(warn))
	}

	r := &ReportData{ConfigFindings: []ConfigFinding{warn, heur, api}}
	computeTriagePriorities(r)
	if r.ConfigFindings[2].Priority == 0 || r.ConfigFindings[2].Priority > 95 {
		t.Errorf("priority = %d, want 1..95", r.ConfigFindings[2].Priority)
	}
	canonicalizeReport(r)
	if r.ConfigFindings[0].Message != api.Message {
		t.Errorf("first finding = %q, want the highest-ranked error", r.ConfigFindings[0].Message)
	}
	recordTopPriority(r)
	if r.Summary.TopPriority != r.ConfigFindings[0].Message || r.Summary.TopPriorityScore != r.ConfigFindings[0].Priority {
		t.Errorf("top priority = %q (%d), want the first finding %q (%d)",
			r.Summary.TopPriority, r.Summary.TopPriorityScore, r.ConfigFindings[0].Message, r.ConfigFindings[0].Priority)
	}
}

func TestAttachNextStepsUsesRuleCatalogAndFallback(t *testing.T) {
	r := &ReportData{ConfigFindings: []ConfigFinding{
		{RuleID: "log:sssd-conf-permissions", Message: "permissions"},
		{RuleID: "correlate:not-in-catalog", Message: "other"},
	}}
	attachNextSteps(r)
	steps := r.ConfigFindings[0].NextSteps
	if len(steps) == 0 || !strings.Contains(steps[0].Command, "sssd.conf") {
		t.Errorf("known rule did not get its specific step: %+v", steps)
	}
	if steps[0].Expected == "" {
		t.Error("known rule step carries no expected output")
	}
	fallback := r.ConfigFindings[1].NextSteps
	if len(fallback) != len(genericNextSteps) || fallback[0].Expected == "" {
		t.Errorf("unknown rule did not get the generic steps: %+v", fallback)
	}
}

// Every step must tell the reader what a healthy result looks like, and a
// catalog command may use only placeholders attachNextSteps knows.
func TestEveryRemediationStepIsCompleteAndRunnable(t *testing.T) {
	check := func(owner string, steps []RemediationStep) {
		if len(steps) == 0 {
			t.Errorf("%s has no steps", owner)
		}
		for i, step := range steps {
			if step.Title == "" || step.Command == "" || step.Risk == "" || step.Expected == "" {
				t.Errorf("%s step %d is incomplete: %+v", owner, i, step)
			}
			left := step.Command
			for _, placeholder := range nextStepPlaceholders {
				left = strings.ReplaceAll(left, placeholder, "")
			}
			if strings.ContainsAny(left, "<>") {
				t.Errorf("%s step %d has a placeholder the tool cannot substitute: %s", owner, i, step.Command)
			}
		}
	}
	for ruleID, steps := range remediationCatalog {
		check(ruleID, steps)
	}
	check("generic", genericNextSteps)
}

// Report values fill the placeholders of a command: domain, realm and host.
func TestAttachNextStepsSubstitutesReportValues(t *testing.T) {
	r := &ReportData{
		AdDomain:      "example.test",
		KerberosRealm: "EXAMPLE.TEST",
		Hostname:      "host.example.test",
		ConfigFindings: []ConfigFinding{
			{RuleID: "correlate:dns-search-mismatch"},
			{RuleID: "correlate:krb5-realm-mismatch"},
			{RuleID: "correlate:hostname-not-fqdn"},
			{RuleID: "log:manual-id-mapping"},
		},
	}
	attachNextSteps(r)

	for i, want := range []string{
		"resolvectl query example.test",
		`kinit -V "$USER"@EXAMPLE.TEST`,
		"getent hosts host.example.test",
		`getent passwd "$USER"@example.test`,
	} {
		found := false
		for _, step := range r.ConfigFindings[i].NextSteps {
			if step.Command == want {
				found = true
			}
			if strings.ContainsAny(step.Command, "<>") {
				t.Errorf("finding %d kept a placeholder with data present: %s", i, step.Command)
			}
		}
		if !found {
			t.Errorf("finding %d has no command %q: %+v", i, want, r.ConfigFindings[i].NextSteps)
		}
	}
}

// A value with shell metacharacters must not reach a command: the placeholder
// stays instead.
func TestAttachNextStepsRejectsUnsafeShellValues(t *testing.T) {
	r := &ReportData{
		AdDomain:      "example.test; reboot",
		KerberosRealm: "EXAMPLE.TEST$(whoami)",
		Hostname:      "host.example.test&&id",
		SearchDomain:  "corp.test`whoami`",
		ConfigFindings: []ConfigFinding{
			{RuleID: "correlate:dns-search-mismatch"},
			{RuleID: "correlate:krb5-realm-mismatch"},
			{RuleID: "correlate:hostname-not-fqdn"},
			{RuleID: "log:manual-id-mapping"},
		},
	}
	attachNextSteps(r)

	for _, f := range r.ConfigFindings {
		for _, step := range f.NextSteps {
			for _, bad := range []string{"; reboot", "$(whoami)", "&&id", "`whoami`"} {
				if strings.Contains(step.Command, bad) {
					t.Errorf("%s command gained shell text %q: %s", f.RuleID, bad, step.Command)
				}
			}
		}
	}
	all := ""
	for _, f := range r.ConfigFindings {
		for _, step := range f.NextSteps {
			all += step.Command + "\n"
		}
	}
	for _, want := range []string{"resolvectl query <domain>", "@<realm>", "getent hosts <hostname>"} {
		if !strings.Contains(all, want) {
			t.Errorf("unsafe value did not keep %q in: %s", want, all)
		}
	}
}

// When the report has no value, the placeholder stays in the command. The
// resolver search domain substitutes <domain> when the AD domain is missing.
func TestAttachNextStepsKeepsMissingPlaceholders(t *testing.T) {
	r := &ReportData{
		KerberosRealm: constants.StatusNotConfigured,
		Hostname:      constants.StatusUnknown,
		ConfigFindings: []ConfigFinding{
			{RuleID: "correlate:dns-search-mismatch"},
			{RuleID: "correlate:krb5-realm-mismatch"},
			{RuleID: "correlate:hostname-not-fqdn"},
		},
	}
	attachNextSteps(r)

	all := ""
	for _, f := range r.ConfigFindings {
		for _, step := range f.NextSteps {
			all += step.Command + "\n"
		}
	}
	for _, want := range []string{"resolvectl query <domain>", "@<realm>", "getent hosts <hostname>"} {
		if !strings.Contains(all, want) {
			t.Errorf("missing value did not keep %q in: %s", want, all)
		}
	}

	r.SearchDomain = "corp.test"
	attachNextSteps(r)
	found := false
	for _, step := range r.ConfigFindings[0].NextSteps {
		if step.Command == "resolvectl query corp.test" {
			found = true
		}
	}
	if !found {
		t.Errorf("search domain did not fill <domain>: %+v", r.ConfigFindings[0].NextSteps)
	}
}

// recordFirstSteps keeps one first step per finding, orders them by finding
// priority and caps the list, with finding ID and risk on every entry.
func TestRecordFirstStepsOrdersByPriorityWithIDAndRisk(t *testing.T) {
	newFinding := func(id string, priority int, risk string) ConfigFinding {
		return ConfigFinding{
			FindingID: id,
			Message:   "finding " + id,
			Priority:  priority,
			NextSteps: []RemediationStep{
				{Title: "first " + id, Command: "cmd1", Risk: risk, Expected: "ok"},
				{Title: "second " + id, Command: "cmd2", Risk: "mutating"},
			},
		}
	}
	r := &ReportData{ConfigFindings: []ConfigFinding{
		newFinding("low", 20, "read-only"),
		newFinding("top", 90, "read-only"),
		newFinding("mid", 60, "mutating"),
		newFinding("fourth", 50, "read-only"),
		newFinding("fifth", 40, "read-only"),
		newFinding("sixth", 10, "read-only"),
	}}
	recordFirstSteps(r)
	if len(r.FirstSteps) != maxFirstSteps {
		t.Fatalf("first steps = %d, want cap %d", len(r.FirstSteps), maxFirstSteps)
	}
	wantOrder := []string{"top", "mid", "fourth", "fifth", "low"}
	for i, want := range wantOrder {
		got := r.FirstSteps[i]
		if got.FindingID != want || got.Priority == 0 || got.Risk == "" || !strings.HasPrefix(got.Title, "first ") {
			t.Errorf("step %d = %+v, want finding %q with its first step, ID and risk", i, got, want)
		}
	}
}

// With more than five findings, TXT, HTML and JSON all carry the same five
// first steps in priority order.
func TestFirstStepsStayConsistentAcrossFormats(t *testing.T) {
	findings := []ConfigFinding{
		{RuleID: "custom:six", FindingID: "id-six", Message: "finding six", Priority: 6, NextSteps: []RemediationStep{{Title: "step six", Command: "six", Risk: "read-only", Expected: "ok"}}},
		{RuleID: "custom:one", FindingID: "id-one", Message: "finding one", Priority: 90, NextSteps: []RemediationStep{{Title: "step one", Command: "one", Risk: "read-only", Expected: "ok"}}},
		{RuleID: "custom:four", FindingID: "id-four", Message: "finding four", Priority: 40, NextSteps: []RemediationStep{{Title: "step four", Command: "four", Risk: "read-only", Expected: "ok"}}},
		{RuleID: "custom:two", FindingID: "id-two", Message: "finding two", Priority: 80, NextSteps: []RemediationStep{{Title: "step two", Command: "two", Risk: "mutating", Expected: "ok"}}},
		{RuleID: "custom:five", FindingID: "id-five", Message: "finding five", Priority: 20, NextSteps: []RemediationStep{{Title: "step five", Command: "five", Risk: "read-only", Expected: "ok"}}},
		{RuleID: "custom:three", FindingID: "id-three", Message: "finding three", Priority: 60, NextSteps: []RemediationStep{{Title: "step three", Command: "three", Risk: "read-only", Expected: "ok"}}},
	}
	r := ReportData{Timestamp: "2026-01-01 00:00:00", ConfigFindings: findings}
	recordFirstSteps(&r)
	want := []string{"id-one", "id-two", "id-three", "id-four", "id-five"}
	if len(r.FirstSteps) != len(want) {
		t.Fatalf("first steps = %d, want %d", len(r.FirstSteps), len(want))
	}
	for i, id := range want {
		if r.FirstSteps[i].FindingID != id {
			t.Errorf("step %d ID = %q, want %q", i, r.FirstSteps[i].FindingID, id)
		}
	}

	text := buildTextReport(r)
	start := strings.Index(text, "FIRST STEPS (BY PRIORITY)")
	end := strings.Index(text, "ROOT-CAUSE BREAKDOWN")
	if start < 0 || end < start {
		t.Fatalf("TXT first-steps section missing")
	}
	textSection := text[start:end]
	for i, id := range want {
		if !strings.Contains(textSection, "["+id+"]") {
			t.Errorf("TXT first steps missing %s", id)
		}
		if i > 0 && strings.Index(textSection, "["+want[i-1]+"]") > strings.Index(textSection, "["+id+"]") {
			t.Errorf("TXT first steps are out of order at %s", id)
		}
	}
	if strings.Contains(textSection, "id-six") {
		t.Errorf("TXT first steps show more than %d entries", maxFirstSteps)
	}

	htmlPath := filepath.Join(t.TempDir(), "report.html")
	if err := writeHTMLReportFile(r, htmlPath); err != nil {
		t.Fatal(err)
	}
	htmlBytes, err := os.ReadFile(htmlPath)
	if err != nil {
		t.Fatal(err)
	}
	html := string(htmlBytes)
	start = strings.Index(html, `id="first-steps"`)
	if start < 0 {
		t.Fatalf("HTML first-steps section missing")
	}
	end = strings.Index(html[start:], "</ol>")
	if end < 0 {
		t.Fatalf("HTML first-steps list is not closed")
	}
	htmlSection := html[start : start+end]
	if got := strings.Count(htmlSection, `class="first-step-id"`); got != len(want) {
		t.Errorf("HTML first steps = %d, want %d", got, len(want))
	}
	prev := -1
	for _, id := range want {
		pos := strings.Index(htmlSection, ">"+id+"</code>")
		if pos < 0 || pos < prev {
			t.Errorf("HTML first steps missing or out of order at %s", id)
		}
		prev = pos
	}
	if strings.Contains(htmlSection, "id-six") {
		t.Error("HTML first steps show more than five entries")
	}

	data, err := buildJSONReport(r)
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		FirstSteps []PriorityStep `json:"first_steps"`
	}
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded.FirstSteps) != len(want) {
		t.Fatalf("JSON first steps = %d, want %d", len(decoded.FirstSteps), len(want))
	}
	for i, id := range want {
		if decoded.FirstSteps[i].FindingID != id {
			t.Errorf("JSON step %d ID = %q, want %q", i, decoded.FirstSteps[i].FindingID, id)
		}
	}
}

// TestReportPrintsFindingCodePriorityAndNextSteps pins the TXT, HTML and JSON
// exports together, so no format drops what the ticket needs.
func TestReportPrintsFindingIDPriorityAndNextSteps(t *testing.T) {
	r := ReportData{
		Timestamp: "2026-01-01 00:00:00",
		Summary: ExecutiveSummary{
			HealthScore:      55,
			CriticalCount:    1,
			TopPriority:      "SSSD cannot read /etc/sssd/sssd.conf",
			TopPriorityScore: 84,
		},
		ConfigFindings: []ConfigFinding{{
			Severity:   SevCritical,
			Category:   "sssd",
			Message:    "SSSD cannot read /etc/sssd/sssd.conf",
			SourcePath: "logs",
			SourceKey:  "sssd.conf-permissions",
			Evidence:   "Can't read config",
			RuleID:     "log:sssd-conf-permissions",
			Confidence: ConfidenceLog,
			FindingID:  "0123456789abcdef",
			Priority:   84,
			NextSteps: []RemediationStep{{
				Title:    "Show the owner, group and mode of sssd.conf",
				Command:  "stat -c '%U:%G %a %n' /etc/sssd/sssd.conf",
				Risk:     "read-only",
				Expected: "root:root with 600, or root:sssd with 640",
			}},
		}},
		FirstSteps: []PriorityStep{{
			FindingID: "0123456789abcdef",
			Message:   "SSSD cannot read /etc/sssd/sssd.conf",
			Priority:  84,
			Title:     "Show the owner, group and mode of sssd.conf",
			Command:   "stat -c '%U:%G %a %n' /etc/sssd/sssd.conf",
			Risk:      "read-only",
			Expected:  "root:root with 600, or root:sssd with 640",
		}},
	}

	text := buildTextReport(r)
	for _, want := range []string{
		"CONFIGURATION FINDINGS",
		"Priority: 84",
		"ID: 0123456789abcdef",
		"Next steps:",
		"stat -c '%U:%G %a %n' /etc/sssd/sssd.conf",
		"Expected: root:root with 600, or root:sssd with 640",
		"FIRST STEPS (BY PRIORITY)",
		"[0123456789abcdef] SSSD cannot read /etc/sssd/sssd.conf (priority 84)",
		"(read-only)",
		"Top Priority:        SSSD cannot read /etc/sssd/sssd.conf (priority 84)",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("TXT report is missing %q", want)
		}
	}

	htmlPath := filepath.Join(t.TempDir(), "report.html")
	if err := writeHTMLReportFile(r, htmlPath); err != nil {
		t.Fatalf("writeHTMLReportFile: %v", err)
	}
	htmlBytes, err := os.ReadFile(htmlPath)
	if err != nil {
		t.Fatal(err)
	}
	html := string(htmlBytes)
	for _, want := range []string{
		"Priority: 84",
		"ID: <code>0123456789abcdef</code>",
		"Next steps",
		"Expected: root:root with 600, or root:sssd with 640",
		"First Steps (by priority)",
		`<code class="first-step-id">0123456789abcdef</code>`,
		"(read-only)",
		"Top Priority:</strong> SSSD cannot read /etc/sssd/sssd.conf (priority 84)",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("HTML report is missing %q", want)
		}
	}

	data, err := buildJSONReport(r)
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		Summary struct {
			TopPriority      string `json:"top_priority"`
			TopPriorityScore int    `json:"top_priority_score"`
		} `json:"summary"`
		ConfigFindings []struct {
			FindingID string            `json:"finding_id"`
			Priority  int               `json:"priority"`
			NextSteps []RemediationStep `json:"next_steps"`
		} `json:"config_findings"`
	}
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded.ConfigFindings) != 1 || decoded.ConfigFindings[0].FindingID != "0123456789abcdef" ||
		decoded.ConfigFindings[0].Priority != 84 || len(decoded.ConfigFindings[0].NextSteps) != 1 ||
		decoded.ConfigFindings[0].NextSteps[0].Expected == "" {
		t.Errorf("JSON finding lost id, priority or next steps: %+v", decoded.ConfigFindings)
	}
	if decoded.Summary.TopPriority == "" || decoded.Summary.TopPriorityScore != 84 {
		t.Errorf("JSON summary lost top priority: %+v", decoded.Summary)
	}
	var decodedSteps struct {
		FirstSteps []PriorityStep `json:"first_steps"`
	}
	if err := json.Unmarshal(data, &decodedSteps); err != nil {
		t.Fatal(err)
	}
	if len(decodedSteps.FirstSteps) != 1 || decodedSteps.FirstSteps[0].FindingID != "0123456789abcdef" ||
		decodedSteps.FirstSteps[0].Risk != "read-only" {
		t.Errorf("JSON lost first_steps ID or risk: %+v", decodedSteps.FirstSteps)
	}
}

// TestAnalysisAssignsIDsPrioritiesAndNextSteps runs the whole pipeline on a
// real bundle and checks the fields reach the report.
func TestAnalysisAssignsIDsPrioritiesAndNextSteps(t *testing.T) {
	input := filepath.Join(scenariosRoot, "fatal-log-lines", "input")
	if _, err := os.Stat(input); err != nil {
		t.Fatalf("scenario input missing: %v", err)
	}
	globalFileCache.Clear()
	report := analyzeData(context.Background(), input, false, nil)
	if len(report.ConfigFindings) == 0 {
		t.Fatal("the fatal-log scenario produced no finding")
	}
	for _, f := range report.ConfigFindings {
		if f.FindingID == "" {
			t.Errorf("%s has no finding_id", f.RuleID)
		}
		if f.Priority == 0 {
			t.Errorf("%s has no priority", f.RuleID)
		}
		if len(f.NextSteps) == 0 || f.NextSteps[0].Expected == "" {
			t.Errorf("%s has no next step with expected output: %+v", f.RuleID, f.NextSteps)
		}
	}
	if report.Summary.TopPriority == "" || report.Summary.TopPriorityScore == 0 {
		t.Errorf("summary has no top priority: %+v", report.Summary)
	}
}
