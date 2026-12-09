// samba_assessment.go
//
// Samba and winbind next to SSSD: what smb.conf declares, whether winbind
// answers NSS/PAM on the analysed host, and whether the two stacks agree on the
// UID/GID they give one AD identity.
//
// Samba can be healthy while a second identity stack on the same host answers
// the same lookups: winbind joined through Samba, pam_winbind in the stack, and
// an idmap range that overlaps the SSSD one. The same AD user then has two
// UIDs, and file ownership depends on which stack wins the lookup.
//
// A supportconfig carries smb.conf inside samba.txt, never as a standalone
// file, so locateConfFile is the only reader that tells "the host has no
// smb.conf" apart from "this bundle does not carry the SMB feature".
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// sambaConfPath is the marker supportconfig writes for the main Samba file.
const sambaConfPath = "/etc/samba/smb.conf"

// Samba's default interval for the "*" block, used when smb.conf sets no range
// for it: the documented default of idmap_tdb and the state of a stock member
// server. Comparing it keeps an SSSD interval that reaches into the window from
// colliding with winbind unnoticed.
const (
	sambaDefaultRangeMin = 3000000
	sambaDefaultRangeMax = 4000000
)

// sambaDefaultRangeSource marks the interval Samba applies on its own, so the
// report never shows a range under smb.conf that the file does not contain.
const sambaDefaultRangeSource = sambaConfPath + " (default)"

// sssdConfSource is the provenance label of a range that comes from sssd.conf.
const sssdConfSource = "sssd.conf"

// Winbind service states, read from systemd.txt.
const (
	winbindRunning      = "running"
	winbindStopped      = "stopped"
	winbindNotInstalled = "not_installed"
	winbindUnknown      = "unknown"
)

// Samba section states.
const (
	sambaConfigured    = "configured"
	sambaNotConfigured = "not_configured"
	sambaNotCollected  = "not_collected"
)

// ID-map coherence verdicts between the SSSD and the Samba/winbind stacks.
const (
	idMapConsistent   = "consistent"
	idMapDivergent    = "divergent"
	idMapRangeOverlap = "range_overlap"
	idMapUnknown      = "unknown"
)

// idmap_sss module packaging. On SLES the module
// (/usr/lib64/samba/idmap/sss.so) ships in sssd-winbind-idmap; libsss_idmap0
// is only its runtime dependency and proves nothing about the module.
const (
	idMapPackageInstalled = "installed"
	idMapPackageMissing   = "missing"
	idMapPackageUnknown   = "unknown"
)

// Machine account password sync values. SSSD keeps the machine password in the
// system keytab, Samba in secrets.tdb; each rotates it on its own schedule, so a
// host that runs both needs one of the documented switches that keeps the other
// copy current (or disables one rotation).
const (
	machineAccountSyncKeytab  = "keytab" // smb.conf: kerberos method = secrets and keytab
	machineAccountSyncSSSD    = "sssd"   // sssd.conf: update secrets.tdb or stop rotating
	machineAccountSyncBoth    = "both"
	machineAccountSyncNone    = "none"
	machineAccountSyncUnknown = "unknown" // smb.conf not collected
)

// WinbindAssessment records where winbind is wired into the host. Dual
// resolution (sss and winbind answering the same passwd/group lookup) is the
// signature of an SSSD + Samba host that was joined twice.
type WinbindAssessment struct {
	Service        string   `json:"service"` // running | stopped | not_installed | unknown
	NSSDatabases   []string `json:"nss_databases,omitempty"`
	PAMServices    []string `json:"pam_services,omitempty"`
	DualResolution bool     `json:"dual_resolution"`
	Configured     bool     `json:"configured"`
	// MachineAccountSync is keytab | sssd | both | none | unknown. Samba and
	// SSSD rotating the same machine account independently invalidate each
	// other's credential, which the SUSE KB for an SSSD + Samba file server
	// requires to be aligned explicitly.
	MachineAccountSync string   `json:"machine_account_sync,omitempty"`
	Evidence           []string `json:"evidence,omitempty"`
}

// IDMapRange is one configured UID/GID interval with its provenance.
type IDMapRange struct {
	Source  string `json:"source"` // sssd.conf | /etc/samba/smb.conf | /etc/samba/smb.conf (default)
	Domain  string `json:"domain,omitempty"`
	Minimum int    `json:"minimum"`
	Maximum int    `json:"maximum"`
}

// IDMapAssessment compares the two identity stacks. Verdict values are
// consistent, divergent, range_overlap and unknown; the last one means the
// bundle did not carry enough evidence to judge the mapping.
type IDMapAssessment struct {
	SambaBackend string       `json:"samba_backend,omitempty"`
	Ranges       []IDMapRange `json:"ranges,omitempty"`
	// Overlaps are SSSD-interval against Samba-range collisions; SambaOverlaps
	// are collisions between two Samba idmap ranges, which winbind resolves
	// into the same ID space.
	Overlaps        []string `json:"overlaps,omitempty"`
	SambaOverlaps   []string `json:"samba_overlaps,omitempty"`
	IDMapSSSPackage string   `json:"idmap_sss_package,omitempty"` // installed | missing | unknown
	// SSSWithoutMapping records that smb.conf delegates to idmap_sss while
	// the matching SSSD domain does not use algorithmic mapping (or is not an
	// AD provider), so the delegation has no mapping to rely on.
	SSSWithoutMapping bool `json:"sss_backend_without_mapping,omitempty"`
	// RFC2307WithoutAttrs records that smb.conf uses idmap_rfc2307 while the
	// collected configuration has no evidence of populated uidNumber/gidNumber
	// attributes (the matching SSSD domain does not use manual RFC2307 mapping).
	RFC2307WithoutAttrs bool   `json:"rfc2307_without_attrs,omitempty"`
	Verdict             string `json:"verdict"`
	Summary             string `json:"summary"`
}

// SambaAssessment covers the Samba/winbind side of the integration. A
// supportconfig only carries smb.conf, never the real ACLs, so the section
// reports configuration and coherence, not effective share permissions.
type SambaAssessment struct {
	Collected  bool              `json:"collected"`
	Installed  bool              `json:"installed"`
	Status     string            `json:"status"`           // configured | not_configured | not_collected
	Source     string            `json:"source,omitempty"` // samba.txt | etc.txt | smb.conf
	Workgroup  string            `json:"workgroup,omitempty"`
	Realm      string            `json:"realm,omitempty"`
	Security   string            `json:"security,omitempty"`
	ServerRole string            `json:"server_role,omitempty"`
	Winbind    WinbindAssessment `json:"winbind"`
	IDMap      IDMapAssessment   `json:"idmap"`
	Summary    string            `json:"summary"`
}

