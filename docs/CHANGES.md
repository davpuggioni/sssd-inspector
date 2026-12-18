# Implementation Summary

## 2026-12-18 — Version 0.3.0

* **Triage fields and next steps**: findings carry a stable `finding_id`, a
  priority score and next steps with risk and expected output; report values
  replace the `<domain>`, `<realm>` and `<hostname>` placeholders in commands.
* **First Steps summary**: TXT, HTML, JSON and the window show the first action
  for the five highest-priority findings at the top of the report.
* **Comparison by finding ID**: `-compare` keys include `finding_id`, so the
  same defect stays unchanged across runs; the window shows a readable ID.
* **YAML next-step catalog**: `next_steps.yaml` adds or overrides next steps
  without recompilation, with fail-safe validation and diagnostics.
* **Definitions Studio next steps editor**: the Studio now edits, validates and
  saves `next_steps.yaml` in the user or system scope with the loader's own
  parser, shows next-step counts and locations in the inventory, and keeps the
  previous file as `.bak`. New `ValidateNextStepsYAML`, `ReadNextStepsYAML` and
  `SaveNextStepsYAML` methods mirror the rules ones, with Go and UI tests.
* **Copy next-step commands**: the First Steps summary and each finding's next
  steps now have a Copy button in the window and in the HTML report. Long
  commands are copied with one click, with a fallback for browsers where the
  Clipboard API is not available.
* **Actionable new findings in comparison**: the New group in the comparison
  view shows severity, priority and the first command for each new finding,
  ordered by severity and priority, with a Copy button for the command.
* **First Steps linked to findings**: the finding ID in each First Step links
  to its finding in the window and in the HTML report. The window opens a
  collapsed findings section, and the target finding is outlined with `:target`.
* **Readable comparison labels**: the `Supportconfig A:` and `Supportconfig B:`
  labels inherit the report text color and use `#e0e0e0` in dark mode, so they
  stay readable on the dark background. A style test pins both themes.
* **More log coverage**: SLES `warn.txt`, gssproxy and KCM failures, and fatal
  log lines now produce findings and timeline events; gssproxy and KCM share
  the existing explanation logic.
* The version is bumped to **0.3.0** in `constants.AppVersion`, `config.yaml`,
  `README.md` and `docs/configuration.md`; no behavior changed with the bump.

## 2026-12-18 — First-steps summary at the top of the report

* **Unified first-steps summary.** The top of the TXT report, the HTML report
  and the window now show one list of the first next step of the
  highest-priority findings, ordered by finding priority and capped at five.
  Each entry carries the finding ID, the finding message, the priority, the
  step command, the risk and the expected output. JSON exports carry the same
  list as `first_steps`.
* **Built after anonymization and ID assignment.** The list is filled in the
  shared finalization step, so its text is already scrubbed and every entry
  carries the same finding ID as the findings section.

## 2026-12-18 — Next-step catalog from YAML

* **`next_steps.yaml` extends the next-step catalog.** The file is discovered
  in the same locations as `rules.yaml` (executable directory, working
  directory, system and user definitions roots, plus the matching
  `next_steps/` directories). An entry adds a `rule_id` or overrides the
  built-in entry for that rule; later files override earlier ones. Rules with
  no entry keep the generic fallback. `next_steps/example.yaml` is the shipped
  template.
* **Same placeholders and safe-value check.** Loaded commands use `<domain>`,
  `<realm>` and `<hostname>` through the existing substitution and safe-value
  check, so an unsafe report value leaves the placeholder in place.
* **Fail-safe validation.** An entry with a missing `rule_id`, no steps, an
  incomplete step, an unknown risk value or an unknown placeholder is skipped
  with a diagnostic that names the file and line.

## 2026-12-17 — Triage fields, fatal log findings and SLES warn.txt

* **Stable `finding_id`.** Every finding carries a 16-character code built from
  its category, path, key and normalized message. A moved or reworded line keeps
  the code, so a ticket can match a finding across runs. The code is assigned
  after anonymization, and the finding list is ordered by severity, then
  priority, then the identifying fields.
* **Triage priority.** Findings get a 0–94 rank inside their severity bucket from
  confidence, blast radius and evidence. The summary names the `Top Priority`
  with its score; TXT, HTML and the window print the priority on each finding.
* **Next steps with expected output.** Each finding lists follow-up commands
  (`Title`, `Command`, `Risk`, `Expected`). Known rules use a small catalog of
  runnable checks; other rules get generic checks. Next steps are masked during
  anonymization and printed in TXT, HTML, JSON and the window.
* **Report values in next-step commands.** `<domain>`, `<realm>` and `<hostname>`
  are replaced with values known in the report for both the built-in catalog
  and `next_steps.yaml` commands. `<domain>` prefers the AD domain and falls
  back to the DNS search domain. A placeholder stays when the value is missing
  or contains characters outside letters, digits, dot and hyphen, so a command
  cannot gain a shell metacharacter; YAML entries with unknown placeholders are
  rejected with a diagnostic.
* **Comparison by finding ID.** `-compare` builds each finding key as
  `category||message||finding_id`. The same defect stays unchanged across runs,
  and two findings with the same text in different sections become resolved and
  new. The window shows the finding ID in a dedicated readable badge in light
  and dark themes; a UI style test pins its contrast and the dark open-section
  title styling.
* **SELinux/ACL mark on `sssd.conf`.** GNU ls appends `.`, `+` or `?` after the
  mode for a security context or ACL. The mark is trimmed before comparing the
  mode, so a correct `sssd.conf` is no longer reported, and a wrong mode still
  names the clean mode in the error.
* **`warn.txt` is a log source.** SLES rsyslog stores warning-level lines in
  `/var/log/warn`, which supportconfig saves as `warn.txt`. It is now part of
  `SupportconfigLogFiles()`, the scanned log set and the default rule files. A
  byte-identical line copied into another file of the bundle is counted once in
  the timeline; repeats inside one file still count.
* **gssproxy and KCM failures.** Failure lines from `gssproxy` and `sssd_kcm` in
  the syslog now become diagnostic rows and timeline events. A line already
  explained by another error pattern keeps that cause; start and reload lines do
  not fire.
* **Fatal log lines are critical findings.** Six log signatures that prove SSSD
  cannot start now raise a critical finding in both analysis modes. The score
  charges the line once as the finding, not also as a log pattern. A golden
  scenario covers all six signatures.
* **CI**: the “Build both binaries” step now passes the Wails tags
  (`desktop production webkit2_41`) like the Makefile.

## 2026-12-10 — Version 0.2.9

* The HTML report and the window now read in the same order, print the
  documentation version in a finding's provenance line, and print the hardware
  value once (details below, 2026-12-10).
* The version is bumped to **0.2.9** in `constants.AppVersion`, `config.yaml`,
  `README.md` and `docs/configuration.md`; no behavior changed with the bump.

## 2026-12-10 — Review of the 0.2.8 session: four smaller versions of the same code

* **`redactQualifiedNames` read its own match back.** It searched the match again
  with `FindStringSubmatchIndex` and juggled four array offsets. It now takes the
  submatches, and the pattern's comment names the groups it really has (2 is the
  whole `CORP\alice` token, not the domain). No behaviour change.
* **Two copies of "compare major.minor".** The curated-article minimum and the
  catalog release each had their own `if major != …` pair. `compareVersionLines`
  in `kb.go` is the one comparison, and both callers read as a sentence
  (`>= 0`, `> 0`).
* **The per-file limit message could say "0 GiB".** The text divided the limit by
  1 GiB, so a limit lowered below that (as `loaders_test.go` does) printed zero.
  It now prints the limit in bytes, which is always true.
* **The determinism test carried its own timestamp reader.**
  `referenceInstant` re-implemented the syslog year rule to re-derive an order
  that `TestCanonicalizeTimelineUsesTheParsedInstant` already pins with a fixed
  clock. The scenario test now checks what only it can: all four stamp shapes
  survive the pipeline and the undated row stays last.
* **A catalog test named one version as "newer".** `2.15.1` was written into
  `config_catalog_test.go`, so the case would invert the day the catalog is
  regenerated from a newer documentation set. Both neighbours now come from
  `catalog.Version`.

## 2026-12-10 — The event timeline is a section, and both reports read the same way

* **The Event Timeline rendered inside the contents list.** Its heading and table
  sat between the `<li>` items of the `<ul>`, so the table appeared under
  "Contents" and before "Triage", and every link after it came out of the list.
  The block moved to where its own link points: after the definition problems.
  The contents list is now only links, and its clustering links follow the page.
* **The Doc line was built twice.** The template carried a nested
  `{{if .DocRef}}{{if .DocVersion}}…{{else if .DocVersion}}…{{end}}{{end}}`. One
  `docLabel` in `report.go` now owns the format, like `docLabel` in the window, so
  the two reports cannot drift apart.
* **The window still showed `Unknown Unknown`.** `SystemInfoTable` printed the
  manufacturer and the model as they came. It now uses `hardwareLabel`, the same
  rule as the HTML row and the test above it.
* **The window listed the definition problems before the system's problems.** The
  section moved after "Critical Problems Detected", in the order the HTML report
  now uses.
* **Tests**: the Doc test counted nothing before (it searched for the message and
  the field on one line); it now requires the field exactly twice.
  `TestDefinitionProblemsFollowTheFindings` also pins the timeline outside the
  contents list and after the definition problems. Two React tests duplicated
  the `docLabel` cases and are gone; one test covers the hardware row.

## 2026-12-10 — The HTML report lists the system's defects before the definition problems

* **Definition Problems sat between the timeline details and the findings.** A
  reader scrolled past a block about the analyst's own rules and KB articles
  before reaching the host's problems. The section now follows the findings and
  the configuration findings, and the contents list carries the same order, so a
  link points where the section is.
* **Tests**: `TestDefinitionProblemsFollowTheFindings` pins both positions in the
  generated HTML (section and contents link), and the existing export tests still
  pass.

## 2026-12-10 — The window shows the documentation version of a finding

* **The React provenance line of a configuration finding did not name its
  documentation at all.** The HTML report showed `Doc: sssd-ldap(5)`; the window
  showed `Source | Key | Line | Evidence` and stopped there, so a reader could not
  tell which man page — or which version of it — judged the finding.
* `ConfigFindingsList` now renders the same Doc field as the HTML report:
  `| Doc: sssd-ldap(5) · SSSD 2.14.0 (2026-09-29)`. A finding with a version but
  no man page shows `Doc: SSSD 2.14.0 (…)`; a finding with neither prints no Doc
  field.
* `frontend/wailsjs/go/models.ts` was regenerated with `make bindings`: `ConfigFinding`
  now carries `doc_version`. The diff is the four expected lines, no reordering.
* **Tests**: `frontend/src/tests/ConfigFindingsList.test.tsx` covers the three
  shapes, an older payload without `doc_version`, and the label helper.

## 2026-12-10 — The HTML Hardware row says "Unknown" once

* **A supportconfig with no hardware section printed "Unknown Unknown"**, which
  reads like a fault of the report instead of missing data. The row now uses
  `hardwareLabel`: two equal values print once, an empty one is dropped, and two
  empty ones print `Unknown`.
* Real values are unchanged (`Dell Inc. PowerEdge R750`), and the TXT report keeps
  its own line: this change touches the HTML template only.
* **Tests**: `TestHardwareLineDoesNotRepeatUnknown` renders the six shapes
  (both unknown, both empty, real values, the same value twice, only the model,
  only the manufacturer) through the real template.

## 2026-12-10 — The HTML report shows the documentation version next to the man page

* **The finding line named the man page and never its version.** `Doc:
  sssd-ldap(5)` was all the reader got; the same man page two years later says
  something else, so the HTML could not answer "which documentation judged
  this?". The line now reads `Doc: sssd-ldap(5) · SSSD 2.14.0 (2026-09-29)`.
* A finding with a version but no man page shows `Doc: SSSD 2.14.0 (…)`, and a
  finding with neither prints no `Doc` field at all instead of an empty one.
* **Tests**: `TestFindingMetaShowsTheDocVersion` renders the three shapes and
  checks the line; the existing graph export test still passes.

## 2026-12-10 — Version 0.2.8

Release cut after the nine hardening points and the three audits above. User
visible changes since 0.2.7:

* An archive that skipped a file names it in the report (`Diagnostics`, with the
  reason), in the CLI, the window and both sides of a comparison.
* Every config finding carries `doc_version`, the SSSD documentation the
  embedded catalog was generated from.
* A KB article that declares `min_sssd_version` no longer fires on an older
  host.
* New rule `access:ldap-filter-ignored`: `ldap_access_filter` next to an access
  provider that does not read it.
* New rule `catalog:option-newer-than-catalog`: an option the catalog does not
  know on a host newer than the catalog is no longer called a typo.
* Anonymization redacts the Samba workgroup and the domain in front of a
  qualified account, and keeps the archive path out of an anonymized report.
* Timeline: a syslog stamp read just after New Year keeps the year it belongs
  to, and an ISO stamp with no timezone is parsed instead of dropped.
* The health score charges each finding once.
* One defect, one finding: an identical finding is dropped, and the corpus
  guard reads `known_redundancies`.
* The determinism guards run on the whole corpus.

## 2026-12-10 — Audit 3: an ISO timestamp with no zone left the timeline

