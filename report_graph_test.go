// report_graph_test.go
//
// The correlation graph used to live only in the GUI: a TXT or HTML report
// exported for a case silently dropped every relationship, even though the
// relationships are the part that explains a diagnosis. These tests pin the
// two exports (presence, content, absence when there is no graph) and the
// fingerprint the golden manifests compare.
package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// graphFixture is a minimal but realistic graph: one entity, one finding, one
// evidence source and the two edges that connect them.
func graphFixture() CorrelationGraph {
	return CorrelationGraph{
		Entities: []GraphEntity{
			{ID: "entity:domain:example.com", Kind: "domain", Label: "example.com", Value: "example.com"},
		},
		Findings: []GraphFindingNode{
			{ID: "finding:1", Category: "dns", Message: "No nameservers configured", Severity: SevError, RuleID: "log:dns"},
		},
		Sources: []GraphSourceNode{
			{ID: "source:sssd.conf:12", SourcePath: "sssd.conf", SourceLine: 12, LineText: "ad_domain = example.com"},
		},
		Edges: []GraphEdge{
			{From: "entity:domain:example.com", To: "finding:1", Kind: "entity_to_finding"},
			{From: "finding:1", To: "source:sssd.conf:12", Kind: "finding_to_source"},
		},
	}
}

func graphReport(graph CorrelationGraph) ReportData {
	return ReportData{Timestamp: "2026-01-01 00:00:00", Graph: graph}
}

func TestTextReportCarriesTheCorrelationGraph(t *testing.T) {
	text := buildTextReport(graphReport(graphFixture()))

	if !strings.Contains(text, "CORRELATION GRAPH") {
		t.Fatal("the TXT report has no correlation graph section")
	}
	for _, want := range []string{
		"No nameservers configured",
		"example.com",
		"sssd.conf:12",
		"entity_to_finding:entity->finding=1",
		"finding_to_source:finding->source=1",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the TXT graph section is missing %q", want)
		}
	}
	if strings.Contains(text, "not listed") {
		t.Error("a two-edge graph must not claim that relationships were omitted")
	}
}

func TestTextReportOmitsTheGraphSectionWhenEmpty(t *testing.T) {
	text := buildTextReport(ReportData{Timestamp: "2026-01-01 00:00:00"})
	if strings.Contains(text, "CORRELATION GRAPH") {
		t.Fatal("an empty graph must not grow a section header")
	}
}

func TestTextReportBoundsTheRelationshipList(t *testing.T) {
	graph := graphFixture()
	for i := 0; i < 27; i++ {
		graph.Edges = append(graph.Edges, GraphEdge{
			From: "finding:1", To: "source:sssd.conf:12", Kind: "finding_to_source",
		})
	}
	text := buildTextReport(graphReport(graph))

	if got := strings.Count(text, "\n - "); got != graphMaxEdgeLines {
		t.Errorf("printed %d relationship(s), want the cap of %d", got, graphMaxEdgeLines)
	}
	if !strings.Contains(text, "9 more relationship(s) not listed") {
		t.Errorf("the omitted count is missing:\n%s", text)
	}
}

func TestGraphSectionSurvivesTheHTMLExport(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "report.html")
	if err := writeHTMLReportFile(graphReport(graphFixture()), path); err != nil {
		t.Fatalf("writeHTMLReportFile: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	html := string(data)

	for _, want := range []string{
		`id="correlation-graph"`,
		"Correlation Graph",
		"No nameservers configured",
		"entity_to_finding:entity-&gt;finding=1",
		`href="#correlation-graph"`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("the HTML graph section is missing %q", want)
		}
	}
}

func TestHTMLReportOmitsTheGraphSectionWhenEmpty(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "report.html")
	if err := writeHTMLReportFile(ReportData{Timestamp: "2026-01-01 00:00:00"}, path); err != nil {
		t.Fatalf("writeHTMLReportFile: %v", err)
	}
	data, _ := os.ReadFile(path)
	if strings.Contains(string(data), `id="correlation-graph"`) {
		t.Fatal("an empty graph must not add a section to the HTML report")
	}
}

