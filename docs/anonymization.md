# Anonymization: what the report removes and what it keeps

`sssd-inspector -anonymize` (CLI), the **Anonymize PII** toggle in the window
and `anonymize: true` in the API scrub the report before it leaves the host.
Both reports of a comparison follow the same rules, and raw-log analysis
(`-logdir`) adds the identities it harvested from the logs to the same list: the
domains from `[sssd[be[<domain>]]]`, `[domain/<domain>]` and `Domain
[<domain>]`, the realms from principals, the host names from the syslog prefix
and the URLs. Only a dotted value counts in the `[be[...]]` prefix, so the
service name in `[be[ldap_id]]` stays.

The report keeps the shape of every finding: the rule id, the category, the
severity, the counts, the option names, the provenance and the text around the
redacted values.

## Removed

| Value | Becomes |
|---|---|
| IPv4 addresses | `XXX.XXX.XXX.XXX` |
| IPv6 addresses | `XXXX:XXXX::XXXX` |
| MAC addresses | `XX:XX:XX:XX:XX:XX` |
| E-mail addresses | `[REDACTED_USER]@example.com` |
| Server name, FQDN and short name, in fields, in the `uname` line and in the syslog prefix of a log excerpt | `redacted-host` |
| Search domain, Kerberos realm, `ad_domain`, every domain the `sssd.conf` snippet declares, their shared parent, and the `dc=` spelling of each | `example.com`, or `dc=example,dc=com` |
| The Samba realm and the idmap domains | the same placeholders, with the `dc=` spelling where the report prints one |
| The Samba workgroup (the NetBIOS name of the AD domain), in the samba section, in the summary, in the findings and in the log excerpts | `EXAMPLE` |
| A distinguished name with no option name in front of it: a certificate subject, the filter `ldap_access_filter` carries, a log line | `[REDACTED]` |
| The value of an `sssd.conf` option that names an identity: `ldap_default_bind_dn`, every `ldap_*_search_base`, `ldap_sasl_authid`, `ldap_default_authtok`, `simple_allow_users`, `simple_deny_users` | `[REDACTED]`, option name kept |
| A user name in a log excerpt after a failure verb (`failed for user bob`), after a label (`user=alice`, `user [alice]`, `Input name: alice`, `sAMAccountName=alice`), or with its domain in front (`EXAMPLE\alice`, `example.test\alice`) | `[REDACTED_USER]`; the domain in front becomes `EXAMPLE` (NetBIOS) or `example.com` (dotted) |
| Paths with a backslash (`logs\report.txt`, `\\server\share`) | unchanged: the part before the backslash must look like a domain (a NetBIOS name in capitals, or a dotted realm), so a path keeps its file name |
| The bind password (`ldap_default_authtok`) | `***`, also without the toggle |
| Hardware manufacturer, hardware model, virtual identity and SCC status | `[REDACTED]` |
| Provenance and evidence: `source_key`, `source_path`, finding messages, graph labels and entity ids, timeline and KB samples | the same rules |

The `[section].key` structure of a source key survives: a key such as
`domain/corp.internal.ldap_id_mapping` becomes
`domain/example.com.ldap_id_mapping`.

## Kept

- File paths, unless a host name, a domain or an address is part of them.
- Option names and their non-identity values, for example `ldap_id_mapping =
  true`, `enumerate = false` or `krb5_realm = EXAMPLE.COM` after redaction.
- Attribute mapping names such as `ldap_user_name = sAMAccountName`: they name
  an attribute, not a person.
- Group names.
- Finding ids, categories, severities, counts, the health score and the
  timestamps.
- The operating system, the kernel release, the package names, the service
  names and the names of the analysed files.
- Ports, intervals, counts and the idmap ranges the Samba section prints.
- The database names in `nsswitch.conf` and the service file names in `pam.d`:
  `passwd`, `common-auth`, not a person.

## Placeholders

`example.com`, `dc=example,dc=com`, `EXAMPLE`, `redacted-host`,
`[REDACTED_USER]`, `[REDACTED_USER]@example.com`, `[REDACTED]`,
`XXX.XXX.XXX.XXX`, `XXXX:XXXX::XXXX`, `XX:XX:XX:XX:XX:XX` and `***`.

## Why some values stay

A value with a single label is not turned into a domain token: a realm written
`EXAMPLE` is also an ordinary word, and replacing it would rewrite the text of
every finding that happens to contain it. A realm with a dot is replaced as
before. The Samba workgroup is the exception: the report knows it is a name and
not prose, so it is replaced with `EXAMPLE`, with word boundaries, in every
text the report writes.

Anonymizing an already anonymized report changes nothing.

## Known limits

- **A bare user name with no label stays visible.** `Requesting info for
  [alice]` names an account, but nothing in the text marks it as one, and the
  same shape is the report's own prose ("for user authentication", "for user
  overrides"). A rule that guessed would rewrite the text and hide nothing, so
  the mask covers the labelled forms, the failure-verb form and the
  domain-qualified form. Read the snippet before you share a report with names
  you cannot publish.
- **A single-label realm stays**, as described above. The NetBIOS workgroup does
  not: it is replaced with `EXAMPLE` wherever the report knows it, and with it
  the domain in front of a qualified account such as `CORP\alice`.
- **A NetBIOS name that is not the workgroup stays** when it appears with no
  account after it and no Samba section: nothing in the text marks it as a
  domain.
- **A DN followed by prose takes the prose with it.** The DN is matched by its
  shape, so `dc=corp,dc=internal is never read` loses the words after the DN
  too. The DN is gone, and some finding text is shorter than it was.
- **A DN is recognised only when it starts with `cn`, `ou`, `dc` or `st`.** A
  run that starts with a single-letter attribute (`o=Org,l=City`) is left
  visible, because short pairs such as `c=1,l=2` are also ordinary text. The
  other attributes still match inside a DN that starts structurally.

An anonymized report cannot be restored. The masking is deterministic: one
value always becomes the same placeholder.
