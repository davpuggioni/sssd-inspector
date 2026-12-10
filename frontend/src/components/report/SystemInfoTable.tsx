// SystemInfoTable — the "System & Virtualization" / "Authentication" / "sssd.conf"
// part of the report. Values come straight from the Go report; React escapes
// them on render, so supportconfig content can never inject markup.
import type { ReportData } from '../../api/backend';
import { listOf } from '../../utils/payload';
import { IniSnippet } from './IniSnippet';

function YesNo({ value }: { value: boolean }) {
  return value ? <span className="success">Yes</span> : <span className="fail">No</span>;
}

function ListItems({ items }: { items?: string[] }) {
  const list = listOf(items);
  if (list.length === 0) {
    return null;
  }
  return (
    <>
      {list.map((item, index) => (
        <li key={`${index}-${item}`}>{item}</li>
      ))}
    </>
  );
}

function HostsStatusBadge({ status }: { status: string }) {
  if (status === 'missing_on_host') {
    return <span className="status-badge error">Missing from Host</span>;
  }
  if (status === 'not_collected') {
    // The supportconfig did not include the file. Saying "Present" here would
    // be a claim we cannot support, and saying "Missing" would be a false
    // alarm: neither is knowable from what we were given.
    return <span className="status-badge warn">Not Collected</span>;
  }
  if (status === 'malformed') {
    // Collected, but not readable as /etc/hosts. Distinct from "present" so a
    // file that parses but lacks a loopback is not shown as corrupt.
    return <span className="status-badge error">Present but Malformed</span>;
  }
  return <span className="status-badge success">Present</span>;
}

// The report stores stable identifiers ("configured", "range_overlap") for
// tooling: the table shows the same words the TXT and HTML reports use.
const SAMBA_STATUS: Record<string, string> = {
  configured: 'Domain member',
  not_configured: 'Not a domain member',
  not_collected: 'smb.conf not collected',
};
const WINBIND_SERVICE: Record<string, string> = {
  running: 'Running',
  stopped: 'Not running',
  not_installed: 'Not installed',
  unknown: 'Unknown',
};
const IDMAP_VERDICT: Record<string, string> = {
  consistent: 'Consistent',
  divergent: 'Divergent',
  range_overlap: 'Range overlap',
  unknown: 'Unknown',
};
const MACHINE_SYNC: Record<string, string> = {
  both: 'Samba and SSSD keep each other current',
  keytab: 'Samba writes the system keytab',
  sssd: "SSSD updates Samba's secrets.tdb",
  none: 'Neither daemon keeps the other current',
  unknown: 'smb.conf not collected',
};

function labelOf(labels: Record<string, string>, value?: string): string {
  if (!value) {
    return 'Unknown';
  }
  return labels[value] ?? value;
}

// SambaRows renders the Samba/winbind section. It exists only when the Go
// report carries it, so a pure SSSD host keeps the table it had before.
function SambaRows({ samba }: { samba: NonNullable<ReportData['samba']> }) {
  const winbind = samba.winbind;
  const idmap = samba.idmap;
  const modes = [
    winbind.nss_databases && winbind.nss_databases.length > 0
      ? `NSS: ${listOf(winbind.nss_databases).join(', ')}`
      : '',
    winbind.pam_services && winbind.pam_services.length > 0
      ? `PAM: ${listOf(winbind.pam_services).map((name) => `pam.d/${name}`).join(', ')}`
      : '',
  ].filter(Boolean);

  return (
    <>
      <tr>
        <td colSpan={2} className="section-title">Samba / Winbind Identity Stack</td>
      </tr>
      <tr>
        <th>smb.conf</th>
        <td>
          {labelOf(SAMBA_STATUS, samba.status)}
          {samba.collected
            ? ` (security: ${samba.security || 'default'} / realm: ${samba.realm || 'not set'} / workgroup: ${samba.workgroup || 'not set'})`
            : ''}
        </td>
      </tr>
      <tr>
        <th>Winbind Service</th>
        <td>
          {labelOf(WINBIND_SERVICE, winbind.service)}
          {winbind.dual_resolution ? (
            <> <span className="status-badge error">Dual resolution</span></>
          ) : null}
        </td>
      </tr>
      <tr><th>Winbind Wiring</th><td>{modes.length > 0 ? modes.join(' · ') : 'Not wired into NSS or PAM'}</td></tr>
      {winbind.machine_account_sync ? (
        <tr><th>Machine Account Sync</th><td>{labelOf(MACHINE_SYNC, winbind.machine_account_sync)}</td></tr>
      ) : null}
      <tr>
        <th>ID Map Verdict</th>
        <td>{labelOf(IDMAP_VERDICT, idmap.verdict)}{idmap.samba_backend ? ` (backend: ${idmap.samba_backend})` : ''}</td>
      </tr>
      {idmap.ranges && idmap.ranges.length > 0 ? (
        <tr>
          <th>ID Ranges</th>
          <td>
            {listOf(idmap.ranges).map((range, index) => (
              <div key={`${index}-${range.source}-${range.domain ?? '*'}`}>
                {range.source} {range.domain || '*'}: {range.minimum}-{range.maximum}
              </div>
            ))}
          </td>
        </tr>
      ) : null}
      <tr><td colSpan={2}>{samba.summary}</td></tr>
    </>
  );
}

