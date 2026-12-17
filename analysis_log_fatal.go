// analysis_log_fatal.go
//
// A fatal log line is not a hint. "Can't read config: 'File ownership and
// permissions check failed'" means every SSSD start fails until somebody fixes
// the file. The log-pattern list ranks it like any other pattern (one row, one
// small penalty), so the score and the headline used to place it below a
// tuning tip.
//
// Each signature below turns its dictionary entry into a critical finding, so
// severity, headline and the score all follow from the same evidence. The
// descriptions are the ones buildErrorPatterns produces.
package main

// fatalLogFinding describes one log pattern that proves SSSD cannot run.
type fatalLogFinding struct {
	// description is the dictionary text from buildErrorPatterns. The match is
	// exact: a new pattern needs a new entry, and a reworded one fails its test.
	description string
	// key names the cause inside the report, after "logs".
	key     string
	message string
	ruleID  string
}

var fatalLogFindings = []fatalLogFinding{
	{
		description: "Config Error: /etc/sssd/sssd.conf has incorrect ownership or permissions.",
		key:         "sssd.conf-permissions",
		message:     "SSSD cannot read /etc/sssd/sssd.conf: the file has the wrong owner, group or permissions. Every SSSD start fails until the file is 'root:root' with mode 0600, or 'root:sssd' with mode 0640.",
		ruleID:      "log:sssd-conf-permissions",
	},
	{
		description: "Config Error: SSSD couldn't load the configuration database. Check sssd.conf for syntax errors or typos.",
		key:         "confdb-init",
		message:     "SSSD cannot load its configuration database, so the daemon does not start. Correct sssd.conf and restart the service.",
		ruleID:      "log:sssd-confdb-init",
	},
	{
		description: "Permission Denied: SSSD cannot access its configuration or state files.",
		key:         "state-permissions",
		message:     "SSSD cannot access its configuration or state files. The daemon cannot run correctly until the permissions on those files and directories are fixed.",
		ruleID:      "log:sssd-state-permissions",
	},
	{
		description: "System Error: The primary group of the root user has been modified, or SSSD pipe permissions are broken.",
		key:         "root-group",
		message:     "The primary group of root, or the SSSD pipe permissions, have been changed. The SSSD services cannot talk to each other until they are restored.",
		ruleID:      "log:sssd-root-group",
	},
	{
		description: "Service Crash: SSSD could not restart the NSS service (Often caused if the 'sssd' system user is missing).",
		key:         "nss-restart",
		message:     "SSSD cannot restart the NSS responder, often because the 'sssd' system user is missing. Name lookups stop working.",
		ruleID:      "log:sssd-nss-restart",
	},
	{
		description: "Library Error: SSSD failed to start due to missing shared libraries.",
		key:         "missing-library",
		message:     "SSSD cannot start: one of its shared libraries is missing or damaged.",
		ruleID:      "log:sssd-missing-library",
	},
}

// isFatalLogRule reports whether the rule raised a fatal log pattern.
func isFatalLogRule(ruleID string) bool {
	for _, fatal := range fatalLogFindings {
		if fatal.ruleID == ruleID {
			return true
		}
	}
	return false
}

// attachFatalLogFindings promotes every matched fatal pattern to a critical
// finding. It runs after the log scan and before the score is computed, in
// both analysis modes.
func attachFatalLogFindings(r *ReportData) {
	for _, fatal := range fatalLogFindings {
		for _, logErr := range r.SSSDLogErrors {
			if logErr.Description != fatal.description {
				continue
			}
			evidence := ""
			if len(logErr.Examples) > 0 {
				evidence = logErr.Examples[0]
			}
			addConfigFindingEx(r, SevCritical, "sssd", fatal.message,
				"logs", fatal.key, 0, evidence, fatal.ruleID, ConfidenceLog, "sssd(8)")
			// One finding per cause, however many times the line repeats.
			break
		}
	}
}
