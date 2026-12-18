// compare_cli.go
//
// runCompare is the CLI entry point for differential analysis. It lives
// outside the cli build tag so the GUI can be tested against it: the window
// and the terminal must produce the same diff from the same two paths, and a
// test that runs both is the only thing that keeps that true.
package main

import (
	"fmt"
	"os"

	"sssd-inspector/constants"
)

// runCompare executes a differential analysis between two supportconfig
// directories and writes a comparison report (TXT and/or JSON).
func runCompare(pathA, pathB string, anonymize, genJSON bool) error {
	extractProgress := func(msg string, pct int) {
		fmt.Fprintf(os.Stderr, "[extract %3d%%] %s\n", pct, msg)
	}

	extractDirA, isArchiveA, gapsA, err := resolveComparePath(pathA, extractProgress)
	if err != nil {
		return fmt.Errorf("failed to resolve A: %w", err)
	}
	// A is already extracted here, so its cleanup is registered before B is
	// resolved: when B fails, the function returns and nobody else would
	// remove A's temp directory.
	defer func() {
		if isArchiveA {
			os.RemoveAll(extractDirA)
		}
	}()

	extractDirB, isArchiveB, gapsB, err := resolveComparePath(pathB, extractProgress)
	if err != nil {
		return fmt.Errorf("failed to resolve B: %w", err)
	}
	defer func() {
		if isArchiveB {
			os.RemoveAll(extractDirB)
		}
	}()

	progressFunc := func(msg string, pct int) {
		fmt.Fprintf(os.Stderr, "[Compare %3d%%] %s\n", pct, msg)
	}

	result := CompareConfigsAnonymized(extractDirA, extractDirB, anonymize, progressFunc)
	attachExtractionGaps(&result.A, pathA, gapsA, anonymize)
	attachExtractionGaps(&result.B, pathB, gapsB, anonymize)

	// The header names the two inputs; under anonymization the raw paths
	// can carry a customer or user name, so use the same neutral label as
	// the extraction-gap diagnostics.
	displayA, displayB := pathA, pathB
	if anonymize {
		displayA, displayB = "archive", "archive"
	}
	fmt.Print(buildCompareText(displayA, displayB, result))

	if genJSON {
		data, err := buildCompareJSON(result)
		if err != nil {
			return fmt.Errorf("failed to serialize comparison JSON: %w", err)
		}
		if err := os.WriteFile(constants.DefaultCompareJSONName, data, 0644); err != nil {
			return fmt.Errorf("failed to write %s: %w", constants.DefaultCompareJSONName, err)
		}
		fmt.Println("JSON comparison report saved to: " + constants.DefaultCompareJSONName)
	}

	return nil
}
