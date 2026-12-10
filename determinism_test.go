// determinism_test.go
//
// The report is a document a support engineer diffs between two hosts and
// attaches to a case. Its bytes must depend on the input, not on the order Go
// happened to pick while ranging a map — and the KB scores must not depend on
// it either, because float addition is not associative.
package main

import (
	"bytes"
	"encoding/json"
	"math"
	"reflect"
	"testing"
)

// shuffleSlices reverses every slice the canonicalizer touches. If the
// canonical pass were missing, the two marshalled reports would differ.
func shuffleSlices(r *ReportData) {
	reverse := func(n int, swap func(i, j int)) {
		for i, j := 0, n-1; i < j; i, j = i+1, j-1 {
			swap(i, j)
		}
	}
	n := len(r.ConfigFindings)
	reverse(n, func(i, j int) { r.ConfigFindings[i], r.ConfigFindings[j] = r.ConfigFindings[j], r.ConfigFindings[i] })
	reverse(len(r.Problems), func(i, j int) { r.Problems[i], r.Problems[j] = r.Problems[j], r.Problems[i] })
	reverse(len(r.Warnings), func(i, j int) { r.Warnings[i], r.Warnings[j] = r.Warnings[j], r.Warnings[i] })
	reverse(len(r.Timeline), func(i, j int) { r.Timeline[i], r.Timeline[j] = r.Timeline[j], r.Timeline[i] })
	reverse(len(r.KBSuggestions), func(i, j int) { r.KBSuggestions[i], r.KBSuggestions[j] = r.KBSuggestions[j], r.KBSuggestions[i] })
	reverse(len(r.TemporalClusters), func(i, j int) {
		r.TemporalClusters[i], r.TemporalClusters[j] = r.TemporalClusters[j], r.TemporalClusters[i]
	})
	reverse(len(r.Diagnostics), func(i, j int) { r.Diagnostics[i], r.Diagnostics[j] = r.Diagnostics[j], r.Diagnostics[i] })
	reverse(len(r.SSSDLogErrors), func(i, j int) { r.SSSDLogErrors[i], r.SSSDLogErrors[j] = r.SSSDLogErrors[j], r.SSSDLogErrors[i] })
	reverse(len(r.MatchedTIDs), func(i, j int) { r.MatchedTIDs[i], r.MatchedTIDs[j] = r.MatchedTIDs[j], r.MatchedTIDs[i] })
	reverse(len(r.Graph.Entities), func(i, j int) { r.Graph.Entities[i], r.Graph.Entities[j] = r.Graph.Entities[j], r.Graph.Entities[i] })
	reverse(len(r.Graph.Findings), func(i, j int) { r.Graph.Findings[i], r.Graph.Findings[j] = r.Graph.Findings[j], r.Graph.Findings[i] })
	reverse(len(r.Graph.Sources), func(i, j int) { r.Graph.Sources[i], r.Graph.Sources[j] = r.Graph.Sources[j], r.Graph.Sources[i] })
	reverse(len(r.Graph.Edges), func(i, j int) { r.Graph.Edges[i], r.Graph.Edges[j] = r.Graph.Edges[j], r.Graph.Edges[i] })
}

func sampleReport() ReportData {
	return ReportData{
		ConfigFindings: []ConfigFinding{
			{Severity: SevWarning, Category: "dns", Message: "b", RuleID: "r2"},
			{Severity: SevError, Category: "join", Message: "a", RuleID: "r1"},
			{Severity: SevWarning, Category: "dns", Message: "a", RuleID: "r3"},
		},
		Problems:          []string{"second problem", "first problem"},
		Warnings:          []string{"w2", "w1"},
		HostsIssues:       []string{"h2", "h1"},
		MACDenialExamples: []string{"m2", "m1"},
		SSSDLogErrors: []SSSDLogError{
			{Description: "z", Examples: []string{"e1"}},
			{Description: "a", Examples: []string{"e2"}},
		},
		MatchedTIDs: []TIDArticle{{TIDID: "T2"}, {TIDID: "T1"}},
		Timeline: []TimelineEvent{
			{Timestamp: "2026-10-01 10:00:00", Message: "later", RawLog: "L"},
			{Timestamp: "2026-10-01 09:00:00", Message: "earlier", RawLog: "E"},
		},
		TemporalClusters: []TemporalCluster{
			{Description: "small", EventCount: 2},
			{Description: "big", EventCount: 9},
		},
		KBSuggestions: []KBSuggestion{
			{TIDID: "T2", Score: 0.2, SampleLine: "x"},
			{TIDID: "T1", Score: 0.7, SampleLine: "y"},
		},
		Diagnostics: []Diagnostic{
			{File: "b.yaml", Line: 1, Message: "m"},
			{File: "a.yaml", Line: 2, Message: "n"},
		},
		Graph: CorrelationGraph{
			Entities: []GraphEntity{{ID: "entity:b"}, {ID: "entity:a"}},
			Findings: []GraphFindingNode{{ID: "finding:b"}, {ID: "finding:a"}},
			Sources:  []GraphSourceNode{{ID: "source:b"}, {ID: "source:a"}},
			Edges: []GraphEdge{
				{From: "n2", To: "n1", Kind: "k"},
				{From: "n1", To: "n2", Kind: "k"},
			},
		},
	}
}

