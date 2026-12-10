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
	"fmt"
	"math"
	"reflect"
	"testing"
	"time"
)

// shuffleSlices reverses every slice the canonicalizer touches. If the
// canonical pass were missing, the two marshalled reports would differ.
func shuffleSlices(r *ReportData) {
	reverse := func(n int, swap func(i, j int)) {
		for i, j := 0, n-1; i < j; i, j = i+1, j-1 {
			swap(i, j)
		}
	}
	reverse(len(r.ConfigFindings), func(i, j int) {
		r.ConfigFindings[i], r.ConfigFindings[j] = r.ConfigFindings[j], r.ConfigFindings[i]
	})
	reverse(len(r.Timeline), func(i, j int) { r.Timeline[i], r.Timeline[j] = r.Timeline[j], r.Timeline[i] })
	reverse(len(r.Graph.Entities), func(i, j int) {
		r.Graph.Entities[i], r.Graph.Entities[j] = r.Graph.Entities[j], r.Graph.Entities[i]
	})
	reverse(len(r.Graph.Findings), func(i, j int) {
		r.Graph.Findings[i], r.Graph.Findings[j] = r.Graph.Findings[j], r.Graph.Findings[i]
	})
	reverse(len(r.Graph.Sources), func(i, j int) {
		r.Graph.Sources[i], r.Graph.Sources[j] = r.Graph.Sources[j], r.Graph.Sources[i]
	})
	reverse(len(r.Graph.Edges), func(i, j int) { r.Graph.Edges[i], r.Graph.Edges[j] = r.Graph.Edges[j], r.Graph.Edges[i] })
}

