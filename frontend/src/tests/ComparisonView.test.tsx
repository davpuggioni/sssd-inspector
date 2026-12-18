// ComparisonView.test.tsx — the New group must give a technician enough
// context to start: severity, priority and the first next-step command.
import { describe, expect, it } from 'vitest';
import { render, screen, within } from '@testing-library/react';
import { ComparisonView } from '../components/report/ComparisonView';
import type { ComparisonState } from '../hooks/useAnalysis';
import { makeComparison, makeReport } from './helpers';

function newFinding(overrides: Record<string, unknown> = {}) {
  const base = makeReport().config_findings?.[0] ?? {
    severity: 1,
    category: 'access',
    message: 'finding',
    source_path: 'sssd.conf',
    source_key: 'key',
    source_line: 1,
    evidence: '',
    rule_id: '',
    confidence: '',
    priority: 0,
  };
  return {
    ...base,
    severity: 1,
    category: 'dns',
    message: 'New high-priority issue',
    finding_id: '1111222233334444',
    priority: 70,
    next_steps: [{ title: 'Check DNS', command: 'resolvectl status', risk: 'read-only', expected: 'DNS servers' }],
    ...overrides,
  };
}

function comparisonWithNewFindings(findings: unknown[], onlyInB: string[]): ComparisonState {
  return {
    report: makeComparison({
      b: makeReport({ config_findings: findings as never }),
      only_in_b: onlyInB,
    }),
    pathA: '/tmp/a.txz',
    pathB: '/tmp/b.txz',
  };
}

describe('ComparisonView — new findings detail', () => {
  it('shows severity, priority and first command for a new finding', () => {
    const finding = newFinding();
    render(<ComparisonView comparison={comparisonWithNewFindings(
      [finding],
      ['dns||New high-priority issue||1111222233334444'],
    )} />);

    expect(screen.getByText('Severity: error')).toBeInTheDocument();
    expect(screen.getByText('Priority: 70')).toBeInTheDocument();
    expect(screen.getByText('First command:')).toBeInTheDocument();
    expect(screen.getByText('resolvectl status')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /copy command: resolvectl status/i })).toBeInTheDocument();
  });

  it('orders new findings by severity and priority so the worst comes first', () => {
    const low = newFinding({
      severity: 0,
      message: 'Low priority issue',
      finding_id: '0000000000000001',
      priority: 10,
      next_steps: [{ title: 'Low', command: 'true', risk: 'read-only' }],
    });
    const critical = newFinding({
      severity: 2,
      message: 'Critical issue',
      finding_id: '0000000000000002',
      priority: 90,
      next_steps: [{ title: 'Critical', command: 'journalctl -u sssd', risk: 'read-only' }],
    });
    const { container } = render(<ComparisonView comparison={comparisonWithNewFindings(
      [low, critical],
      [
        'dns||Low priority issue||0000000000000001',
        'dns||Critical issue||0000000000000002',
      ],
    )} />);

    const newSection = screen.getByRole('heading', { name: /New \(present in B, absent in A\)/ }).closest('details') as HTMLElement;
    const items = within(newSection).getAllByRole('listitem');
    expect(items).toHaveLength(2);
    expect(items[0]).toHaveTextContent('Critical issue');
    expect(items[0]).toHaveTextContent('Severity: critical');
    expect(items[0]).toHaveTextContent('Priority: 90');
    expect(items[0]).toHaveTextContent('journalctl -u sssd');
    expect(items[1]).toHaveTextContent('Low priority issue');
    expect(container.querySelectorAll('.comparison-new .comparison-entry-details')).toHaveLength(2);
  });

  it('keeps cluster entries and old payloads without metadata readable', () => {
    render(<ComparisonView comparison={comparisonWithNewFindings(
      [],
      ['cluster||Backend flapping', 'dns||Unknown finding||aaaaaaaaaaaaaaaa'],
    )} />);

    expect(screen.getByText('Backend flapping')).toBeInTheDocument();
    expect(screen.getByText('Unknown finding')).toBeInTheDocument();
    expect(screen.queryByText(/Severity:/)).toBeNull();
  });
});