func TestCanonicalizeReportIsOrderIndependent(t *testing.T) {
	first := sampleReport()
	canonicalizeReport(&first)
	firstJSON, err := json.Marshal(first)
	if err != nil {
		t.Fatal(err)
	}

	second := sampleReport()
	shuffleSlices(&second)
	canonicalizeReport(&second)
	secondJSON, err := json.Marshal(second)
	if err != nil {
		t.Fatal(err)
	}

	if string(firstJSON) != string(secondJSON) {
		t.Fatalf("two equal reports canonicalized to different bytes:\n%s\n%s", firstJSON, secondJSON)
	}
}

func TestCanonicalizeReportOrdersBySeverityThenName(t *testing.T) {
	r := sampleReport()
	canonicalizeReport(&r)

	want := []string{"join/a", "dns/a", "dns/b"}
	got := make([]string, len(r.ConfigFindings))
	for i, f := range r.ConfigFindings {
		got[i] = f.Category + "/" + f.Message
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("config findings = %v, want %v", got, want)
	}
	if ids := []string{r.Graph.Entities[0].ID, r.Graph.Entities[1].ID}; ids[0] != "entity:a" || ids[1] != "entity:b" {
		t.Errorf("graph entities = %v, want ID order", ids)
	}
	if delta := r.Timeline[0].Timestamp; delta != "2026-10-01 09:00:00" {
		t.Errorf("timeline starts at %q, want the earliest event", delta)
	}
}

// The timeline keeps the timestamp as the log line spelled it, in every format
// the single-pass parser accepts. Sorting those strings as text put "Unknown
// Time" first, an ISO stamp before an SSSD one and a syslog date after both:
// the order must come from the parsed instant, with the unparseable rows last.
func TestCanonicalizeTimelineUsesTheParsedInstant(t *testing.T) {
	r := ReportData{Timeline: []TimelineEvent{
		{Timestamp: "Unknown Time", Message: "no-timestamp"},
		{Timestamp: "Oct  1 09:00:00", Message: "syslog-09"},
		{Timestamp: "2026-10-01T10:00:00Z", Message: "iso-10"},
		{Timestamp: "2026-10-01 11:00:00", Message: "native-11"},
		{Timestamp: "", Message: "empty"},
		{Timestamp: "2026-10-01 09:00:00", Message: "native-09"},
	}}

	canonicalizeReport(&r)

	want := []string{"native-09", "syslog-09", "iso-10", "native-11", "empty", "no-timestamp"}
	got := make([]string, len(r.Timeline))
	for i, ev := range r.Timeline {
		got[i] = ev.Message
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("timeline order = %v, want %v", got, want)
	}
}

// Every scenario must come out in chronological order, whatever timestamp
// formats its logs use, and the rows without a parsable stamp must be last.
func TestScenarioTimelinesAreChronological(t *testing.T) {
	for _, id := range discoverScenarios(t) {
		rep := runScenario(t, id)
		last := ""
		unknownSeen := false
		for _, ev := range rep.Timeline {
			ts := normalizeTimestamp(ev.Timestamp)
			if ts == "" {
				unknownSeen = true
				continue
			}
			if unknownSeen {
				t.Fatalf("scenario %s: event %q with a parsed timestamp follows one without", id, ev.Timestamp)
			}
			if last != "" && ts < last {
				t.Fatalf("scenario %s: timeline goes back in time: %q after %q", id, ts, last)
			}
			last = ts
		}
	}
}