func sampleReport() ReportData {
	return ReportData{
		ConfigFindings: []ConfigFinding{
			{Severity: SevWarning, Category: "dns", Message: "b", RuleID: "r2"},
			{Severity: SevError, Category: "join", Message: "a", RuleID: "r1"},
			{Severity: SevWarning, Category: "dns", Message: "a", RuleID: "r3"},
		},
		Timeline: []TimelineEvent{
			{Timestamp: "2026-10-01 10:00:00", Message: "later", RawLog: "L"},
			{Timestamp: "2026-10-01 09:00:00", Message: "earlier", RawLog: "E"},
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

// Alphabetical order is NOT the order of these two lists: it is the analysis
// order, which is the priority (structural problems first, correlated root
// causes last, as the chain they describe). Sorting them by text would also
// split a chain or invert it. This pins the decision.
func TestCanonicalizeKeepsProblemsAndWarningsInAnalysisOrder(t *testing.T) {
	problems := []string{
		"No Kerberos Keytab (Machine Account) principal found. AD join might be broken.",
		"[CORRELATED ROOT CAUSE] Backend went OFFLINE and online authentication subsequently failed.",
		"[CORRELATED ROOT CAUSE] DNS/SRV service discovery failure (sequence: SRV timeout -> host/SRV resolve fail -> LDAP connect fail -> backend offline).",
	}
	warnings := []string{
		"[TUNING] No LDAP timeout specified.",
		"CONFIGURATION WARNING: unknown parameter 'ldap_url' in section [domain/example.test].",
		"[SECURITY] Legacy 'rc4-hmac' encryption found in /etc/krb5.conf.",
	}
	r := ReportData{
		Problems: append([]string(nil), problems...),
		Warnings: append([]string(nil), warnings...),
	}

	canonicalizeReport(&r)

	if !reflect.DeepEqual(r.Problems, problems) {
		t.Fatalf("problems were reordered:\n got %q\nwant %q", r.Problems, problems)
	}
	if !reflect.DeepEqual(r.Warnings, warnings) {
		t.Fatalf("warnings were reordered:\n got %q\nwant %q", r.Warnings, warnings)
	}
}

func TestCanonicalizeReportOrdersFindingsBySeverityThenName(t *testing.T) {
	r := sampleReport()
	canonicalizeReport(&r)

	want := []string{"join/a", "dns/a", "dns/b"}
	got := make([]string, len(r.ConfigFindings))
	for i, f := range r.ConfigFindings {
		got[i] = f.Category + "/" + f.Message
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("config findings = %v, want %v", got, want)
	}
}

// The timeline keeps the timestamp as the log line spelled it, in every format
// the single-pass parser accepts. Sorting those strings as text put "Unknown
// Time" first, an ISO stamp before an SSSD one and a syslog date after both:
// the order must come from the parsed instant, with the unparseable rows last.
func TestCanonicalizeTimelineUsesTheParsedInstant(t *testing.T) {
	// 1 January 00:00 of the current year is never in the future, so the syslog
	// rows stay in this year whatever the date of the run; the dated rows use
	// the same year. Sorted as text the ISO row would come after both native
	// rows, because a space sorts before "T".
	year := time.Now().Year()
	dated := func(suffix string) string { return fmt.Sprintf("%d%s", year, suffix) }

	r := ReportData{Timeline: []TimelineEvent{
		{Timestamp: "Unknown Time", Message: "no-timestamp"},
		{Timestamp: "Jan  1 00:00:00", Message: "syslog-00"},
		{Timestamp: dated("-01-01T07:00:00Z"), Message: "iso-07"},
		{Timestamp: dated("-01-01 08:00:00"), Message: "native-08"},
		{Timestamp: "", Message: "empty"},
		{Timestamp: dated("-01-01 06:00:00"), Message: "native-06"},
		{Timestamp: "Jan  1 09:00:00", Message: "syslog-09"},
	}}

	canonicalizeReport(&r)

	want := []string{"syslog-00", "native-06", "iso-07", "native-08", "syslog-09", "empty", "no-timestamp"}
	got := make([]string, len(r.Timeline))
	for i, ev := range r.Timeline {
		got[i] = ev.Message
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("timeline order = %v, want %v", got, want)
	}
}

// referenceInstant parses a stamp the way the documentation describes it: the
// native and ISO formats carry their date, the syslog one gets the current year
// unless that would put it more than a day in the future. It is the test's own
// reader, not the code under test.
func referenceInstant(ts string, now time.Time) (time.Time, bool) {
	for _, layout := range []string{"2006-01-02 15:04:05", "2006-01-02T15:04:05Z"} {
		if t, err := time.Parse(layout, ts); err == nil {
			return t, true
		}
	}
	if t, err := time.Parse("Jan  2 15:04:05", ts); err == nil {
		at := time.Date(now.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), 0, time.UTC)
		if at.After(now.Add(24 * time.Hour)) {
			at = at.AddDate(-1, 0, 0)
		}
		return at, true
	}
	return time.Time{}, false
}

// The corpus scenario mixed-timestamp-timeline carries the four shapes a log
// line can have — SSSD native, ISO 8601, syslog and none at all — written out of
// order in the file. The whole pipeline, not just the comparator, must sort by
// the parsed instant and keep the undated row last.
//
// The syslog row has no year, so its place in the order depends on the clock:
// that is the documented behaviour, and the expectation is computed from it
// rather than written down, so the test does not expire on 1 January.
func TestMixedTimestampScenarioOrdersTheTimeline(t *testing.T) {
	rep := runScenario(t, "mixed-timestamp-timeline")

	got := make([]string, len(rep.Timeline))
	for i, ev := range rep.Timeline {
		got[i] = ev.Timestamp
	}

	// Coverage: the four shapes are all there, and the undated row is last.
	wantSet := map[string]bool{
		"2026-01-02 09:10:00":  true,
		"2026-01-02T09:20:00Z": true,
		"Dec 31 09:25:00":      true,
		"Unknown Time":         true,
	}
	if len(got) != len(wantSet) {
		t.Fatalf("timeline = %q, want one row per timestamp shape", got)
	}
	for _, ts := range got {
		if !wantSet[ts] {
			t.Fatalf("timeline carries an unexpected row %q: %q", ts, got)
		}
	}
	if got[len(got)-1] != "Unknown Time" {
		t.Fatalf("the row without a timestamp is not last: %q", got)
	}

	// Order: chronological by the parsed instant, whatever the year is.
	now := time.Now()
	for i := 0; i+1 < len(got)-1; i++ {
		a, okA := referenceInstant(got[i], now)
		b, okB := referenceInstant(got[i+1], now)
		if !okA || !okB {
			t.Fatalf("cannot read the timeline order from %q", got)
		}
		if b.Before(a) {
			t.Fatalf("timeline is not chronological: %q after %q", got[i+1], got[i])
		}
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
//
// Every scenario runs, not a sample. Map iteration order is random in Go, so a
// nondeterministic loop anywhere in the pipeline fires on one input in a few
// runs and on another almost never: a fixed sample of three left the guard
// dependent on which scenario the bug happened to touch.
func TestAnalysisProducesTheSameBytesTwice(t *testing.T) {
	for _, id := range discoverScenarios(t) {
		t.Run(id, func(t *testing.T) {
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
			if !bytes.Equal(a, b) {
				t.Fatalf("the second run differs from the first")
			}
		})
	}
}

// The analysis must already return a canonical report: re-canonicalizing it
// cannot change a byte. This fails if the pass at the end of the pipeline is
// removed, even when a single run happens to keep its insertion order.
func TestAnalysisOutputIsAlreadyCanonical(t *testing.T) {
	for _, id := range discoverScenarios(t) {
		t.Run(id, func(t *testing.T) {
			assertScenarioIsCanonical(t, id)
		})
	}
}

// assertScenarioIsCanonical is the body of the guard, so one scenario can also
// be checked on its own while a failure is under investigation.
func assertScenarioIsCanonical(t *testing.T, id string) {
	t.Helper()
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
	// Reverse every slice: a report that carries a total order comes back to
	// the same bytes after a canonicalize pass.
	shuffleSlices(&shuffled)
	canonicalizeReport(&shuffled)
	shuffled.Timestamp = ""
	got, err := json.Marshal(shuffled)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(want, got) {
		t.Fatalf("the report is not in canonical order (re-ordering changed its bytes)")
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