func TestGraphFingerprintIsStableAndCountsEachShape(t *testing.T) {
	kinds, shapes := graphFingerprint(graphFixture())

	if got, want := strings.Join(kinds, ","), "entity=1,finding=1,source=1"; got != want {
		t.Errorf("node kinds = %q, want %q", got, want)
	}
	if got, want := strings.Join(shapes, ","),
		"entity_to_finding:entity->finding=1,finding_to_source:finding->source=1"; got != want {
		t.Errorf("edge shapes = %q, want %q", got, want)
	}

	// Same graph, repeated runs: the fingerprint is sorted, so map iteration
	// order can never make the golden manifest flaky.
	for i := 0; i < 10; i++ {
		againKinds, againShapes := graphFingerprint(graphFixture())
		if strings.Join(againKinds, ",") != strings.Join(kinds, ",") ||
			strings.Join(againShapes, ",") != strings.Join(shapes, ",") {
			t.Fatal("graphFingerprint is not deterministic")
		}
	}
}

func TestGraphFingerprintMarksDanglingEndpoints(t *testing.T) {
	graph := graphFixture()
	graph.Edges = append(graph.Edges, GraphEdge{From: "finding:1", To: "finding:ghost", Kind: "finding_to_source"})

	_, shapes := graphFingerprint(graph)
	found := false
	for _, shape := range shapes {
		if strings.Contains(shape, "finding_to_source:finding->?=") {
			found = true
		}
	}
	if !found {
		t.Errorf("an edge pointing at a missing node must be reported as a dangling shape, got %v", shapes)
	}
}

func TestCompareFingerprintRejectsABareEntry(t *testing.T) {
	mismatches := compareFingerprint("graph_edge_shapes",
		[]string{"entity_to_finding:entity->finding"},
		[]string{"entity_to_finding:entity->finding=1"})

	if len(mismatches) != 1 {
		t.Fatalf("got %d mismatch(es), want the bare entry reported: %+v", len(mismatches), mismatches)
	}
	if !strings.Contains(mismatches[0].Detail, "has no shape=<count>") {
		t.Errorf("detail = %q, want the parse error naming the entry", mismatches[0].Detail)
	}
}

func TestCompareFingerprintReportsCountChanges(t *testing.T) {
	mismatches := compareFingerprint("graph_edge_shapes",
		[]string{"entity_to_finding:entity->finding=1"},
		[]string{"entity_to_finding:entity->finding=2"})

	if len(mismatches) != 1 {
		t.Fatalf("got %d mismatch(es), want 1: %+v", len(mismatches), mismatches)
	}
	if mismatches[0].Kind != "graph_edge_shapes" {
		t.Errorf("mismatch kind = %q", mismatches[0].Kind)
	}
	if !strings.Contains(mismatches[0].Detail, "expected 1, got 2") {
		t.Errorf("detail does not explain the delta: %q", mismatches[0].Detail)
	}
}