* **`normalizeTimestamp` listed only ISO forms that carry a zone.** A line
  written as `2026-01-02T09:20:00` — journald JSON, a syslog-ng template, an
  application log — parsed to nothing: the row lost its instant, sorted with the
  undated rows at the end of the timeline, and could not take part in a temporal
  cluster.
  The zone-less forms, with and without fractional seconds, are now in the list.
* **Tests**: `TestNormalizeTimestampAcceptsZonelessISO` covers the plain form,
  two fractional spellings and the `Z` form that already worked. The golden
  corpus is unchanged.

## 2026-12-10 — Audit 2: an anonymized report leaked the archive path

* **Extraction gaps are attached after the anonymizer runs**, so their `file`
  field kept the path the caller chose — usually a case directory that names the
  customer (`/home/analyst/cases/acme/supportconfig.tar.xz`). No domain rule
  covers a path, and the report promises that a shared copy carries no customer
  name.
  `attachExtractionGaps` now takes the anonymization flag and names the archive
  `archive` when the report is anonymized. A normal report keeps the full path:
  there the reader needs to know which file was incomplete.
* **Tests**: the existing gap test keeps asserting the full path, and the new
  case asserts that an anonymized report carries neither the path nor the
  customer directory in the message.

## 2026-12-10 — Audit 1: the health score charged every finding twice

* **`addConfigFindingEx` copies each finding into `Problems`/`Warnings`, and the
  score then counted both.** A warning finding cost 2 + 2, an error finding
  12 + 4: the linear model was calibrated on one penalty per defect and ran on
  two, so the scores of every report with a finding were harsher than the
  documented model and one mistake looked as costly as two.
  `computeExecutiveSummary` now charges the lists only for the entries no finding
  already carries. The counts keep the length of each list, because that is what
  the report shows next to it.
* **Tests**: `TestComputeExecutiveSummary_ChargesAMirroredFindingOnce` builds the
  report the way the pipeline does (the finding and its mirrored list entry) and
  checks both severities. The existing scoring test still passes: its list
  entries are not mirrors.

## 2026-12-10 — One defect, one finding — and a guard that keeps it that way

* **`known_redundancies` was parsed and never read.** The manifest could list a
  rule that duplicates another one in the same scenario, and nothing used the
  list: double reporting could grow without a failing test.
* `addConfigFindingEx` — the single constructor — now drops a finding that is
  the same rule, at the same place, with the same message as one already
  reported. Two passes that reach the same line no longer inflate the counts in
  the summary or make one mistake look like two.
* **Tests**: `redundancy_guard_test.go` walks every scenario and fails on both
  shapes of the problem — the same finding twice, and two rules pointing at one
  source line — unless the duplicate rule is listed in `known_redundancies`
  (which the guard now prints, so the tolerated debt stays visible).
  `TestAddConfigFindingExEmitsOneCopy` covers the dedupe and the two cases that
  must survive: a different line, and a different rule on the same line.
* **The guard was checked against a forced duplicate**: with the constructor
  patched to append each finding twice it failed on every scenario (66 errors);
  restored, it passes on the corpus.

## 2026-12-10 — An unknown option on a newer host is not called a typo

* **The catalog is a snapshot of one SSSD release, and the report never said
  so.** On a host that runs a newer SSSD, an option the snapshot lacks was
  reported as a typo with a suggestion, and the advice it carries is to remove
  the setting — which would break a working configuration.
  `reportUnknownOption` now compares the host's SSSD with the catalog version and
  raises `catalog:option-newer-than-catalog` when the host is newer: the message
  names the catalog version, says the option may be new rather than misspelled,
  and asks the administrator to check `sssd.conf(5)` on the host. On a host at or
  below the catalog version nothing changes: there the catalog decides.
* An unknown host version keeps the old finding, because an unknown version is
  not a newer one.
* **Tests**: a unit table for the three version cases (rule, severity, source
  line, and the catalog version in the new message), and the corpus scenario
  `option-newer-than-catalog` (host 2.15.1, catalog 2.14.0), which also records
  `catalog:unknown-option` under `must_not_fire`.

## 2026-12-10 — A finding says which documentation judged it

* **`doc_ref` named the man page, never its version.** A report read a year
  later could not tell an option that does not exist from one that is newer than
  the catalog the binary was built with. Every finding now carries
  `doc_version` ("2.14.0 (2026-09-29)"), filled by `addConfigFindingEx` — the
  single constructor every validator uses — from the embedded catalog. No
  catalog, no version: an empty field is the truth, a guess is not.
* The field is `omitempty`, so a report produced by a binary whose catalog could
  not be read looks exactly as it did before.
* **Tests**: `TestFindingsCarryTheCatalogDocVersion` compares the field with the
  catalog's own `version` and `generated` values, so a catalog regeneration
  needs no test edit.

## 2026-12-10 — The determinism guard covers the whole corpus

* **Two guards read three scenarios each.** `TestAnalysisProducesTheSameBytesTwice`
  and `TestAnalysisOutputIsAlreadyCanonical` named `catalog-typo`,
  `tls-sasl-chain`, `samba-winbind-double-join` and one more, so a
  nondeterministic loop — map iteration order is random — fired only when the
  bug lived in the code path those inputs reach. That is exactly how
  `catalog-typo` stayed flaky in one run out of six while the guard stayed
  green.
* Both now run every scenario discovered in `testdata/scenarios`, one subtest
  per scenario, so a failure names the input. The cost is about half a second.
* Checked with `-count=5` on the whole corpus: 5 clean passes, no flake.

## 2026-12-10 — An `ldap_access_filter` that SSSD ignores is reported

* **The filter was accepted and then dropped, and the report stayed quiet.**
  `ldap_access_filter` is read by the LDAP access provider only. On an AD domain
  the access provider defaults to `ad`, which reads `ad_access_filter`: the
  filter in `sssd.conf` did nothing, and every user who authenticated was
  granted access — the opposite of what the filter was written for.
  `validateDomainStructure` now takes the effective provider (the section's
  `access_provider`, else its `id_provider`) and raises
  `access:ldap-filter-ignored` when it is not `ldap`. The message names the
  provider and the option to use instead; severity is a warning, because SSSD
  starts and the option is legal.
* A domain with no `id_provider` and no `access_provider` stays silent: the
  missing provider is already reported on its own.
* **Tests**: two unit cases (the AD domain is flagged with its rule, severity,
  source key and doc reference; an `ldap` domain and an AD domain with
  `access_provider = ldap` are not), plus the new corpus scenario
  `ldap-filter-ignored`, which the coverage guard requires.

## 2026-12-10 — A curated article names the SSSD it applies to, and the matcher honours it

* **`min_sssd_version` was parsed and then dropped.** The curated KB schema puts
  it in `conditions`, `normalizeTIDArticle` promoted the patterns but not the
  version, so the RC4 article ("from 2.9") also matched a 2.8 host, where the
  bug it describes does not exist: a pattern that happens to appear in the log
  became a finding with an article that does not apply.
* `TIDArticle.MinSSSDVersion` now receives the value, and both matchers (the
  single-pass one `analyzeData` uses, and the legacy `matchKBArticles`) skip an
  article whose minimum is above the host's SSSD. Only major and minor are
  compared. An article with no minimum applies to every host, and so does one
  with an unreadable minimum (a typo in the corpus must not silence it) or a
  host whose version is unknown: an unknown version is not an old one.
* **Tests**: `TestMinSSSDVersionIsPromotedAndEnforced` covers the promotion and
  the gate for an older major, an older minor, the same line, a newer line, an
  unreadable version and no packages at all. The golden corpus is unchanged.

## 2026-12-10 — The Samba workgroup is an identity, and so is the domain in front of an account

* **A report that called itself anonymized still carried the customer's AD
  domain name.** The workgroup is the NetBIOS name of the AD domain: it has no
  dot, so no domain rule saw it, and it passed through `maskString` untouched in
  the samba section, in the summary, in the findings and in the log lines that
  quote `CORP\user`. The account in those lines was already redacted; the domain
  in front of it was not, because the old rule kept it on purpose.
* `maskString` now replaces the workgroup with `EXAMPLE` (word boundaries,
  case-insensitive) in every text the report writes, and
  `redactQualifiedNames` rewrites both halves of a qualified account in one pass:
  a NetBIOS name becomes `EXAMPLE`, a dotted domain `example.com`, the account
  `[REDACTED_USER]`. Both rules are idempotent.
* `docs/anonymization.md` no longer lists the workgroup as a known limit, and
  names `EXAMPLE` among the placeholders.
