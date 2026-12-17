package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeCompareConf(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "sssd.conf"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func findingWithCategory(t *testing.T, r ReportData, category string) ConfigFinding {
	t.Helper()
	for _, f := range r.ConfigFindings {
		if f.Category == category {
			return f
		}
	}
	t.Fatalf("no %q finding in %+v", category, r.ConfigFindings)
	return ConfigFinding{}
}

func compareEntriesWithPrefix(entries []string, prefix string) []string {
	var out []string
	for _, entry := range entries {
		if strings.HasPrefix(entry, prefix) {
			out = append(out, entry)
		}
	}
	return out
}

// A finding with the same category and message in another section is not the
// same finding. The finding ID carries the source key, so A's defect is
// resolved and B's is new instead of appearing unchanged.
func TestCompareSeparatesSameTextAtDifferentSourceKeys(t *testing.T) {
	confA := `[sssd]
services = nss, pam
domains = one.test, two.test

[domain/one.test]
id_provider = ad
case_sensitive = true

[domain/two.test]
id_provider = ad
`
	confB := `[sssd]
services = nss, pam
domains = one.test, two.test

[domain/one.test]
id_provider = ad

[domain/two.test]
id_provider = ad
case_sensitive = true
`
	result := CompareConfigsAnonymized(
		writeCompareConf(t, confA),
		writeCompareConf(t, confB),
		false, nil,
	)

	findingA := findingWithCategory(t, result.A, "case_sensitive")
	findingB := findingWithCategory(t, result.B, "case_sensitive")
	if findingA.Message != findingB.Message {
		t.Fatalf("test setup: messages differ: %q vs %q", findingA.Message, findingB.Message)
	}
	if findingA.FindingID == findingB.FindingID {
		t.Fatalf("different source keys share finding ID %s", findingA.FindingID)
	}

	resolved := compareEntriesWithPrefix(result.OnlyInA, "case_sensitive||")
	if len(resolved) != 1 || !strings.HasSuffix(resolved[0], "||"+findingA.FindingID) {
		t.Errorf("OnlyInA = %v, want one entry ending with A's ID %s", result.OnlyInA, findingA.FindingID)
	}
	added := compareEntriesWithPrefix(result.OnlyInB, "case_sensitive||")
	if len(added) != 1 || !strings.HasSuffix(added[0], "||"+findingB.FindingID) {
		t.Errorf("OnlyInB = %v, want one entry ending with B's ID %s", result.OnlyInB, findingB.FindingID)
	}
	if unchanged := compareEntriesWithPrefix(result.Common, "case_sensitive||"); len(unchanged) != 0 {
		t.Errorf("Common = %v, want the two findings kept apart", unchanged)
	}
}

// A moved line keeps its finding ID, so the finding stays in Common and the
// entry names the stable ID.
func TestCompareKeepsFindingUnchangedAcrossLineShift(t *testing.T) {
	confA := `[sssd]
services = nss, pam
domains = one.test

[domain/one.test]
id_provider = ad
case_sensitive = true
`
	confB := "# extra comment line moved the option down\n" + confA
	result := CompareConfigsAnonymized(
		writeCompareConf(t, confA),
		writeCompareConf(t, confB),
		false, nil,
	)

	findingA := findingWithCategory(t, result.A, "case_sensitive")
	findingB := findingWithCategory(t, result.B, "case_sensitive")
	if findingA.SourceLine == findingB.SourceLine {
		t.Fatalf("test setup: line did not move (%d)", findingA.SourceLine)
	}
	if findingA.FindingID != findingB.FindingID {
		t.Fatalf("moved line changed finding ID: %s vs %s", findingA.FindingID, findingB.FindingID)
	}

	unchanged := compareEntriesWithPrefix(result.Common, "case_sensitive||")
	if len(unchanged) != 1 || !strings.HasSuffix(unchanged[0], "||"+findingA.FindingID) {
		t.Errorf("Common = %v, want one entry ending with ID %s", result.Common, findingA.FindingID)
	}
	if len(compareEntriesWithPrefix(result.OnlyInA, "case_sensitive||")) != 0 ||
		len(compareEntriesWithPrefix(result.OnlyInB, "case_sensitive||")) != 0 {
		t.Errorf("moved finding treated as changed: onlyA=%v onlyB=%v", result.OnlyInA, result.OnlyInB)
	}
}

// compareFindingKey still builds a stable key when a caller did not assign
// FindingID yet.
func TestCompareFindingKeyFallsBackToComputedID(t *testing.T) {
	f := ConfigFinding{Category: "dns", Message: "resolver slow", SourcePath: "resolv.conf", SourceKey: "search"}
	want := "dns||resolver slow||" + findingCode(f)
	if got := compareFindingKey(f); got != want {
		t.Errorf("key = %q, want %q", got, want)
	}
}
