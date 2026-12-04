//go:build cli

// Package main is the entry point for SSSD Inspector CLI mode
// This file contains the main function for the static CLI binary
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"sssd-inspector/constants"
)

// main is the application entry point for CLI mode.
//
// It is intentionally reduced to a single statement: everything decidable
// lives in runCLIEntry/dispatchCLI, which are unit-testable (main_cli_entry_test.go)
// and are also exercised end-to-end against the real binary by
// main_coverage_test.go.
func main() {
	os.Exit(runCLIEntry(os.Args[1:], os.Stdout, os.Stderr))
}

// runCLIEntry parses args and runs the CLI-only dispatch, returning the
// process exit code: 0 on success, 1 on a runtime error, 2 on a usage error.
//
// Keeping the routing here (instead of inside main) matters: this is the code
// path where the -logdir flag was silently lost during a project restructure,
// so every dispatch decision is pinned by tests.
func runCLIEntry(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet(os.Args[0], flag.ContinueOnError)
	fs.SetOutput(stderr)
	opts := registerCLIFlags(fs, true)
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	return dispatchCLI(args, fs.Args(), opts, stdout, stderr)
}

// dispatchCLI applies the documented dispatch order:
// -v (version) -> -gen-catalog -> definitions -> -compare -> -logdir -> -analyze
// -> positional path.
func dispatchCLI(rawArgs, positional []string, opts *cliOptions, stdout, stderr io.Writer) int {
	if *opts.Version {
		fmt.Fprintf(stdout, "%s version %s (CLI)\n", constants.AppName, constants.AppVersion)
		return 0
	}

	// Generate catalog from upstream man pages / API files
	if *opts.GenCatalog != "" {
		if err := RunGenerateCatalog(*opts.GenCatalog); err != nil {
			fmt.Fprintf(stderr, "Catalog generation failed: %v\n", err)
			return 1
		}
		return 0
	}

	// Definitions surface (-definitions-info / -validate-rules / -rules-test).
	// Handled before compare/analyze because these are read-only diagnostics of
	// the definition search paths: they must never trigger an analysis. The
	// implementation is shared with the hybrid binary (definitions_cli.go).
	if handled, code := runDefinitionsCommand(opts, providedFlags(rawArgs), stdout, stderr); handled {
		return code
	}

	// Compare mode: differential analysis between two supportconfigs
	if *opts.Compare != "" {
		parts := strings.SplitN(*opts.Compare, ":", 2)
		if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
			fmt.Fprintln(stderr, "Error: -compare requires two paths separated by ':' (e.g., -compare /path/A:/path/B)")
			return 1
		}
		if err := runCompare(parts[0], parts[1], *opts.Anonymize, *opts.JSON); err != nil {
			fmt.Fprintf(stderr, "Compare execution failed: %v\n", err)
			return 1
		}
		return 0
	}

	// Raw SSSD log mode: analyze *.log files directly (e.g. /var/log/sssd)
	// without any supportconfig. Takes precedence over -analyze, matching the
	// historical dispatch order (Version -> Compare -> LogDir -> Analyze -> path).
	if *opts.LogDir != "" {
		if err := runLogDirAnalyze(*opts.LogDir, *opts.TXT, *opts.HTML, *opts.Anonymize, *opts.JSON); err != nil {
			fmt.Fprintf(stderr, "LogDir execution failed: %v\n", err)
			return 1
		}
		return 0
	}

	// Traffic Cop Logic (If they used the strict -analyze flag)
	if *opts.Analyze != "" {
		if err := runCLI(*opts.Analyze, *opts.TXT, *opts.HTML, *opts.Anonymize, *opts.JSON); err != nil {
			fmt.Fprintf(stderr, "CLI execution failed: %v\n", err)
			return 1
		}
		return 0
	}

	// Fallback logic for positional arguments
	if len(positional) > 0 {
		path := positional[0]
		genTxt := *opts.TXT
		genHtml := *opts.HTML
		genJSON := *opts.JSON
		genAnonymize := *opts.Anonymize

		// Manual flag scanning for format flags placed after the path.
		for _, arg := range rawArgs {
			switch arg {
			case "-" + constants.FlagTXT, "--" + constants.FlagTXT:
				genTxt = true
			case "-" + constants.FlagHTML, "--" + constants.FlagHTML:
				genHtml = true
			case "-" + constants.FlagJSON, "--" + constants.FlagJSON:
				genJSON = true
			case "-" + constants.FlagAnonymize, "--" + constants.FlagAnonymize:
				genAnonymize = true
			}
		}

		// Apply defaults from configuration if no format specified
		if !genTxt && !genHtml && !genJSON && appConfig != nil && appConfig.CLI.DefaultGenerateBothFormats {
			genTxt = true
			genHtml = true
		}

		if err := runCLI(path, genTxt, genHtml, genAnonymize, genJSON); err != nil {
			fmt.Fprintf(stderr, "CLI execution failed: %v\n", err)
			return 1
		}
		return 0
	}

	// No -v/-compare/-analyze and no positional path: nothing to do, exactly
	// like the historical flag.ExitOnError implementation (silent exit 0).
	return 0
}