// sambaNSS is the nsswitch.conf databases the Samba checks read.
type sambaNSS struct {
	Collected  bool
	Passwd     string
	Group      string
	Initgroups string
	Sudo       string
	Services   string
}

// sambaPAMService is one /etc/pam.d file with the modules the Samba checks
// look for.
type sambaPAMService struct {
	Name       string
	HasWinbind bool
	HasSSS     bool
}

// sambaKey canonicalises an smb.conf option name so "idmap config *:range" and
// "IDMap Config * : Range" are the same key.
func sambaKey(raw string) string {
	parts := strings.Split(raw, ":")
	for i := range parts {
		parts[i] = strings.Join(strings.Fields(parts[i]), " ")
	}
	return strings.ToLower(strings.Join(parts, " : "))
}

// isSambaSkippable reports whether a logical line carries no option: a blank
// line or a comment, which smb.conf(5) allows to start with # or ; only.
func isSambaSkippable(line string) bool {
	return line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";")
}

// sambaLogicalLines unfolds Samba's backslash continuation and drops comments,
// so the [global] parser sees one logical option per line.
func sambaLogicalLines(content string) []string {
	var out []string
	pending := ""
	for _, raw := range strings.Split(content, "\n") {
		line := strings.TrimSpace(raw)
		if pending != "" {
			line = pending + " " + line
			pending = ""
		}
		if strings.HasSuffix(line, "\\") {
			pending = strings.TrimSpace(strings.TrimSuffix(line, "\\"))
			continue
		}
		if isSambaSkippable(line) {
			continue
		}
		out = append(out, line)
	}
	if pending != "" {
		out = append(out, pending)
	}
	return out
}

// parseSambaConf returns the effective [global] options. Other shares are
// ignored: the ID-mapping decisions all live in [global], and this section does
// not model share permissions.
func parseSambaConf(content string) map[string]string {
	options := map[string]string{}
	// Samba treats everything before the first section header as [global].
	inGlobal := true
	for _, line := range sambaLogicalLines(content) {
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			name := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(line, "["), "]"))
			inGlobal = strings.EqualFold(name, "global")
			continue
		}
		if !inGlobal {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		options[sambaKey(key)] = strings.TrimSpace(value)
	}
	return options
}

// rpmPackages returns the package names in the collected rpm list. ok is false
// when the bundle carries no list, which is different from an empty list.
func rpmPackages(dirPath string) (names []string, ok bool) {
	if dirPath == "" {
		return nil, false
	}
	if _, err := os.Stat(filepath.Join(dirPath, "rpm.txt")); err != nil {
		return nil, false
	}
	scanFiles(dirPath, []string{"rpm.txt"}, func(line string) {
		if fields := strings.Fields(strings.ToLower(line)); len(fields) > 0 {
			names = append(names, fields[0])
		}
	})
	return names, true
}

// sambaPackages reports whether the bundle proves Samba, and winbind with it,
// is installed. Matching the package name, not a substring, keeps
// sssd-winbind-idmap from passing for Samba's winbind.
func sambaPackages(dirPath string) (samba, winbind bool) {
	packages, _ := rpmPackages(dirPath)
	for _, name := range packages {
		switch {
		case strings.HasPrefix(name, "samba"):
			samba = true
			if strings.HasPrefix(name, "samba-winbind") {
				winbind = true
			}
		}
	}
	return samba, winbind
}

// idmapSSSPackage reports whether the collected package list proves the module
// behind 'idmap config <DOM> : backend = sss' is installed.
func idmapSSSPackage(dirPath string) string {
	packages, ok := rpmPackages(dirPath)
	if !ok {
		return idMapPackageUnknown
	}
	for _, name := range packages {
		if strings.HasPrefix(name, "sssd-winbind-idmap") {
			return idMapPackageInstalled
		}
	}
	return idMapPackageMissing
}

// nssHasWinbind reports whether one nsswitch database consults winbind.
func nssHasWinbind(value string) bool {
	for _, field := range strings.Fields(strings.ToLower(value)) {
		if strings.HasPrefix(strings.Trim(field, "[]"), "winbind") {
			return true
		}
	}
	return false
}

// nssHasSSS reports whether one nsswitch database consults SSSD.
func nssHasSSS(value string) bool {
	for _, field := range strings.Fields(strings.ToLower(value)) {
		if strings.HasPrefix(strings.Trim(field, "[]"), "sss") {
			return true
		}
	}
	return false
}

// readNSSwitchContent returns /etc/nsswitch.conf from the bundle. supportconfig
// writes it into etc.txt (or sssd.txt) behind its marker; a standalone file
// keeps raw directories and fixtures working.
func readNSSwitchContent(dirPath string) string {
	content := readFileSafe(dirPath, "nsswitch.conf")
	if content == "" {
		content = extractSection(dirPath, "etc.txt", "# /etc/nsswitch.conf")
	}
	if content == "" {
		content = extractSection(dirPath, "sssd.txt", "# /etc/nsswitch.conf")
	}
	return content
}

// readNSSInfo returns the databases the Samba checks read.
func readNSSInfo(dirPath string) sambaNSS {
	content := readNSSwitchContent(dirPath)
	nss := sambaNSS{Collected: content != ""}
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		database, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		switch strings.TrimSpace(database) {
		case "passwd":
			nss.Passwd = strings.TrimSpace(value)
		case "group":
			nss.Group = strings.TrimSpace(value)
		case "initgroups":
			nss.Initgroups = strings.TrimSpace(value)
		case "sudo":
			nss.Sudo = strings.TrimSpace(value)
		case "services":
			nss.Services = strings.TrimSpace(value)
		}
	}
	return nss
}

// readPAMServices returns every /etc/pam.d block in pam.txt with the modules
// the Samba checks look for.
func readPAMServices(dirPath string) []sambaPAMService {
	var out []sambaPAMService
	index := map[string]int{}
	current := -1
	scanFiles(dirPath, []string{"pam.txt"}, func(line string) {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "# /etc/pam.d/") {
			name := strings.TrimSpace(strings.TrimPrefix(trimmed, "# /etc/pam.d/"))
			if idx := strings.IndexAny(name, " \t"); idx >= 0 {
				name = strings.TrimSpace(name[:idx])
			}
			if name == "" {
				current = -1
				return
			}
			if _, ok := index[name]; !ok {
				index[name] = len(out)
				out = append(out, sambaPAMService{Name: name})
			}
			current = index[name]
			return
		}
		if current < 0 || strings.HasPrefix(trimmed, "#") {
			return
		}
		if strings.Contains(trimmed, "pam_winbind.so") {
			out[current].HasWinbind = true
		}
		if strings.Contains(trimmed, "pam_sss.so") {
			out[current].HasSSS = true
		}
	})
	return out
}

