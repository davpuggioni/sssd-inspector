// ConfigFindingsList.test.tsx — the provenance line of a configuration finding
// names the man page, and the version of the documentation behind it. The
// version travels with the finding because the same man page a year later says
// something else: without it a reader cannot tell an option that does not exist
// from one that is newer than the catalog the binary carries.
import { describe, expect, it } from 'vitest';
import { render, screen } from '@testing-library/react';
import { ConfigFindingsList, docLabel } from '../components/report/ConfigFindingsList';
import type { ConfigFinding } from '../api/backend';

function finding(overrides: Partial<ConfigFinding> = {}): ConfigFinding {
  return {
    severity: 2,
    category: 'access',
    message: 'a finding',
    source_path: 'sssd.conf',
    source_key: 'domain/example.test.ldap_access_filter',
    source_line: 10,
    evidence: '',
    rule_id: 'access:ldap-filter-ignored',
    confidence: 'heuristic',
    doc_ref: 'sssd-ldap(5)',
    doc_version: '2.14.0 (2026-09-29)',
    ...overrides,
  } as ConfigFinding;
}

describe('ConfigFindingsList — documentation provenance', () => {
  it('shows the man page and the documentation version', () => {
    render(<ConfigFindingsList findings={[finding()]} />);
    expect(screen.getByText(/Doc: sssd-ldap\(5\) · SSSD 2\.14\.0 \(2026-09-29\)/)).toBeInTheDocument();
  });

  it('prints no Doc field when the finding carries no documentation', () => {
    const { container } = render(<ConfigFindingsList findings={[finding({ doc_ref: '', doc_version: '' })]} />);
    expect(container.querySelector('.finding-meta')?.textContent).not.toContain('Doc:');
  });

  it('builds the label for every combination', () => {
    expect(docLabel('sssd-ldap(5)', '2.14.0')).toBe('sssd-ldap(5) · SSSD 2.14.0');
    expect(docLabel('sssd-ldap(5)', '')).toBe('sssd-ldap(5)');
    expect(docLabel('', '2.14.0')).toBe('SSSD 2.14.0');
    expect(docLabel(undefined, undefined)).toBe('');
  });
});

describe('ConfigFindingsList — triage fields', () => {
  it('shows the finding id, the priority and the next steps with their expected output', () => {
    render(
      <ConfigFindingsList
        findings={[
          finding({
            finding_id: '0123456789abcdef',
            priority: 84,
            next_steps: [
              {
                title: 'Show the owner of sssd.conf',
                command: "stat -c '%U:%G %a %n' /etc/sssd/sssd.conf",
                risk: 'read-only',
                expected: 'root:root with 600, or root:sssd with 640',
              },
            ],
          }),
        ]}
      />,
    );

    expect(screen.getByText('0123456789abcdef').closest('.finding-id')).not.toBeNull();
    expect(screen.getByText('0123456789abcdef').closest('.finding')?.id).toBe('finding-0123456789abcdef');
    expect(screen.getByText(/Priority: 84/)).toBeInTheDocument();
    expect(screen.getByText('Next steps')).toBeInTheDocument();
    expect(screen.getByText(/Expected: root:root with 600, or root:sssd with 640/)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /copy command/i })).toBeInTheDocument();
  });
});
