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
// same. maxTotalExtractedSize is a variable so a test can lower the budget
// instead of building a 4 GiB archive.
const maxFileSize = 2 * 1024 * 1024 * 1024 // 2 GiB per file

var maxTotalExtractedSize int64 = 4 * 1024 * 1024 * 1024 // 4 GiB per archive

// extractArchiveToTemp safely extracts relevant files to a temporary directory.
func extractArchiveToTemp(archivePath string, progressFunc func(string, int)) (string, error) {
	tempDir, err := os.MkdirTemp("", "sssd-inspector-*")
	if err != nil {
		return "", fmt.Errorf("failed to create temp dir: %v", err)
	}

	f, err := os.Open(archivePath)
	if err != nil {
		os.RemoveAll(tempDir)
		return "", err
	}
	defer f.Close()

	r, err := xz.NewReader(f)
	if err != nil {
		os.RemoveAll(tempDir)
		return "", err
	}

	tr := tar.NewReader(r)

	if progressFunc != nil {
		progressFunc("Decompressing archive securely to disk...", 5)
	}

	var skippedFiles int
	var extracted int64
	budgetHit := false

	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			os.RemoveAll(tempDir)
			return "", fmt.Errorf("tar extraction error: %v", err)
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
			if hdr.Size > maxFileSize || extracted+hdr.Size > maxTotalExtractedSize {
				// The budget covers the archive, so an entry that does not fit is
				// skipped even when it is small: the files already written stay,
				// and the analysis reports from what it has.
				if extracted+hdr.Size > maxTotalExtractedSize {
					budgetHit = true
				}
				skippedFiles++
				continue
			}

			outFile, err := os.OpenFile(targetPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
			if err != nil {
				skippedFiles++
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

	return tempDir, nil
}