// hardwareLabel prints the manufacturer and the model once when they are the
// same, and "Unknown" when the supportconfig carried neither. "Unknown Unknown"
// reads like a fault of the window instead of missing data. It mirrors
// hardwareLabel in report.go, so both reports answer the same question.
export function hardwareLabel(manufacturer?: string, model?: string): string {
  const make = manufacturer?.trim() ?? '';
  const name = model?.trim() ?? '';
  if (!make && !name) return 'Unknown';
  if (!name || make.toLowerCase() === name.toLowerCase()) return make || name;
  return `${make} ${name}`;
}

export interface SystemInfoTableProps {
  report: ReportData;
}

export function SystemInfoTable({ report }: SystemInfoTableProps) {
  return (
    <table className="info-table">
      <tbody>
        <tr>
          <td colSpan={2} className="section-title">System &amp; Virtualization Information</td>
        </tr>
        <tr><th>OS Release</th><td>{report.sles_release || 'Unknown'}</td></tr>
        <tr><th>Kernel Version</th><td>{report.kernel_version || 'Unknown'}</td></tr>
        <tr><th>SCC Status</th><td>{report.scc_status || 'Unknown'}</td></tr>
        <tr><th>Hardware</th><td>{hardwareLabel(report.hardware_manufacturer, report.hardware_model)}</td></tr>
        <tr>
          <th>Virtualization</th>
          <td>{report.hypervisor || 'Unknown'} (Identity: {report.virtual_identity || 'Unknown'})</td>
        </tr>
        <tr><th>MAC Security</th><td>{report.mac_type || 'Unknown/None'}</td></tr>

        <tr>
          <td colSpan={2} className="section-title">Base Authentication Services</td>
        </tr>
        <tr><th>SSSD Installed</th><td><YesNo value={report.sssd_installed} /></td></tr>
        <tr>
          <th>SSSD Packages</th>
          <td>
            {report.sssd_packages && report.sssd_packages.length > 0
              ? <pre className="pkg-list">{listOf(report.sssd_packages).join('\n')}</pre>
              : 'None Detected'}
          </td>
        </tr>
        <tr><th>SSSD Config Found</th><td><YesNo value={report.sssd_config_found} /></td></tr>
        <tr><th>SSSD Service Status</th><td>{report.sssd_service || 'Unknown'}</td></tr>
        <tr><th>Winbind Service</th><td>{report.winbind_service || 'Unknown'}</td></tr>
        <tr><th>nscd Status</th><td>{report.nscd_status || 'Unknown'}</td></tr>
        <tr><th>nscd Caching</th><td><ListItems items={report.nscd_caching} /></td></tr>

        <tr>
          <td colSpan={2} className="section-title">Authentication Configuration</td>
        </tr>
        <tr><th>nsswitch.conf Valid</th><td><YesNo value={report.nsswitch_valid} /></td></tr>
        <tr><th>pam_sss Installed</th><td><YesNo value={report.pam_sss_installed} /></td></tr>
        <tr><th>GDPR Restricted Mode</th><td><YesNo value={report.pam_gdpr_restricted} /></td></tr>
        <tr><th>Hosts File Status</th><td><HostsStatusBadge status={report.hosts_file_status} /></td></tr>
        <tr><th>Hosts File Issues</th><td><ListItems items={report.hosts_issues} /></td></tr>
        <tr><th>Nameservers</th><td><ListItems items={report.nameservers} /></td></tr>
        <tr><th>Search Domain</th><td>{report.search_domain || 'None'}</td></tr>
        <tr><th>Time Service</th><td>{report.time_service || 'Unknown'}</td></tr>
        <tr><th>Kerberos Realm</th><td>{report.kerberos_realm || 'Not configured'}</td></tr>
        <tr><th>Keytab Found</th><td><YesNo value={report.keytab_found} /></td></tr>

        <tr>
          <td colSpan={2} className="section-title">Advanced SSSD Configuration</td>
        </tr>
        <tr><th>AD Provider Mode</th><td><YesNo value={report.ad_provider_mode} /></td></tr>
        <tr><th>Enumerate Issue</th><td><YesNo value={report.enumerate_issue} /></td></tr>
        <tr><th>Use FQDN Set</th><td><YesNo value={report.use_fqdn_set} /></td></tr>
        {report.catalog_provenance ? (
          <tr><th>Option Catalog</th><td>{report.catalog_provenance}</td></tr>
        ) : null}

        {report.samba ? <SambaRows samba={report.samba} /> : null}

        <tr>
          <td colSpan={2} className="section-title">Configuration Files</td>
        </tr>
        <tr>
          <td colSpan={2}>
            {report.sssd_config_snippet ? (
              <details open>
                <summary style={{ cursor: 'pointer', fontWeight: 'bold', padding: '5px 0' }}>
                  View sssd.conf
                </summary>
                <IniSnippet content={report.sssd_config_snippet} />
              </details>
            ) : 'sssd.conf not found / not readable'}
          </td>
        </tr>
      </tbody>
    </table>
  );
}

export default SystemInfoTable;
