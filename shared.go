// Package main provides shared functionality for both CLI and GUI modes
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"sssd-inspector/config"
	"sssd-inspector/constants"
)

// Global configuration instance
var appConfig *config.Config

// init initializes the application configuration
func init() {
	var err error
	appConfig, err = config.LoadConfig("")
	if err != nil {
		log.Printf("Warning: %v, using defaults", err)
		appConfig = config.DefaultConfig()
	}

	// Validate configuration
	if err := appConfig.Validate(); err != nil {
		log.Printf("Configuration validation error: %v", err)
	}
}

// printDefinitionDiagnostics writes skipped-definition warnings to stderr so
// CLI users see them even when the report body goes to stdout or into a file.
// The GUI gets the same payload through the "definitions-warning" event and
// the report's Diagnostics field.
func printDefinitionDiagnostics(report ReportData) {
	for _, d := range report.Diagnostics {
		fmt.Fprintf(os.Stderr, "[!] %s: %s\n", diagnosticLocation(d), d.Message)
	}
}

// runCLI executes the application in command-line mode
// It handles both directory and archive inputs, performs analysis, and generates reports.
// Returns an error if any step of the CLI execution fails.
func runCLI(path string, genTxt bool, genHtml bool, anonymize bool, genJSON bool) error {
	fmt.Printf("Running in CLI mode analyzing: %s\n", path)
	if anonymize {
		fmt.Println("[!] Anonymization mode enabled. PII will be redacted.")
	}

	// Mock progress func for CLI output so the streaming engine doesn't panic
	progressFunc := func(msg string, pct int) {
		fmt.Printf("[Progress %d%%] %s\n", pct, msg)
	}

	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("error accessing path: %w", err)
	}

	var dirPath string
	var gaps []extractionGap
	if info.IsDir() {
		dirPath = path
	} else {
		// Use the new secure archive extractor
		dirPath, gaps, err = extractArchiveToTempGaps(path, progressFunc)
		if err != nil {
			return fmt.Errorf("extract error: %w", err)
		}
		defer os.RemoveAll(dirPath) // Clean up temp files when done
	}

	// Use the updated analyzeData signature
	report := analyzeData(context.Background(), dirPath, anonymize, progressFunc)
	attachExtractionGaps(&report, path, gaps, anonymize)

	printDefinitionDiagnostics(report)

	report.Timestamp = time.Now().Format(constants.TimestampFormat)
	report.AppVersion = constants.AppVersion

	reportText := buildTextReport(report)
	fmt.Println("\n" + reportText)

	baseName := filepath.Base(path)

	return writeReports(report, baseName, reportText, genTxt, genHtml, genJSON)
}

// buildCompareJSON renders the differential report exactly as written to
// compare_report.json: two-space indentation, the same document the CLI writes
// with -compare -json. Shared by the CLI and the GUI export so a case attached
// from the window is the file support receives.
func buildCompareJSON(report ComparisonReport) ([]byte, error) {
	return json.MarshalIndent(report, "", "  ")
}

// buildCompareText renders the differential report as the CLI prints it with
// -compare: the same header, counts and RESOLVED/NEW/UNCHANGED sections. Shared
// by the terminal and the GUI's TXT export, so a saved diff is the text support
// would have read in the terminal.
//
// Callers that anonymize the comparison must pass redacted path labels: an
// absolute path often carries a customer or user name, which the report
// promises not to expose.
func buildCompareText(pathA, pathB string, report ComparisonReport) string {
	var sb strings.Builder
	sb.WriteString("============================================================\n")
	sb.WriteString("       SUPPORTCONFIG SSSD COMPARISON REPORT (DIFF)\n")
	sb.WriteString("============================================================\n")
	fmt.Fprintf(&sb, " Supportconfig A: %s\n", pathA)
	fmt.Fprintf(&sb, " Supportconfig B: %s\n", pathB)
	fmt.Fprintf(&sb, " Health Score A:  %d/100\n", report.A.Summary.HealthScore)
	fmt.Fprintf(&sb, " Health Score B:  %d/100\n", report.B.Summary.HealthScore)
	fmt.Fprintf(&sb, " Score Delta:     %+d\n", report.ScoreDelta)
	sb.WriteString("------------------------------------------------------------\n")
	fmt.Fprintf(&sb, " Common findings:    %d\n", len(report.Common))
	fmt.Fprintf(&sb, " Only in A:          %d\n", len(report.OnlyInA))
	fmt.Fprintf(&sb, " Only in B:          %d\n", len(report.OnlyInB))
	sb.WriteString("============================================================\n\n")

	for _, group := range []struct {
		title, marker string
		entries       []string
	}{
		{"--- RESOLVED (present in A, absent in B) ---", "[✓]", report.OnlyInA},
		{"--- NEW (present in B, absent in A) ---", "[✗]", report.OnlyInB},
		{"--- UNCHANGED (present in both) ---", "[=]", report.Common},
	} {
		if len(group.entries) == 0 {
			continue
		}
		sb.WriteString(group.title + "\n")
		for _, entry := range group.entries {
			fmt.Fprintf(&sb, "  %s %s\n", group.marker, entry)
		}
		sb.WriteString("\n")
	}
	return sb.String()
}

