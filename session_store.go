// session_store.go
//
// The GUI keeps the last analysis in memory only: a reload of the webview
// finds it again, a restart of the application does not. Losing a 40-second
// analysis because the window was closed is a real cost when a case is open.
//
// This store mirrors the last analysis on disk, with three rules that exist
// because the file outlives the process (it lands in a backup, in a synced
// home directory, in a screen-sharing session):
//
//   - ONLY anonymized reports are written. An unscrubbed report carrying a
//     customer hostname must never become a file nobody thinks about again;
//     the caller passes the flag it analyzed with and the store refuses.
//   - The write is atomic (temp file, fsync, rename) and private (0600 in a 0700
//     directory). The flush is not optional: without it the rename can publish
//     a file whose blocks never reached the disk, and a crash leaves a zero
//     length document where the previous session used to be.
//   - The file is versioned. A cache written by another build is reported and
//     ignored rather than half-applied; a missing or unreadable file is a cold
//     start, not a fatal error.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"sssd-inspector/constants"
)

// sessionCacheVersion is bumped whenever the shape of SessionState changes in
// a way an older build cannot read. Adding the analysis mode did not: an older
// build ignores the field, and a file written without it still opens.
const sessionCacheVersion = 1

// SessionState is what the store keeps: the report, when it was saved, and the
// mode that produced it. Without the mode a raw-log report reopens with the
// supportconfig input selected, which is a lie about where the data came from.
type SessionState struct {
	Version int        `json:"version"`
	SavedAt string     `json:"saved_at"`
	Mode    string     `json:"mode"`
	Report  ReportData `json:"report"`
}

// sessionFileFn resolves the store location. A variable so tests can point it
// at a temporary directory instead of the developer's real config dir.
var sessionFileFn = defaultSessionFile

// defaultSessionFile is the per-user location of the store:
// <config>/sssd-inspector/last-analysis.json (on Linux ~/.config/...).
func defaultSessionFile() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("cannot locate the user configuration directory: %w", err)
	}
	return filepath.Join(dir, "sssd-inspector", "last-analysis.json"), nil
}

// syncSessionFile flushes the temporary file before it replaces the stored
// session. A variable so a test can count the flush, and simulate its failure,
// without a real failing disk.
var syncSessionFile = func(f *os.File) error { return f.Sync() }

// writeSessionFile persists state atomically: the JSON is written to a
// temporary file in the destination directory, flushed to the disk and renamed
// over the target, so a reader never sees a partial document and a crash keeps
// the old file or the complete new one — never an empty file where a report
// used to be.
func writeSessionFile(path string, state SessionState) error {
	data, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("cannot serialize the session: %w", err)
	}

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("cannot create %s: %w", dir, err)
	}

	tmp, err := os.CreateTemp(dir, ".last-analysis-*.json")
	if err != nil {
		return fmt.Errorf("cannot create the temporary session file: %w", err)
	}
	tmpPath := tmp.Name()
	// Remove the temp file on every error path; after a successful rename it
	// no longer exists and the cleanup is a no-op.
	defer func() { _ = os.Remove(tmpPath) }()

	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("cannot restrict the session file permissions: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("cannot write the session: %w", err)
	}
	if err := syncSessionFile(tmp); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("cannot flush the session file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("cannot close the session file: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("cannot replace the previous session: %w", err)
	}
	return nil
}

// readSessionFile loads a stored session. A missing file is reported as
// os.ErrNotExist so the caller can treat it as "nothing saved yet"; any other
// problem (unreadable, not JSON, another version) is returned as an error the
// GUI surfaces instead of silently starting empty.
func readSessionFile(path string) (SessionState, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return SessionState{}, err
	}
	var state SessionState
	if err := json.Unmarshal(data, &state); err != nil {
		return SessionState{}, fmt.Errorf("the saved session is not readable JSON: %w", err)
	}
	if state.Version != sessionCacheVersion {
		return SessionState{}, fmt.Errorf("the saved session was written by another version (%d, this build reads %d)",
			state.Version, sessionCacheVersion)
	}
	if state.Report.Timestamp == "" {
		return SessionState{}, errors.New("the saved session carries no report")
	}
	// The mode is a preset for the selector, not part of the report: an empty
	// value (a file written before the field existed) or one this build does
	// not know must never cost the user a report that is perfectly readable.
	if state.Mode != constants.AnalysisModeLogDir {
		state.Mode = constants.AnalysisModeSupportconfig
	}
	return state, nil
}
