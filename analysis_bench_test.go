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
	"path/filepath"
	"testing"
)

// benchmarkScenario is the largest input in the corpus (1437 bytes). It is
// named, not discovered by walking the scenarios: the fixture sizes are data,
// so a walk silently moved the benchmark to whatever grew last and two runs
// stopped being comparable.
const benchmarkScenario = "catalog-ipa-host"

// BenchmarkAnalyzeScenario measures a full analysis of the heaviest scenario.
//
// The anonymization pass is deliberately NOT benchmarked on its own: it mutates
// the report in place, so repeated iterations would measure scrubbing an
// already-scrubbed report. A benchmark that measures the wrong workload is
// worse than no benchmark.
func BenchmarkAnalyzeScenario(b *testing.B) {
	input := filepath.Join(scenariosRoot, benchmarkScenario, "input")
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		globalFileCache.Clear()
		_ = analyzeData(context.Background(), input, false, nil)
	}
}
