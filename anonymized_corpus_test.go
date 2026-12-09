// anonymized_corpus_test.go
//
// The anonymizer is the feature that makes a supportconfig safe to attach to a
// ticket. The existing tests pin it against hand-written fixtures; nothing
// checked the whole scenario corpus, so a new detector that quoted a config
// value in its message (or a graph entity that skipped the scrub) could leak a
// customer's domain without any test noticing.
//
// One pass over the corpus, two properties:
//   - none of the identity values read out of the scenario's own input survives
//     in the serialized report — the host name, the domains/realm/URI hosts and
//     the user names the input names in `simple_allow_users` or in a log line;
//   - the report still says something. Redaction that erases the diagnosis
//     would pass every leak test while shipping an empty report.
package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var (
	hostnameLine   = regexp.MustCompile(`(?m)^\s*Hostname:\s*(\S+)`)
	configIdentity = regexp.MustCompile(`(?mi)^[ \t]*(?:domains|ad_domain|ldap_uri|krb5_realm)[ \t]*=[ \t]*(.+?)[ \t]*$`)
	urlHost        = regexp.MustCompile(`^[a-z]+://([^/:]+)`)
	// The two places a scenario names a person without a domain: the simple
	// access provider's allow list, and the label a PAM or SSSD line puts in
	// front of the account ("user=alice", "for user bob").
	allowUsersLine = regexp.MustCompile(`(?mi)^[ \t]*simple_allow_users[ \t]*=[ \t]*(.+?)[ \t]*$`)
	logUserName    = regexp.MustCompile(`(?i)\b(?:user=|for user[ \t]+\[?)([A-Za-z0-9][A-Za-z0-9._-]*)`)
)

// identityTokens returns the values that must not survive anonymization: the
// hostname and its short form, and every domain/realm/URI host named in
// sssd.conf.
//
// A section header or an empty `domains =` is not an identity value, and a
// short generic word would match everywhere and prove nothing, so a bare label
// is accepted only when it comes from the Hostname line.
func identityTokens(t *testing.T, input string) (tokens []string, userTokens int) {
	t.Helper()
	seen := map[string]bool{}
	add := func(value string, allowBare bool) {
		value = strings.TrimSpace(strings.Trim(value, `"'`))
		if len(value) < 4 || seen[value] || strings.HasPrefix(value, "[") {
			return
		}
		if !allowBare && !strings.Contains(value, ".") {
			return
		}
		seen[value] = true
		tokens = append(tokens, value)
	}

	if data, err := os.ReadFile(filepath.Join(input, "basic-environment.txt")); err == nil {
		if m := hostnameLine.FindSubmatch(data); m != nil {
			fqdn := string(m[1])
			add(fqdn, false)
			if dot := strings.Index(fqdn, "."); dot > 0 {
				add(fqdn[:dot], true)
			}
		}
	}

	// A user name needs no dot and may be short ("bob"), so it has its own
	// adder: the domain rules above would drop it.
	addUser := func(value string) bool {
		value = strings.Trim(strings.TrimSpace(value), `"'[]`)
		if len(value) < 3 || seen[value] || strings.ContainsAny(value, " \t") {
			return false
		}
		seen[value] = true
		tokens = append(tokens, value)
		return true
	}

	if data, err := os.ReadFile(filepath.Join(input, "sssd.conf")); err == nil {
		for _, m := range configIdentity.FindAllSubmatch(data, -1) {
			value := string(m[1])
			if host := urlHost.FindStringSubmatch(value); host != nil {
				value = host[1]
			}
			for _, part := range strings.Split(value, ",") {
				add(part, false)
			}
		}
		for _, m := range allowUsersLine.FindAllSubmatch(data, -1) {
			for _, part := range strings.Split(string(m[1]), ",") {
				if addUser(part) {
					userTokens++
				}
			}
		}
	}

	// Log lines: every file in the input is scanned, because a raw log can sit
	// in sssd.txt, messages or a file of its own.
	entries, err := os.ReadDir(input)
	if err != nil {
		t.Fatalf("read the scenario input: %v", err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(input, entry.Name()))
		if err != nil {
			continue
		}
		for _, m := range logUserName.FindAllSubmatch(data, -1) {
			if addUser(string(m[1])) {
				userTokens++
			}
		}
	}
	return tokens, userTokens
}

func TestAnonymizedCorpusIsSafeAndStillUseful(t *testing.T) {
	ids := discoverScenarios(t)
	checked, totalTokens, userTokens := 0, 0, 0
	findings, problems, warnings, graphNodes := 0, 0, 0, 0

	for _, id := range ids {
		id := id
		t.Run(id, func(t *testing.T) {
			input := filepath.Join(scenariosRoot, id, "input")
			globalFileCache.Clear()
			rep := analyzeData(context.Background(), input, true, nil)

			data, err := json.Marshal(rep)
			if err != nil {
				t.Fatalf("marshal anonymized report: %v", err)
			}
			payload := strings.ToLower(string(data))
			tokens, users := identityTokens(t, input)
			for _, token := range tokens {
				if strings.Contains(payload, strings.ToLower(token)) {
					t.Errorf("the anonymized report still contains %q, an identity value of the input", token)
				}
			}

			// Subtests run sequentially, so accumulating here is safe and keeps
			// one analysis per scenario instead of two.
			checked++
			totalTokens += len(tokens)
			userTokens += users
			findings += len(rep.ConfigFindings)
			problems += len(rep.Problems)
			warnings += len(rep.Warnings)
			graphNodes += len(rep.Graph.Entities) + len(rep.Graph.Findings) + len(rep.Graph.Sources)
		})
	}

	// A guard that silently checks nothing is worse than no guard.
	if checked == 0 || totalTokens == 0 {
		t.Fatalf("the leak guard inspected no identity value (checked %d scenario(s), %d token(s))", checked, totalTokens)
	}
	// The user-name half must see at least one account, or it guards nothing.
	if userTokens == 0 {
		t.Fatalf("the leak guard inspected no user name in %d scenario(s)", checked)
	}
	if findings == 0 || problems == 0 || warnings == 0 {
		t.Fatalf("anonymized corpus reported findings=%d problems=%d warnings=%d: redaction is erasing the diagnosis",
			findings, problems, warnings)
	}
	if graphNodes == 0 {
		t.Error("anonymized corpus produced an empty correlation graph")
	}
	t.Logf("checked %d scenario(s), %d identity token(s) (%d user names); corpus kept findings=%d problems=%d warnings=%d graph_nodes=%d",
		checked, totalTokens, userTokens, findings, problems, warnings, graphNodes)
}