// isUnitSectionMarker reports whether a line starts another systemctl block
// (status banner, supportconfig command marker, or show-style Id=).
func isUnitSectionMarker(line string) bool {
	return strings.HasPrefix(line, "●") ||
		strings.HasPrefix(line, "#") ||
		strings.HasPrefix(line, "Id=") ||
		strings.HasPrefix(line, "Unit ")
}

// winbindServiceState reads systemctl status/show output for winbind.service.
// known stays false when the bundle never mentions the unit: an installed
// package is not proof that the daemon exists in this boot, and the report must
// not invent a state.
func winbindServiceState(dirPath string) (state string, known bool, evidence []string) {
	active := ""
	inUnit := false
	scanFiles(dirPath, []string{"systemd.txt"}, func(raw string) {
		line := strings.TrimSpace(raw)
		switch {
		case strings.Contains(line, "winbind.service"):
			inUnit = true
			evidence = append(evidence, line)
			return
		case isUnitSectionMarker(line):
			// A block for another unit ends the winbind one. Without this, the
			// next unit's Active/ActiveState line is read as winbind's state,
			// inventing a running daemon the bundle never showed.
			inUnit = false
			return
		}
		if !inUnit {
			return
		}
		if strings.Contains(line, "Active:") || strings.HasPrefix(line, "ActiveState=") {
			active = line
			evidence = append(evidence, line)
			inUnit = false
		}
	})
	if active == "" {
		return winbindUnknown, false, evidence
	}
	lower := strings.ToLower(active)
	switch {
	case strings.Contains(lower, "active (running)"), strings.HasSuffix(lower, "activestate=active"):
		return winbindRunning, true, evidence
	case strings.Contains(lower, "inactive"), strings.Contains(lower, "failed"):
		return winbindStopped, true, evidence
	}
	return winbindUnknown, true, evidence
}

// assessWinbind records where winbind is wired into NSS and PAM, and what
// systemd says about the daemon.
func assessWinbind(dirPath string, nss sambaNSS, pamServices []sambaPAMService, installed bool) WinbindAssessment {
	var wb WinbindAssessment
	for _, database := range []struct{ name, value string }{
		{"passwd", nss.Passwd}, {"group", nss.Group},
		{"initgroups", nss.Initgroups}, {"sudo", nss.Sudo},
		{"services", nss.Services},
	} {
		if !nssHasWinbind(database.value) {
			continue
		}
		wb.NSSDatabases = append(wb.NSSDatabases, database.name)
		wb.Evidence = append(wb.Evidence, fmt.Sprintf("nsswitch.conf %s: %s", database.name, database.value))
		// sss and winbind answering the same identity database is the
		// signature of a host that was joined twice.
		if (database.name == "passwd" || database.name == "group") && nssHasSSS(database.value) {
			wb.DualResolution = true
		}
	}
	for _, service := range pamServices {
		if !service.HasWinbind {
			continue
		}
		wb.PAMServices = append(wb.PAMServices, service.Name)
		wb.Evidence = append(wb.Evidence, "pam.d/"+service.Name+": pam_winbind.so")
		if service.HasSSS {
			wb.DualResolution = true
		}
	}

	state, known, systemdEvidence := winbindServiceState(dirPath)
	wb.Service = state
	wb.Evidence = append(wb.Evidence, systemdEvidence...)
	if !known && !installed {
		wb.Service = winbindNotInstalled
	}
	wb.Configured = len(wb.NSSDatabases) > 0 || len(wb.PAMServices) > 0 || wb.Service == winbindRunning
	return wb
}

// parseIDMapInterval reads "10000-999999" (spaces optional) as an interval.
func parseIDMapInterval(value string) (int, int, bool) {
	low, high, ok := strings.Cut(value, "-")
	if !ok {
		return 0, 0, false
	}
	minimum, errLow := strconv.Atoi(strings.TrimSpace(low))
	maximum, errHigh := strconv.Atoi(strings.TrimSpace(high))
	if errLow != nil || errHigh != nil || minimum > maximum || minimum < 0 {
		return 0, 0, false
	}
	return minimum, maximum, true
}

// sambaIDMapDomain splits "idmap config <domain> : <option>" into its domain.
// The "*" default range counts as a domain named "*".
func sambaIDMapDomain(key, option string) (string, bool) {
	const prefix = "idmap config "
	suffix := " : " + option
	if !strings.HasPrefix(key, prefix) || !strings.HasSuffix(key, suffix) {
		return "", false
	}
	domain := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(key, prefix), suffix))
	return domain, domain != ""
}

// sambaIDMapRanges returns every "idmap config <domain> : range" interval in a
// stable order.
func sambaIDMapRanges(options map[string]string) []IDMapRange {
	var out []IDMapRange
	for key, value := range options {
		domain, ok := sambaIDMapDomain(key, "range")
		if !ok {
			continue
		}
		minimum, maximum, valid := parseIDMapInterval(value)
		if !valid {
			continue
		}
		out = append(out, IDMapRange{Source: sambaConfPath, Domain: domain, Minimum: minimum, Maximum: maximum})
	}
	// The "*" block allocates from 3000000-4000000 when smb.conf declares no
	// range for it, and idmap_tdb is its default backend.
	if _, declared := options[sambaIDMapKey("*", "range")]; !declared {
		switch strings.ToLower(strings.TrimSpace(options[sambaIDMapKey("*", "backend")])) {
		case "", "tdb":
			out = append(out, IDMapRange{
				Source: sambaDefaultRangeSource, Domain: "*",
				Minimum: sambaDefaultRangeMin, Maximum: sambaDefaultRangeMax,
			})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Domain < out[j].Domain })
	return out
}

// sambaIDMapKey builds the canonical key of one idmap option.
func sambaIDMapKey(domain, option string) string {
	return sambaKey("idmap config " + domain + " : " + option)
}

// sambaBackendFor picks the backend that governs a domain: the first name that
// has a block of its own wins, then the "*" default.
func sambaBackendFor(options map[string]string, names ...string) string {
	for _, name := range names {
		if name == "" {
			continue
		}
		if value := strings.ToLower(strings.TrimSpace(options[sambaIDMapKey(name, "backend")])); value != "" {
			return value
		}
	}
	return strings.ToLower(strings.TrimSpace(options[sambaIDMapKey("*", "backend")]))
}

