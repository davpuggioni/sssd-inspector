// analysis_bench_test.go
//
// Benchmarks are not a gate: they are how a performance claim gets a number.
// The corpus is small (48 scenarios, well under a second in total), so a
// wall-clock budget would be noise; what is worth measuring is the single
// heaviest scenario and the anonymization pass, which run on every customer
// supportconfig.
package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// heaviestScenario returns the scenario whose input directory is the largest,
// measured in bytes on disk. It is discovered rather than hardcoded so the
// benchmark follows the corpus instead of quietly measuring a small fixture.
func heaviestScenario(tb testing.TB) string {
	tb.Helper()
	ids := discoverScenarios(tb)
	best, bestSize := "", int64(-1)
	for _, id := range ids {
		size := int64(0)
		_ = filepath.WalkDir(filepath.Join(scenariosRoot, id, "input"), func(_ string, entry os.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return nil
			}
			if info, infoErr := entry.Info(); infoErr == nil {
				size += info.Size()
			}
			return nil
		})
		if size > bestSize {
			best, bestSize = id, size
		}
	}
	if best == "" {
		tb.Fatalf("no scenario found under %s", scenariosRoot)
	}
	tb.Logf("benchmarking %q (%d bytes of input)", best, bestSize)
	return best
}

// BenchmarkAnalyzeScenario measures a full analysis of the heaviest scenario.
//
// The anonymization pass is deliberately NOT benchmarked on its own: it mutates
// the report in place, so repeated iterations would measure scrubbing an
// already-scrubbed report. A benchmark that measures the wrong workload is
// worse than no benchmark.
func BenchmarkAnalyzeScenario(b *testing.B) {
	input := filepath.Join(scenariosRoot, heaviestScenario(b), "input")
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		globalFileCache.Clear()
		_ = analyzeData(context.Background(), input, false, nil)
	}
}