* **Tests**: the workgroup test fails on the code before this change (the
  workgroup, the summary, the warning and `CORP\` all survived);
  `TestAnonymizeReport_RedactsTheDomainOfAQualifiedAccount` covers a qualified
  account with no Samba section at all. The existing paths test still passes:
  `logs\report.txt` and `\\server\share` keep their names.

## 2026-12-10 — A syslog stamp cannot be from next year

* **"Dec 31" read on 5 January was dated to the next December.** Syslog lines
  carry no year and `normalizeTimestamp` always used the current one, so a log
  written last December sorted eleven months later: the timeline placed it after
  the January events, and the temporal clusters and the causal sequences read a
  burst that crossed the new year as two unrelated incidents.
  `withSyslogYear` keeps the current year unless that puts the stamp more than a
  day ahead of the clock (24 hours allows ordinary drift and timezone gaps), and
  in that case uses the previous year. `normalizeTimestampAt` takes an explicit
  clock so the rule is testable without waiting for a new year.
* **Tests**: `TestNormalizeTimestampSyslogYear` covers the new-year case,
  clock drift within the day, a stamp two days ahead, the format that already
  carries a year, and the untouched native and ISO formats. The timeline tests
  now compute the syslog row's place from the same documented rule, so they do
  not expire on 1 January.

## 2026-12-10 — A file the archive skipped is named in the report

* **The report could say "sssd.conf not found" when the extractor had skipped
  it.** `extractArchiveToTemp` counted the skipped entries and wrote the count to
  stderr only, so neither the JSON export nor the window could tell an absent
  file from an unextracted one. The extractor now returns one `extractionGap`
  per entry (name and reason: per-file limit, archive budget, cannot be created,
  truncated copy) and `attachExtractionGaps` turns them into `Diagnostics` with
  the archive path as `file`. The CLI, `App.Analyze` and both sides of the
  comparison attach them; the report is canonicalized again because these
  diagnostics arrive after the analysis.
* The stderr line for a diagnostic no longer claims it comes from
  "definitions": extraction gaps are not definition problems.
* **Tests**: `TestExtractArchiveToTempGaps_ReportsTheSkippedEntry` (entry over a
  lowered per-file limit is named, the file within the limit is still
  extracted) and `TestAttachExtractionGapsAddsADiagnostic` (the gap reaches the
  report, the report stays canonical, a clean extraction adds nothing).

## 2026-12-10 — Archive extraction has a total budget, not just a per-file one

* **A bundle of many small files could still fill the disk.**
  `extractArchiveToTemp` capped one entry at 2 GiB but counted nothing across
  the archive, so a hostile or corrupt bundle of a thousand files just under
  the limit was extracted in full. The extractor now also stops at a 4 GiB
  budget for the whole archive: entries that still fit are kept, the rest are
  skipped, and the stderr warning says the budget was hit. The per-file limit
  counts as a skipped file now too.
* **Test**: `TestExtractArchiveToTemp_TotalBudget` lowers the budget to 1 KiB
  and feeds three 600-byte files; only the first is extracted, complete. With
  the budget check removed the test reports all three.

## 2026-12-10 — The problems list is back under its own heading

* **The HTML export put the list under the wrong title.** In
  `report_tpl/report.html.tpl` the "Configuration Findings (with provenance)"
  block sat between the "Actionable Problems Found" heading and its
  `ul.problem-list`, so the first heading had no content of its own and the
  problems appeared to belong to the config findings. The list now follows its
  heading; the findings block comes after it. Nothing moved between sections and
  no text changed.

## 2026-12-10 — The compare mode removes A's extraction when B fails

* **A leaked a temporary directory on every failed comparison.** `runCompare`
  extracted A first, then resolved B, and registered the cleanup of both only
  after B had succeeded. A path that does not exist, or a file that is not an
  archive, returned early and left A's extracted tree in the temp directory.
  A's cleanup is now registered as soon as A is resolved.
* **Test**: `TestCompareCleansUpAWhenBFails` runs the real CLI path with a valid
  archive A and two unusable B sides (missing, not an archive), and counts the
  `sssd-inspector-*` directories before and after. With the cleanup disabled,
  both subtests report the leak.

## 2026-12-10 — The report is the same bytes on every run

* **The config findings followed Go's map iteration order.** The catalog
  validation collects them while ranging the parsed sections and options, so
  `catalog-typo` reported the same findings in a different order on every run —
  the only scenario of the 58 that did (four runs each). New `determinism.go`
  (`canonicalizeReport`, `canonicalizeGraph`, `canonicalizeComparison`) imposes
  a total order with explicit tie-breakers and runs once at the end of
  `finalizeReport`, which both the supportconfig and the raw-log pipeline call.
  It sorts the config findings (severity, category, message, provenance, rule),
  the timeline and the graph nodes and edges; compare mode returns sorted
  `common` / `only_in_a` / `only_in_b` lists, which are built by ranging two
  maps.
* **The KB scores depended on it too.** `cosineSimilarity` and `kbBM25` summed
  over maps, and float addition is not associative: the last digit of a score
  changed between runs. Both now sum over `sortedMapKeys`, and the suggestion
  candidates are assembled from sorted keys.
* **The catalog validation now walks section options in sorted order.** Its
  warnings keep the analysis order and are not sorted afterwards, so ranging
  `sec.Options` made two runs of `catalog-typo` list its config warnings in a
  different order. `validateConfigAgainstCatalog` and `validateDuplicateKeys`
  use `sortedMapKeys`; ten runs of the determinism test no longer see a
  difference (before, one run in six failed).
* **Lists that were already ordered are left alone.** The error descriptions,
  the matched TIDs, the temporal clusters and the KB suggestions come out of a
  deterministic producer; the suggestions are ranked by BM25 and truncated to
  the top three, so re-sorting them by the cosine score shown in the report
  would have inverted the intended ranking.
* **Problems and warnings keep the analysis order, because that order is the
  priority.** Each phase appends its findings — the structural ones first, the
  correlated root causes last, as the chain they describe. Alphabetical order
  not only buried them under the `[` prefix: in `dns-failover-chain` it put
  "Backend went OFFLINE" before the DNS/SRV failure that caused it, so the
  chain read backwards. The producers are sequential (the single-pass scan
  starts no goroutines) and ten runs per scenario gave the same sequence.
  `TestCanonicalizeKeepsProblemsAndWarningsInAnalysisOrder` pins it.
* **Tests**: `determinism_test.go` pins the order independence (reverse the
  slices, canonicalize, compare bytes), the canonical shape of a real analysis,
  the stability of the two scores over 200 runs, and two full runs of three
  scenarios serializing to the same bytes. Removing the pass fails
  `TestAnalysisOutputIsAlreadyCanonical`.
* **The timeline is ordered by the parsed instant, not by its text.** The
  timeline keeps the timestamp as the log line spelled it — SSSD native
  (`2026-10-01 09:00:00`), ISO 8601 (`2026-10-01T09:00:00Z`), syslog
  (`Oct  1 09:00:00`) and the sentinel `Unknown Time` — and sorting those
  strings put `Unknown Time` first, the ISO stamp before the native one and the
  syslog row last. `canonicalizeReport` now compares `normalizeTimestamp`, the
  same parser the timeline builder uses, and keeps the rows without a parsable
  stamp at the end.
* **Tests**: `TestCanonicalizeTimelineUsesTheParsedInstant` mixes all four
  forms; `TestScenarioTimelinesAreChronological` checks every scenario. The
  corpus scenario `mixed-timestamp-timeline` carries one line per format — SSSD
  native, ISO 8601, syslog and one with no date — written out of order, and
  `TestMixedTimestampScenarioOrdersTheTimeline` pins the order the full pipeline
  produces for it: 09:10 SSSD, 09:20 ISO, then the syslog row, undated last. The
  syslog line carries no year (the parser takes the current one), so it says
  "Dec 31": it stays the latest dated row in every year and the expectation
  does not expire. The unit test builds its dated rows with the current year for
  the same reason.
* **Corpus regenerated**: 8 manifests now also pin the graph-only rules the
  renderer writes (`log:log-error`, `log:kb-suggestion`): the earlier commit
  that taught the renderer to emit `graph_findings` had not been applied to
  them, so the update surfaced the drift. Counts reviewed, all green.

## 2026-12-10 — The session cache is flushed before it replaces the old one

* **The atomic write was not durable.** `writeSessionFile` wrote the temp file,
  set `0600`, and renamed it over `last-analysis.json`. `rename` publishes the
  name at once, but the data blocks can still sit in the page cache: a crash
  right after it left a zero-length file where the previous report used to be.
  The temp file is now flushed with `Sync` before the rename, and a failed
  flush is reported, the temp file removed and the old session left untouched.
* **`syncSessionFile` is a variable** so the tests can watch the flush and
  break it without a real failing disk.
* **Tests**: `session_store_test.go` checks that the flush happens once, on the
  temp file, before the target exists; and that a failed flush keeps the old
  bytes, reports the error and leaves one file in the directory.

## 2026-12-10 — A bad regex in a rules file skips the rule, not the process

* **One typo in `pattern_type: regex` ended the program.** `applyAnalysisRules`
  compiled the user's patterns through `globalRegexCache.Get`, which calls
  `regexp.MustCompile`: a pattern like `[unclosed` panicked inside the scan, and
  the CLI (and the GUI with it) died on a file it is supposed to tolerate.
  `parseRulesDocument` now compiles every regex rule with the same `(?i)` prefix
  the matcher uses, and skips the rule with a diagnostic that names the rule,
  the line and the pattern. `-validate-rules` prints it, the report carries it,
  and the valid rules of the same file still load.
* **`RegexCache.Compile` is `Get` without the panic**, and
  `compileRegexPatterns` is now the only compile path for user patterns: no
  pattern from a file can reach `MustCompile`. A rule built without the loader
  is dropped by the matcher instead of taking the process down.
* **Tests**: `rules_regex_invalid_test.go` pins the loader diagnostic, the
  hand-built rule that no longer panics, and the valid rule beside a broken one
  that still fires. Removing the guard makes the second test panic with
  `regexp: Compile((?i)[)`.

## 2026-12-10 — Every rule has a scenario of its own

* **The exception map is gone.** `rule_coverage_test.go` still listed four
  Samba rules: each had unit cases, but all four Samba scenarios pinned it in
  `must_not_fire`, so nothing made it fire. Three scenarios now do, and the map
  went with them, together with the staleness check and the empty-reason check
  that only existed to police it.
* **`samba-winbind-double-join`**: nsswitch consults `sss` and `winbind` for the
  same identity databases, and `kerberos method = secrets only` leaves the
  machine account to nobody. Fires `assessment:winbind:dual-resolution` and
  `assessment:winbind:machine-password-rotation`.
* **`samba-idmap-sss-package-missing`**: smb.conf delegates the domain to
  `idmap_sss` while `rpm.txt` does not list `sssd-winbind-idmap`. Fires
  `assessment:idmap:sss-package-missing`.
* **`samba-winbind-dual-pam-stack`**: nsswitch never consults winbind, but
  `common-auth` lists `pam_sss.so` and `pam_winbind.so` in one stack. This is
  the PAM half of `assessment:winbind:dual-resolution`: the NSS half comes from
  `samba-winbind-double-join`, and the unit cases could not tell the two apart.
  The machine account is synced, so the rotation rule must stay silent here.
* **`samba-idmap-star-sss-package-missing`**: the same missing package behind
  `idmap config * : backend = sss`, with no domain of its own. The rule resolves
  the backend from the wildcard block here, a path the named-domain scenario
  above does not reach; it pins the verdict `unknown` that comes with it.
* **`samba-smbd-without-winbind`**: an AD member configuration with
  `winbind.service` inactive. Fires `assessment:winbind:smbd-without-winbind`.
* **Nothing is exempt any more.** The corpus now carries 52 of the 65 ID-shaped
  literals in the sources; the 13 left are not rules at all — graph node
  examples, evidence keys such as `sequence:tls`, and the shapes printed in two
  comments. A rule the corpus does not make fire fails the test.

## 2026-12-10 — The log-only rules are covered by a scenario now

* **Three rules could never be expected.** A temporal burst, a log error and a
  fuzzy KB suggestion are nodes of the correlation graph, not findings of the
  report, so `findings` in `expect.yaml` could not name them: the coverage
  guard fell back on exceptions for `log:log-error`, `log:temporal-burst` and
  `log:kb-suggestion`.
* **The manifest gained `graph_findings`.** It takes the same
  `rule_id`/`severity`/`min_count` entries as `findings` and is matched against
  the graph's nodes. `-update-golden` writes there only the rules the graph
  carries on its own, so a config finding is never repeated: it stays in
  `findings`, where the report holds it.
* **`log-burst-and-kb-suggestion`** is a healthy bundle whose only input of
  interest is `sssd.txt`: the same `krb5_auth` line three times in three seconds
  (the burst, and three log errors) plus an `ldap_sasl_interactive_bind_s failed
  (49) Invalid credentials` line that the fuzzy matcher links to
  TID-000022454 at 0.207. The manifest expects all three rules and the
  `correlate:tls-before-sasl` finding the pair produces.
* **The guard is green through the corpus.** It now finds 48 of the 65 rule IDs
  in the corpus, and the exceptions are down to the four Samba rules, which all
  four Samba scenarios pin in `must_not_fire`.

## 2026-12-10 — A rule with no scenario is now a test failure

* **The corpus never said which rules it does not cover.** Every golden scenario
  proves the rules it names; nothing noticed a rule that no manifest named, and
  the coverage counts in this file are written by hand. `TestEveryRuleHasAScenario`
  (`rule_coverage_test.go`) reads the rule IDs that appear as string literals in
  the package sources and fails when no `expect.yaml` expects one to fire. Of the
  65 IDs the sources carry, 45 fire somewhere in the corpus.
* **Only `findings` count as coverage.** A rule that appears only in
  `must_not_fire` stays uncovered: the scenario proved that it keeps quiet, not
  that it works.
* **Seven rules are exempt, each with a reason.** `log:log-error`,
  `log:temporal-burst` and `log:kb-suggestion` fire from the log sweep, and no
  bundle in the corpus carries the log they read. The four Samba rules
  (`assessment:winbind:dual-resolution`, `assessment:idmap:sss-package-missing`,
  `assessment:winbind:smbd-without-winbind`,
  `assessment:winbind:machine-password-rotation`) have unit cases, but all four
  Samba scenarios pin them in `must_not_fire`, so nothing makes them fire. The
  test fails when an entry stops being true — the rule disappears from the
  sources or a scenario starts expecting it — so the list cannot outlive the
  gap. Literals that only look like rule IDs (graph node examples, source keys
  such as `sequence:tls`) are exempt the same way.

## 2026-12-10 — The user-name guard has a log line to guard

* **Half of the guard inspected nothing.** `TestAnonymizedCorpusIsSafeAnd
  StillUseful` collects user names from `simple_allow_users` and from `user=` /
  `for user` log lines, but no scenario carried a log line in either form, so
  the second half always found zero names. A guard with no data proves nothing.
* **`pam-failure-user-in-log`** is a healthy bundle with one PAM line:
  `PAM_AUTHINFO_UNAVAIL: pam_sss(sssd:auth): authentication failure; ...
  user=alice`. The line is one the sweep recognises, so the account reaches the
  report twice — in the timeline and in the SSSD log errors — and the guard
  checks both copies. The corpus run went from 2 to 3 user names.
* **The guard now fails if that mask moves.** Removing the `user=` rule from
  `logUserNamePatterns` makes the corpus test fail on this scenario with
  `still contains "alice"`; the rule is back in place.

## 2026-12-09 — The window smoke runs in CI

* **A renderer could break and still merge.** `make smoke-gui` rendered the six
  window scenes only by hand, so the CI job never opened the built bundle: the
  Samba rows shipped unchecked. The job now installs a Chrome for Testing build
  (`browser-actions/setup-chrome`) after the frontend build and runs the same
  target, so a scene that fails blocks the pull request.
* **A push to any branch runs the job.** The trigger listed five branches, and
  the branch this work lives on was not one of them: a push got no result at
  all, and only a pull request ran the checks. The list is now `"**"`.
* **The target now honours `CHROME_BIN`.** `make smoke-gui` overwrote the
  variable with the browser it found on `PATH`, and then told the user to set a
  variable it ignored. An existing `CHROME_BIN` wins; the `command -v` search is
  the fallback.

## 2026-12-09 — Anonymization hides the identities sssd.conf names

* **The bind password left the host.** `sssd_config_snippet` carried
  `ldap_default_authtok` in clear text whenever the report was shared without
  `-anonymize`. The value is now `***` at the moment the snippet is stored
  (`maskSSSDSecrets`), the same form the config findings already printed; the
  option name and `ldap_default_authtok_type` stay.
* **Identity values of sssd.conf options are redacted.**
  `ldap_default_bind_dn`, every `ldap_*_search_base`, `ldap_sasl_authid` and
  `ldap_default_authtok` name a person or an organization, and they share no
  label with the AD domain, so the domain tokens never reached them: the bind
  account and the organization stayed in the snippet and in every finding that
  quotes the line. `redactSSSDIdentityValues` replaces the value with
  `[REDACTED]` and keeps the option name, a second assignment on the same line
  and whatever follows a `;`.
* **A DN without an option name is redacted by its shape.** A certificate
  subject (`CN=host,OU=Workstations,O=Organization`) and the filter
  `ldap_access_filter` carries reached the report with no key in front of them.
  Two or more `attr=value` components with a name LDAP uses become `[REDACTED]`,
  including the spaced spelling openssl prints (`CN = host, O = Organization`).
  The DN of the anonymized domain keeps its spelling: `dc=corp,dc=internal`
  becomes `dc=example,dc=com`, and a DN the report never learned goes whole.
* **The shape rule must start with a structural attribute.** A single-letter
  `o=`, `l=` or `c=` was enough to begin a match, so short key pairs from metrics
  and log lines (`c=1,l=2`) were hidden as if they were DNs, damaging the text
  without hiding an identity. `cn`, `ou`, `dc` and `st` now start the match, and
  the other attributes still match inside a DN (`CN=host,O=Org` is redacted).
  A DN written `o=Org,l=City` no longer matches by shape, and is listed in
  `docs/anonymization.md` with the other limits. Pinned by
  `TestAnonymizeReport_LeavesShortSingleLetterRunsAlone`.
* **The words after a bare DN go with it.** The shape rule cannot tell where a
  DN value ends when nothing separates it from the prose, so
  `dc=corp,dc=internal is never read` loses the words too. The DN is gone and
  the rest of the line survives; `TestAnonymizeReport_HidesTheWordsAfterABareDN`
  pins it, and `docs/anonymization.md` states it.
* **Domain tokens run longest first, once.** `corp.com` inside `corp.com.au`
  rewrote the longer domain into `example.com.au`. Every identity literal (the
  search domain, the realm, `ad_domain`, every domain the snippet declares, the
  shared parent of the AD domain and the `dc=` spelling of each) is now one list
  sorted by length, so one pass is final. Only a dotted value becomes a token:
  a single label such as the realm `EXAMPLE` is also an ordinary word, and it
  used to be replaced everywhere. Pinned by
  `TestAnonymizingTwiceChangesNothing` and
  `TestAnonymizeReport_DoesNotRedactASingleLabelRealm`.
* **User names in log excerpts are masked.** The page named this as a limit: a
  PAM denial line quotes the account, and the excerpt is the part of the report
  an engineer pastes into a ticket. `redactUserNames` hides the name after a
  failure verb (`failed for user bob`, `denied for user [alice]`), after a label
  (`user=alice`, `user [alice]`, `Input name:`, `sAMAccountName=`) and in the
  qualified form (`EXAMPLE\alice`, with the domain left as its placeholder). A
  bracketed name keeps one pair of brackets: the placeholder replaces the pair
  instead of sitting inside it. The part before the backslash must look like a
  domain (a NetBIOS name in capitals, or a dotted realm), so `logs\report.txt`
  and `\\server\share` keep their name. A bare name with no label stays visible,
  and the page says why: the same shape is the report's own prose ("for user
  authentication"). Pinned by `TestAnonymizeReport_HidesTheNamesInLogExcerpts`
  and `TestAnonymizeReport_LeavesABareUserNameAlone`.
* **Raw-log mode harvests the backend prefix.** `[sssd[be[corp.internal]]]`
  names the domain the log belongs to, but the harvest knew only `[domain/x]`
  and `Domain [x]`: a report made with `-logdir -anonymize` from such a log kept
  the customer domain in every excerpt. It is collected now, dotted values only,
  so `[be[ldap_id]]` stays a service name. Pinned by
  `TestHarvestPIITokens_ReadsTheDomainFromTheBackendPrefix`.
* **The corpus guard watches user names now.** `TestAnonymizedCorpusIsSafeAnd
  StillUseful` read host names and domains from each scenario, so a user name
  could come back without a test noticing. It also collects the accounts in
  `simple_allow_users` and the ones a log line marks with `user=` or `for user`,
  and fails if one survives. Today it finds two names, both from the allow list
  of `simple-allow-ignored`; removing the allow-list redaction makes it fail on
  `alice` and `bob`.
* **The simple access provider's user lists are identity values.**
  `simple_allow_users = alice, bob` stayed in the snippet because only
  `ldap_*` keys were redacted. It now becomes `[REDACTED]`, and
  `simple_deny_users` with it; `simple_allow_groups` keeps its value, because
  the page keeps group names. Pinned by
  `TestAnonymizeReport_HidesTheSimpleAllowUsersList`.
* **What stays is the reference list**: option names and their non-identity
  values, group names, paths, counts, severity, timestamps and the text of the
  findings (the table matches `docs/anonymization.md` in RealmAudit).
* **The guarantee has its own page**: `docs/anonymization.md` lists what is
  removed, what stays, the placeholders and the known limits, and the README
  links it, so the promise no longer lives only in the code.
* **The GUI tooltip now says what it does**: "Redacts IP Addresses and Domain
  Names" was less than the toggle actually removes.
* **Tests** (`anonymization_identity_test.go`): the password hidden in the
  snippet without `-anonymize`, the three identity options, a certificate
  subject, the domain's own DN kept, the spaced DN spelling, the prefix bug, the
  log user names, the allow list, the bare name that stays, and idempotence.

## 2026-12-09 — Samba and winbind join the analysis, and the ID gap is checked

* **`samba.txt` was filtered out.** It joins `constants.RelevantFiles()` and the
  default `config.yaml` list, so the supportconfig SMB feature is extracted and
  read instead of being dropped before the analysis.
* **New Samba/winbind section**, ported from the RealmAudit engine and adapted
  to this flat `ReportData` (there is no assessment layer here): `smb.conf` is
  read from `samba.txt` (falling back to `etc.txt`) through `locateConfFile`, so
  "the host has no smb.conf" and "this bundle does not carry the SMB feature"
  stay apart. Workgroup, realm, security and server role are recorded, and
  winbind is rebuilt from `systemd.txt`, `nsswitch.conf` and `pam.txt` instead
  of the single `WinbindService` string the old detector produced. The section
  is nil when the bundle shows neither `smb.conf` nor a winbind stack, so a
  pure SSSD report is unchanged.
* **ID-map checks against the matching SSSD domain**: a realm names exactly
  one domain and matches only it (through `krb5_realm`, or `ad_domain` when the
  realm is inferred), the only AD domain is used when smb.conf names no realm,
  and with no domain identified the section reports `unknown` instead of a
  divergence it cannot prove. `assessment:idmap:backend-divergent`
  (`rid`/`autorid`, or `idmap_ad` where SSSD maps from the SID),
  `assessment:idmap:range-overlap` (the SSSD interval against a Samba range,
  and two Samba ranges against each other, with testparm's `idmap_ad`/
  `idmap_nss` exception), `assessment:idmap:sss-package-missing`
  (`sssd-winbind-idmap` absent while the backend is `sss`),
  `assessment:idmap:sss-backend-without-mapping` and
  `assessment:idmap:rfc2307-without-attrs`.
* **The `*` block is compared at its default interval too.** Samba allocates
  3000000-4000000 for `idmap config *` when smb.conf sets no range, which is the
  state of a stock member server. The section now adds that interval, so an SSSD
  `max_id` that reaches into the window is reported as an overlap instead of
  passing unseen. An explicit range replaces the default, and the added interval
  carries a `(default)` source label so the report never shows a range under
  smb.conf that the file does not contain.
* **An idmap block is found by realm first.** The block that governs the AD
  domain was looked up by workgroup alone, so a site whose `workgroup` differs
  from the DNS domain read as "no backend declared" and answered `unknown`. The
  realm's domain part is tried first, then the workgroup, then the `*` default.
  Pinned by `TestSambaSectionFindsTheIdmapBlockByRealm`.
* **The domain name is the implicit `ad_domain`.** The realm match looked at
  explicit `krb5_realm` and `ad_domain` only, so `[domain/example.test]` with
  nothing but `id_provider = ad` matched no realm and the ID verdict fell to
  `unknown`. With `ad_domain` absent, the section name answers: the AD provider
  takes it as the domain. An explicit `ad_domain` still wins over the label, so a
  section renamed for convenience is not judged against the wrong realm. Pinned
  by `TestSambaSectionUsesTheImplicitAdDomain`.
* **Winbind checks**: `assessment:winbind:dual-resolution` (`sss` and `winbind`
  on one nsswitch database, or `pam_sss` and `pam_winbind` in one stack),
  `assessment:winbind:smbd-without-winbind` (an AD member whose `smbd` has no
  `winbindd` since Samba 4.8) and
  `assessment:winbind:machine-password-rotation` (SSSD and Samba rotate the same
  machine account with no `kerberos method` or SSSD switch aligning them).
* **Error severity is explicit**: the six rules that break identity mapping are
  allowlisted in `errorCapableRules`, so the central policy cannot downgrade
  them to warnings.
* **Anonymization covers the new section**: realm, workgroup, idmap domains and
  overlap strings are scrubbed by the existing `maskString`, because the corpus
  guard compares every anonymized scenario with the identities of its input.
* **The unconditional "Winbind is running" problem is gone.** A running
  winbind is not a defect by itself (smbd needs it since Samba 4.8); the
  section now reports only the configurations that really conflict. The
  `winbind_service` header string is kept, but its old `Active: active` scan in
  `analyzeServices` is gone: the header is filled from the section's structured
  state, so the two cannot disagree.
* **All three renderers**: a TXT block, rows in the HTML table, and the same
  rows in the React table. They show labels ("Domain member", "Range overlap",
  "Not running"), not the identifiers the JSON keeps for tooling.
* **Regression tests**: 15 unit cases in `samba_assessment_test.go` (divergent
  backend, overlapping range, dual resolution, missing module, `idmap_sss` over
  an SSSD domain without algorithmic mapping, `idmap_rfc2307` with no POSIX
  attributes, unsynced machine account, `smbd` without winbind, standalone Samba
  stays silent, pure SSSD host gets no section, no sssd.conf, a realm no SSSD
  domain serves, `etc.txt` fallback, relevant-file list, TXT rendering) plus
  four golden scenarios: `samba-idmap-divergent` pins the divergent backend as
  the only finding in a bundle whose ranges do not overlap,
  `samba-idmap-sss-without-mapping` and `samba-idmap-rfc2307-no-posix` carry the
  two verdicts that only unit tests covered, and `samba-idmap-default-range`
  declares no `* : range`, so the interval Samba allocates on its own is checked
  from the input to the report, the finding text and the graph instead of by a
  unit test alone. Its manual mapping needs `ldap_id_mapping = false`, which
  also raises `log:manual-id-mapping`; the manifest says so.
* **Not imported**: the share/mask/denial model (F2/F3) and the group
  membership model (F1). They need the assessment layer this codebase does not
  have, and stay tracked separately.

## 2026-12-04 — Differential analysis reaches the window

* **`-compare` was CLI-only.** Comparing "before" and "after" a change meant
  leaving the window. The analysis mode selector gained **Compare**: two paths
  (A and B, each with its own Browse), the CLI's archive rules applied to both,
  and a differential view with the two health scores, the delta and the
  RESOLVED / NEW / UNCHANGED groups the terminal prints.
* **One resolution path, not two.** The CLI's local `resolveDir` became
  `resolveComparePath` in `shared.go`, used by both `runCompare` and the new
  `Compare` binding: directory or archive, same messages ("failed to resolve
  A: …"), same cleanup of extracted archives. `runCompare` moved to
  `compare_cli.go`, outside the `cli` build tag, so a test can run the CLI's
  own entry point against the binding.
* **The diff is tested against the CLI, not against expectations written
  twice**: same score delta, same health scores, same key sets in all three
  groups, and identical error strings for a missing side. Anonymization applies
  to both sides (a single unscrubbed side would leak through the comparison).
* **The diff can leave the window**: "Export diff JSON" (`SaveCompareJSON`)
  writes the same `compare_report.json` the CLI writes with `-compare -json`,
  byte for byte — one `buildCompareJSON` for both — and defaults to the CLI's
  own file name. A test compares the two files on the same two supportconfigs.
* **And it reads as it would in the terminal**: "Export diff TXT"
  (`SaveCompareTXT`) writes the exact text `-compare` prints to stdout — one
  `buildCompareText` for both — as `compare_report.txt`; a test compares the
  file with that text byte for byte.

## 2026-12-04 — Raw SSSD log mode reaches the window

* **`-logdir` was CLI-only.** A user holding a directory of SSSD logs had to
  open a terminal; the window only knew supportconfig archives. The analysis
  mode selector now switches between **Supportconfig** (`Analyze`) and **SSSD
  logs** (`AnalyzeLogDir`), and "Browse..." opens the directory picker in the
  latter — the archive file filter cannot select a folder.
* **No second implementation.** `AnalyzeLogDir` resolves the target with the
  CLI's own `collectLogFiles` and scans with `analyzeLogsOnly`, so the two paths
  cannot accept different inputs or disagree about the report; a test compares
  the binding against the CLI functions on the same fixture. Paths the CLI
  refuses (missing, not a log file, no logs in the directory) produce the CLI's
  exact message in the window.
* **The mode survives a restart.** `SessionState` gained `mode`, so a
  restored raw-log analysis reopens with the **SSSD logs** input selected and
  the next Analyze calls `AnalyzeLogDir` instead of offering the archive
  picker. Sessions written before the field existed — or carrying a value this
  build does not know — read back as `supportconfig`, because the mode is a
  preset for the selector: it is never a reason to throw a readable report away.
* **The mode is explicit, not guessed.** A supportconfig archive pasted in
  raw-log mode is refused with "switch the analysis mode to Supportconfig"
  instead of failing later with a message about log files. Only anonymized
  raw-log runs are remembered on disk, like every other run.

## 2026-12-04 — The GUI catches up with the CLI; the anonymizer stops leaking sssd.conf domains

* **The HTML export existed only in the CLI.** `-html` wrote a standalone,
  self-contained report while the GUI could only print the window. The new
  `SaveHTML` binding (button "Export HTML", `Ctrl+H`) writes the same document,
  correlation graph section included.
* **Two real PII leaks, found by a corpus-wide guard.** Domains that appear only
  in `sssd.conf` — the `[domain/<name>]` section headers and the
  `domains = a, b` list — were never redacted: the anonymizer only knew the DNS
  search domain and `ad_domain`. They survived in `sssd_config_snippet`, in
  finding messages ("domain 'example.test'"), in provenance keys
  (`domain/example.test.enumerate`) and in the graph entity values. The
  anonymizer now collects those domains from the raw config before masking.
* **A cancelled export no longer looks like a success.** The frontend compared
  the dialog result against `'cancelled'` while Go returns
  `constants.ErrCancelled` (`"operation cancelled"`), so dismissing a save
  dialog reported "report saved to: operation cancelled".
* **The last analysis survives a restart** (GUI): `SaveLastSession` /
  `LoadLastSession` store it under `<config>/sssd-inspector/last-analysis.json`,
  atomically and `0600` in a `0700` directory. Only anonymized reports are
  written — enforced in Go, not in the UI — and a corrupt or foreign-version
  file is reported instead of being silently ignored.
* **The exported reports carry the correlation graph.** TXT and HTML used to
  drop it entirely; both now print node counts, edge shapes and a bounded list
  of relationships (20 lines, with the omitted count).
* **The graph left the mouse behind**: SVG and PNG download, per-node keyboard
  navigation (Tab, Enter/Space), and a `<details>` text view with the nodes and
  relationships for screen readers and copy-paste.
* **The golden corpus pins the graph.** `expect.yaml` gained
  `graph_node_kinds` and `graph_edge_shapes`, so a rewiring that keeps every
  `rule_id` identical now fails a scenario. `-update-golden=<scenario>`
  regenerates a single manifest, and a manifest that is already correct is not
  rewritten — a second run is a verified no-op.
* **One command for CI**: `make check` (fmt, vet in both build modes, vitest,
  Go tests in both modes, the two CLI smoke tests) and `make race`. CI gained
  `-shuffle=on -count=1`, the missing `npm test` step, and a
  `1.23`/`stable` toolchain matrix with `GOTOOLCHAIN=local` — `go.mod` says
  `1.23` while the CI used `1.26`.
* **New guards with teeth**: every shipped rules document is validated through
  the analysis loader, a `rules.yaml` dropped in a definition root is proven to
  fire end to end, and the whole 48-scenario corpus is anonymized and searched
  for the identity values of its own input. A benchmark measures the heaviest
  scenario; a wall-clock budget would be noise at 0.2 s of corpus.

## 2026-10-06 — The README described a tree that no longer exists; the golden corpus reaches 32/42

* **The README documented the parallel analysis paths after they were deleted.**
  The *Performance Optimizations* section promised `analyzePhase1Parallel` /
  `analyzePhase2Parallel` and `utils_parallel.go`, the architecture tree listed
  `analyzer_parallel.go` and `utils_parallel.go`, and no `.go` file in the
  repository mentions any of them — they went with the unreachable-analysis
  cleanup. The test-suite list advertised "Parallel processing tests" and
  "Benchmark tests" for suites that no longer exist, and the Testing section
  offered a `-bench` command that matches zero benchmarks in the tree. All of
  it is gone; the bullets that remain (regex cache, file cache, scanner pool,
  context cancellation) were re-checked against the code. The docs-freshness
  test guards the frontend documents but never looked at this file, which is
  how the drift survived.
* **The README now documents the golden-scenario corpus it never mentioned:**
  `testdata/scenarios/`, the `TestGoldenScenarios` run, the `-update-golden`
  regeneration flow with its "review the diff, never accept it blindly" rule,
  and the current coverage — 31 hand-authored scenarios pinning 32 of the 42
  rule IDs, the remaining log-content-driven ones left for a follow-up. The
  Contributing section points new tests at the corpus instead of the generic
  "add test cases for edge cases".
* **The stale `kerberos_method` rule is dropped** (`rules/example.yaml` was the
  only place it was still advertised): no code emits it since `provider_method`
  took over, and the remaining duplicate-reporting window is closed by
  `catalogEnumSkip`, so an option flagged once by the catalog check is no longer
  re-flagged by the enum check in the same run.
* **The golden corpus grew from 12 to 31 scenarios** — semantic, structure,
  domain, catalog, idmap, correlate, security, sasl/log and access rules are
  now pinned end-to-end by expectation manifests, making the false-positive
  rate a number the suite prints rather than a feeling.

## 2026-09-30 — Version 0.2.4: /etc/hosts verdicts, sssd.conf section headers, graph colours

* **`/etc/hosts` states are now four, not two.** A supportconfig that never
  collected the file, one that records it missing on the host, and one whose
  content cannot be read as a hosts file used to share a verdict. Only the last
  earns the word *malformed*, and only when not a single entry parsed; a file
  that parses but lacks a loopback line is a configuration gap, reported as a
  warning against a *present* file. Unparsable lines are still named when other
  entries keep the file usable. Parsing uses `net.ParseIP` on the first field, so
  a line starting with a word is not silently counted as an entry.
* **The loopback check compared raw text.** It rejected the expanded IPv6 form
  (`0:0:0:0:0:0:0:1`) and the rest of `127.0.0.0/8`, warning about a loopback
  that was present — the operator was sent to repair a correct file. Now
  `addr.IsLoopback()`, and the issue text asks the question that is actually
  asked.
* **`sssd.conf` section headers are validated against the man-page-derived
  catalog**, warning on an unknown section kind and suggesting near matches.
  The kind is read before `/`, so a user-defined `[domain/example.com]` is not
  reported as unknown.
* **The correlation graph drew its nodes black on a near-black canvas.** The
  React port dropped the `fill` and `stroke` the imperative renderer had set;
  the layout still computed a fill per node and nothing rendered it. SVG
  defaulted to black, invisible against `#1e1e24`, and every existing test
  passed because they check structure rather than presentation.
* **The graph drag crashed in a DOM without SVG geometry.** The null check on
  the element passed while `getScreenCTM` threw, since those are SVG 2 DOM
  methods. Vitest reported the resulting unhandled error with all tests green.
  Guarding the methods degrades the gesture to "no drag" instead.
* **The correlation graph CSS was three overlapping blocks**, each redefining
  the same selectors, so the file said one thing and rendered another. Merged,
  keeping the value the cascade actually applied for every property.
* **The GUI smoke never looked at the graph.** It had a `Correlation Graph`
  marker that passed while the screenshot stopped above the fold. A scene now
  opens the section and scrolls the canvas into view, and a check reads the
  fill of every rendered shape to fail on a black or missing one.
* **Documentation is corrected against the tree** and `docs_freshness_test.go`
  keeps it so: docs describing deleted files as existing, naming a renderer
  the code does not use, or documenting an npm script that is gone now fail the
  build. The checks are in Go because the frontend is browser-only and has no
  `@types/node`.

`constants.AppVersion` is the single literal; `config.yaml`, `README.md` and
`docs/configuration.md` follow it, enforced by `TestCurrentDocsQuoteAppVersion`.

## 2026-09-29 — Definitions Studio crash on a machine with no custom rules

Opening the Studio in the GUI failed with
`null is not an object (evaluating 't.rules.length')`. The cause was a plain
mismatch between the Go type and the JSON it produces: `DefinitionsInventory.Rules`
is tagged `json:"rules"` with no `omitempty`, and `encoding/json` renders a **nil
slice as `null`**, so an installation with no custom rules — the default, and the
most common one — delivered `"rules": null` while the generated model declares
`rules: RuleInfo[]`. `DefinitionInventoryPanel` trusted the type and read
`.length` off it. `Files` had the same hole, as did `RuleTestResult.Outcomes`,
the catalog sources and every report list.

Fixed on both sides, because either alone leaves a trap:

* **Frontend — `utils/payload.ts`.** `listOf(value)` returns an array for
  `null`, `undefined` and anything else, and every array read from a payload
  goes through it (inventory, catalog, editor verdict, dry-run, report, graph).
  The read is made total instead of trusted: the payload crosses a bridge, so it
  is only as good as the Go struct behind it, and the UI must not go down with
  it. It lives outside `api/backend.ts` because tests replace that module
  wholesale, and a pure helper must not vanish with the bridge it protects.
* **Backend — `nonNilSlice` in `definitions_service.go`.** The service owns these
  payloads, so it is where the generated types' promise is kept: slice fields
  tagged without `omitempty` now always leave the boundary non-nil.

Pinned three ways. `TestServicePayloadsNeverMarshalArraysAsNull` marshals every
service payload and fails on any field that comes out as `null` — reverting the
one-line `nonNilSlice` fix makes it report `field "rules" marshals as null`,
which is the bug verbatim. Two React tests render the Studio against an inventory
with null arrays, one of them completely empty. And the GUI smoke gained a third
scene, `studio-empty`, which feeds the built bundle exactly the payload a clean
installation produces; its render-crash detector turns a regression into a hard
failure. Gate green: `gofmt`/`go vet`/`go build`/`go test` on the `sssdinspector`
and `wails` tags, frontend typecheck, build, 72 Vitest tests, smoke 7/7 + 4/4 + 7/7.

## 2026-09-29 — M3 follow-up: docs, an anonymization gap, and a GUI smoke that runs headless

### Documentation
`docs/api.md` had been left behind at M0: it documented `Analyze` and the
exports but none of the seven Definitions Studio bindings, and still described
`TIDArticle.Evidence` as `json:"-"`. Both fixed, plus the `CatalogInfo` fields
the M3 override added. `README.md` now documents the catalog override (precedence
table, the diagnostic-and-fallback rule, the content-keyed cache) and the Studio
in the GUI workflow, including the `Ctrl+1`/`Ctrl+2` view switch.

### Anonymization: a real gap, found by fixing a wrong test
The KB evidence test asserted that a subdomain of the search domain survives
anonymization. It does not — that assertion was wrong: the fixture used
`SearchDomain: "example.com"`, which is the *replacement token*, so the
substitution was a no-op and the "leak" was an artefact. With a realistic
domain, `dc01.corp.example` → `dc01.example.com` and the IP → `XXX.XXX.XXX.XXX`.

Re-testing all three identities properly did surface a genuine gap: the AD
domain is masked as a substring, but a log line naming one of the AD's own hosts
does not contain it (`dc01.corp.example` does not contain `ad.corp.example`), so
a report whose only known identity is `ad_domain` shipped the customer domain
through every DC host name. `parentDomain` now masks the shared parent as well,
and refuses to go below two labels so it cannot mask a bare word. Pinned by
`TestAnonymizationMasksSubdomainsOfEveryRedactedDomain`,
`TestParentDomainOnlyForMultiLabelDomains` and
`TestAnonymizationKeepsTwoLabelAdDomainReadable`.

### GUI smoke without a desktop session
The Wails window needs a desktop session and WebKitGTK, which a headless build
agent does not have, so the GUI was never actually looked at. `frontend/scripts/
gui-smoke.mjs` (`npm run smoke:gui`) loads the **built** `dist/` bundle in
headless Chromium behind a stubbed `window.go` / `window.runtime` bridge, drives
the UI (fill the path, tick *Anonymize PII*, **Analyze**, switch to the Studio,
**Validate**, **Run dry-run**) and asserts the markers a user would look for,
failing on a render crash or a missing bridge, and writing a screenshot per view.

The report it renders is a real one produced by the engine
(`-anonymize -json`), not a hand-written fixture, so it also proves the engine's
output renders in the UI. Both scenes pass 7/7 markers; the screenshots carry
10k+ distinct colours, i.e. real content. The Go ↔ WebKit boundary still needs a
manual pass on a workstation, and the guide says so.


## 2026-09-29 — M3 closing: install a catalog override from the Studio

`InstallCatalog(path, scope)` copies a generated `catalog.json` into a
definitions root, so replacing the catalog no longer means "know the path and
copy the file by hand". The OS chooser (`OpenCatalogFile`) hands it the path.

It reuses the machinery that already exists rather than adding a second way to
write definitions: the document is decoded with `decodeCatalog` — the loader's
own validation — so a file that would be skipped on load is **refused** (nothing
is written, the error names the reason), the write is atomic, and the previous
catalog is kept as `catalog.json.bak`. Because the override cache is keyed by
content, the next analysis picks the new catalog up without restarting.

The Studio's catalog panel gained "Install catalog (user)" and "Install for
system" (the latter needs root, and the service returns the same actionable
hint as the rules editor). After a successful install the panel reloads, so it
cannot keep claiming the release that was in effect before.

`TestInstallCatalogMakesTheOverrideEffective` is the test that matters: after
installing a 9.9.9 catalog, `loadOptionCatalog` must return it — an install
that did not change the effective catalog would be a copy, not a feature.
Refusal, backup and scope errors are covered alongside it, plus five frontend
cases (install per scope, cancelled chooser, refused install, service failure).
70 frontend tests in total.


## 2026-09-29 — M3: the option catalog can be overridden, KB evidence ships, the legacy JavaScript is gone

Three follow-ups from M0–M2, each closing a gap those milestones documented
instead of hiding.

### Catalog override (the M1 scope deviation)
`CatalogInfo` was read-only because the embedded catalog is build-time and no
override precedence existed, so `ImportCatalog` would have been a dead feature.
Now a `catalog.json` dropped in a definitions root overrides the embedded
catalog, with the rules loader's precedence (per-user before per-system) and the
embedded copy as the fallback — a build stays pinned to a release, but a support
engineer on a newer distro can validate against the release the customer runs.

`catalog_resolve.go` owns the resolution and one `decodeCatalog` validates both
layers, so an override can never be accepted for being "close enough". A broken
override (unreadable, malformed, or an empty options map) is a **diagnostic plus
a fallback**, never a half-applied state: validation continues against the
embedded catalog and the report states which release it actually used. Parsed
overrides are cached by content hash, so an edit takes effect on the next
analysis without restarting the GUI. `GetCatalogInfo` now reports `effective`,
`using_override`, `override_paths` and `diagnostics`; `-definitions-info` lists
the override locations and names the catalog in effect; the Studio's catalog
panel shows the same, and the inventory gained a `catalog` kind.

`TestCatalogOverrideChangesValidation` is the test that matters: with an
override that does not know `ldap_uri`, the analysis must start flagging it —
an override that only changes the display would be a lie.

### KB evidence
`TIDArticle.Evidence` was `json:"-"`, so the log lines that made a KB article
match never reached the report and the "Evidence Found" block could not render.
They are ordinary log excerpts and `anonymizeReport` already scrubbed them, so
they now ship (`evidence,omitempty`) and the block is back. The anonymization
test pins **parity** with the other log excerpts rather than inventing a
stronger guarantee: a subdomain of the search domain (`dc01.example.com`)
survives anonymization everywhere in the report today, and narrowing that mask
is a separate, report-wide decision.

### Legacy JavaScript
`config/constants.js`, `config/FrontendConfig.js`, `utils/validators.js`,
`utils/helpers.js`, `components/UIComponents.js` and the browser test-runner are
deleted. What was used moved to `config/ui.ts` (nine strings, the zoom bounds,
the accepted extensions) and `utils/fileValidation.ts`; the drag & drop and
Wails event coverage moved into `App.test.tsx`, which drives the real
components through a backend stub that records the registered callbacks.

Porting `validateFileExtension` surfaced a bug: it took the substring from the
**last** dot and compared it against `['.txz', '.tar.xz']`, so
`supportconfig.tar.xz` reduced to `.xz` and the GUI refused the most common
supportconfig filename its own file dialog offers. It now matches the longest
supported suffix, and an already-extracted supportconfig directory is accepted
because the analysis supports directories.

The porting also surfaced a real UI defect: a progress event arriving after the
analysis promise resolved (Wails can deliver the final 100% tick late) left the
progress panel stuck over a finished report. `useAnalysis` now ignores progress
outside an active run, with a regression test.

### Tests
`catalog_resolve_test.go` (precedence, fallback + diagnostic, empty-catalog
rejection, content-keyed cache, `GetCatalogInfo`, inventory),
`analyzer_config_catalog_e2e_test.go` (an override really changes validation; a
broken override reaches the report), `kb_evidence_test.go` (JSON round trip,
omission when empty, anonymization parity) and 16 new vitest cases — 51 in
total, all green, plus the full Go suite on both build tags.



## 2026-09-29 — Definitions Studio M2: the GUI is React + TypeScript, and the Studio exists

M1 built the service and the CLI surface but left the rules editor with nothing
to talk to. M2 migrates the whole frontend to React 18 + TypeScript and builds
the Definitions Studio on top of the M1 service.

### The migration
`src/main.js` (one 537-line file, imperative DOM, one `innerHTML` template per
report) is now `src/main.tsx` + typed components. The report is no longer a
string of HTML: `ReportView` and its section components (exec summary, system
info, diagnostics, config findings, timeline, KB articles, temporal clusters,
correlation graph) are React elements typed against the **generated Wails
models** (`wailsjs/go/models.ts`), so a field rename in Go breaks the build
instead of rendering `undefined`. Escaping is now a property of the framework
rather than a function that must be remembered. `CorrelationGraph.js` is
untouched and mounted through a ref — it is a self-contained SVG renderer and
rewriting it is not part of this migration. Dead legacy files (`main_old.js`,
`main_original.js`, `style.css`, `app.css`) are gone; the browser test-runner
and the JS utilities it exercises are kept.

Toolchain: React 18.3, Vite 5, TypeScript 5.9 in `strict` mode. `npm run build`
now runs `tsc --noEmit` first, so the Wails build fails on a type error. New
`npm test` (vitest + jsdom + Testing Library): 23 tests over the report view,
the Studio and the bridge guard.

### api/backend.ts
One typed façade over the generated bindings. Components never import
`wailsjs/*` directly, and every call is guarded by `backendAvailable()`: running
`npm run dev` in a plain browser now explains itself instead of throwing a
`TypeError` on `window.go`.

### The Definitions Studio
Second tab (`Ctrl+2`; analysis is `Ctrl+1`), four panels:

- **Discovery inventory** — every search location in loader order with its
  state, rule/article counts, size and a real write probe; the loaded rules with
  their file and line; the skipped inputs. "Open user/system folder" calls
  `OpenDefinitionsRoot`.
- **Rule editor** — load, edit, validate, save, per scope. Changing the scope
  reloads the document so the editor can never show one scope while saving into
  another. A refused save renders the diagnostics and says "refused"; it is
  never reported as a success.
- **Dry-run** — prefilled with the path the analysis view holds; firing rules
  first with the evidence line, silent rules listed too ("my rule did nothing"
  is answerable). A refresh back to the inventory happens on a successful save.
- **Option catalog** — the embedded catalog's provenance (read-only).

A "Schema reference" table in the editor mirrors `rules_engine.go`: the loader is
the authority, and a starter template that is valid by construction.

### New Go surface
`ReadRuleYAML(scope)` (`RuleDocument`): the editor needs the document that is
actually in effect, and a scope without one is the normal state of a fresh
install — `Exists=false` is not an error. Exposed as the seventh Wails binding
and covered by `TestReadRuleYAML*`.

### Known gap found on the way
`TIDArticle.Evidence` is tagged `json:"-"` in `types.go`, so the legacy "Evidence
Found" block in the KB articles section could never render. The React port does
not fake it; shipping that evidence needs a backend decision (it is scrubbed
only in anonymize mode) and is left to a later milestone.



## 2026-09-29 — Definitions Studio M0+M1: definition loading is visible and verifiable

Every data-driven definition (YAML rules, external KB articles) has always been
loaded fail-safe — a bad file is skipped — but silently, from a set of search
paths a user could not discover. That is now impossible: the loader reports
what it skipped, and a new service exposes the search paths, the validation and
a rule dry-run to both the CLI and the GUI.

### M0 — loading diagnostics (never silent)
`Diagnostic{File,Line,Message,Severity}` is attached to every report
(`ReportData.Diagnostics`, `omitempty` so existing consumers keep parsing) and
`ReportData.AddDiagnostics` deduplicates. The rules loader (`loadAnalysisRules`)
and the KB loaders (`loadKBArticlesDiag`, external directories merged by
precedence) return diagnostics with real line numbers (`yaml.Node`,
`jsonErrorLine`) and absolute paths. They reach the user through the
TXT/HTML/JSON reports, a stderr banner (`[!] definitions: file:line: message`)
and the `definitions-warning` GUI event; anonymization scrubs `File`/`Message`.

### M1 — definitions service, CLI surface, Wails bindings
`definitions_service.go` is the single implementation behind both front-ends:
`ListDefinitions` (every candidate path, what is there, whether it is
writable), `ValidateRuleYAML` (`parseRulesDocument` — the loader's own
validator, so the editor cannot disagree with the analysis), `TestRulesAgainst`
(`applyAnalysisRules` on a throwaway report: the real matcher, no side
effects), `SaveRuleYAML` (refuses documents the analysis would skip, atomic
write, keeps `rules.yaml.bak`, only the user/system scopes) and
`GetCatalogInfo`.

Rules parsing now has one validation path shared by the loader, the editor and
the CLI gate. It also catches the mistakes that silently produced **zero**
rules: a missing top-level `rules:` header, another top-level key, a rule
without a name, and duplicate names — within a file and across files.

New CLI flags, registered for BOTH binaries (`definitions_cli.go` dispatches
them through one implementation, so they cannot drift as `-logdir` once did):

| Flag | Behaviour |
|------|-----------|
| `-definitions-info` | prints every definition search path, its contents and writability |
| `-validate-rules` | validates the installed definitions; exits 1 if anything would be skipped |
| `-rules-test <path>` | dry-runs the loaded rules against a supportconfig; exits 2 without a path |

Wails bindings (`app_definitions.go`) expose the same five operations plus
`OpenDefinitionsRoot`, which opens the definitions folder in the file manager;
`frontend/wailsjs` was regenerated with `wails generate module`.

### Tests
`definitions_service_test.go`, `definitions_cli_test.go`,
`app_definitions_test.go` and `definitions_e2e_test.go` (real binaries: exit
codes 0/1/2 of the three flags, on both the CLI and the hybrid binary). M0
added `definitions_diagnostics_test.go` plus `main_test.go` (TestMain isolates
the definition roots from the machine's real ones). The entry-point coverage
guard now drives the three new flags as well.


## 2026-09-29 — evidence contract, severity policy, semantic rules

Follow-up pass from the plan-mode review: three structural weaknesses behind
the recent false positives are fixed, with no new dependencies and the binary
staying standalone and deterministic.

### Ground-truth confidence on every catalog option
`OptionMeta` gains `Confidence` (`api` > `man` > `curated`), derived once from
`Source` by `applyConfidenceTags` at the end of generation. Of the 519 SSSD
2.14.0 options, 481 are API-backed, 37 man-only and 1 curated. `catalog.md`
renders the layer per option (`sssd-ad.conf (api)`); findings carry it as
`confidence`, and unknown-option verdicts cite the full API-backed catalog.

### Central severity policy
`catalogSeverity` in `config_severity.go` caps every non-allowlisted rule at
`SevWarning`, so a weak knowledge layer can never sink the health score on
its own. Pre-existing checks are grandfathered with stable rule IDs
(`structure:*`, `domain:*`, `idmap:*`, `correlate:*`, `log:*`); user YAML
rules (`rule:*`) keep their declared severity. Severity is therefore a table,
not a per-call-site decision.

### Evidence contract
`ConfigFinding` (and `GraphFindingNode`) gain `rule_id`, `confidence` and
`doc_ref`, threaded through `addConfigFindingEx`, the correlation graph, the
HTML template and the Wails `models.ts`. Every finding is now traceable to
the check and documentation that produced it.

### Provider-aware semantic rules
`config_semantics.go` adds three cross-option checks the syntactic catalog
cannot express: `semantic:ldap-uri-without-ldap-provider`,
`semantic:dead-bind-credentials` (evidence redacts the secret as `***`) and
`semantic:dead-ldap-options`. All stay `SevWarning`. The user LDAP
supportconfig from the previous pass still yields exactly its 2 genuine
findings, plus zero semantic noise.

### Tests
9 new tests in `config_semantics_test.go`: per-rule positives and negatives
(including the real LDAP config staying clean), the severity cap, the
evidence contract on catalog findings, and the confidence tags surviving the
embed round-trip.

## 2026-09-28 — fix the provider/* section false positives on a real LDAP domain

A second review of a real supportconfig (SLES 15 SP7, SSSD 2.10.2, `id_provider = ldap`)
surfaced two more false positives, both regressions of the previous pass.

### `ldap_group_*` / `ldap_user_member_of` rejected inside `[domain/NAME]`
The report claimed four options were "only valid in [provider/ad/id],
[provider/ipa/id], [provider/ldap/id]". Those section names come from the API
definitions (`sssd.api.d/*.conf`), which name SSSD's internal configuration
hierarchy — an sssd.conf has no `[provider/...]` section at all. The options
affected are declared *only* by the API files, so the man-page pass never
reached them and their `provider/*` sections were the only ones recorded,
making the family comparison fail. `normalizeAPISection` now maps the API
headers to their real sssd.conf names (`provider/ad/id` -> `domain/ad/id`,
`provider` -> `domain`); no `provider/` section survives generation. The
previously fixed `ldap_uri` had escaped the bug only because the man pages also
declared it.

### `id_provider = files` reported as a fatal CONFIGURATION ERROR
`validateDomainStructure` compared against a hardcoded literal that had drifted
from the documentation and did not contain `files`, so a legitimate
`[domain/files]` section produced a `SevError` finding, a `problems` entry and
a depressed health score. The accepted values now come from the embedded
catalog via `idProviderList`, with `fallbackIdProviders` used only when the
catalog is unavailable; the list can no longer drift from the documentation.

On the reported configuration the findings drop from 7 to 2, and both remaining
ones are genuine: `reconnection_retries` in `[nss]` and `ldap_group_number`,
neither of which is an SSSD option.

### Tests
`TestNormalizeAPISection`, `TestCatalog_LdapGroupOptionsValidInDomainSection`
(the catalog shape plus the end-to-end LDAP configuration),
`TestCatalog_IdProviderFilesIsAccepted` and `TestIdProviderList` (both the
catalog-derived list and the fallback). An earlier version of the
`id_provider` test did not actually guard the fallback path and passed against
the reverted code; extracting `idProviderList` made it testable, and a mutation
check now confirms the test fails when `files` is removed from the fallback.

## 2026-09-28 — catalog section awareness, provenance, false-positive fixes

A user review of a real supportconfig report found that the catalog validator,
although working, produced two false positives out of four findings and never
stated where its knowledge came from. This pass fixes all of it.

### Findings were not attributed to their source
The report asserted *"It is not part of the SSSD option list for this release"*
without ever saying which release, or how many options had been compared —
`grep -rn 'catalog' report.go types.go` returned nothing. Now every catalog
finding ends with `[checked against the SSSD 2.14.0 option catalog: 519
options from 54 documentation sources]`, and the same line is published as
`ReportData.CatalogProvenance` (`catalog_provenance` in JSON) and rendered in
the HTML and text reports, so the audit trail is visible even when no finding
is raised. `OptionMeta.Source` records the exact man page each option came from.

### `config_file_version` reported as unknown (false positive)
It is a real `[sssd]` option, absent from the upstream `sssd.conf.5.xml` of
this release. New curated table `curatedOptions` in `catalog_gen.go` fills such
gaps; entries are tagged `"source": "curated"` so curated knowledge stays
distinguishable from man-page knowledge.

### 88 phantom options in the catalog
`<term>` elements were harvested unconditionally, but a man page is full of
things that are not options: PAM return codes (`pam_auth_err` in pam_sss(8)),
signal names (`sighup` in sssd(8)), LDAP attribute names (`gecos` in the
InfoPipe tables), and the *enumerated values* of an option, which upstream
writes as a nested `<variablelist>` inside the option's own entry
(`always`, `true`, `no_session`, `hybrid`, ...). The consequence was the worst
kind of false negative: a genuine typo like `gecos = x` validated as a known
option, and those names could be offered as "did you mean" suggestions.

Fixed by resolving the sssd.conf section of every `<term>` from the enclosing
DocBook `refsect` id (`docSectionMarkers` / `sectionRefID`, which also maps
`all-section-options` and the responder sections), tracking the
`variablelist` nesting depth (`indexedTerms`), turning nested terms into the
parent option's allowed values, and pruning anything that cannot be placed in a
section. The bare `.B <word>` roff fallback may now only enrich options that
are already known, never invent them. Net effect: 596 → 519 options, 54 → 49
sections, and the man-page enumerations for `pac_check` and
`pam_initgroups_scheme` are now learned automatically instead of being curated.

### Section-blind validation
`OptionMeta.Sections` was generated but never read: a valid option in the wrong
section could not be distinguished from a typo. New check `wrongSectionReason`
emits a `config_section` finding naming the section the option belongs to,
which has a different remediation (move the key, do not rename it).

Provider options are written in `[domain/<name>]`, while the provider man pages
document them per provider, so the comparison is done on the section *family*
(`sectionFamily`): an `sssd.conf` has no `[provider/ad]` section, and whether
`ldap_uri` applies to a given domain depends on its `id_provider`, which the
catalog does not model. Reporting `ldap_uri` or `ad_gpo_access_control` as
invalid inside `[domain/example.com]` would have been a new false positive.

### Regression tests
`config_catalog_test.go` gained the four cases from the reported supportconfig:
`config_file_version` known, `reconnection_retries` still unknown but with
provenance, enumerated values absent from the option list, wrong section
distinguished from typo, plus a full valid AD configuration that must produce
no finding, provenance publication, `sectionFamily` and `wrongSectionReason`.

## 2026-09-28 — /etc/hosts states, embedded KB, offline option catalog

### False "Malformed /etc/hosts" fixed (`conffiles.go`)
- Supportconfig never ships `/etc/hosts` as a standalone file: it is inlined
  into `network.txt`, so the old lookup for a file literally named `hosts`
  always missed and the report claimed the file was malformed.
- `analyzeHosts` now classifies three states (`HostsFileStatus`):
  `HostsOK`, `HostsMissing`, `HostsMalformed`. Only genuinely broken content
  raises a finding; an absent file is reported as "not captured" instead.
- Covered by `conffiles_test.go` / `analyzer_hosts_test.go`.

### Knowledge base embedded in the binary (`kb.go`)
- `kb_articles/*.json` is embedded with `go:embed`; external
  `kb_articles/` next to the binary or in the CWD is still merged on top
  (external entries win on ID collision). The inspector no longer needs the
  data directory to be shipped alongside it.

### Offline sssd.conf option catalog (`-gen-catalog`)
- New maintainer-oriented generator flag `-gen-catalog <dir>` (registered in
  `cli_flags.go`, dispatched from both `main_cli.go` and `main_gui.go`).
- `catalog_gen.go` builds `sssd_catalog/catalog.json` + `catalog.md` from
  `upstream/sssd.api.conf`, `upstream/sssd.api.d/*.conf`, DocBook man pages
  (`upstream/src/man/**/*.xml`) and, as a fallback, compiled roff pages
  (`sssd*.5`, `sssd*.5.gz`). `enrichKnownEnums` fills the value lists that
  upstream only documents as prose.
- `sssd_catalog/catalog.json` (519 options, 49 sections for SSSD 2.14.0) is
  embedded with `go:embed` and committed, together with the readable
  `catalog.md`.
- New `config_catalog.go` validates every `sssd.conf` key against the
  catalog: unknown parameter (with a "did you mean?" suggestion via
  Levenshtein distance), wrong type for bool/int options, and values outside
  the documented enumeration. All three are `SevWarning` — SSSD ignores such
  settings, it does not fail.
- `upstream/` is a git-ignored drop-zone (`upstream/README.md` documents the
  exact files to copy); regenerate with `go run . -gen-catalog upstream`.

### Bug fixes found by the catalog
- `ldap_idmap_min_id` / `ldap_idmap_max_id` are **not** SSSD options: the
  ID-mapping range overlap check never matched a real `sssd.conf`. It now
  reads `ldap_idmap_range_min` / `ldap_idmap_range_max` (with the legacy
  `idmap_range_*` spellings kept as aliases) and treats `range_max` as
  exclusive.
- `ad_gpo_access_control = disabled` is documented in `sssd-ad(5)` but was
  reported as a `CONFIGURATION ERROR`. All three documented modes
  (`disabled`, `permissive`, `enforcing`) are now accepted.

### Regression guards
- `config_catalog_test.go`: embedded catalog integrity, typo suggestion,
  type/enum checks, pure helper coverage.
- `analyzer_config_catalog_e2e_test.go`: end-to-end `analyzeData` run proving
  the findings reach the report warnings (and only the warnings).
- `analyzer_config_checks_test.go` / `analyzer_config_validate_test.go`:
  real option names, adjacent-range acceptance, GPO `disabled`.
- `main_cover_measure_test.go` now runs `-gen-catalog` both ways (success
  from a minimal fixture and a missing source directory).
- `cli_flags_test.go` README cross-check rewritten to capture whole
  backticked cells, so it validates both directions.

---

## 2026-09-25 — Version 0.2.3: single-source version + release packaging

### Version alignment
- `constants.AppVersion` (`0.2.3`) is now the only literal: `analyzer_core.go`
  hardcoded `"0.2.0"` and `config.DefaultAppVersion` duplicated the value.
- The CLI path masked the drift (`shared.go` re-copies the constant onto the
  report), but the GUI path (`app.go` → `analyzeData`, and therefore the
  PDF/TXT/JSON exports) and the config default still carried `0.2.0`.
- `analyzer_core.go` and `config.DefaultAppVersion` now reference
  `constants.AppVersion`; `config.yaml`, `README.md`,
  `docs/configuration.md`, the sample reports (`scA_report.json`,
  `mocksc_report.json`) and the frontend `APP_VERSION`
  (`FrontendConfig.app.version`) quote `0.2.3`.

### Regression guard
- New `version_drift_test.go`: no `AppVersion` string literal outside
  `constants/`, `config.DefaultAppVersion == constants.AppVersion`, and every
  `version:` in `config.yaml`, `README.md` and `docs/configuration.md` must
  match the constant. The drift that shipped in the GUI could not pass it.
- `test_fixture_hygiene_test.go` skips the generated `dist/` directory.

### Release packaging
- New `build_release.sh`: `wails build -platform linux/amd64 -tags webkit2_41
  -ldflags "-w -s" -clean` (output captured with `tee`, `pipefail` so a failed
  build aborts the script), a `-v` smoke test comparing the binary output with
  `constants.AppVersion` (safe headless: `runHybridCLI` returns before
  `launchGUI`), then `dist/sssd-inspector-0.2.3-linux-amd64.tar.gz` containing
  the binary, `kb_articles/` (loaded next to the executable), `LICENSE`,
  `LICENCE.md`, `README.md`, `config.yaml` and `build_instructions.txt`, plus a
  `.sha256` checksum.
- `.gitignore` ignores the generated `dist/`; `build_instructions.txt`
  documents the current command (the old one lacked `-tags webkit2_41`).
- `docs/development.md` Release Process now points at `build_release.sh` and
  uses the `v0.2.3` tag example.

---


## Overview

This document summarizes the comprehensive refactoring and enhancement of the SSSD Inspector project, implementing Senior Go Developer and Senior Frontend Developer best practices while maintaining all existing functionality.

## Completed Improvements

### 1. 📚 Complete Documentation System

**Created comprehensive documentation structure:**
- `docs/README.md` - Project overview and architecture
- `docs/configuration.md` - Detailed configuration guide
- `docs/api.md` - Complete API reference
- `docs/development.md` - Development guide and standards
- `docs/CHANGES.md` - This summary document

**Documentation features:**
- Architecture diagrams and explanations
- API method documentation with examples
- Configuration reference with all options
- Development workflow and coding standards
- Troubleshooting guides

### 2. ⚙️ Configuration Management System

**Implemented flexible YAML-based configuration:**
- `config.yaml` - Main configuration file with all settings
- `config/config.go` - Configuration structures and loading logic
- Support for multiple configuration locations
- Environment variable overrides
- Configuration validation

**Configuration includes:**
- Application metadata and versioning
- Analysis parameters (file sizes, timeouts, buffers)
- GUI settings (window dimensions, colors)
- Anonymization patterns and replacements
- Knowledge base settings
- Logging configuration
- Performance tuning options
- Report generation settings

### 3. 🔧 Constants Management

**Created comprehensive constants system:**
- `constants/constants.go` - All application-wide constants
- Eliminated magic numbers throughout codebase
- Centralized string constants for UI elements
- File pattern definitions
- Error message constants
- Progress message constants

**Benefits:**
- Improved maintainability
- Reduced duplication
- Easier configuration management
- Better testing capabilities

### 4. 📖 GoDoc Documentation

**Added comprehensive GoDoc comments:**
- All exported functions documented
- Struct and type documentation
- Parameter and return value descriptions
- Usage examples and context
- Error handling documentation

**Files enhanced:**
- `app.go` - Complete API method documentation
- `main.go` - Entry point and CLI documentation
- `utils.go` - Utility function documentation
- `config/config.go` - Configuration documentation

### 5. 🛡️ Enhanced Error Handling

**Implemented proper error wrapping:**
- Replaced `fmt.Errorf("%v", err)` with `fmt.Errorf("context: %w", err)`
- Added context to all error messages
- Proper error propagation in call chains
- Structured error types for different scenarios

**Error handling improvements:**
- CLI functions now return errors instead of calling `log.Fatalf`
- Better error context and debugging information
- Consistent error handling patterns
- Graceful degradation where possible

### 6. 🏗️ Clean Code Refactoring

**Refactored utils.go with clean architecture:**
- `FileProcessor` struct for streaming operations
- `SectionExtractor` struct for file section parsing
- `SafeFileReader` struct for small file operations
- `FileFilter` struct for file relevance checking
- Backward compatibility functions for existing code

**Clean code principles applied:**
- Single Responsibility Principle
- Dependency Injection
- Struct-based organization
- Clear separation of concerns
- Comprehensive error handling

### 7. ✅ Testing Compatibility

**Ensured all existing tests pass:**
- Maintained backward compatibility
- Updated function signatures where needed
- Preserved all existing functionality
- Added configuration-aware testing

**Test results:**
```
ok      sssd-inspector  0.013s
?       sssd-inspector/config   [no test files]
?       sssd-inspector/constants        [no test files]
```

## Technical Improvements

### Architecture Enhancements

1. **Modular Design**: Clear separation between configuration, constants, utilities, and application logic
2. **Dependency Management**: Proper package structure with minimal coupling
3. **Configuration-Driven**: Application behavior controlled through YAML configuration
4. **Error Resilience**: Robust error handling with proper context and wrapping

### Code Quality Improvements

1. **Documentation**: Comprehensive GoDoc and markdown documentation
2. **Constants**: Eliminated magic numbers and strings
3. **Type Safety**: Strong typing with proper struct definitions
4. **Error Handling**: Consistent error patterns throughout codebase

### Maintainability Improvements

1. **Configuration**: Externalized all configurable parameters
2. **Documentation**: Complete API and development documentation
3. **Testing**: Maintained test compatibility while improving structure
4. **Standards**: Applied Go best practices and clean code principles

## Configuration Example

```yaml
app:
  name: "SSSD Inspector"
  version: "0.2.3"

analysis:
  max_file_size: "100MB"
  buffer_size: "64KB"
  timeout: "30m"

gui:
  window:
    width: 1024
    height: 768
    title: "SSSD Inspector"

anonymization:
  enabled: true
  patterns:
    ip_v4: '\b(?:[0-9]{1,3}\.){3}[0-9]{1,3}\b'
  replacements:
    ip_v4: "XXX.XXX.XXX.XXX"
```

## API Documentation Example

```go
// Analyze handles the secure extraction, routing, and cleanup of the target logs.
// This is the main analysis method that orchestrates the entire diagnostic process.
//
// Parameters:
//   - targetPath: Path to the supportconfig directory or archive file
//   - anonymize: Whether to redact PII (Personally Identifiable Information) from the report
//
// Returns:
//   - ReportData: Comprehensive analysis results
//   - error: Any error that occurred during the analysis process
func (a *App) Analyze(targetPath string, anonymize bool) (ReportData, error)
```

## Usage Examples

### CLI Usage
```bash
# Basic analysis
./sssd-inspector /path/to/supportconfig.txz

# With anonymization
./sssd-inspector -anonymize /path/to/supportconfig.txz

# Generate specific formats
./sssd-inspector -txt -html /path/to/supportconfig.txz
```

### Configuration Override
```bash
# Override configuration location
SSSD_INSPECTOR_CONFIG=/custom/path/config.yaml ./sssd-inspector

# Override specific settings
SSSD_INSPECTOR_LOG_LEVEL=debug ./sssd-inspector
```

## Benefits Achieved

### For Developers
- **Easier Maintenance**: Clear structure and comprehensive documentation
- **Better Testing**: Modular design enables focused testing
- **Configuration Flexibility**: Externalized configuration for different environments
- **Code Standards**: Consistent patterns and best practices

### For Users
- **Customizable Behavior**: Configuration file controls all aspects
- **Better Error Messages**: Clear, actionable error information
- **Documentation**: Complete guides for usage and troubleshooting
- **Stability**: Robust error handling and graceful degradation

### For Operations
- **Deployment**: Configuration-driven deployment
- **Monitoring**: Structured logging and error reporting
- **Maintenance**: Clear documentation and modular design
- **Scaling**: Performance tuning through configuration

## Future Enhancements Enabled

The refactored architecture enables several future improvements:

1. **Plugin System**: Modular design supports plugin architecture
2. **Configuration Templates**: Environment-specific configurations
3. **Advanced Logging**: Structured logging with configurable levels
4. **Performance Monitoring**: Built-in performance metrics
5. **API Extensions**: Clean API structure for future enhancements

## Validation

✅ **All Tests Pass**: Existing functionality preserved  
✅ **Build Success**: Project compiles without errors  
✅ **Configuration Loading**: YAML configuration works correctly  
✅ **CLI Functionality**: Command-line interface operates properly  
✅ **Documentation Complete**: Comprehensive docs created  
✅ **Code Standards**: Go best practices applied  

## Conclusion

This refactoring successfully transformed the SSSD Inspector project into a well-structured, documented, and maintainable codebase while preserving all existing functionality. The implementation follows Senior Go Developer and Senior Frontend Developer best practices, providing a solid foundation for future development and maintenance.

The project now features:
- Professional documentation system
- Flexible configuration management
- Clean, maintainable code architecture
- Robust error handling
- Comprehensive testing compatibility
- Developer-friendly standards and guidelines

All improvements were implemented without removing any existing functionality, ensuring backward compatibility while significantly enhancing code quality and maintainability.

---

## 2026-09-18 — Regression test net + PII-leak fix (unreleased work)

### Regression guard for the CLI flag surface (the `-logdir` lesson)
- The CLI flag set lived in two duplicated `main()` functions (`main_cli.go`,
  `main_gui.go`); a previous `-logdir` feature was silently lost in a merge.
- All flags now come from a single registry: `registerCLIFlags()` in
  `cli_flags.go` (tag-free, shared by both binaries; `-compare` stays
  CLI-only by construction).
- `cli_flags_test.go` locks: (1) a hardcoded flag contract (`v, analyze,
  txt, html, json, anonymize, compare`), (2) every flag shown in `-h`
  usage, (3) a two-way lock between the registry and the README.md Options
  table. Deleting or silently adding a user-visible flag now fails the suite.
- `integration_test.go` is GUI-only: added `//go:build !cli` so
  `go test -tags cli ./...` builds and runs (it previously failed), enabling
  the CLI regression matrix.
- New CI workflow `.github/workflows/ci.yml`: gofmt, `go vet` in both
  build modes, both binary builds, `go test` default + `-tags cli`, `-race`
  in both modes, and a CLI smoke test on the built binary.

### Coverage of previously untested areas (71.6% -> 82.5% statements)
- `runCLI` end-to-end (`shared_cli_test.go`, `shared_cli_modes_test.go`):
  dir + tar.xz input, txt/html/json generation, stdout contract, PII
  redaction, missing-path error, no-output mode.
- Archive extraction (`loaders_test.go`): real `.tar.xz` built in-test,
  relevant-files-only contract, invalid archive error, path-traversal flattening.
- Parallel phases (`analyzer_parallel_test.go`): equivalence and
  repeatability of `analyzePhase1/2Parallel` vs the sequential phases.
- Correlation engine (`analyzer_correlate_test.go`,
  `analyzer_correlate_checks_test.go`): helper tables + the four
  contradiction checks with no-false-positive anchors.
- `analyzeKerberosAndKeytab` (`analyzer_auth_keytab*.go`), FileFilter +
  context scanning (`utils_filter_test.go`), caches
  (`cache_test.go`), plus `findingKeys`/`categoryFor`/`chainable`
  (`analyzer_extras_test.go`).

### Entry-point coverage and remaining test gaps closed
- `main()` cannot be called from a unit test (it ends in `os.Exit`), so the
  decidable logic of both binaries moved into unit-testable functions and the
  entry points are now guarded at process level:
  - `runCLIEntry` / `dispatchCLI` (`main_cli_entry_test.go`, `//go:build cli`):
    dispatch order (`-v` → `-compare` → `-analyze` → positional), exit codes
    (0/1/2), usage output, trailing-format-flag rescan and the
    default-both-formats behaviour.
  - `runHybridCLI` / `launchGUI` split (`main_gui_entry_test.go`): the hybrid
    binary must handle a path without ever starting the GUI, plus the
    CLI-only `-compare` rejection.
  - `main_coverage_test.go`: builds the real `cli` and hybrid binaries and runs
    them (`-v`, `-h`, unknown flag, `-analyze`, positional path, `-compare`),
    asserting exit codes and output. This is what covers `main()` itself and
    protects against turning an `os.Exit(1)` into a `log.Fatalf`.
- GUI export paths are now testable through dialog seams
  (`openFileDialogFn` / `saveFileDialogFn` in `app.go`):
  `OpenFileBrowser`, `SavePDF` (base64 data-URL decode), `SaveJSON`, `SaveTXT`,
  cancellation semantics (`ErrCancelled`), dialog errors and write errors
  (`app_export_test.go`, `//go:build !cli`), plus the Wails `startup` hook.
- Remaining zero-coverage code is only the parts that require a display server:
  `launchGUI()` and the `main()` statements that call it.
- `README.md`: Author section now states that the code was developed with the
  help of AI assistants, and the Testing section documents the new
  entry-point/process-level tests and both regression guards.

### PII fix found by the new tests
- `TestRunCLI_AnonymizeRedacts` exposed a real leak: with `-anonymize`, the
  top-level `/ad_domain` and `/hostname` fields and the graph entity IDs
  still carried raw PII; the uppercased AD-domain variant leaked into the
  sssd.conf snippet and the correlation messages.
- `anonymizeReport` (analyzer_core.go) now: snapshots the originals before
  overwriting, masks `ad_domain`/hostname case variants inside every
  embedding field, replaces the top-level fields with placeholders, and
  re-keys graph entity IDs from the scrubbed values (rewriting edge
  endpoints and collapsing duplicates).

---

## 2026-09-23 — Raw SSSD log mode restored (`-logdir`)

### The feature
- `-logdir <path>` analyses raw SSSD logs without any supportconfig: a
  directory of `*.log` files (rotated `*.log.N` / `*.log-<date>` included) or
  a single log file, e.g. `/var/log/sssd`.
- The flag was originally added in `9f2d01e` and silently lost during a
  repository restructure (duplicated flag surface in two `main()` functions).
  It is now registered in the shared `cli_flags.go` registry, so it exists on
  BOTH binaries and is pinned by the flag contract test + the README lock.
- Dispatch order (pinned by tests): `Version -> Compare -> LogDir -> Analyze ->
  positional`. `-logdir` is handled by the hybrid dispatcher too, so it can
  never fall through to `launchGUI()` (headless guard).
- Same engines as supportconfig mode: single-pass scan, timeline, temporal
  clusters, KB suggestions (the historical version passed a nil KB list,
  disabling all KB features), root-cause sequence correlation, executive
  summary and correlation graph.
- Fields that only a supportconfig can provide are reported as
  `N/A (raw log mode)` (`constants.RawLogModeNA`); supportconfig-only findings
  ("sssd.conf not found", "sssd.service not running", "No Kerberos Keytab")
  are never emitted.
- Report output reuses `writeReports` (extracted from `runCLI`), so both modes
  write `<basename>_report.{txt,html,json}`; like `-analyze`, only explicitly
  requested formats are written.

### Anonymization hardening (found while building the mode)
- Without an `sssd.conf` there is no parsed domain/realm/hostname, so raw-log
  mode HARVESTS them from the log lines themselves (`Domain [...]`,
  `[domain/...]`, `realm=`, principals, `ldap://` URIs, syslog `prog[pid]`
  prefixes) and seeds both the report fields and a new `extraTokens` parameter
  of `anonymizeReport` — otherwise `-anonymize` would have been a silent no-op
  (the same failure class as the Hostname-less supportconfig leak fixed in
  `208a05d`).
- New `isRedactableToken` guard: the N/A marker and the unknown-value markers
  (`""`, `None`, `Not configured`, `Unknown`) can never be used as redaction
  tokens — replacing them would corrupt every field carrying them and would
  turn graph nodes into `redacted-host` without anything being redacted.
  Applied across `maskString`, the top-level field overwrites and the graph
  entity/replacement guards (`analysis_graph.go` included).
- Harvest anti-corruption rules: explicit domain markers allow single labels,
  anything else must contain a dot (keeps `[be[ldap_id]]`-style service names
  out of the domain list); `looksLikeRealm` rejects `realm=supports`-style
  captures; the syslog host must be followed by `prog[pid]:`; a shared
  blacklist drops `root`/`kernel`/generic words. Host tokens are applied BEFORE
  domain tokens so `dc01.example.test` collapses whole instead of leaving the
  `dc01` label behind.
- `finalizeReport` now holds the graph+anonymize closing steps, shared by
  `analyzeData` and `analyzeLogsOnly`, so the PII-critical tail has exactly one
  implementation. (Dedup/executive summary stay inline: the supportconfig
  `debug_level` hint is appended after the summary and moving it would change
  existing health scores.)
- `constants.SupportconfigLogFiles()` replaces the four duplicated
  `[]string{"sssd.txt", "messages", "messages.txt"}` literals
  (`analyzer_logs.go`, `analyzer_singlepass.go`, `analyzer_auth.go`, `kb.go`),
  and `performSinglePassScanOnFiles` parameterises the single-pass scanner so
  raw-log mode reuses it while the supportconfig path keeps its exact file set.

### Tests added
- `logdir_test.go`: file-selection table (`*.log` + rotations; not `.gz`, not
  supportconfig names), `collectLogFiles` paths (dir / single file / missing /
  empty / non-log), harvesting (identity values found + false positives
  rejected), `analyzeLogsOnly` (errors detected, NO supportconfig-only
  findings, N/A markers, seeded identity fields, summary/clusters/graph),
  anonymization (zero raw PII in JSON, N/A markers survive, raw values kept
  without `-anonymize`), `runLogDirAnalyze` end-to-end for all three formats,
  and the bidirectional isolation guard (`analyzeData` ignores `*.log`).
- `main_cli_entry_test.go`: dispatch precedence (`-logdir` beats `-analyze`),
  missing path -> exit 1, end-to-end JSON.
- `main_gui_entry_test.go`: `-logdir` is handled (never reaches `launchGUI()`)
  and keeps the same precedence as the CLI binary.
- `main_cover_measure_test.go`: `-logdir` success + failure runs in both
  binaries, keeping the `dispatchCLI`/`runHybridCLI` coverage thresholds honest.
- `cli_flags_test.go`: `FlagLogDir` added to the hardcoded flag contract (this
  test failed first, before the README/docs were updated — exactly as designed).
- CI: smoke step builds raw logs, runs `-logdir -json -anonymize`, asserts the
  error is found, the domain is redacted, and `-h` advertises the flag.

---

## 2026-09-23 — Test-data hygiene: no real domains or hostnames

### The problem
- Test fixtures, test comments, CI smoke data and the `-logdir` documentation
  contained real-world values taken from an analysed environment: a real
  third-party company domain, internal hostnames taken from web/prod machines,
  a private IP address and an employer domain used as test data. Tests must
  only ever use reserved/generic names — so none of those literals is repeated
  here either (the ban list in the guard test is where they are named).

### The fix
- All occurrences replaced with reserved values: domain `example.test`
  (RFC 6761 `.test`, and deliberately NOT `example.com` so the redaction tests
  can still observe the placeholder), hostnames `testhost01`/`testhost02`, IP
  `192.0.2.10` (RFC 5737 TEST-NET-1), realm `EXAMPLE.TEST`.
- `anonymize_sources_intra_test.go` renamed to
  `anonymize_sources_domain_test.go` (the name itself carried the domain).
- New guard `test_fixture_hygiene_test.go` walks `*.go`, `*.md` and the CI
  workflows, strips the legitimate knowledge-base documentation URLs, and
  fails when any banned real value appears. The ban list is assembled from
  string parts so the guard does not trip on itself, and grows whenever a new
  real value is discovered.
- Left untouched on purpose: the knowledge-base article URLs (product
  documentation) and the author identification in `wails.json`/`config.yaml`.
