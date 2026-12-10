//go:build !cli

// Package main provides the main application structure for SSSD Inspector
// This file contains the App struct and methods that handle the Wails framework integration,
// providing the bridge between the Go backend and the JavaScript frontend.
package main

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"sssd-inspector/constants"
)

// App represents the main application structure for SSSD Inspector.
// It holds the application context and provides methods for file operations,
// analysis, and report generation that are exposed to the frontend.
type App struct {
	ctx context.Context // Wails application context for runtime operations
}

// NewApp creates and returns a new App instance.
// This function is called by the Wails framework during application initialization.
func NewApp() *App {
	return &App{}
}

// startup is called by the Wails framework when the application starts.
// It initializes the application context and performs any necessary setup.
// This method is automatically called by Wails and should not be called manually.
func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
}

// Native dialog seams.
//
// They default to the Wails runtime implementations and exist so that the GUI
// export paths (OpenFileBrowser, SavePDF, SaveJSON, SaveTXT) can be unit
// tested. The Wails runtime helpers call log.Fatalf when no frontend context
// is attached, which would terminate a test process instead of returning an
// error, so the dialog call itself must be substitutable.
var (
	openFileDialogFn      = runtime.OpenFileDialog
	openDirectoryDialogFn = runtime.OpenDirectoryDialog
	saveFileDialogFn      = runtime.SaveFileDialog
)

// emitEvent safely emits a Wails runtime event, silently skipping if no
// valid context is available (e.g., during unit tests or CLI mode).
func (a *App) emitEvent(event string, args ...interface{}) {
	if a.ctx == nil {
		return
	}
	runtime.EventsEmit(a.ctx, event, args...)
}

// analysisProgress returns the reporter every analysis binding hands to the
// engine: one place for the progress event the UI's bar listens to.
func (a *App) analysisProgress() func(string, int) {
	return func(msg string, pct int) {
		a.emitEvent(constants.EventAnalyzeProgress, msg, pct)
	}
}

// analysisContext is the context the analysis runs under: the Wails context
// when the app is attached, a background one in tests (where a.ctx is nil).
func (a *App) analysisContext() context.Context {
	if a.ctx == nil {
		return context.Background()
	}
	return a.ctx
}

// surfaceDefinitionProblems banners skipped rules/KB articles: the report
// carries them too, but the event shows them before the user opens the report.
func (a *App) surfaceDefinitionProblems(report ReportData) {
	if len(report.Diagnostics) > 0 {
		a.emitEvent(constants.EventDefinitionsWarning, report.Diagnostics)
	}
}

// OpenFileBrowser opens a native file browser dialog for selecting supportconfig archives.
// It returns the selected file path or an empty string if the user cancels the dialog.
// The dialog filters for supportconfig archive files (.txz, .tar.xz) but also allows
// selection of all file types.
//
// Returns:
//   - string: The selected file path, or empty string if cancelled
//   - error: Any error that occurred while opening the dialog
func (a *App) OpenFileBrowser() (string, error) {
	options := runtime.OpenDialogOptions{
		Title: constants.TitleSelectArchive,
		Filters: []runtime.FileFilter{
			{DisplayName: constants.FilterSupportconfig, Pattern: constants.PatternSupportconfig},
			{DisplayName: constants.FilterAllFiles, Pattern: constants.PatternAllFiles},
		},
	}
	return openFileDialogFn(a.ctx, options)
}

// OpenDirectoryBrowser opens the native directory picker used by raw-log mode
// (-logdir): a supportconfig is a file, an SSSD log directory is not, so the
// file filter of OpenFileBrowser cannot select it.
func (a *App) OpenDirectoryBrowser() (string, error) {
	options := runtime.OpenDialogOptions{Title: constants.TitleSelectLogDir}
	return openDirectoryDialogFn(a.ctx, options)
}

