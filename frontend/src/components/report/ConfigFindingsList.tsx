// ConfigFindingsList — structured, provenance-aware configuration findings.
//
// Each entry keeps the evidence trail the Go validator produced: source file,
// key and line, so a reviewer can jump to the exact sssd.conf line.
import type { ConfigFinding } from '../../api/backend';
import { severityLabel } from '../../api/backend';
import { findingAnchorId } from '../../utils/findingAnchor';
import { CopyCommandButton } from './CopyCommandButton';

export interface ConfigFindingsListProps {
  findings: ConfigFinding[];
}

// docLabel names the man page and the documentation version the finding was
// judged by: "sssd-ldap(5) · SSSD 2.14.0 (2026-09-29)". The same man page a year
// later says something else, so the page alone cannot answer "newer option or
// typo?". An empty string means the finding carries no documentation at all, and
// no Doc field is printed.
export function docLabel(docRef?: string, docVersion?: string): string {
  const ref = docRef?.trim() ?? '';
  const version = docVersion?.trim() ?? '';
  if (ref && version) return `${ref} · SSSD ${version}`;
  if (ref) return ref;
  if (version) return `SSSD ${version}`;
  return '';
}

export function ConfigFindingsList({ findings }: ConfigFindingsListProps) {
  return (
    <>
      {findings.map((finding, index) => {
        const cls = severityLabel(finding.severity);
        const line = finding.source_line && finding.source_line > 0 ? finding.source_line : 'n/a';
        const doc = docLabel(finding.doc_ref, finding.doc_version);
        const anchorId = finding.finding_id ? findingAnchorId(finding.finding_id) : undefined;
        return (
          <div id={anchorId} className={`finding ${cls}`} key={`${finding.source_path}-${finding.source_key}-${index}`}>
            <div className="headline">{finding.message}</div>
            <div className="finding-meta">
              Source: {finding.source_path} | Key: {finding.source_key} | Line: {line}
              {finding.priority ? <> | Priority: {finding.priority}</> : null}
              {finding.finding_id ? <span className="finding-id"> | ID: <code>{finding.finding_id}</code></span> : null}
              {doc ? <> | Doc: {doc}</> : null}
              {finding.evidence ? (<><br />Evidence: {finding.evidence}</>) : null}
            </div>
            {finding.next_steps?.length ? (
              <div className="finding-actions">
                <div className="finding-actions-title">Next steps</div>
                <ol>
                  {finding.next_steps.map((step, stepIndex) => (
                    <li key={`${index}-${stepIndex}-${step.command}`}>
                      {step.title}: <code>{step.command}</code>
                      <CopyCommandButton command={step.command} /> ({step.risk})
                      {step.expected ? <div className="ad-meta">Expected: {step.expected}</div> : null}
                    </li>
                  ))}
                </ol>
              </div>
            ) : null}
          </div>
        );
      })}
    </>
  );
}

export default ConfigFindingsList;
