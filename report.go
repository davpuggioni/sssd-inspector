// report.go
package main

import (
	"embed"
	"encoding/json"
	"fmt"
	"html/template"
	"os"
	"strings"
)

// reportAssetsFS pins the single NAMED "embed" import for package main.
//
// NOTE: main_gui.go also needs "embed" for `assets embed.FS`; Go forbids
// importing the same module twice in one package with different bindings,
// so every //go:embed Var in package main must share this one named import
// (never `import _ "embed"`).
var _ = embed.FS{}

// reportHTMLTemplate is the maintainable HTML report template (P6). It is
// embedded into the single binary via go:embed — no external files at
// runtime, no network, no JS framework.
//
//go:embed report_tpl/report.html.tpl
var reportHTMLTemplate string

func buildTextReport(report ReportData) string {
	var sb strings.Builder

	sb.WriteString(strings.Repeat("=", 60) + "\n")
	sb.WriteString("             SUPPORTCONFIG SSSD ANALYSIS REPORT\n")
	sb.WriteString(strings.Repeat("=", 60) + "\n")
	sb.WriteString(fmt.Sprintf(" Generated: %s\n", report.Timestamp))
	if report.SupportCaseID != "" {
		sb.WriteString(fmt.Sprintf(" Support Case (SR#): %s\n", report.SupportCaseID))
	}
	sb.WriteString(strings.Repeat("-", 60) + "\n")

	sb.WriteString(strings.Repeat("-", 60) + "\n")
	sb.WriteString("                  EXECUTIVE SUMMARY (TRIAGE)\n")
	sb.WriteString(strings.Repeat("-", 60) + "\n")
	for _, line := range summaryLines(report) {
		sb.WriteString(line + "\n")
	}
	sb.WriteString(strings.Repeat("-", 60) + "\n")

	if steps := firstStepsLines(report); len(steps) > 0 {
		sb.WriteString(strings.Repeat("=", 60) + "\n")
		sb.WriteString("             FIRST STEPS (BY PRIORITY)\n")
		sb.WriteString(strings.Repeat("=", 60) + "\n")
		for _, line := range steps {
			sb.WriteString(line + "\n")
		}
		sb.WriteString(strings.Repeat("-", 60) + "\n")
	}

	// Root-cause breakdown (P4a): group config + log signals per coarse cause.
	sb.WriteString("             ROOT-CAUSE BREAKDOWN (GROUPED)\n")
	sb.WriteString(strings.Repeat("-", 60) + "\n")
	for _, line := range buildRootCauseBreakdownLines(report) {
		sb.WriteString(line + "\n")
	}
	sb.WriteString(strings.Repeat("-", 60) + "\n")

	// Definition-loading diagnostics: skipped rules/KB articles must be
	// visible, otherwise the analysis looks complete while silently missing
	// the user's own checks.
	if len(report.Diagnostics) > 0 {
		sb.WriteString("       DEFINITION PROBLEMS (SKIPPED INPUT)\n")
		sb.WriteString(strings.Repeat("-", 60) + "\n")
		for _, d := range report.Diagnostics {
			location := d.File
			if d.Line > 0 {
				location = fmt.Sprintf("%s:%d", d.File, d.Line)
			}
			sb.WriteString(fmt.Sprintf(" [!] %s: %s\n", location, d.Message))
		}
		sb.WriteString(strings.Repeat("-", 60) + "\n")
	}

	sb.WriteString(fmt.Sprintf("[+] OS Release:        %s\n", report.SLESRlease))
	sb.WriteString(fmt.Sprintf("[+] Kernel:            %s\n", report.KernelVersion))
	sb.WriteString(fmt.Sprintf("[+] SCC Status:        %s\n", report.SCCStatus))
	sb.WriteString(fmt.Sprintf("[+] Hardware:          %s %s\n", report.HardwareManufacturer, report.HardwareModel))
	sb.WriteString(fmt.Sprintf("[+] Virtualization:    %s (Identity: %s)\n", report.Hypervisor, report.VirtualIdentity))
	sb.WriteString(strings.Repeat("-", 60) + "\n")

	sb.WriteString(fmt.Sprintf("[+] SSSD Installed:    %v\n", report.SssdInstalled))
	sb.WriteString(fmt.Sprintf("[+] SSSD Config:       %v\n", report.SssdConfigFound))
	if report.CatalogProvenance != "" {
		sb.WriteString(fmt.Sprintf("[+] Config Catalog:    %s\n", report.CatalogProvenance))
	}
	sb.WriteString(fmt.Sprintf("[+] SSSD Service:      %s\n", report.SssdService))
	sb.WriteString(fmt.Sprintf("[+] Winbind Status:    %s\n", report.WinbindService))
	sb.WriteString(fmt.Sprintf("[+] NSCD Service:      %s\n", report.NscdStatus))
	if len(report.NscdCaching) > 0 {
		sb.WriteString(fmt.Sprintf("[!] NSCD Caching:      YES (%s)\n", strings.Join(report.NscdCaching, ", ")))
	} else {
		sb.WriteString("[+] NSCD Caching:      Safely Disabled for SSSD modules\n")
	}

	sb.WriteString(strings.Repeat("-", 60) + "\n")
	sb.WriteString("               AD / KERBEROS INTEGRATION CHECKS\n")
	sb.WriteString(strings.Repeat("-", 60) + "\n")

	sb.WriteString(fmt.Sprintf("[+] DNS Nameservers:   %s\n", strings.Join(report.Nameservers, ", ")))
	sb.WriteString(fmt.Sprintf("[+] DNS Search Domain: %s\n", report.SearchDomain))
	sb.WriteString(fmt.Sprintf("[+] Time Service:      %s\n", report.TimeService))
	sb.WriteString(fmt.Sprintf("[+] Kerberos Realm:    %s\n", report.KerberosRealm))
	sb.WriteString(fmt.Sprintf("[+] Machine Keytab:    %v\n", report.KeytabFound))

	if report.PamGDPRRestricted {
		sb.WriteString("[!] PAM pam_sss.so:    Restricted (GDPR)\n")
	} else {
		sb.WriteString(fmt.Sprintf("[+] PAM pam_sss.so:    %v\n", report.PamSssInstalled))
	}
	sb.WriteString(fmt.Sprintf("[+] NSSwitch valid:    %v\n", report.NsswitchValid))
	if report.HostsFileStatus != "" {
		sb.WriteString(fmt.Sprintf("[+] Hosts File:        %s\n", report.HostsFileStatus))
	}

	sb.WriteString(strings.Repeat("-", 60) + "\n")
	sb.WriteString(fmt.Sprintf("[+] SSSD AD Provider:  %v\n", report.ADProviderMode))
	sb.WriteString(fmt.Sprintf("[+] SSSD Use FQDN:     %v\n", report.UseFQDNSet))
	sb.WriteString(fmt.Sprintf("[!] SSSD Enumerate:    %v\n", report.EnumerateIssue))

	// Samba and winbind next to SSSD. The section exists only when the bundle
	// shows smb.conf or a winbind stack, so a pure SSSD host gets no headers.
	if report.Samba != nil {
		sb.WriteString(strings.Repeat("=", 60) + "\n")
		sb.WriteString("              SAMBA / WINBIND IDENTITY STACK\n")
		sb.WriteString(strings.Repeat("=", 60) + "\n")
		for _, line := range sambaReportLines(*report.Samba) {
			sb.WriteString(line + "\n")
		}
		sb.WriteString(strings.Repeat("-", 60) + "\n")
	}

	sb.WriteString(strings.Repeat("=", 60) + "\n")
	sb.WriteString("                  INSTALLED SSSD PACKAGES\n")
	sb.WriteString(strings.Repeat("=", 60) + "\n")
	if len(report.SSSDPackages) > 0 {
		for _, pkg := range report.SSSDPackages {
			sb.WriteString(fmt.Sprintf(" [+] %s\n", pkg))
		}
	} else {
		sb.WriteString(" [-] No SSSD packages found.\n")
	}

	sb.WriteString(strings.Repeat("=", 60) + "\n")
	sb.WriteString("                 SSSD LOG ERRORS (sssd.txt)\n")
	sb.WriteString(strings.Repeat("=", 60) + "\n")
	if len(report.SSSDLogErrors) == 0 {
		sb.WriteString(" [+] No critical AD/Kerberos errors found in SSSD logs.\n")
	} else {
		for _, errData := range report.SSSDLogErrors {
			sb.WriteString(fmt.Sprintf(" [!] %s\n", errData.Description))
			for _, line := range errData.Examples {
				sb.WriteString(fmt.Sprintf("     - %s\n", line))
			}
		}
	}

	// Configuration findings with the code a ticket keeps, their triage rank
	// and the follow-up commands with the output that confirms them.
	if len(report.ConfigFindings) > 0 {
		sb.WriteString(strings.Repeat("=", 60) + "\n")
		sb.WriteString("             CONFIGURATION FINDINGS\n")
		sb.WriteString(strings.Repeat("=", 60) + "\n")
		for _, f := range report.ConfigFindings {
			sb.WriteString(fmt.Sprintf(" [%s] %s\n", severityTag(f.Severity), f.Message))
			source := fmt.Sprintf("        Source: %s | Key: %s | Line: %d", f.SourcePath, f.SourceKey, f.SourceLine)
			if f.Priority > 0 {
				source += fmt.Sprintf(" | Priority: %d", f.Priority)
			}
			if f.FindingID != "" {
				source += " | ID: " + f.FindingID
			}
			sb.WriteString(source + "\n")
			if doc := docLabel(f.DocRef, f.DocVersion); doc != "" {
				sb.WriteString(fmt.Sprintf("        Doc: %s\n", doc))
			}
			if len(f.NextSteps) > 0 {
				sb.WriteString("        Next steps:\n")
				for i, step := range f.NextSteps {
					sb.WriteString(fmt.Sprintf("          %d. %s: %s (%s)\n", i+1, step.Title, step.Command, step.Risk))
					if step.Expected != "" {
						sb.WriteString(fmt.Sprintf("             Expected: %s\n", step.Expected))
					}
				}
			}
		}
		sb.WriteString(strings.Repeat("-", 60) + "\n")
	}

	// Correlation graph: the GUI renders it interactively, but a TXT report
	// pasted into a case must still say what is connected to what. The section
	// is skipped entirely when the graph is empty (no headers, no "0 nodes").
	if lines := graphSummaryLines(report); len(lines) > 0 {
		sb.WriteString(strings.Repeat("=", 60) + "\n")
		sb.WriteString("                   CORRELATION GRAPH\n")
		sb.WriteString(strings.Repeat("=", 60) + "\n")
		for _, line := range lines {
			sb.WriteString(line + "\n")
		}
		sb.WriteString("\n")
	}

	sb.WriteString(strings.Repeat("=", 60) + "\n")
	sb.WriteString("                     ACTIONABLE PROBLEMS\n")
	sb.WriteString(strings.Repeat("=", 60) + "\n")

	if len(report.Problems) == 0 {
		sb.WriteString(" No major SSSD/Auth issues detected based on the checks.\n")
	} else {
		for _, prob := range report.Problems {
			sb.WriteString(fmt.Sprintf(" [X] %s\n", prob))
		}
	}

	if len(report.MACDenialExamples) > 0 {
		sb.WriteString(strings.Repeat("-", 60) + "\n")
		sb.WriteString("              APPARMOR / SELINUX DENIALS FOUND\n")
		sb.WriteString(strings.Repeat("-", 60) + "\n")
		for _, line := range report.MACDenialExamples {
			sb.WriteString(fmt.Sprintf(" [!] %s\n", line))
		}
	}

	if len(report.Warnings) > 0 {
		sb.WriteString(strings.Repeat("-", 60) + "\n")
		sb.WriteString("                 TUNING & DIAGNOSTIC HINTS\n")
		sb.WriteString(strings.Repeat("-", 60) + "\n")
		for _, warn := range report.Warnings {
			sb.WriteString(fmt.Sprintf(" [i] %s\n", warn))
		}
	}

	if len(report.MatchedTIDs) > 0 {
		sb.WriteString(strings.Repeat("=", 60) + "\n")
		sb.WriteString("               KNOWLEDGE BASE ARTICLES (TIDs)\n")
		sb.WriteString(strings.Repeat("=", 60) + "\n")
		for _, tid := range report.MatchedTIDs {
			sb.WriteString(fmt.Sprintf(" [KB] %s: %s\n", tid.TIDID, tid.Title))
			sb.WriteString(fmt.Sprintf("      Link: %s\n", tid.URL))
			sb.WriteString(fmt.Sprintf("      Desc: %s\n", tid.Description))
			if len(tid.Evidence) > 0 {
				sb.WriteString("      Log Evidence:\n")
				for _, ev := range tid.Evidence {
					sb.WriteString(fmt.Sprintf("       - %s\n", ev))
				}
			}
			sb.WriteString("\n")
		}
	}

	if len(report.TemporalClusters) > 0 {
		sb.WriteString(strings.Repeat("=", 60) + "\n")
		sb.WriteString("        TEMPORAL CLUSTERS (RETRY LOOPS / FLAPPING)\n")
		sb.WriteString(strings.Repeat("=", 60) + "\n")
		for _, c := range report.TemporalClusters {
			sb.WriteString(fmt.Sprintf(" [~] %s\n", c.Description))
			sb.WriteString(fmt.Sprintf("     %d occurrences between %s and %s\n", c.EventCount, c.WindowStart, c.WindowEnd))
			if c.SampleRawLog != "" {
				sb.WriteString(fmt.Sprintf("     Sample: %s\n", c.SampleRawLog))
			}
		}
		sb.WriteString("\n")
	}

	if len(report.KBSuggestions) > 0 {
		sb.WriteString(strings.Repeat("=", 60) + "\n")
		sb.WriteString("        KB SUGGESTIONS (FUZZY TF-IDF MATCH)\n")
		sb.WriteString(strings.Repeat("=", 60) + "\n")
		for _, s := range report.KBSuggestions {
			sb.WriteString(fmt.Sprintf(" [?] %s: %s (similarity %.0f%%)\n", s.TIDID, s.Title, s.Score*100))
			sb.WriteString(fmt.Sprintf("      Link: %s\n", s.URL))
			if s.SampleLine != "" {
				sb.WriteString(fmt.Sprintf("      Matched log line: %s\n", s.SampleLine))
			}
		}
		sb.WriteString("\n")
	}

	sb.WriteString(strings.Repeat("=", 60) + "\n")
	sb.WriteString(fmt.Sprintf(" %s - SUSE Technical Support - Released under the GNU GPL v3 (see LICENSE).\n", toolSignature(report.AppVersion)))
	sb.WriteString(strings.Repeat("=", 60) + "\n")

	return sb.String()
}