// Analyze handles the secure extraction, routing, and cleanup of the target logs.
// This is the main analysis method that orchestrates the entire diagnostic process.
// It supports both directory and archive file inputs, provides real-time progress
// updates via events, and automatically cleans up temporary files.
//
// Parameters:
//   - targetPath: Path to the supportconfig directory or archive file
//   - anonymize: Whether to redact PII (Personally Identifiable Information) from the report
//
// Returns:
//   - ReportData: Comprehensive analysis results containing system information,
//     detected problems, warnings, and knowledge base matches
//   - error: Any error that occurred during the analysis process
//
// Events:
//   - Emits "analyze-progress" events with (message, percentage) tuples during processing
func (a *App) Analyze(targetPath string, anonymize bool) (ReportData, error) {
	progressFunc := a.analysisProgress()
	progressFunc(constants.MsgInitializing, constants.ProgressStart)

	info, err := os.Stat(targetPath)
	if err != nil {
		return ReportData{}, fmt.Errorf("error accessing path: %w", err)
	}

	var dirPath string
	var gaps []extractionGap

	if info.IsDir() {
		dirPath = targetPath
	} else {
		dirPath, gaps, err = extractArchiveToTempGaps(targetPath, progressFunc)
		if err != nil {
			return ReportData{}, err
		}
		// ALWAYS clean up the massive logs off the disk after analysis!
		defer os.RemoveAll(dirPath)
	}

	report := analyzeData(a.analysisContext(), dirPath, anonymize, progressFunc)
	attachExtractionGaps(&report, targetPath, gaps, anonymize)
	progressFunc(constants.MsgAnalysisComplete, constants.ProgressComplete)
	a.surfaceDefinitionProblems(report)
	return report, nil
}

// AnalyzeLogDir analyzes raw SSSD logs instead of a supportconfig (-logdir).
//
// This is the same analysis the CLI runs in raw-log mode, reached from the
// window: the target may be a directory (the usual /var/log/sssd) or a single
// *.log file, and the resolution stays in collectLogFiles so the GUI and the
// CLI accept and reject exactly the same inputs. Every supportconfig-only
// field is marked "N/A (raw log mode)" by analyzeLogsOnly, never guessed.
//
// Parameters:
//   - targetPath: Path to a directory of raw SSSD logs, or to one *.log file
//   - anonymize: Whether to redact the identity values harvested from the logs
//
// Returns:
//   - ReportData: The report, with log-derived summary, clusters and graph
//   - error: Any error that occurred while resolving or scanning the logs
func (a *App) AnalyzeLogDir(targetPath string, anonymize bool) (ReportData, error) {
	progressFunc := a.analysisProgress()

	dirPath, logFiles, err := collectLogFiles(targetPath)
	if err != nil {
		return ReportData{}, err
	}
	// One event, at the start: analyzeLogsOnly reports its own phases from 20%.
	progressFunc(fmt.Sprintf("Found %d SSSD log files", len(logFiles)), constants.ProgressStart)

	report := analyzeLogsOnly(a.analysisContext(), dirPath, logFiles, anonymize, progressFunc)
	progressFunc(constants.MsgAnalysisComplete, constants.ProgressComplete)
	a.surfaceDefinitionProblems(report)
	return report, nil
}

// Compare analyzes two supportconfigs and returns the differential report
// (-compare): findings common to both, findings unique to A (resolved) and to
// B (new), plus the health-score delta (B − A, positive means B is healthier).
//
// Each side may be a directory or an archive; the resolution is
// resolveComparePath, the same function the CLI uses, so the window accepts the
// same inputs and reports the same resolution errors. Extracted archives are
// removed on the way out, and anonymization applies to both sides.
//
// Parameters:
//   - pathA: First supportconfig (directory or archive)
//   - pathB: Second supportconfig (directory or archive)
//   - anonymize: Whether to redact PII in both sides of the comparison
//
// Returns:
//   - ComparisonReport: The two reports and the delta between them
//   - error: Resolution or analysis error, including which side failed
func (a *App) Compare(pathA, pathB string, anonymize bool) (ComparisonReport, error) {
	progressFunc := a.analysisProgress()
	if strings.TrimSpace(pathA) == "" || strings.TrimSpace(pathB) == "" {
		return ComparisonReport{}, fmt.Errorf("compare requires two supportconfig paths")
	}

	dirA, extractedA, gapsA, err := resolveComparePath(pathA, progressFunc)
	if err != nil {
		return ComparisonReport{}, fmt.Errorf("failed to resolve A: %w", err)
	}
	if extractedA {
		defer os.RemoveAll(dirA)
	}
	dirB, extractedB, gapsB, err := resolveComparePath(pathB, progressFunc)
	if err != nil {
		return ComparisonReport{}, fmt.Errorf("failed to resolve B: %w", err)
	}
	if extractedB {
		defer os.RemoveAll(dirB)
	}

	report := CompareConfigsAnonymized(dirA, dirB, anonymize, progressFunc)
	attachExtractionGaps(&report.A, pathA, gapsA, anonymize)
	attachExtractionGaps(&report.B, pathB, gapsB, anonymize)
	progressFunc(constants.MsgAnalysisComplete, constants.ProgressComplete)
	return report, nil
}

