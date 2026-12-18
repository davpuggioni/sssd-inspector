// nextStepsTemplate — starter document and schema reference for the
// next_steps.yaml editor. The starter is a valid document accepted by
// parseNextStepsDocument; the help text mirrors next_steps_catalog.go.

export const NEXT_STEPS_FILENAME = 'next_steps.yaml';

export const STARTER_NEXT_STEPS = `# sssd-inspector next steps
# Every entry needs rule_id and at least one complete step.
next_steps:
  - rule_id: "log:sssd-conf-permissions"
    steps:
      - title: "Show the owner, group and mode of sssd.conf"
        command: "stat -c '%U:%G %a %n' /etc/sssd/sssd.conf"
        risk: "read-only"              # read-only | mutating
        expected: "root:root with 600, or root:sssd with 640"
`;

export const NEXT_STEPS_SCHEMA_HELP: Array<{ field: string; required: boolean; description: string }> = [
  { field: 'rule_id', required: true, description: 'Rule id this entry adds or overrides (for example log:sssd-conf-permissions). A duplicate entry is reported and the later one wins.' },
  { field: 'steps', required: true, description: 'One or more follow-up steps. An entry without steps is skipped.' },
  { field: 'title', required: true, description: 'Short description of the check.' },
  { field: 'command', required: true, description: 'Command to run. It may use only <domain>, <realm> and <hostname>.' },
  { field: 'risk', required: true, description: 'read-only | mutating. Any other value is skipped.' },
  { field: 'expected', required: true, description: 'Output or result that confirms the check passed.' },
];
