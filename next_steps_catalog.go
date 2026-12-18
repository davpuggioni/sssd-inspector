// next_steps_catalog.go
//
// The built-in next-step catalog (analysis_actions.go) covers the rules the
// analysis knows. A site can extend or replace an entry without recompiling
// with a next_steps.yaml file, discovered in the same locations as rules.yaml:
//
//	next_steps:
//	  - rule_id: "log:sssd-conf-permissions"
//	    steps:
//	      - title: "Check sssd.conf permissions"
//	        command: "stat -c '%U:%G %a %n' /etc/sssd/sssd.conf"
//	        risk: "read-only"
//	        expected: "root:root with 600, or root:sssd with 640"
//
// A later file overrides an earlier one for the same rule_id, and a YAML entry
// overrides the built-in entry for that rule. A new rule_id adds an entry; any
// rule without an entry still gets genericNextSteps. Invalid entries are
// skipped with a Diagnostic carrying file and line, like invalid rules.
// Commands use the same placeholders (<domain>, <realm>, <hostname>) and the
// same substitution and safe-value check as the built-in catalog.
package main

import (
	"fmt"
	"os"
	"strings"

	"gopkg.in/yaml.v3"
)

// NextStepsFileName is the YAML file a user drops into a definitions root to
// extend or override the next-step catalog.
const NextStepsFileName = "next_steps.yaml"

// nextStepsEntry maps one rule ID to its follow-up steps.
type nextStepsEntry struct {
	RuleID string            `yaml:"rule_id" json:"rule_id"`
	Steps  []RemediationStep `yaml:"steps" json:"steps"`
}

// nextStepsFile models one next_steps YAML document.
type nextStepsFile struct {
	NextSteps []nextStepsEntry `yaml:"next_steps"`
}

// nextStepsDocumentCheck walks the raw YAML before decoding and reports a
// missing or wrong top-level list instead of silently loading zero entries.
func nextStepsDocumentCheck(content []byte) (string, error) {
	node, issue, err := yamlTopLevelSequence(content, "next_steps")
	if err != nil || issue != "" {
		return issue, err
	}
	if node == nil {
		return "", nil
	}
	for i, item := range node.Content {
		if item.Kind != yaml.MappingNode && item.Kind != yaml.AliasNode {
			return fmt.Sprintf("next step entry #%d (line %d) must be a mapping with rule_id and steps; found %s",
				i+1, item.Line, yamlKindName(item.Kind)), nil
		}
	}
	return "", nil
}

// nextStepPlaceholdersValid reports whether command uses only the placeholders
// attachNextSteps can substitute.
func nextStepPlaceholdersValid(command string) bool {
	left := command
	for _, placeholder := range nextStepPlaceholders {
		left = strings.ReplaceAll(left, placeholder, "")
	}
	return !strings.ContainsAny(left, "<>")
}