// toolSignature returns the single, source-of-truth attribution for the footer
// of every report. The version is read from constants so it never drifts from
// the binary (main.go prints the same string for -v).
func toolSignature(version string) string {
	return fmt.Sprintf("sssd-inspector v%s", version)
}

// buildJSONReport serializes the full structured report (including the
// executive summary and the provenance-aware ConfigFindings) as pretty-printed
// JSON. This is the machine-readable export for tooling and case management.
func buildJSONReport(report ReportData) ([]byte, error) {
	return json.MarshalIndent(report, "", "  ")
}

// hardwareLabel prints the manufacturer and the model without repeating a value
// the two share. A supportconfig that carries neither field reports "Unknown"
// for both, and "Unknown Unknown" reads like a fault of the report instead of
// missing data.
func hardwareLabel(manufacturer, model string) string {
	m := strings.TrimSpace(manufacturer)
	model = strings.TrimSpace(model)
	switch {
	case m == "" && model == "":
		return "Unknown"
	case m == "" || strings.EqualFold(m, model):
		return model
	case model == "":
		return m
	}
	return m + " " + model
}

// docLabel names the documentation behind a finding: the man page and the
// version of the catalog that judged it, for example
// "sssd-ldap(5) · SSSD 2.14.0 (2026-09-29)". The same man page a year later says
// something else, so the page alone cannot tell an option that does not exist
// from one newer than the catalog. It returns "" when the finding carries
// neither, and the caller then prints no Doc field at all.
func docLabel(ref, version string) string {
	ref = strings.TrimSpace(ref)
	version = strings.TrimSpace(version)
	switch {
	case ref != "" && version != "":
		return ref + " · SSSD " + version
	case ref != "":
		return ref
	case version != "":
		return "SSSD " + version
	}
	return ""
}

