// ReportView.test.tsx — the "Risultati" view must show everything the Go
// analysis produced, including the skipped-definition diagnostics that the
// M0 gate depends on.
import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { ReportView } from '../components/report/ReportView';
import { makeReport } from './helpers';

describe('ReportView', () => {
  it('renders the executive summary from the report summary', () => {
    render(<ReportView report={makeReport()} />);
    expect(screen.getByText('72')).toBeInTheDocument();
    expect(screen.getByText('RC4 enctype in sssd.conf')).toBeInTheDocument();
    expect(screen.getByText(/Critical: 1/)).toBeInTheDocument();
    expect(screen.getByText(/Log Patterns: 4/)).toBeInTheDocument();
  });

  it('shows the unified first-steps summary with finding ID, priority and risk', () => {
    const first_steps = [
      {
        finding_id: '0123456789abcdef',
        message: 'SSSD cannot read /etc/sssd/sssd.conf',
        priority: 84,
        title: 'Show the owner of sssd.conf',
        command: "stat -c '%U:%G %a %n' /etc/sssd/sssd.conf",
        risk: 'read-only',
        expected: 'root:root with 600',
      },
      {
        finding_id: 'fedcba9876543210',
        message: 'KDC clock skew',
        priority: 60,
        title: 'Check the host clock',
        command: 'chronyc tracking',
        risk: 'mutating',
      },
    ];
    const { container } = render(<ReportView report={makeReport({ first_steps })} />);
    const summary = container.querySelector('.first-steps');
    expect(summary).not.toBeNull();
    const items = summary?.querySelectorAll('.first-step') ?? [];
    expect(items).toHaveLength(2);
    expect(items[0].textContent).toContain('0123456789abcdef');
    expect(items[0].textContent).toContain('Priority: 84');
    expect(items[0].textContent).toContain('(read-only)');
    expect(items[0].textContent).toContain('Expected: root:root with 600');
    expect(items[1].textContent).toContain('fedcba9876543210');
    expect(items[1].textContent).toContain('(mutating)');
  });

  it('links every first step to its matching finding in the report', () => {
    const base = makeReport().config_findings?.[0];
    const findings = [
      { ...(base ?? {}), finding_id: 'aaaaaaaaaaaaaaaa', message: 'First finding', source_key: 'first' },
      { ...(base ?? {}), finding_id: 'bbbbbbbbbbbbbbbb', message: 'Second finding', source_key: 'second' },
    ];
    const first_steps = [
      { finding_id: 'aaaaaaaaaaaaaaaa', message: 'First finding', priority: 84, title: 'Check first', command: 'cmd-first', risk: 'read-only' },
      { finding_id: 'bbbbbbbbbbbbbbbb', message: 'Second finding', priority: 60, title: 'Check second', command: 'cmd-second', risk: 'read-only' },
    ];
    const { container } = render(<ReportView report={makeReport({ config_findings: findings as never, first_steps })} />);

    const firstLink = screen.getByRole('link', { name: 'aaaaaaaaaaaaaaaa' });
    expect(firstLink).toHaveAttribute('href', '#finding-aaaaaaaaaaaaaaaa');
    const secondLink = screen.getByRole('link', { name: 'bbbbbbbbbbbbbbbb' });
    expect(secondLink).toHaveAttribute('href', '#finding-bbbbbbbbbbbbbbbb');

    const firstTarget = container.querySelector('#finding-aaaaaaaaaaaaaaaa') as HTMLElement;
    const secondTarget = container.querySelector('#finding-bbbbbbbbbbbbbbbb') as HTMLElement;
    expect(firstTarget).not.toBeNull();
    expect(firstTarget).toHaveTextContent('First finding');
    expect(secondTarget).not.toBeNull();
    expect(secondTarget).toHaveTextContent('Second finding');

    const section = firstTarget.closest('details') as HTMLDetailsElement;
    section.open = false;
    fireEvent.click(firstLink);
    expect(section.open).toBe(true);
  });

  it('copies a first-step command with the copy button', async () => {
    const originalClipboard = navigator.clipboard;
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true });
    const first_steps = [{
      finding_id: '0123456789abcdef',
      message: 'SSSD cannot read /etc/sssd/sssd.conf',
      priority: 84,
      title: 'Show the owner of sssd.conf',
      command: "stat -c '%U:%G %a %n' /etc/sssd/sssd.conf",
      risk: 'read-only',
      expected: 'root:root with 600',
    }];
    try {
      const { container } = render(<ReportView report={makeReport({ first_steps })} />);
      const item = container.querySelector('.first-step') as HTMLElement;
      const button = within(item).getByRole('button', { name: /copy command/i });
      fireEvent.click(button);
      await waitFor(() => expect(writeText).toHaveBeenCalledWith(first_steps[0].command));
      expect(button).toHaveTextContent('Copied');
    } finally {
      Object.defineProperty(navigator, 'clipboard', { value: originalClipboard, configurable: true });
    }
  });

  it('omits the first-steps summary when the report has none', () => {
    const { container } = render(<ReportView report={makeReport()} />);
    expect(container.querySelector('.first-steps')).toBeNull();
  });

  it('shows the top-priority finding with its priority', () => {
    const summary = { ...makeReport().summary, top_priority: 'RC4 enctype present', top_priority_score: 84 };
    render(<ReportView report={makeReport({ summary })} />);
    expect(screen.getByText(/Top Priority:/).closest('.exec-top-priority')).toHaveTextContent(
      'Top Priority: RC4 enctype present (priority 84)',
    );
  });

  it('lists skipped definition inputs with their file and line', () => {
    render(<ReportView report={makeReport()} />);
    const section = screen.getByText(/Definition Problems/).closest('details');
    expect(section).not.toBeNull();
    expect(within(section as HTMLElement).getByText(/missing patterns or message/)).toBeInTheDocument();
    expect(within(section as HTMLElement).getByText(/\/home\/u\/\.sssd-inspector\/rules\.yaml:4/)).toBeInTheDocument();
  });

  it('prints a shared hardware value once', () => {
    const { container } = render(<ReportView report={makeReport({ hardware_manufacturer: 'Unknown', hardware_model: 'Unknown' })} />);
    expect(container.textContent).toContain('HardwareUnknown');
    expect(container.textContent).not.toContain('Unknown Unknown');
  });

  it('shows configuration findings with provenance', () => {
    render(<ReportView report={makeReport()} />);
    expect(screen.getByText(/Configuration Findings/)).toBeInTheDocument();
    expect(screen.getByText(/Source: sssd\.conf \| Key: ad_config \| Line: 12/)).toBeInTheDocument();
    expect(screen.getByText(/Evidence: ldap_default_authtok/)).toBeInTheDocument();
  });

  it('renders the sssd.conf snippet with INI highlighting', () => {
    const { container } = render(<ReportView report={makeReport()} />);
    expect(container.querySelector('.ini-section')?.textContent).toBe('[sssd]');
    expect(container.querySelector('.ini-key')?.textContent).toBe('services');
  });

  it('omits empty sections instead of rendering empty headers', () => {
    const report = makeReport({ problems: [], warnings: [], mac_denial_examples: [], timeline: [], diagnostics: undefined });
    render(<ReportView report={report} />);
    expect(screen.queryByText(/Critical Problems Detected/)).toBeNull();
    expect(screen.queryByText(/Warnings & Recommendations/)).toBeNull();
    expect(screen.queryByText(/Event Timeline/)).toBeNull();
    expect(screen.queryByText(/Definition Problems/)).toBeNull();
  });

  it('reports a missing summary without crashing (older bridge payload)', () => {
    const report = makeReport();
    // A report from a bridge that predates the summary field.
    delete (report as unknown as { summary?: unknown }).summary;
    render(<ReportView report={report} />);
    expect(screen.getByText('0')).toBeInTheDocument();
  });

  it('links knowledge base articles and shows the dry-run style evidence blocks', () => {
    render(<ReportView report={makeReport()} />);
    const link = screen.getByRole('link', { name: 'SSSD fails with RC4' });
    expect(link).toHaveAttribute('href', 'https://example.com/tid/1234');
    expect(screen.getByText(/Temporal Clusters/)).toBeInTheDocument();
    expect(screen.getByText(/12 occurrences between/)).toBeInTheDocument();
  });

  it('shows the log line that made a knowledge base article match', () => {
    render(<ReportView report={makeReport()} />);
    expect(screen.getByText('Evidence Found')).toBeInTheDocument();
    expect(screen.getByText(/rc4-hmac rejected by dc01/)).toBeInTheDocument();
  });

  it('omits the evidence block for an article matched without log evidence', () => {
    const report = makeReport();
    delete (report.matched_tids![0] as { evidence?: string[] }).evidence;
    render(<ReportView report={report} />);
    expect(screen.queryByText('Evidence Found')).toBeNull();
  });
});