// TestAnalysisProducesTheSameBytesTwice runs the whole pipeline twice on the
// same input. Timestamp is the only field that may differ (it is the wall
// clock): everything else, KB scores included, must serialize to the same
// bytes.
func TestAnalysisProducesTheSameBytesTwice(t *testing.T) {
	for _, id := range []string{"tls-sasl-chain", "log-burst-and-kb-suggestion", "samba-winbind-double-join"} {
		first := runScenario(t, id)
		second := runScenario(t, id)
		first.Timestamp = ""
		second.Timestamp = ""

		a, err := json.Marshal(first)
		if err != nil {
			t.Fatal(err)
		}
		b, err := json.Marshal(second)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Equal(a, b) {
			continue
		}
		n := len(a)
		if len(b) < n {
			n = len(b)
		}
		i := 0
		for i < n && a[i] == b[i] {
			i++
		}
		lo := i - 80
		if lo < 0 {
			lo = 0
		}
		hi := i + 80
		if hi > n {
			hi = n
		}
		t.Fatalf("scenario %s: the second run differs at byte %d:\nfirst:  %s\nsecond: %s", id, i, a[lo:hi], b[lo:hi])
	}
}

// The analysis must already return a canonical report: re-canonicalizing it
// cannot change a byte. This fails if the pass at the end of the pipeline is
// removed, even when a single run happens to keep its insertion order.
func TestAnalysisOutputIsAlreadyCanonical(t *testing.T) {
	for _, id := range []string{"tls-sasl-chain", "log-burst-and-kb-suggestion", "samba-winbind-double-join"} {
		rep := runScenario(t, id)
		rep.Timestamp = ""
		want, err := json.Marshal(rep)
		if err != nil {
			t.Fatal(err)
		}

		var shuffled ReportData
		if err := json.Unmarshal(want, &shuffled); err != nil {
			t.Fatal(err)
		}
		// Reverse every slice: a report that carries a total order comes back
		// to the same bytes after a canonicalize pass.
		shuffleSlices(&shuffled)
		canonicalizeReport(&shuffled)
		shuffled.Timestamp = ""
		got, err := json.Marshal(shuffled)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(want, got) {
			t.Fatalf("scenario %s: the report is not in canonical order (re-ordering changed its bytes)", id)
		}
	}
}

// referenceCosine is cosineSimilarity written out with one loop over sorted
// keys, so the test states the expected summation order instead of trusting
// the implementation's own.
func referenceCosine(a, b map[string]float64) float64 {
	var dot, na, nb float64
	for _, k := range sortedMapKeys(a) {
		na += a[k] * a[k]
		if vb, ok := b[k]; ok {
			dot += a[k] * vb
		}
	}
	for _, k := range sortedMapKeys(b) {
		nb += b[k] * b[k]
	}
	return dot / (math.Sqrt(na) * math.Sqrt(nb))
}

func TestCosineSimilaritySumsInSortedOrder(t *testing.T) {
	// 64 terms, values whose last bits depend on the summation order.
	terms := make([]string, 0, 64)
	for i := 0; i < 64; i++ {
		terms = append(terms, "term-"+string(rune('a'+i%26))+"-"+string(rune('0'+i/26)))
	}
	a := make(map[string]float64, len(terms))
	b := make(map[string]float64, len(terms))
	for i, term := range terms {
		a[term] = float64(i+1) / 7.0
		b[term] = float64(64-i) / 11.0
	}

	want := referenceCosine(a, b)
	for i := 0; i < 200; i++ {
		if got := cosineSimilarity(a, b); got != want {
			t.Fatalf("cosineSimilarity changed between runs: %v, want %v (run %d)", got, want, i)
		}
	}

	// And the BM25 gate: same query, document and corpus -> same score.
	query := kbVector(terms)
	df := make(map[string]int, len(terms))
	for _, term := range terms {
		df[term] = 3
	}
	wantBM := kbBM25(query, b, len(terms), len(terms), 10, df)
	for i := 0; i < 200; i++ {
		if got := kbBM25(query, b, len(terms), len(terms), 10, df); got != wantBM {
			t.Fatalf("kbBM25 changed between runs: %v, want %v (run %d)", got, wantBM, i)
		}
	}
}
