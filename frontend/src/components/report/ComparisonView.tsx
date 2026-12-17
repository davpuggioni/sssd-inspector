// ComparisonView — the -compare report: two analyses and the delta between them.
//
// The CLI prints this as a text diff (RESOLVED / NEW / UNCHANGED). The window
// keeps the same three groups and the same keys — `category||message||finding_id`
// for a finding, `cluster||description` for a temporal cluster — but splits the
// key so the category reads as a label and the finding ID stays visible.
import type { ComparisonState } from '../../hooks/useAnalysis';
import { listOf } from '../../utils/payload';
import { Section } from '../common/Section';

// The three buckets, in the order the CLI's text report prints them.
const GROUPS = [
  { tone: 'resolved', title: 'Resolved (present in A, absent in B)' },
  { tone: 'new', title: 'New (present in B, absent in A)' },
  { tone: 'common', title: 'Unchanged (present in both)' },
] as const;

type GroupTone = (typeof GROUPS)[number]['tone'];

// Every key is built by the Go side as "<category>||<text>" or
// "<category>||<text>||<finding_id>". Older payloads without the ID still
// split at the first separator.
function Entry({ entry }: { entry: string }) {
  const parts = entry.split('||');
  const category = parts[0] ?? '';
  const findingId = parts.length > 2 ? parts[parts.length - 1] : '';
  const text = (findingId ? parts.slice(1, -1) : parts.slice(1)).join('||');
  return (
    <li>
      <span className="comparison-category">{category}</span>
      <span>{text}</span>
      {findingId ? <code className="comparison-id">{findingId}</code> : null}
    </li>
  );
}

function EntryList({ entries }: { entries: string[] }) {
  if (entries.length === 0) {
    return <p className="comparison-empty">None.</p>;
  }
  return (
    <ul className="comparison-list">
      {entries.map((entry) => (
        <Entry key={entry} entry={entry} />
      ))}
    </ul>
  );
}

export function ComparisonView({ comparison }: { comparison: ComparisonState }) {
  const { report, pathA, pathB } = comparison;
  const onlyInA = listOf(report.only_in_a);
  const onlyInB = listOf(report.only_in_b);
  const common = listOf(report.common);
  const entries: Record<GroupTone, string[]> = { resolved: onlyInA, new: onlyInB, common };
  const scoreA = report.a.summary.health_score;
  const scoreB = report.b.summary.health_score;
  const delta = report.score_delta;

  return (
    <>
      <h1>Comparison Report</h1>

      <div className="report-meta">
        <strong>Supportconfig A:</strong> {pathA}
        <br />
        <strong>Supportconfig B:</strong> {pathB}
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
          <EntryList entries={entries[group.tone]} />
        </Section>
      ))}
    </>
  );
}

export default ComparisonView;