// SavePDF saves a base64-encoded PDF report to a user-selected location.
// This method handles the decoding of base64 PDF data and provides a native
// save dialog for the user to choose the output location.
//
// Parameters:
//   - b64: Base64-encoded PDF data with data URL prefix (e.g., "data:application/pdf;base64,...")
//
// Returns:
//   - string: Path where the file was saved, or "cancelled" if the user cancelled
//   - error: Any error that occurred during the save operation
func (a *App) SavePDF(b64 string) (string, error) {
	parts := strings.SplitN(b64, "base64,", 2)
	if len(parts) != 2 {
		return "", fmt.Errorf("invalid PDF data received from frontend")
	}

	pdfBytes, err := base64.StdEncoding.DecodeString(parts[1])
	if err != nil {
		return "", fmt.Errorf("failed to decode base64: %w", err)
	}

	options := runtime.SaveDialogOptions{
		DefaultFilename: constants.DefaultPDFName,
		Title:           constants.TitleSavePDF,
		Filters: []runtime.FileFilter{
			{DisplayName: constants.FilterPDF, Pattern: constants.PatternPDF},
		},
	}
	filePath, err := saveFileDialogFn(a.ctx, options)
	if err != nil {
		return "", err
	}

	if filePath == "" {
		return constants.ErrCancelled, nil
	}

	err = os.WriteFile(filePath, pdfBytes, 0644)
	if err != nil {
		return "", fmt.Errorf("failed to write file: %w", err)
	}

	return filePath, nil
}

// SaveJSON saves a JSON-structured report to a user-selected location.
// Unlike the TXT/PDF exports it contains the full machine-readable data:
// executive summary, config findings with provenance, timeline and KB
// evidence — suitable for tooling and long-term case archiving.
func (a *App) SaveJSON(report ReportData) (string, error) {
	options := runtime.SaveDialogOptions{
		DefaultFilename: constants.DefaultJSONName,
		Title:           "Save JSON Report",
		Filters: []runtime.FileFilter{
			{DisplayName: constants.FilterJSON, Pattern: constants.PatternJSON},
		},
	}
	filePath, err := saveFileDialogFn(a.ctx, options)
	if err != nil {
		return "", err
	}
	if filePath == "" {
		return constants.ErrCancelled, nil
	}
	data, err := buildJSONReport(report)
	if err != nil {
		return "", fmt.Errorf("failed to serialize JSON report: %w", err)
	}
	if err := os.WriteFile(filePath, data, 0644); err != nil {
		return "", fmt.Errorf("failed to write file: %w", err)
	}
	return filePath, nil
}

// SaveCompareJSON saves the differential report (-compare) as the JSON document
// the CLI writes with -compare -json: the same buildCompareJSON, pretty-printed
// with two spaces, so the file attached from the window is the file support
// already receives. The dialog defaults to the CLI's own compare_report.json.
//
// A dismissed dialog returns constants.ErrCancelled and writes nothing.
func (a *App) SaveCompareJSON(report ComparisonReport) (string, error) {
	options := runtime.SaveDialogOptions{
		DefaultFilename: constants.DefaultCompareJSONName,
		Title:           constants.TitleSaveCompareJSON,
		Filters: []runtime.FileFilter{
			{DisplayName: constants.FilterJSON, Pattern: constants.PatternJSON},
		},
	}
	filePath, err := saveFileDialogFn(a.ctx, options)
	if err != nil {
		return "", err
	}
	if filePath == "" {
		return constants.ErrCancelled, nil
	}
	data, err := buildCompareJSON(report)
	if err != nil {
		return "", fmt.Errorf("failed to serialize comparison JSON: %w", err)
	}
	if err := os.WriteFile(filePath, data, 0644); err != nil {
		return "", fmt.Errorf("failed to write file: %w", err)
	}
	return filePath, nil
}