// parseNextStepsDocument parses and validates one next_steps YAML document.
// An entry with an empty rule_id, no steps, an incomplete step, an unknown
// risk value or an unknown placeholder is skipped with a diagnostic, so a
// broken entry cannot silently replace a working catalog entry.
func parseNextStepsDocument(content []byte, label string) (map[string][]RemediationStep, []Diagnostic) {
	structuralIssue, syntaxErr := nextStepsDocumentCheck(content)
	if syntaxErr != nil {
		return nil, []Diagnostic{{
			File:     label,
			Line:     yamlErrorLine(syntaxErr),
			Message:  fmt.Sprintf("invalid next steps file: %s", friendlyYAMLError(syntaxErr)),
			Severity: SevWarning,
		}}
	}
	if structuralIssue != "" {
		return nil, []Diagnostic{{File: label, Message: structuralIssue, Severity: SevWarning}}
	}

	var doc nextStepsFile
	if err := yaml.Unmarshal(content, &doc); err != nil {
		return nil, []Diagnostic{{
			File:     label,
			Line:     yamlErrorLine(err),
			Message:  fmt.Sprintf("invalid next steps file: %s", friendlyYAMLError(err)),
			Severity: SevWarning,
		}}
	}
	if len(doc.NextSteps) == 0 {
		return nil, nil
	}

	lines := yamlSequenceLines(content, "next_steps")
	entries := make(map[string][]RemediationStep, len(doc.NextSteps))
	var diags []Diagnostic
	for i, entry := range doc.NextSteps {
		line := 0
		if i < len(lines) {
			line = lines[i]
		}
		ruleID := strings.TrimSpace(entry.RuleID)
		if ruleID == "" {
			diags = append(diags, Diagnostic{
				File:     label,
				Line:     line,
				Message:  fmt.Sprintf("next step entry #%d: missing rule_id, skipped", i+1),
				Severity: SevWarning,
			})
			continue
		}
		if len(entry.Steps) == 0 {
			diags = append(diags, Diagnostic{
				File:     label,
				Line:     line,
				Message:  fmt.Sprintf("next steps for rule %q: no steps, skipped", ruleID),
				Severity: SevWarning,
			})
			continue
		}
		steps := append([]RemediationStep(nil), entry.Steps...)
		invalid := ""
		for j := range steps {
			steps[j].Risk = strings.ToLower(strings.TrimSpace(steps[j].Risk))
			step := steps[j]
			switch {
			case strings.TrimSpace(step.Title) == "" || strings.TrimSpace(step.Command) == "" ||
				strings.TrimSpace(step.Expected) == "":
				invalid = fmt.Sprintf("step #%d needs title, command and expected, skipped", j+1)
			case step.Risk != "read-only" && step.Risk != "mutating":
				invalid = fmt.Sprintf("step #%d has invalid risk %q (expected read-only or mutating), skipped", j+1, step.Risk)
			case !nextStepPlaceholdersValid(step.Command):
				invalid = fmt.Sprintf("step #%d has a placeholder the tool cannot substitute (%s), skipped", j+1, step.Command)
			}
			if invalid != "" {
				break
			}
		}
		if invalid != "" {
			diags = append(diags, Diagnostic{
				File:     label,
				Line:     line,
				Message:  fmt.Sprintf("next steps for rule %q: %s", ruleID, invalid),
				Severity: SevWarning,
			})
			continue
		}
		if _, exists := entries[ruleID]; exists {
			diags = append(diags, Diagnostic{
				File:     label,
				Line:     line,
				Message:  fmt.Sprintf("next steps for rule %q are defined twice; the later entry replaces the earlier", ruleID),
				Severity: SevWarning,
			})
		}
		entries[ruleID] = steps
	}
	return entries, diags
}

// loadNextStepsAt loads the next-steps documents at one candidate location (a
// file or a directory of YAML files). The inventory uses it to describe each
// location separately; the aggregate loader below uses it to apply override
// precedence across locations.
func loadNextStepsAt(path string) (map[string][]RemediationStep, []Diagnostic) {
	entries := make(map[string][]RemediationStep)
	var diags []Diagnostic
	for _, f := range rulesFilesIn(path) {
		content, err := os.ReadFile(f)
		if err != nil {
			diags = append(diags, Diagnostic{
				File:     absPath(f),
				Message:  fmt.Sprintf("cannot read next steps file: %v", err),
				Severity: SevWarning,
			})
			continue
		}
		fileEntries, fileDiags := parseNextStepsDocument(content, absPath(f))
		diags = append(diags, fileDiags...)
		for ruleID, steps := range fileEntries {
			entries[ruleID] = steps
		}
	}
	return entries, diags
}

// loadNextStepCatalog discovers and parses every next_steps YAML document in
// definitionCandidatePaths(). Later files override earlier ones for the same
// rule ID. A missing catalog is not an error: the built-in catalog applies.
func loadNextStepCatalog() (map[string][]RemediationStep, []Diagnostic) {
	entries := make(map[string][]RemediationStep)
	var diags []Diagnostic
	for _, candidate := range definitionCandidatePaths(NextStepsFileName, "next_steps") {
		fileEntries, fileDiags := loadNextStepsAt(candidate)
		diags = append(diags, fileDiags...)
		for ruleID, steps := range fileEntries {
			entries[ruleID] = steps
		}
	}
	return entries, diags
}