// sambaIDMapNames lists the names smb.conf can give the domain Samba joins: the
// realm's domain part first, then the workgroup, which an admin can set to a
// NetBIOS name that differs from the DNS domain. Without this, a block named
// after the realm reads as "no backend declared".
func sambaIDMapNames(sa SambaAssessment) []string {
	var names []string
	if domain := strings.SplitN(strings.TrimSpace(sa.Realm), ".", 2)[0]; domain != "" {
		names = append(names, domain)
	}
	if workgroup := strings.TrimSpace(sa.Workgroup); workgroup != "" {
		names = append(names, workgroup)
	}
	return names
}

// sambaDeclaresDomainIDMap reports whether smb.conf maps a domain. The "*"
// block is Samba's default for local SIDs and proves nothing about domain
// membership, so only a named block counts.
func sambaDeclaresDomainIDMap(options map[string]string) bool {
	for key := range options {
		for _, option := range []string{"backend", "range"} {
			if domain, ok := sambaIDMapDomain(key, option); ok && domain != "*" {
				return true
			}
		}
	}
	return false
}

// sssdADDomains returns the sssd.conf domains that join a directory: an AD
// provider, or a section that names ad_domain.
func sssdADDomains(cfg *ParsedConfig) []*SssdSection {
	if cfg == nil {
		return nil
	}
	var out []*SssdSection
	for _, name := range cfg.Order {
		section := cfg.Sections[name]
		if section.Kind != "domain" {
			continue
		}
		provider, _, _ := firstOption(section, "id_provider")
		adDomain, _, _ := firstOption(section, "ad_domain")
		if !strings.EqualFold(strings.TrimSpace(provider), "ad") && strings.TrimSpace(adDomain) == "" {
			continue
		}
		out = append(out, section)
	}
	return out
}

// sssdDomainForSamba picks the SSSD domain the Samba configuration describes.
// A realm names one domain and matches only it; comparing it with a different
// domain would judge an identity stack Samba does not use. Without a realm the
// only AD domain is the only candidate.
func sssdDomainForSamba(cfg *ParsedConfig, realm string) *SssdSection {
	ad := sssdADDomains(cfg)
	if realm != "" {
		for _, section := range ad {
			if sssdDomainIsRealm(section, realm) {
				return section
			}
		}
		return nil
	}
	if len(ad) == 1 {
		return ad[0]
	}
	return nil
}

// sssdDomainIsRealm reports whether the domain joins the realm Samba names. The
// AD provider derives its realm from ad_domain, so a domain that sets only
// ad_domain still owns that realm; with neither option written, ad_domain
// defaults to the domain name in the section header, and Samba's `realm` is
// that same DNS domain, so the header answers too.
func sssdDomainIsRealm(section *SssdSection, realm string) bool {
	krb5Realm, _, _ := firstOption(section, "krb5_realm")
	adDomain, _, _ := firstOption(section, "ad_domain")
	if strings.EqualFold(strings.TrimSpace(krb5Realm), realm) ||
		strings.EqualFold(strings.TrimSpace(adDomain), realm) {
		return true
	}
	if strings.TrimSpace(adDomain) != "" {
		// An explicit ad_domain names the domain; the header is only a label
		// here, and matching it would judge a realm Samba does not join.
		return false
	}
	return strings.EqualFold(strings.TrimPrefix(section.Name, "domain/"), realm)
}

// sssdIDMapInterval returns the domain's uid/gid interval. SSSD defaults are
// max_id=0 (unbounded) and min_id=1, so an unbounded configuration is reported
// as no interval instead of a fabricated upper limit.
func sssdIDMapInterval(section *SssdSection) (int, int, bool) {
	if section == nil {
		return 0, 0, false
	}
	minimum, maximum := 1, 0
	if value, _, ok := firstOption(section, "min_id"); ok {
		if n, err := strconv.Atoi(strings.TrimSpace(value)); err == nil {
			minimum = n
		}
	}
	if value, _, ok := firstOption(section, "max_id"); ok {
		if n, err := strconv.Atoi(strings.TrimSpace(value)); err == nil {
			maximum = n
		}
	}
	if maximum <= 0 || maximum < minimum {
		return 0, 0, false
	}
	return minimum, maximum, true
}

// sssdUsesSIDMapping reports whether SSSD derives uid/gid from the SID. The AD
// provider defaults ldap_id_mapping to true, so an unset option is algorithmic.
// Without a matching domain there is nothing to compare: false.
func sssdUsesSIDMapping(section *SssdSection) bool {
	if section == nil {
		return false
	}
	value, _, ok := firstOption(section, "ldap_id_mapping")
	return !ok || !strings.EqualFold(strings.TrimSpace(value), "false")
}

// sssdProviderName returns the domain's id_provider, lowercased.
func sssdProviderName(section *SssdSection) string {
	value, _, _ := firstOption(section, "id_provider")
	return strings.ToLower(strings.TrimSpace(value))
}

// sssBackendWithoutMapping reports whether the SSSD domain that idmap_sss
// delegates to cannot supply the algorithmic mapping the backend expects.
func sssBackendWithoutMapping(section *SssdSection) bool {
	return section != nil && (sssdProviderName(section) != "ad" || !sssdUsesSIDMapping(section))
}

// rfc2307AttrsEvidenced reports whether the collected configuration shows the
// RFC2307 lookup path. Only an explicit manual mapping proves SSSD is reading
// uidNumber/gidNumber; the algorithmic default is evidence of the opposite.
func rfc2307AttrsEvidenced(section *SssdSection) bool {
	if section == nil {
		return false
	}
	value, _, ok := firstOption(section, "ldap_id_mapping")
	return ok && strings.EqualFold(strings.TrimSpace(value), "false")
}

// sambaAllowsIDMapRangeOverlap mirrors testparm's idmap range check: two
// overlapping ranges are rejected unless both domains use the same backend and
// that backend reads IDs from AD/NSS (idmap_ad, idmap_nss) instead of
// allocating them from the range.
func sambaAllowsIDMapRangeOverlap(a, b string) bool {
	return a == b && (a == "ad" || a == "nss")
}

// sambaIDMapDelegates reports whether the backend asks another stack for the
// ID. Its range is then a filter over existing IDs, not an allocator.
func sambaIDMapDelegates(backend string) bool {
	return backend == "nss" || backend == "sss"
}

// sambaBackendNeedsSSSD reports whether judging the backend means comparing it
// with an SSSD domain: rid and autorid allocate the ID themselves, idmap_ad
// reads it from AD, and both agree or disagree only with a known SSSD mapping.
func sambaBackendNeedsSSSD(backend string) bool {
	switch backend {
	case "rid", "autorid", "ad":
		return true
	}
	return false
}

