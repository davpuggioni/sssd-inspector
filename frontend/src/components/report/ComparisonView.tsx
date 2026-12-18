// ComparisonView — the -compare report: two analyses and the delta between them.
//
// The CLI prints this as a text diff (RESOLVED / NEW / UNCHANGED). The window
// keeps the same three groups and the same keys — `category||message||finding_id`
// for a finding, `cluster||description` for a temporal cluster — but splits the
// key so the category reads as a label and the finding ID stays visible.
import type { ComparisonState } from '../../hooks/useAnalysis';
import type { ConfigFinding } from '../../api/backend';
import { severityLabel } from '../../api/backend';
import { listOf } from '../../utils/payload';
import { Section } from '../common/Section';
import { CopyCommandButton } from './CopyCommandButton';

// The three buckets, in the order the CLI's text report prints them.
const GROUPS = [
  { tone: 'resolved', title: 'Resolved (present in A, absent in B)' },
  { tone: 'new', title: 'New (present in B, absent in A)' },
  { tone: 'common', title: 'Unchanged (present in both)' },
] as const;

type GroupTone = (typeof GROUPS)[number]['tone'];

interface ParsedEntry {
  raw: string;
  order: number;
  category: string;
  text: string;
  findingId: string;
  finding?: ConfigFinding;
}

function findingCompareKey(finding: ConfigFinding): string {
  return `${finding.category ?? ''}||${finding.message ?? ''}||${finding.finding_id ?? ''}`;
}

function parseEntry(entry: string, order: number, findings: ConfigFinding[]): ParsedEntry {
  const parts = entry.split('||');
  const category = parts[0] ?? '';
  const findingId = parts.length > 2 ? parts[parts.length - 1] : '';
  const text = (findingId ? parts.slice(1, -1) : parts.slice(1)).join('||');

  let finding = category === 'cluster'
    ? undefined
    : findings.find((candidate) => findingCompareKey(candidate) === entry);
  if (!finding && category !== 'cluster') {
    // Older payloads may omit finding_id from the key; fall back to the
    // category and message the reader sees.
    finding = findings.find((candidate) => candidate.category === category && candidate.message === text);
  }
  return { raw: entry, order, category, text, findingId, finding };
}

function parseEntries(entries: string[], findings: ConfigFinding[], sortByUrgency: boolean): ParsedEntry[] {
  const parsed = entries.map((entry, order) => parseEntry(entry, order, findings));
  if (!sortByUrgency) {
    return parsed;
  }
  return [...parsed].sort((a, b) => {
    if (a.finding && !b.finding) return -1;
    if (!a.finding && b.finding) return 1;
    if (a.finding && b.finding) {
      const severityDelta = (b.finding.severity ?? 0) - (a.finding.severity ?? 0);
      if (severityDelta !== 0) return severityDelta;
      const priorityDelta = (b.finding.priority ?? 0) - (a.finding.priority ?? 0);
      if (priorityDelta !== 0) return priorityDelta;
    }
    return a.order - b.order;
  });
}

function NewFindingDetails({ finding }: { finding: ConfigFinding }) {
  const severity = severityLabel(finding.severity);
  const firstCommand = finding.next_steps?.[0]?.command ?? '';
  return (
    <div className="comparison-entry-details">
      <span className={`comparison-severity comparison-severity-${severity}`}>
        Severity: {severity}
      </span>
      {typeof finding.priority === 'number' ? (
        <span className="comparison-priority">Priority: {finding.priority}</span>
      ) : null}
      {firstCommand ? (
        <div className="comparison-first-command">
          <span className="comparison-first-command-label">First command:</span>{' '}
          <code>{firstCommand}</code>
          <CopyCommandButton command={firstCommand} />
        </div>
      ) : null}
    </div>
  );
}

function EntryList({
  entries,
  findings = [],
  showFindingDetails = false,
  sortByUrgency = false,
}: {
  entries: string[];
  findings?: ConfigFinding[];
  showFindingDetails?: boolean;
  sortByUrgency?: boolean;
}) {
  if (entries.length === 0) {
    return <p className="comparison-empty">None.</p>;
  }
  const parsed = parseEntries(entries, findings, sortByUrgency);
  return (
    <ul className="comparison-list">
      {parsed.map((entry) => (
        <li key={entry.raw}>
          <div className="comparison-entry-line">
            <span className="comparison-category">{entry.category}</span>
            <span>{entry.text}</span>
            {entry.findingId ? <code className="comparison-id">{entry.findingId}</code> : null}
          </div>
          {showFindingDetails && entry.finding ? <NewFindingDetails finding={entry.finding} /> : null}
        </li>
      ))}
    </ul>
  );
}

export function ComparisonView({ comparison }: { comparison: ComparisonState }) {
  const { report, pathA, pathB } = comparison;
  const onlyInA = listOf(report.only_in_a);
  const onlyInB = listOf(report.only_in_b);
  const common = listOf(report.common);
  const findingsB = listOf(report.b?.config_findings);
  const entries: Record<GroupTone, string[]> = { resolved: onlyInA, new: onlyInB, common };
  const scoreA = report.a.summary.health_score;
  const scoreB = report.b.summary.health_score;
  const delta = report.score_delta;

  return (
    <>
      <h1>Comparison Report</h1>

      <div className="report-meta">
        <strong className="comparison-path-label">Supportconfig A:</strong> {pathA}
        <br />
        <strong className="comparison-path-label">Supportconfig B:</strong> {pathB}
      </div>

      <div className="comparison-scores">
        <div className="comparison-score">
          <span className="comparison-label">Health score A</span>
          <span className="comparison-value">{scoreA}/100</span>
        </div>
        <div className="comparison-score">
          <span className="comparison-label">Health score B</span>
          <span className="comparison-value">{scoreB}/100</span>
        </div>
        <div className={`comparison-score comparison-delta ${delta >= 0 ? 'improved' : 'worsened'}`}>
          <span className="comparison-label">Score delta (B − A)</span>
          <span className="comparison-value">{delta > 0 ? `+${delta}` : delta}</span>
        </div>
      </div>

      <p className="comparison-summary">
        {common.length} unchanged · {onlyInA.length} resolved · {onlyInB.length} new
      </p>

      {GROUPS.map((group) => (
        <Section
          key={group.tone}
          title={group.title}
          count={entries[group.tone].length}
          className={`comparison-section comparison-${group.tone}`}
        >
          <EntryList
            entries={entries[group.tone]}
            findings={group.tone === 'new' ? findingsB : []}
            showFindingDetails={group.tone === 'new'}
            sortByUrgency={group.tone === 'new'}
          />
        </Section>
      ))}
    </>
  );
}

export default ComparisonView;
