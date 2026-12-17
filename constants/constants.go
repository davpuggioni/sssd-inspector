// Package constants defines all application-wide constants for SSSD Inspector
package constants

import "time"

// Application constants
const (
	// App metadata
	AppName    = "SSSD Inspector"
	AppVersion = "0.2.9"

	// Window dimensions
	DefaultWindowWidth  = 1024
	DefaultWindowHeight = 768

	// Background color RGBA
	BackgroundR = 244
	BackgroundG = 244
	BackgroundB = 249
	BackgroundA = 255
)

// File processing constants
const (
	// Size limits
	DefaultMaxFileSize   = "100MB"
	DefaultMaxLineLength = "1MB"
	DefaultBufferSize    = "64KB"
	DefaultChunkSize     = "32KB"

	// Archive formats
	TXZFormat   = "txz"
	TarXZFormat = "tar.xz"
	TarGZFormat = "tar.gz"

	// Analysis timeout
	DefaultTimeout = "30m"

	// Progress steps
	DefaultProgressSteps = 10
)

// Performance constants
const (
	// Worker management
	DefaultMaxWorkers = 4
	DefaultGCPercent  = 100
)

// Report constants
const (
	// Default formats
	TXTFormat  = "txt"
	HTMLFormat = "html"
	PDFFormat  = "pdf"

	// Output settings
	DefaultOutputSuffix = "_report"
	DefaultOutputDir    = "./reports"

	// Template paths
	DefaultHTMLTemplate = "./templates/report.html"
	DefaultTXTTemplate  = "./templates/report.txt"
)

// CLI constants
const (
	// CLI flags
	FlagVersion    = "v"
	FlagAnalyze    = "analyze"
	FlagTXT        = "txt"
	FlagHTML       = "html"
	FlagAnonymize  = "anonymize"
	FlagJSON       = "json"
	FlagCompare    = "compare"
	FlagLogDir     = "logdir"
	FlagGenCatalog = "gen-catalog"

	// Definitions flags: the CLI face of the Definitions Studio
	// (definitions_service.go). They answer the three questions users ask
	// about data-driven definitions — "where does the inspector look for my
	// rules?", "is my rules file valid?" and "does my rule actually fire?" —
	// through the same code the analysis runs.
	FlagDefinitionsInfo = "definitions-info"
	FlagValidateRules   = "validate-rules"
	FlagRulesTest       = "rules-test"

	// Flag descriptions
	DescVersion    = "Print program version"
	DescAnalyze    = "Path to supportconfig directory or archive (.txz/.tar.xz/.tar.gz)"
	DescTXT        = "Generate a TXT report"
	DescHTML       = "Generate an HTML report"
	DescAnonymize  = "Redact PII (IPs, Domains) from the report"
	DescJSON       = "Generate a JSON report (structured, machine-readable)"
	DescCompare    = "Compare two supportconfig paths (format: pathA:pathB)"
	DescLogDir     = "Analyze raw SSSD logs from a directory or file (e.g., /var/log/sssd)"
	DescGenCatalog = "Generate sssd_catalog/catalog.{json,md} from upstream man pages and API definitions"

	DescDefinitionsInfo = "List every definition search path (rules and KB articles), what was found and whether it is writable"
	DescValidateRules   = "Validate the installed definition files; exits non-zero if any rule or KB article would be skipped"
	DescRulesTest       = "Dry-run the installed analysis rules against a supportconfig directory or archive"

	// Default behavior
	DefaultGenerateBothFormats = true
)

// Anonymization constants
const (
	// PII patterns
	IPv4Pattern  = `\b(?:[0-9]{1,3}\.){3}[0-9]{1,3}\b`
	IPv6Pattern  = `(?i)\b(?:[a-f0-9]{1,4}:){7}[a-f0-9]{1,4}\b|\b(?:[a-f0-9]{1,4}:){1,7}:|\b:(?::[a-f0-9]{1,4}){1,7}\b`
	MACPattern   = `(?i)\b(?:[0-9a-f]{2}[:-]){5}[0-9a-f]{2}\b`
	EmailPattern = `(?i)\b[a-z0-9._%+-]+@[a-z0-9.-]+\.[a-z]{2,}\b`

	// Replacement strings
	IPv4Replacement   = "XXX.XXX.XXX.XXX"
	IPv6Replacement   = "XXXX:XXXX::XXXX"
	MACReplacement    = "XX:XX:XX:XX:XX:XX"
	EmailReplacement  = "[REDACTED_USER]@example.com"
	DomainReplacement = "example.com"
	// WorkgroupReplacement replaces the NetBIOS name of the customer's AD
	// domain, the one identity a report can quote with no dot in it.
	WorkgroupReplacement = "EXAMPLE"
	HardwareReplacement  = "[REDACTED]"

	// Anonymization markers
	RedactedMarker = "[REDACTED]"
)