// A finding names the man page it was checked against. The version of that
// documentation travels with it, because the same man page a year later says
// something else: without it a reader cannot tell an option that does not exist
// from one that is newer than the catalog the binary carries.
func TestFindingMetaShowsTheDocVersion(t *testing.T) {
	report := ReportData{
		ConfigFindings: []ConfigFinding{
			{Severity: SevWarning, Category: "access", Message: "with a man page", DocRef: "sssd-ldap(5)", DocVersion: "2.14.0 (2026-09-29)"},
			{Severity: SevWarning, Category: "config", Message: "no man page", DocVersion: "2.14.0 (2026-09-29)"},
			// A finding with no documentation behind it prints no Doc field at
			// all, rather than an empty one.
			{Severity: SevWarning, Category: "dns", Message: "without documentation"},
		},
	}
	path := filepath.Join(t.TempDir(), "report.html")
	if err := writeHTMLReportFile(report, path); err != nil {
		t.Fatalf("writeHTMLReportFile: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	html := string(data)

	want := "Doc: sssd-ldap(5) · SSSD 2.14.0 (2026-09-29)"
	if !strings.Contains(html, want) {
		t.Errorf("the finding meta line is missing %q", want)
	}
	if !strings.Contains(html, "Doc: SSSD 2.14.0 (2026-09-29)") {
		t.Error("a finding with a version but no man page must still show the version")
	}
	// Two of the three findings carry documentation, so the field appears twice:
	// the third would print an empty one.
	if got := strings.Count(html, "Doc:"); got != 2 {
		t.Errorf("the Doc field appears %d time(s), want 2", got)
	}
}

// A supportconfig that carries no hardware information reports "Unknown" for
// both fields. "Unknown Unknown" reads like a fault of the report instead of
// missing data, so the shared value is printed once.
func TestHardwareLineDoesNotRepeatUnknown(t *testing.T) {
	cases := []struct {
		name         string
		manufacturer string
		model        string
		want         string
	}{
		{"both unknown", "Unknown", "Unknown", "Unknown"},
		{"both empty", "", "", "Unknown"},
		{"real values", "Dell Inc.", "PowerEdge R750", "Dell Inc. PowerEdge R750"},
		{"same value twice", "QEMU", "QEMU", "QEMU"},
		{"only the model", "", "PowerEdge R750", "PowerEdge R750"},
		{"only the manufacturer", "Dell Inc.", "", "Dell Inc."},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := hardwareLabel(tc.manufacturer, tc.model); got != tc.want {
				t.Fatalf("hardwareLabel(%q, %q) = %q, want %q", tc.manufacturer, tc.model, got, tc.want)
			}

			report := ReportData{HardwareManufacturer: tc.manufacturer, HardwareModel: tc.model}
			path := filepath.Join(t.TempDir(), "report.html")
			if err := writeHTMLReportFile(report, path); err != nil {
				t.Fatalf("writeHTMLReportFile: %v", err)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			html := string(data)
			if !strings.Contains(html, "<th>Hardware</th><td>"+tc.want+"</td>") {
				t.Errorf("the Hardware row does not read %q", tc.want)
			}
			if strings.Contains(html, "Unknown Unknown") {
				t.Error("the report still repeats Unknown")
			}
		})
	}
}

// The reader scrolls for the system's own defects first. Definition problems
// are a fault of the input the analyst supplied (a broken rule, a skipped KB
// article), so they follow the findings instead of interrupting the timeline.
func TestDefinitionProblemsFollowTheFindings(t *testing.T) {
	report := ReportData{
		Problems:    []string{"No nameservers configured"},
		Diagnostics: []Diagnostic{{File: "/tmp/rules.yaml", Line: 4, Message: "rule #1: missing name, skipped"}},
		Timeline:    []TimelineEvent{{Timestamp: "2026-03-03 09:12:02", Message: "ldap_sasl_interactive_bind_s failed"}},
	}
	path := filepath.Join(t.TempDir(), "report.html")
	if err := writeHTMLReportFile(report, path); err != nil {
		t.Fatalf("writeHTMLReportFile: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	html := string(data)

	findings := strings.Index(html, "Actionable Problems Found")
	definitions := strings.Index(html, "<h2 id=\"definitions\">")
	if findings < 0 || definitions < 0 {
		t.Fatalf("a section is missing (findings=%d, definitions=%d)", findings, definitions)
	}
	if definitions < findings {
		t.Error("Definition Problems still comes before the findings")
	}
	// The Event Timeline is a section of the page, not an item of the contents
	// list: its heading used to render inside the <ul>.
	navEnd := strings.Index(html, "</nav>")
	timeline := strings.Index(html, "<h2 id=\"timeline\">")
	if timeline < 0 {
		t.Fatal("the timeline section is missing")
	}
	if timeline < navEnd {
		t.Error("the timeline section still renders inside the contents list")
	}
	if timeline < definitions {
		t.Error("the timeline section does not follow the definition problems")
	}
	// The contents list keeps the same order, so the links match the page.
	if toc := strings.Index(html, `href="#definitions"`); toc < 0 || toc < strings.Index(html, `href="#findings"`) {
		t.Error("the contents list does not follow the new order")
	}
}
