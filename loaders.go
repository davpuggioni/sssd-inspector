package main

import (
	"archive/tar"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/ulikunitz/xz"
)

// Extraction limits. A real supportconfig is a few hundred megabytes at most.
// The per-file limit stops one entry from filling the disk; the total budget
// stops an archive made of many entries just under that limit from doing the
// same. Both are variables so a test can lower them instead of building a
// multi-gigabyte archive.
var (
	maxFileSize           int64 = 2 * 1024 * 1024 * 1024 // 2 GiB per file
	maxTotalExtractedSize int64 = 4 * 1024 * 1024 * 1024 // 4 GiB per archive
)

// extractionGap is one entry of the archive the extractor refused to write,
// with the reason. A skipped sssd.conf or etc.txt is an evidence gap: the
// report must be able to say "not extracted" instead of "not found".
type extractionGap struct {
	Name   string
	Reason string
}

// extractArchiveToTemp safely extracts relevant files to a temporary directory,
// dropping the gaps. Use extractArchiveToTempGaps when the caller can report
// them.
func extractArchiveToTemp(archivePath string, progressFunc func(string, int)) (string, error) {
	dir, _, err := extractArchiveToTempGaps(archivePath, progressFunc)
	return dir, err
}

// extractArchiveToTempGaps extracts the relevant files and returns what it had
// to skip: an entry over the per-file limit, an entry that no longer fits the
// archive budget, a file that cannot be created and a copy that failed.
func extractArchiveToTempGaps(archivePath string, progressFunc func(string, int)) (string, []extractionGap, error) {
	tempDir, err := os.MkdirTemp("", "sssd-inspector-*")
	if err != nil {
		return "", nil, fmt.Errorf("failed to create temp dir: %v", err)
	}

	f, err := os.Open(archivePath)
	if err != nil {
		os.RemoveAll(tempDir)
		return "", nil, err
	}
	defer f.Close()

	r, err := xz.NewReader(f)
	if err != nil {
		os.RemoveAll(tempDir)
		return "", nil, err
	}

	tr := tar.NewReader(r)

	if progressFunc != nil {
		progressFunc("Decompressing archive securely to disk...", 5)
	}

	var skippedFiles int
	var extracted int64
	var gaps []extractionGap
	budgetHit := false

	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			os.RemoveAll(tempDir)
			return "", nil, fmt.Errorf("tar extraction error: %v", err)
		}

		if hdr.Typeflag != tar.TypeReg {
			continue
		}

		fileName := filepath.Base(hdr.Name)
		if isRelevantFile(fileName) {
			// Prevent path traversal
			targetPath := filepath.Join(tempDir, fileName)
			if !strings.HasPrefix(targetPath, filepath.Clean(tempDir)+string(os.PathSeparator)) {
				continue
			}

			// Prevent Zip/Tar Bombs: one file, and the archive as a whole.
			if hdr.Size > maxFileSize {
				skippedFiles++
				gaps = append(gaps, extractionGap{fileName, fmt.Sprintf("larger than the %d GiB per-file limit", maxFileSize>>30)})
				continue
			}
			if extracted+hdr.Size > maxTotalExtractedSize {
				// The budget covers the archive, so an entry that does not fit
				// is skipped even when it is small: the files already written
				// stay, and the analysis reports from what it has.
				skippedFiles++
				budgetHit = true
				gaps = append(gaps, extractionGap{fileName, "did not fit the archive's extraction budget"})
				continue
			}

			outFile, err := os.OpenFile(targetPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
			if err != nil {
				skippedFiles++
				gaps = append(gaps, extractionGap{fileName, "cannot be created on disk"})
				continue
			}

			_, err = io.CopyN(outFile, tr, hdr.Size)
			if err != nil {
				outFile.Close()
				// A truncated/failed copy leaves a PARTIAL file behind. Leaving
				// it in place is worse than skipping the entry: the analysis
				// would read a half-written sssd.conf or etc.txt and report
				// invented findings (missing sections, invalid ranges, ...)
				// as if they were real. Remove it and move on.
				os.Remove(targetPath)
				skippedFiles++
				gaps = append(gaps, extractionGap{fileName, "the archive ended before its data"})
				continue
			}
			outFile.Close()
			extracted += hdr.Size
		}
	}

	if budgetHit {
		fmt.Fprintf(os.Stderr, "[!] Warning: the archive is larger than the %d GiB extraction budget; the remaining files were skipped.\n", maxTotalExtractedSize>>30)
	}
	if skippedFiles > 0 {
		fmt.Fprintf(os.Stderr, "[!] Warning: %d file(s) could not be extracted from the archive and were skipped.\n", skippedFiles)
	}

	return tempDir, gaps, nil
}

// attachExtractionGaps records the skipped entries in the report, so "sssd.conf
// not found" can never hide "sssd.conf not extracted". Diagnostics are added
// after the analysis, so the report is canonicalized again: the ordering pass
// runs at the end of the pipeline, and a late diagnostic must not break it.
//
// An anonymized report names the archive "archive": the diagnostics are added
// after the anonymizer ran, and the path the caller chose (often a case
// directory) is not covered by any domain rule. A path can be anything, and the
// report promises that a shared copy carries no customer name.
func attachExtractionGaps(r *ReportData, archivePath string, gaps []extractionGap, anonymized bool) {
	if len(gaps) == 0 {
		return
	}
	if anonymized {
		archivePath = "archive"
	}
	diags := make([]Diagnostic, 0, len(gaps))
	for _, g := range gaps {
		diags = append(diags, Diagnostic{
			File:     archivePath,
			Message:  fmt.Sprintf("%s was not extracted: %s", g.Name, g.Reason),
			Severity: SevWarning,
		})
	}
	r.AddDiagnostics(diags)
	canonicalizeReport(r)
}