func writeHTMLReportFile(report ReportData, filename string) error {
	t, err := template.New("report").Funcs(template.FuncMap{
		"hardwareLabel":    hardwareLabel,
		"docLabel":         docLabel,
		"sambaStatus":      sambaStatusText,
		"sambaService":     sambaServiceText,
		"sambaVerdict":     sambaVerdictText,
		"sambaSync":        sambaSyncText,
		"healthScoreClass": healthScoreClass,
		"mult":             func(a, b float64) float64 { return a * b },
		"sevClass": func(s Severity) string {
			switch s {
			case SevCritical:
				return "critical"
			case SevError:
				return "error"
			default:
				return "warning"
			}
		},
		"rootBreakdown":   rootCauseBreakdown,
		"timelineTotal":   timelineTotalOccurrences,
		"timelinePreview": timelinePreviewRows,
		"timelineShown":   timelineShownCount,
		"occurrenceCount": timelineRowOccurrences,
		"graphView":       graphViewOf,
	}).Parse(reportHTMLTemplate)
	if err != nil {
		return fmt.Errorf("template parsing error: %w", err)
	}

	file, err := os.Create(filename)
	if err != nil {
		return fmt.Errorf("failed to create HTML report: %w", err)
	}
	defer file.Close()

	if err := t.Execute(file, report); err != nil {
		return fmt.Errorf("template execution error: %w", err)
	}
	return nil
}