// sambaBackendDiverges reports whether the Samba backend gives one identity a
// different ID from SSSD. idmap_ad reads the POSIX attributes from AD, so it
// agrees with SSSD only when SSSD reads those same attributes instead of hashing
// the SID; without a domain there is nothing to compare, so it cannot diverge.
func sambaBackendDiverges(backend string, section *SssdSection) bool {
	if !sambaBackendNeedsSSSD(backend) {
		return false
	}
	return backend != "ad" || sssdUsesSIDMapping(section)
}

// sssdMappingLabel names how SSSD derives the uid/gid, for the finding text.
func sssdMappingLabel(section *SssdSection) string {
	if section == nil {
		return "with an unknown algorithm"
	}
	if sssdUsesSIDMapping(section) {
		return "from the SID (algorithmic mapping)"
	}
	return "from the AD POSIX attributes (rfc2307)"
}

// sambaRangeName names one smb.conf range in a sentence. The interval Samba
// applies on its own says so: the file does not contain it.
func sambaRangeName(r IDMapRange) string {
	if r.Source == sambaDefaultRangeSource {
		return r.Domain + " (default)"
	}
	return r.Domain
}

// rangeOverlap returns a human-readable overlap description, or "".
func rangeOverlap(sssd, samba IDMapRange) string {
	low := max(sssd.Minimum, samba.Minimum)
	high := min(sssd.Maximum, samba.Maximum)
	if low > high {
		return ""
	}
	return fmt.Sprintf("%d-%d (sssd.conf %d-%d, smb.conf %s %d-%d)",
		low, high, sssd.Minimum, sssd.Maximum, sambaRangeName(samba), samba.Minimum, samba.Maximum)
}

// sambaRangeOverlap describes where two Samba idmap ranges intersect, or "".
func sambaRangeOverlap(a, b IDMapRange) string {
	low := max(a.Minimum, b.Minimum)
	high := min(a.Maximum, b.Maximum)
	if low > high {
		return ""
	}
	return fmt.Sprintf("%d-%d (smb.conf %s %d-%d overlaps %s %d-%d)",
		low, high, sambaRangeName(a), a.Minimum, a.Maximum, sambaRangeName(b), b.Minimum, b.Maximum)
}

// sambaSyncsSystemKeytab reports whether Samba keeps the system keytab — the
// file SSSD reads — current with the machine account password.
//
// Samba decides this in sync_pw2keytabs() (source3/libads/kerberos_keytab.c),
// and only on a domain member. An explicit 'sync machine password to keytab'
// is honoured whatever 'kerberos method' says; it is a cmdlist of keytab
// strings, so each entry must carry the mandatory machine_password token
// ('disabled' is the only value that turns the whole sync off). Without the
// option Samba syncs the system keytab only for the keytab verification modes
// (system keytab, secrets and keytab): 'dedicated keytab' writes a private file
// SSSD never reads, and 'secrets only' (the default) generates none.
func sambaSyncsSystemKeytab(options map[string]string) bool {
	sync := strings.ToLower(strings.TrimSpace(options["sync machine password to keytab"]))
	if sync != "" {
		return sync != "disabled" && strings.Contains(sync, ":machine_password")
	}
	method := strings.ToLower(strings.TrimSpace(options["kerberos method"]))
	return strings.Contains(method, "system keytab") || strings.Contains(method, "secrets and keytab")
}

// sambaIsDomainMember reports whether smb.conf joins a domain. Without a join
// there is no machine account, so no daemon has a password to rotate and
// sync_pw2keytabs() returns early.
func sambaIsDomainMember(security string) bool {
	return security == "ads" || security == "domain"
}

// machineAccountSync reports which daemon keeps the shared machine account
// current. The SUSE KB for an SSSD + Samba file server requires either Samba to
// also write the system keytab or SSSD to write secrets.tdb (or to stop
// rotating); without one of them each daemon invalidates the other's password.
func machineAccountSync(options map[string]string, cfg *ParsedConfig, collected bool) string {
	if !collected {
		return machineAccountSyncUnknown
	}
	keytab := sambaSyncsSystemKeytab(options)
	// The machine account belongs to the realm smb.conf joins, so only that
	// domain's options say whether SSSD keeps Samba's store current. When the
	// realm matches no single AD domain there is nothing to attribute, and any
	// aligning domain is the most the bundle can show.
	domains := sssdADDomains(cfg)
	if realm := strings.TrimSpace(options["realm"]); realm != "" {
		if section := sssdDomainForSamba(cfg, realm); section != nil {
			domains = []*SssdSection{section}
		}
	}
	sssd := false
	for _, section := range domains {
		if value, _, ok := firstOption(section, "ad_update_samba_machine_account_password"); ok && strings.EqualFold(strings.TrimSpace(value), "true") {
			sssd = true
		}
		// 0 disables SSSD's rotation, which leaves the account to Samba.
		if value, _, ok := firstOption(section, "ad_maximum_machine_account_password_age"); ok && strings.TrimSpace(value) == "0" {
			sssd = true
		}
	}
	switch {
	case keytab && sssd:
		return machineAccountSyncBoth
	case keytab:
		return machineAccountSyncKeytab
	case sssd:
		return machineAccountSyncSSSD
	}
	return machineAccountSyncNone
}

// sambaSummary is the one-line verdict the report shows for the section.
func sambaSummary(sa SambaAssessment) string {
	switch sa.Status {
	case sambaNotCollected:
		return "Samba/winbind appears on this host but smb.conf was not collected; the Samba ID mapping and the winbind service state remain unverified."
	case sambaConfigured:
		return fmt.Sprintf("smb.conf is collected: security=%s, workgroup=%s, realm=%s (%s). Winbind: %s. ID map: %s.",
			sambaValueOr(sa.Security, "default"), sambaValueOr(sa.Workgroup, "not set"), sambaValueOr(sa.Realm, "not set"),
			sambaValueOr(sa.ServerRole, "role not collected"), sa.Winbind.Service, sa.IDMap.Summary)
	default:
		return "Samba is not configured as a domain member on this host; no winbind identity stack is in play."
	}
}