// SaveCompareTXT saves the differential report (-compare) as a text file: the
// same text the CLI prints to stdout, from the same buildCompareText, so a
// diff saved from the window is the diff support would have read in their
// terminal. Both paths are needed because the text names them.
//
// A dismissed dialog returns constants.ErrCancelled and writes nothing.
func (a *App) SaveCompareTXT(report ComparisonReport, pathA, pathB string) (string, error) {
	options := runtime.SaveDialogOptions{
		DefaultFilename: constants.DefaultCompareTXTName,
		Title:           constants.TitleSaveCompareTXT,
		Filters: []runtime.FileFilter{
			{DisplayName: constants.FilterText, Pattern: constants.PatternText},
		},
	}
	filePath, err := saveFileDialogFn(a.ctx, options)
	if err != nil {
		return "", err
	}
	if filePath == "" {
		return constants.ErrCancelled, nil
	}
	data := buildCompareText(pathA, pathB, report)
	if err := os.WriteFile(filePath, []byte(data), 0644); err != nil {
		return "", fmt.Errorf("failed to write file: %w", err)
	}
	return filePath, nil
}

// SaveHTML saves the standalone HTML report to a user-selected location.
//
// This is the export the CLI already had (writeReports with -html) and the GUI
// did not: without it the only way to attach a styled report to a case was to
// print the window. The file is self-contained (embedded CSS, no external
// runtime), so it opens on any workstation, and it carries the correlation
// graph section the GUI shows.
func (a *App) SaveHTML(report ReportData) (string, error) {
	options := runtime.SaveDialogOptions{
		DefaultFilename: constants.DefaultHTMLName,
		Title:           constants.TitleSaveHTML,
		Filters: []runtime.FileFilter{
			{DisplayName: constants.FilterHTML, Pattern: constants.PatternHTML},
		},
	}
	filePath, err := saveFileDialogFn(a.ctx, options)
	if err != nil {
		return "", err
	}
	if filePath == "" {
		return constants.ErrCancelled, nil
	}
	if err := writeHTMLReportFile(report, filePath); err != nil {
		return "", err
	}
	return filePath, nil
}

// SaveLastSession mirrors the last analysis on disk so a restart reopens it.
//
// anonymized is the flag the analysis ran with and is NOT advisory: an
// unscrubbed report is never written, because the file survives the session
// (backups, synced homes, screen sharing) and nobody remembers it is there.
// The returned path is empty when the save was skipped for that reason.
//
// mode is the analysis mode the report was produced with (supportconfig or
// logdir) and is restored with it, so the window reopens on the input the data
// came from.
func (a *App) SaveLastSession(report ReportData, anonymized bool, mode string) (string, error) {
	if !anonymized {
		return "", nil
	}
	path, err := sessionFileFn()
	if err != nil {
		return "", err
	}
	state := SessionState{
		Version: sessionCacheVersion,
		SavedAt: time.Now().Format(time.RFC3339),
		Mode:    mode,
		Report:  report,
	}
	if err := writeSessionFile(path, state); err != nil {
		return "", err
	}
	return path, nil
}

// LoadLastSession returns the analysis saved by SaveLastSession.
//
// A cold start (no file yet) is not an error: it returns an empty state and
// the caller shows the empty view. An unreadable or foreign-version file IS
// returned as an error, so the GUI can say the saved analysis was ignored
// instead of silently starting empty — a cache that stopped working must not
// look like a cache that was never written.
func (a *App) LoadLastSession() (SessionState, error) {
	path, err := sessionFileFn()
	if err != nil {
		return SessionState{}, err
	}
	state, err := readSessionFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return SessionState{}, nil
	}
	if err != nil {
		return SessionState{}, err
	}
	return state, nil
}

// SaveTXT saves a text report based on the provided ReportData structure.
// This method converts the analysis results to a formatted text report and
// provides a native save dialog for the user to choose the output location.
//
// Parameters:
//   - report: ReportData structure containing the analysis results
//
// Returns:
//   - string: Path where the file was saved, or "cancelled" if the user cancelled
//   - error: Any error that occurred during the save operation
func (a *App) SaveTXT(report ReportData) (string, error) {
	options := runtime.SaveDialogOptions{
		DefaultFilename: constants.DefaultTXTName,
		Title:           constants.TitleSaveTXT,
		Filters: []runtime.FileFilter{
			{DisplayName: constants.FilterText, Pattern: constants.PatternText},
		},
	}
	filePath, err := saveFileDialogFn(a.ctx, options)
	if err != nil {
		return "", err
	}
	if filePath == "" {
		return constants.ErrCancelled, nil
	}
	txtContent := buildTextReport(report)
	err = os.WriteFile(filePath, []byte(txtContent), 0644)
	if err != nil {
		return "", fmt.Errorf("failed to write file: %w", err)
	}
	return filePath, nil
}