// File patterns constants
const (
	// Relevant files for analysis
	NSSwitchConf        = "nsswitch.conf"
	HostsFile           = "hosts"
	NSCDConf            = "nscd.conf"
	SSSDConf            = "sssd.conf"
	SystemdTXT          = "systemd.txt"
	BasicEnvTXT         = "basic-environment.txt"
	UpdatesTXT          = "updates.txt"
	Y2LogTXT            = "y2log.txt"
	SSSDTXT             = "sssd.txt"
	RPMTXT              = "rpm.txt"
	ETCTXT              = "etc.txt"
	NetworkTXT          = "network.txt"
	NTPTXT              = "ntp.txt"
	PAMTXT              = "pam.txt"
	SambaTXT            = "samba.txt"
	FSDiskIO_TXT        = "fs-diskio.txt"
	StorageTXT          = "storage.txt"
	SecurityAppArmorTXT = "security-apparmor.txt"
	SecuritySELinuxTXT  = "security-selinux.txt"
	MemoryTXT           = "memory.txt"
	SARTXT              = "sar.txt"
	MessagesFile        = "messages"
	MessagesTXT         = "messages.txt"
	WarnTXT             = "warn.txt"
	BootTXT             = "boot.txt"
)

// SupportconfigLogFiles returns the log files that carry SSSD log messages
// inside a supportconfig archive or directory. It is the single source of
// truth for that list: the single-pass scanner, the legacy analyzers and the
// KB matcher must all agree on it, otherwise a rename in one place silently
// disables detection in the others.
// warn.txt is /var/log/warn, which rsyslog writes next to /var/log/messages on
// SLES: it keeps the warning-level lines, and a login failure that logs one
// (clock skew, preauthentication, gssproxy rejecting a ticket) is often there
// and nowhere else.
func SupportconfigLogFiles() []string {
	return []string{SSSDTXT, MessagesFile, MessagesTXT, WarnTXT}
}

// RawSSDLLogSuffix is the extension of raw SSSD log files as found in
// /var/log/sssd (sssd_<domain>.log, ldap_child.log, krb5_child.log, ...).
// Rotated files add a numeric or date suffix after it (file.log.1,
// file.log-20260918); compressed archives (file.log.gz) are NOT scanned.
const RawSSDLLogSuffix = ".log"

// RawLogModeNA marks report fields that cannot be known in raw-log mode
// (-logdir), where no supportconfig metadata is available. It doubles as the
// "no supportconfig" signal for the text/HTML/JSON reports. Never use it as a
// redaction token: see isRedactableToken in analyzer_core.go.
const RawLogModeNA = "N/A (raw log mode)"

// Analysis modes of the GUI. The last session stores the mode it was produced
// with, so a restored report reopens in that mode: a raw-log report reopened in
// supportconfig mode would offer the archive picker for a directory of logs.
const (
	AnalysisModeSupportconfig = "supportconfig"
	AnalysisModeLogDir        = "logdir"
)

// Service status constants
const (
	StatusNotRunning    = "Not Running / Unknown"
	StatusNotConfigured = "Not configured"
	StatusUnknown       = "Unknown"
	StatusRedacted      = "[REDACTED]"
)

// Knowledge base constants
const (
	DefaultTIDDirectory    = "./kb_articles"
	DefaultRefreshInterval = "24h"
	DefaultAutoRefresh     = true
)

// Logging constants
const (
	// Log levels
	LogLevelDebug = "debug"
	LogLevelInfo  = "info"
	LogLevelWarn  = "warn"
	LogLevelError = "error"

	// Log formats
	LogFormatJSON = "json"
	LogFormatText = "text"

	// Default settings
	DefaultLogLevel      = LogLevelInfo
	DefaultLogFormat     = LogFormatJSON
	DefaultLogPath       = "./logs/sssd-inspector.log"
	DefaultLogMaxSize    = "10MB"
	DefaultLogMaxBackups = 5
	DefaultLogCompress   = true
)

