// SystemInfoTable.test.tsx — the hosts-file badge must not assert more than
// the supportconfig actually showed.
//
// Four states, and they are not interchangeable: a file that was never
// collected is not evidence of anything, and a file that parses but lacks a
// loopback line is not corrupt. Rendering any of them as "Present" would be a
// claim the analysis cannot support.
import { describe, expect, it } from 'vitest';
import { render, screen } from '@testing-library/react';
import { SystemInfoTable } from '../components/report/SystemInfoTable';
import { makeReport } from './helpers';

function badgeFor(status: string) {
  render(<SystemInfoTable report={{ ...makeReport(), hosts_file_status: status } as never} />);
  const row = screen.getByText('Hosts File Status').closest('tr');
  const badge = row?.querySelector('.status-badge') as HTMLElement;
  return { text: badge.textContent, modifier: badge.className };
}

describe('SystemInfoTable — Samba/winbind section', () => {
  it('renders the section when the report carries it', () => {
    const report = makeReport();
    // The section exists only when the Go analysis built one: the table must
    // show what was found, and stay silent when nothing was.
    report.samba = {
      collected: true,
      installed: true,
      status: 'configured',
      security: 'ads',
      realm: 'EXAMPLE.TEST',
      workgroup: 'EXAMPLE',
      winbind: {
        service: 'running',
        nss_databases: ['passwd'],
        pam_services: [],
        dual_resolution: false,
        configured: true,
        machine_account_sync: 'keytab',
      },
      idmap: {
        verdict: 'range_overlap',
        summary: 'The SSSD uid/gid interval overlaps a Samba idmap range.',
        ranges: [{ source: 'smb.conf', domain: 'EXAMPLE', minimum: 15000, maximum: 30000 }],
      },
      summary: 'smb.conf is collected.',
    } as never;

    render(<SystemInfoTable report={report as never} />);

    expect(screen.getByText('Samba / Winbind Identity Stack')).toBeTruthy();
    // The identifiers stay in the JSON; the table reads like the rest of the
    // report ("Present", "Running"), not like the export.
    expect(screen.getByText('smb.conf').closest('tr')?.textContent).toContain('Domain member');
    // The header table has its own Winbind Service row; the section's one is
    // the row that names the structured state.
    const serviceRows = screen
      .getAllByText('Winbind Service')
      .map((th) => th.closest('tr')?.textContent ?? '');
    expect(serviceRows.some((text) => text.includes('Running'))).toBeTruthy();
    expect(screen.getByText('ID Map Verdict').closest('tr')?.textContent).toContain('Range overlap');
    expect(screen.getByText('ID Ranges').closest('tr')?.textContent).toContain('15000-30000');
  });

  it('leaves a pure SSSD report without the section', () => {
    render(<SystemInfoTable report={makeReport() as never} />);
    expect(screen.queryByText('Samba / Winbind Identity Stack')).toBeNull();
  });
});

describe('SystemInfoTable — hosts file status', () => {
  it('reports a collected, parsable file as present', () => {
    expect(badgeFor('present').text).toBe('Present');
  });

  it('reports a file absent from the host as missing', () => {
    const badge = badgeFor('missing_on_host');
    expect(badge.text).toBe('Missing from Host');
    expect(badge.modifier).toContain('error');
  });

  it('does not claim a file it never saw is present', () => {
    const badge = badgeFor('not_collected');
    expect(badge.text).toBe('Not Collected');
    // A warning, not an error: the file may well be fine, the bundle is
    // simply silent about it.
    expect(badge.modifier).toContain('warn');
    expect(badge.text).not.toBe('Present');
  });

  it('separates an unreadable file from a parsable one', () => {
    const badge = badgeFor('malformed');
    expect(badge.text).toBe('Present but Malformed');
    expect(badge.modifier).toContain('error');
  });
});