// sambaValueOr returns value, or fallback when value is empty.
func sambaValueOr(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

// assessSamba builds the Samba/winbind section. It returns nil when the bundle
// shows neither smb.conf nor a winbind stack: a pure SSSD host must not gain the
// section, and must not gain its findings either.
func assessSamba(dirPath string, cfg *ParsedConfig) *SambaAssessment {
	sambaInstalled, winbindInstalled := sambaPackages(dirPath)
	nss := readNSSInfo(dirPath)
	pamServices := readPAMServices(dirPath)

	content, confStatus, source := locateConfFile(dirPath, []string{"samba.txt", "etc.txt"}, sambaConfPath)
	collected := confStatus == ConfPresent

	sa := &SambaAssessment{Collected: collected, Installed: sambaInstalled, Status: sambaNotConfigured}
	options := map[string]string{}
	if collected {
		options = parseSambaConf(content)
		sa.Source = source
		sa.Workgroup = options["workgroup"]
		sa.Realm = options["realm"]
		sa.Security = strings.ToLower(strings.TrimSpace(options["security"]))
		sa.ServerRole = options["server role"]
	}

	sa.Winbind = assessWinbind(dirPath, nss, pamServices, winbindInstalled)
	member := sambaIsDomainMember(sa.Security) || sambaDeclaresDomainIDMap(options)
	switch {
	case sa.Collected && (member || sa.Winbind.Configured):
		sa.Status = sambaConfigured
	case !sa.Collected && sa.Winbind.Configured:
		sa.Status = sambaNotCollected
	}
	if !sa.Collected && !sa.Winbind.Configured {
		return nil
	}

	sa.Winbind.MachineAccountSync = machineAccountSync(options, cfg, sa.Collected)
	sa.IDMap = assessIDMap(options, cfg, *sa, nss, idmapSSSPackage(dirPath))
	sa.Summary = sambaSummary(*sa)
	return sa
}

// assessIDMap decides whether the two stacks can disagree about one AD
// identity. It only judges coherence when winbind actually resolves identities:
// a configured but unused winbind cannot produce a second UID.
func assessIDMap(options map[string]string, cfg *ParsedConfig, sa SambaAssessment, nss sambaNSS, sssPackage string) IDMapAssessment {
	idm := IDMapAssessment{IDMapSSSPackage: sssPackage}
	domain := sssdDomainForSamba(cfg, sa.Realm)
	idm.SambaBackend = sambaBackendFor(options, sambaIDMapNames(sa)...)

	// Ranges: the SSSD interval and every idmap range declared in smb.conf.
	if minimum, maximum, ok := sssdIDMapInterval(domain); ok {
		// The section header is "domain/<name>": the range belongs to <name>.
		idm.Ranges = append(idm.Ranges, IDMapRange{
			Source: sssdConfSource, Domain: strings.TrimPrefix(domain.Name, "domain/"), Minimum: minimum, Maximum: maximum,
		})
	}
	idm.Ranges = append(idm.Ranges, sambaIDMapRanges(options)...)
	if sa.Winbind.Configured {
		idm.SSSWithoutMapping = idm.SambaBackend == "sss" && sssBackendWithoutMapping(domain)
		idm.RFC2307WithoutAttrs = idm.SambaBackend == "rfc2307" && !rfc2307AttrsEvidenced(domain)
		// An idmap range that winbind never uses cannot collide with anything,
		// so the overlaps are collected only for the host that actually maps.
		var sambaRanges []IDMapRange
		for _, r := range idm.Ranges {
			if r.Source != sssdConfSource {
				sambaRanges = append(sambaRanges, r)
			}
		}
		for _, sssdRange := range idm.Ranges {
			if sssdRange.Source != sssdConfSource {
				continue
			}
			for _, sambaRange := range sambaRanges {
				// idmap_nss and idmap_sss ask NSS/SSSD for the ID; their range
				// filters IDs the other stack already produced, so overlapping
				// the SSSD interval is the intended configuration.
				if sambaIDMapDelegates(sambaBackendFor(options, sambaRange.Domain)) {
					continue
				}
				if overlap := rangeOverlap(sssdRange, sambaRange); overlap != "" {
					idm.Overlaps = append(idm.Overlaps, overlap)
				}
			}
		}
		// Two Samba ranges that overlap are a configuration defect of their
		// own, except where Samba itself allows it: testparm accepts an
		// overlap only when both domains use idmap_ad or both use idmap_nss,
		// because those backends read the ID from AD/NSS instead of
		// allocating it from the range.
		for i := 0; i < len(sambaRanges); i++ {
			for j := i + 1; j < len(sambaRanges); j++ {
				if sambaAllowsIDMapRangeOverlap(sambaBackendFor(options, sambaRanges[i].Domain), sambaBackendFor(options, sambaRanges[j].Domain)) {
					continue
				}
				if overlap := sambaRangeOverlap(sambaRanges[i], sambaRanges[j]); overlap != "" {
					idm.SambaOverlaps = append(idm.SambaOverlaps, overlap)
				}
			}
		}
	}

	switch {
	case !sa.Winbind.Configured:
		idm.Verdict = idMapConsistent
		idm.Summary = "Winbind does not resolve identities on this host; Samba shares use the SSSD UIDs/GIDs, so the two stacks cannot disagree."
	case !sa.Collected:
		idm.Verdict = idMapUnknown
		idm.Summary = "smb.conf was not collected; the Samba idmap backend and range are unverified, so ID coherence between winbind and SSSD cannot be judged."
	case idm.SambaBackend == "sss" && idm.IDMapSSSPackage == idMapPackageMissing:
		idm.Verdict = idMapUnknown
		idm.Summary = "Winbind is configured with idmap_sss, but the sssd-winbind-idmap package that ships the module is not installed: winbind cannot load the backend and falls back to the default idmap backend, so SMB identities are no longer mapped through SSSD."
	case idm.SambaBackend == "sss" && domain == nil:
		// idmap_sss has no algorithm of its own: it asks an SSSD domain. With
		// several AD domains and a realm matching none, that delegation has no
		// target, so "consistent" would be a guess.
		idm.Verdict = idMapUnknown
		idm.Summary = "Winbind uses idmap_sss, which delegates SID→UID/GID mapping to an SSSD domain, but the smb.conf realm matches no single SSSD AD domain; whether the delegation resolves is unverified."
	case idm.SSSWithoutMapping:
		idm.Verdict = idMapUnknown
		idm.Summary = "Winbind uses idmap_sss, which delegates SID→UID/GID mapping to SSSD, but the matching SSSD domain does not use AD algorithmic mapping (ldap_id_mapping = false or a non-AD provider). SMB identities therefore depend on populated uidNumber/gidNumber attributes, which the bundle does not evidence."
	case idm.SambaBackend == "sss":
		idm.Verdict = idMapConsistent
		idm.Summary = "Winbind uses idmap_sss, which delegates SID→UID/GID mapping to SSSD: both stacks return the same identity."
	case idm.SambaBackend == "nss":
		// The SUSE KB configures an SSSD + Samba file server with idmap_nss:
		// winbind asks the NSS stack, which SSSD answers. It is coherent only
		// while nsswitch really routes those lookups to SSSD.
		switch {
		case !nss.Collected:
			idm.Verdict = idMapUnknown
			idm.Summary = "Winbind uses idmap_nss, which resolves SIDs through the NSS stack; nsswitch.conf was not collected, so whether that stack is SSSD is unverified."
		case !nssHasSSS(nss.Passwd) || !nssHasSSS(nss.Group):
			idm.Verdict = idMapUnknown
			idm.Summary = "Winbind uses idmap_nss, which resolves SIDs through the NSS stack, but nsswitch.conf does not route passwd/group lookups to SSSD: idmap_nss has no source for AD identities and every SMB session fails to map its user."
		default:
			idm.Verdict = idMapConsistent
			idm.Summary = "Winbind uses idmap_nss, which resolves SIDs through the NSS stack; nsswitch.conf routes passwd and group to SSSD, so both stacks return the same identity."
		}
	case domain == nil && sambaBackendNeedsSSSD(idm.SambaBackend):
		// Without the SSSD domain Samba joins, the two stacks cannot be
		// compared: claiming a divergence would describe an identity stack
		// that may not exist on this host.
		idm.Verdict = idMapUnknown
		idm.Summary = fmt.Sprintf("Winbind maps SIDs with its own %s backend, but the smb.conf realm matches no single SSSD AD domain; whether both stacks give one identity the same UID/GID is unverified.", idm.SambaBackend)
	case sambaBackendDiverges(idm.SambaBackend, domain):
		idm.Verdict = idMapDivergent
		idm.Summary = fmt.Sprintf("Winbind maps SIDs with its own %s backend while SSSD maps them %s, so the same AD user receives two different UIDs/GIDs; whichever stack answers the lookup wins, and file ownership depends on it.",
			idm.SambaBackend, sssdMappingLabel(domain))
	case len(idm.Overlaps) > 0 || len(idm.SambaOverlaps) > 0:
		idm.Verdict = idMapRangeOverlap
		var summaries []string
		if len(idm.Overlaps) > 0 {
			summaries = append(summaries, "The SSSD uid/gid interval overlaps a Samba idmap range ("+strings.Join(idm.Overlaps, "; ")+"), so a locally generated ID can collide with a winbind-generated one.")
		}
		if len(idm.SambaOverlaps) > 0 {
			summaries = append(summaries, "Two Samba idmap ranges overlap ("+strings.Join(idm.SambaOverlaps, "; ")+"), so winbind can return the same UID/GID for identities of two different domains.")
		}
		idm.Summary = strings.Join(summaries, " ")
	case idm.SambaBackend == "rfc2307" && idm.RFC2307WithoutAttrs:
		idm.Verdict = idMapUnknown
		idm.Summary = "Winbind uses idmap_rfc2307, which reads uidNumber/gidNumber from LDAP/AD, but no matching SSSD domain uses manual RFC2307 mapping and the collected configuration contains no evidence those POSIX attributes are populated; users and groups may have no POSIX identity."
	case idm.SambaBackend == "":
		idm.Verdict = idMapUnknown
		idm.Summary = "Winbind resolves identities but smb.conf declares no idmap backend; the effective Samba mapping, built-in defaults included, is not visible in the bundle, so ID coherence cannot be judged."
	default:
		idm.Verdict = idMapConsistent
		idm.Summary = "The configured SSSD and winbind ID spaces do not overlap in the collected configuration."
	}
	return idm
}

// analyzeSamba adds the Samba/winbind section and its findings to the report.
func analyzeSamba(dirPath string, cfg *ParsedConfig, report *ReportData) {
	sa := assessSamba(dirPath, cfg)
	if sa == nil {
		return
	}
	report.Samba = sa
	// One truth for the service state: the legacy header string is filled from
	// the structured state, so it cannot say "not running" while the section
	// reads a running unit from the same systemd.txt.
	switch sa.Winbind.Service {
	case winbindRunning:
		report.WinbindService = "Running"
	case winbindStopped:
		report.WinbindService = "Not Running / Disabled"
	}
	emitSambaFindings(sa, report)
}

// emitSambaFindings projects the section onto ConfigFinding, the contract every
// other check uses. Evidence stays on the check that proves it: the Samba
// evidence for a watchpoint the section owns, the ID-map ranges for a mapping
// verdict.
func emitSambaFindings(sa *SambaAssessment, report *ReportData) {
	add := func(sev Severity, category, sourceKey, message string, evidence []string, ruleID, docRef string) {
		addConfigFindingEx(report, sev, category, message, "smb.conf", sourceKey, 0,
			sambaEvidenceText(evidence), ruleID, ConfidenceHeuristic, docRef)
	}
	if sa.Winbind.DualResolution {
		add(SevError, "winbind", "winbind.dual_resolution",
			"SSSD and winbind both resolve AD identities on this host ("+strings.Join(sa.Winbind.NSSDatabases, ", ")+" and/or pam_winbind in the same PAM stack). The same AD account can receive a different UID/GID from each stack, so file ownership and share access depend on which lookup wins. This is a local identity-stack configuration problem, not an SSSD backend failure.",
			sa.Winbind.Evidence, "assessment:winbind:dual-resolution", "nsswitch.conf(5)")
	}
	if sa.Installed && sa.Status == sambaConfigured && !sa.Winbind.Configured &&
		!strings.Contains(strings.ToLower(sa.ServerRole), "domain controller") {
		// Since Samba 4.8 smbd delegates SMB session authentication to
		// winbindd; the fallback to the DC was removed, so the shares fail even
		// though SSSD resolves the same users.
		add(SevWarning, "winbind", "winbind.smbd_without_winbind",
			"smb.conf is an AD member configuration but winbind is neither running nor wired into NSS/PAM. Since Samba 4.8 smbd delegates SMB session authentication to winbindd; every SMB login fails even though SSSD resolves the same users locally.",
			sa.Winbind.Evidence, "assessment:winbind:smbd-without-winbind", "smb.conf(5)")
	}
	if sa.Winbind.Configured && sambaIsDomainMember(sa.Security) && sa.Winbind.MachineAccountSync == machineAccountSyncNone {
		add(SevWarning, "winbind", "winbind.machine_account_sync",
			"SSSD and winbind share the machine account but not the credential store: SSSD keeps it in the system keytab, Samba in secrets.tdb, and neither is told to update the other. Each rotation by one daemon invalidates the other. Set 'kerberos method = secrets and keytab' (or 'sync machine password to keytab') in smb.conf, or 'ad_update_samba_machine_account_password = true' (or 'ad_maximum_machine_account_password_age = 0') in sssd.conf.",
			[]string{"smb.conf: no keytab sync", "sssd.conf: ad_update_samba_machine_account_password / ad_maximum_machine_account_password_age not set"},
			"assessment:winbind:machine-password-rotation", "smb.conf(5)")
	}
	switch sa.IDMap.Verdict {
	case idMapDivergent:
		add(SevError, "idmap", "idmap.backend",
			sa.IDMap.Summary, idMapEvidence(sa.IDMap), "assessment:idmap:backend-divergent", "smb.conf(5)")
	case idMapRangeOverlap:
		add(SevError, "idmap", "idmap.range",
			sa.IDMap.Summary, idMapEvidence(sa.IDMap), "assessment:idmap:range-overlap", "smb.conf(5)")
	}
	if sa.Winbind.Configured && sa.IDMap.SambaBackend == "sss" && sa.IDMap.IDMapSSSPackage == idMapPackageMissing {
		add(SevError, "idmap", "idmap.sss_package",
			"smb.conf maps a domain with 'idmap config ... : backend = sss', but the sssd-winbind-idmap package that provides /usr/lib64/samba/idmap/sss.so is not in the collected package list. Winbind cannot load idmap_sss and falls back to the default idmap backend, so the domain's SMB identities are mapped outside SSSD's ID space instead of being delegated to it.",
			[]string{"smb.conf: idmap backend = sss", "rpm.txt: sssd-winbind-idmap not installed"},
			"assessment:idmap:sss-package-missing", "smb.conf(5)")
	}
	if sa.IDMap.SSSWithoutMapping {
		add(SevError, "idmap", "idmap.sss_backend_without_mapping",
			"smb.conf delegates the domain to idmap_sss, but the matching SSSD domain does not use AD algorithmic mapping (ldap_id_mapping = false or a non-AD provider). idmap_sss cannot generate an algorithmic ID, so SMB identities depend on populated uidNumber/gidNumber attributes, which the bundle does not evidence.",
			idMapEvidence(sa.IDMap), "assessment:idmap:sss-backend-without-mapping", "sssd-ldap(5)")
	}
	if sa.IDMap.RFC2307WithoutAttrs {
		add(SevError, "idmap", "idmap.rfc2307_without_attrs",
			"smb.conf uses idmap_rfc2307, which reads uidNumber/gidNumber from LDAP/AD, but the collected configuration contains no evidence those POSIX attributes are populated (the matching SSSD domain does not use manual RFC2307 mapping); users and groups may have no POSIX identity.",
			idMapEvidence(sa.IDMap), "assessment:idmap:rfc2307-without-attrs", "sssd-ldap(5)")
	}
}

// idMapEvidence lists the intervals the verdict was computed from, so the
// finding shows where each side keeps its IDs.
func idMapEvidence(idm IDMapAssessment) []string {
	var out []string
	for _, r := range idm.Ranges {
		out = append(out, fmt.Sprintf("%s %s: %d-%d", r.Source, r.Domain, r.Minimum, r.Maximum))
	}
	return out
}

// sambaEvidenceText joins the proving lines into the single Evidence string of
// a ConfigFinding, capped so one noisy block does not fill the report.
func sambaEvidenceText(lines []string) string {
	const maxLines = 3
	if len(lines) > maxLines {
		lines = lines[:maxLines]
	}
	return strings.Join(lines, " ; ")
}

// The section stores stable identifiers ("configured", "range_overlap") for
// tooling and the JSON export. Every renderer shows the label instead, so the
// section reads like the rest of the report.

func sambaStatusText(status string) string {
	switch status {
	case sambaConfigured:
		return "Domain member"
	case sambaNotConfigured:
		return "Not a domain member"
	case sambaNotCollected:
		return "smb.conf not collected"
	}
	return "Unknown"
}

func sambaServiceText(state string) string {
	switch state {
	case winbindRunning:
		return "Running"
	case winbindStopped:
		return "Not running"
	case winbindNotInstalled:
		return "Not installed"
	}
	return "Unknown"
}

func sambaVerdictText(verdict string) string {
	switch verdict {
	case idMapConsistent:
		return "Consistent"
	case idMapDivergent:
		return "Divergent"
	case idMapRangeOverlap:
		return "Range overlap"
	}
	return "Unknown"
}

func sambaSyncText(sync string) string {
	switch sync {
	case machineAccountSyncBoth:
		return "Samba and SSSD keep each other current"
	case machineAccountSyncKeytab:
		return "Samba writes the system keytab"
	case machineAccountSyncSSSD:
		return "SSSD updates Samba's secrets.tdb"
	case machineAccountSyncNone:
		return "Neither daemon keeps the other current"
	case machineAccountSyncUnknown:
		return "smb.conf not collected"
	}
	return ""
}

// sambaReportLines renders the section for the TXT report.
func sambaReportLines(sa SambaAssessment) []string {
	lines := []string{
		fmt.Sprintf(" [+] smb.conf:        %s", sambaStatusText(sa.Status)),
	}
	if sa.Collected {
		lines = append(lines, fmt.Sprintf(" [+] Security/Realm:  %s / %s (%s)",
			sambaValueOr(sa.Security, "default"), sambaValueOr(sa.Realm, "not set"), sambaValueOr(sa.ServerRole, "role not collected")))
	}
	lines = append(lines, fmt.Sprintf(" [+] Winbind service: %s", sambaServiceText(sa.Winbind.Service)))
	if len(sa.Winbind.NSSDatabases) > 0 {
		lines = append(lines, fmt.Sprintf(" [!] Winbind in NSS:  %s", strings.Join(sa.Winbind.NSSDatabases, ", ")))
	}
	if len(sa.Winbind.PAMServices) > 0 {
		lines = append(lines, fmt.Sprintf(" [!] Winbind in PAM:  %s", strings.Join(sa.Winbind.PAMServices, ", ")))
	}
	if sa.Winbind.DualResolution {
		lines = append(lines, " [X] Dual resolution: sss and winbind answer the same lookup")
	}
	if sa.Winbind.MachineAccountSync != "" {
		lines = append(lines, fmt.Sprintf(" [+] Machine acct:    %s", sambaSyncText(sa.Winbind.MachineAccountSync)))
	}
	lines = append(lines, fmt.Sprintf(" [+] ID map verdict:  %s", sambaVerdictText(sa.IDMap.Verdict)))
	for _, r := range sa.IDMap.Ranges {
		lines = append(lines, fmt.Sprintf("     %s %s: %d-%d", r.Source, r.Domain, r.Minimum, r.Maximum))
	}
	if sa.IDMap.Summary != "" {
		lines = append(lines, "     "+sa.IDMap.Summary)
	}
	return lines
}