// File dialog constants
const (
	// Dialog titles
	TitleSelectArchive = "Select Supportconfig Archive"
	// TitleSelectLogDir is the -logdir counterpart: a raw SSSD log directory
	// (or a single *.log file) is a folder, not an archive.
	TitleSelectLogDir = "Select SSSD Log Directory"
	TitleSavePDF      = "Save PDF Report"
	TitleSaveTXT      = "Save TXT Report"
	TitleSaveHTML     = "Save HTML Report"
	// TitleSaveCompareJSON names the differential report export (-compare).
	TitleSaveCompareJSON = "Save Comparison JSON Report"
	// TitleSaveCompareTXT names the text export of the same diff.
	TitleSaveCompareTXT = "Save Comparison TXT Report"

	// File filters
	FilterSupportconfig = "Supportconfig Archives (*.txz, *.tar.xz)"
	FilterAllFiles      = "All Files (*.*)"
	FilterPDF           = "PDF Document (*.pdf)"
	FilterText          = "Text Document (*.txt)"
	FilterHTML          = "HTML Document (*.html)"
	FilterJSON          = "JSON Report (*.json)"

	// Filter patterns
	PatternSupportconfig = "*.txz;*.tar.xz"
	PatternAllFiles      = "*.*"
	PatternPDF           = "*.pdf"
	PatternText          = "*.txt"
	PatternHTML          = "*.html"
	PatternJSON          = "*.json"

	// Default filenames
	DefaultPDFName  = "SSSD_Analysis_Report.pdf"
	DefaultTXTName  = "SSSD_Analysis_Report.txt"
	DefaultHTMLName = "SSSD_Analysis_Report.html"
	// DefaultJSONName is the default file name for the machine-readable JSON report.
	DefaultJSONName = "SSSD_Analysis_Report.json"
	// DefaultCompareJSONName is the file the CLI writes with
	// -compare -json; the GUI defaults to the same name.
	DefaultCompareJSONName = "compare_report.json"
	// DefaultCompareTXTName mirrors it for the text export: the CLI prints
	// that text to stdout and writes no file.
	DefaultCompareTXTName = "compare_report.txt"
)

// Event constants
const (
	// Event names
	EventAnalyzeProgress = "analyze-progress"
	// EventDefinitionsWarning is emitted with a []Diagnostic payload when an
	// analysis loaded at least one definition (YAML rule, KB article) that
	// had to be skipped, so the GUI can banner it without polling the report.
	EventDefinitionsWarning = "definitions-warning"

	// Event messages
	MsgInitializing     = "Initializing streaming engine..."
	MsgScanningHardware = "Scanning Hardware & OS Data..."
	MsgAnalyzingNetwork = "Analyzing Network & Kerberos state..."
	MsgEvaluatingConfig = "Evaluating SSSD Configurations..."
	MsgStreamingLogs    = "Streaming and Parsing SSSD Logs..."
	MsgMatchingKB       = "Matching Knowledge Base Articles..."
	MsgSanitizingPII    = "Sanitizing PII data..."
	MsgAnalysisComplete = "Analysis Complete!"
)

// Progress percentage constants
const (
	ProgressStart      = 0
	ProgressHardware   = 10
	ProgressNetwork    = 25
	ProgressConfig     = 40
	ProgressLogs       = 60
	ProgressKB         = 85
	ProgressSanitizing = 95
	ProgressComplete   = 100
)

// Time format constants
const (
	// Timestamp formats
	TimestampFormat = "02:01:2006 15:04:05"

	// Default timeout duration
	DefaultTimeoutDuration = 30 * time.Minute
)

// Error messages
const (
	ErrConfigNotFound   = "configuration file not found, using defaults"
	ErrInvalidConfig    = "invalid configuration"
	ErrFileAccess       = "file access error"
	ErrInvalidFormat    = "invalid file format"
	ErrPermissionDenied = "permission denied"
	ErrParseError       = "parse error"
	ErrMemoryError      = "memory error"
	ErrTimeoutExceeded  = "timeout exceeded"
	ErrCancelled        = "operation cancelled"
)

// RelevantFiles returns the complete list of relevant files for analysis
func RelevantFiles() []string {
	return []string{
		NSSwitchConf, HostsFile, NSCDConf, SSSDConf,
		SystemdTXT, BasicEnvTXT, UpdatesTXT,
		Y2LogTXT, SSSDTXT, RPMTXT, ETCTXT,
		NetworkTXT, NTPTXT, PAMTXT, SambaTXT, FSDiskIO_TXT,
		StorageTXT, SecurityAppArmorTXT, SecuritySELinuxTXT,
		MemoryTXT, SARTXT, MessagesFile, MessagesTXT, WarnTXT, BootTXT,
	}
}

// ArchiveFormats returns the list of supported archive formats
func ArchiveFormats() []string {
	return []string{TXZFormat, TarXZFormat, TarGZFormat}
}

// DefaultReportFormats returns the default report formats
func DefaultReportFormats() []string {
	return []string{TXTFormat, HTMLFormat}
}

// GetProgressMessage returns the progress message for a given percentage
func GetProgressMessage(percentage int) string {
	switch {
	case percentage == ProgressStart:
		return MsgInitializing
	case percentage == ProgressHardware:
		return MsgScanningHardware
	case percentage == ProgressNetwork:
		return MsgAnalyzingNetwork
	case percentage == ProgressConfig:
		return MsgEvaluatingConfig
	case percentage == ProgressLogs:
		return MsgStreamingLogs
	case percentage == ProgressKB:
		return MsgMatchingKB
	case percentage == ProgressSanitizing:
		return MsgSanitizingPII
	case percentage == ProgressComplete:
		return MsgAnalysisComplete
	default:
		return "Processing..."
	}
}