// resolveComparePath resolves one side of a differential analysis (-compare):
// a supportconfig directory is used as it is, an archive is extracted to a
// temporary directory that the caller must remove (extracted reports that).
//
// Shared by the CLI and the GUI binding so the two front ends accept exactly
// the same inputs and fail with the same messages.
func resolveComparePath(path string, progress func(string, int)) (dir string, extracted bool, gaps []extractionGap, err error) {
	info, err := os.Stat(path)
	if err != nil {
		return path, false, nil, err
	}
	if info.IsDir() {
		return path, false, nil, nil
	}
	dir, gaps, err = extractArchiveToTempGaps(path, progress)
	if err != nil {
		return path, false, nil, err
	}
	return dir, true, gaps, nil
}

// writeReports renders the requested report formats as <baseName>_report.* in
// the working directory and prints where each file went. It is shared by the
// supportconfig path (runCLI) and raw-log mode (runLogDirAnalyze) so both
// cannot drift apart. reportText is the pre-rendered text report, so callers
// that already printed it do not pay for a second rendering.
func writeReports(report ReportData, baseName, reportText string, genTxt, genHtml, genJSON bool) error {
	if genTxt {
		txtReportFile := baseName + constants.DefaultOutputSuffix + "." + constants.TXTFormat
		if err := os.WriteFile(txtReportFile, []byte(reportText), 0644); err != nil {
			return fmt.Errorf("error writing txt report: %w", err)
		}
		fmt.Printf("Text report saved to: %s\n", txtReportFile)
	}

	if genHtml {
		htmlReportFile := baseName + constants.DefaultOutputSuffix + "." + constants.HTMLFormat
		if err := writeHTMLReportFile(report, htmlReportFile); err != nil {
			return fmt.Errorf("error writing html report: %w", err)
		}
		fmt.Printf("HTML report saved to: %s\n", htmlReportFile)
	}

	if genJSON {
		jsonReportFile := baseName + constants.DefaultOutputSuffix + ".json"
		data, err := buildJSONReport(report)
		if err != nil {
			return fmt.Errorf("error serializing JSON report: %w", err)
		}
		if err := os.WriteFile(jsonReportFile, data, 0644); err != nil {
			return fmt.Errorf("error writing JSON report: %w", err)
		}
		fmt.Printf("JSON report saved to: %s\n", jsonReportFile)
	}

	return nil
}

// runLogDirAnalyze analyzes raw SSSD log files directly (-logdir): it scans
// the *.log files (plus rotated variants) of the given directory or a single
// log file and generates the requested reports. Unlike runCLI it does not
// expect a supportconfig archive or directory layout.
//
// Format semantics mirror -analyze: only explicitly requested formats are
// written (-txt/-html/-json); with none of them the report is printed to
// stdout only.
func runLogDirAnalyze(path string, genTxt bool, genHtml bool, anonymize bool, genJSON bool) error {
	fmt.Printf("Running in CLI mode analyzing raw SSSD logs: %s\n", path)
	if anonymize {
		fmt.Println("[!] Anonymization mode enabled. PII will be redacted.")
	}

	dirPath, logFiles, err := collectLogFiles(path)
	if err != nil {
		return err
	}
	fmt.Printf("Found %d SSSD log files\n", len(logFiles))

	progressFunc := func(msg string, pct int) {
		fmt.Printf("[Progress %d%%] %s\n", pct, msg)
	}

	report := analyzeLogsOnly(context.Background(), dirPath, logFiles, anonymize, progressFunc)

	printDefinitionDiagnostics(report)

	report.Timestamp = time.Now().Format(constants.TimestampFormat)
	report.AppVersion = constants.AppVersion

	reportText := buildTextReport(report)
	fmt.Println("\n" + reportText)

	// For a directory "/var/log/sssd" the report is "sssd_report.*"; for a
	// single file "sssd_example.com.log" it is "sssd_example.com.log_report.*".
	baseName := filepath.Base(path)

	return writeReports(report, baseName, reportText, genTxt, genHtml, genJSON)
}
