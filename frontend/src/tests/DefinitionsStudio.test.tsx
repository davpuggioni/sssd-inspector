// DefinitionsStudio.test.tsx — the Studio must only ever show what the Go
// service returned, and must never report success for a refused save.
import { describe, expect, it, vi, beforeEach } from 'vitest';
import { act, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useStatus } from '../hooks/useStatus';
import { mockBackend, makeCatalog, makeDryRun, makeInventory, makeNextStepsValidation, makeValidation } from './helpers';

const backend = mockBackend();
vi.mock('../api/backend', () => backend);

const { DefinitionsStudio } = await import('../components/definitions/DefinitionsStudio');
const { StatusBanner } = await import('../components/shell/StatusBanner');

/**
 * Minimal harness: the Studio shares the shell's status API, so the banner is
 * rendered here too — a message the user must see is part of what is tested.
 */
function Studio() {
  const status = useStatus();
  return (
    <>
      <StatusBanner status={status.status} onDismiss={status.dismiss} />
      <DefinitionsStudio status={status} goToAnalysis={() => undefined} path="" />
    </>
  );
}

beforeEach(() => {
  // Re-seed every mock: a mockResolvedValue set by a previous test would
  // otherwise leak into the next one.
  Object.assign(backend, mockBackend());
  backend.listDefinitions.mockResolvedValue(makeInventory());
  backend.getCatalogInfo.mockResolvedValue(makeCatalog());
  backend.readRuleYaml.mockResolvedValue({ path: '/home/u/.sssd-inspector/rules.yaml', scope: 'user', exists: true, bytes: 10, content: 'rules:\n  - name: "x"\n' });
});

describe('DefinitionsStudio — inventory', () => {
  it('shows every discovery location with its state and counts', async () => {
    render(<Studio />);
    await waitFor(() => expect(screen.getByText('/etc/sssd-inspector/rules.yaml')).toBeInTheDocument());
    expect(screen.getByText('missing')).toBeInTheDocument();
    expect(screen.getByText('present, writable')).toBeInTheDocument();
    expect(screen.getByText('1')).toBeInTheDocument(); // rule_count badge
  });

  it('surfaces skipped definition inputs from the inventory', async () => {
    backend.listDefinitions.mockResolvedValue(makeInventory({
      diagnostics: [{ file: '/etc/sssd-inspector/rules.yaml', line: 2, message: 'invalid rules file: bad indent', severity: 0 }],
    }));
    render(<Studio />);
    await waitFor(() => expect(screen.getByText(/Skipped input/)).toBeInTheDocument());
    expect(screen.getByText(/invalid rules file: bad indent/)).toBeInTheDocument();
  });

  it('shows the catalog override in effect, not just the embedded release', async () => {
    backend.getCatalogInfo.mockResolvedValue(makeCatalog({
      version: '2.16.0', generated: '2026-10-01', option_count: 1, section_count: 1,
      effective: '/home/u/.sssd-inspector/catalog.json', using_override: true,
    }));
    render(<Studio />);
    await waitFor(() => expect(screen.getByText('2.16.0')).toBeInTheDocument());
    expect(screen.getByText('override')).toBeInTheDocument();
    expect(screen.getAllByText('/home/u/.sssd-inspector/catalog.json').length).toBeGreaterThan(0);
    expect(screen.getByText(/Drop a generated/)).toBeInTheDocument();
  });

  it('lists a skipped catalog override instead of hiding it', async () => {
    backend.getCatalogInfo.mockResolvedValue(makeCatalog({
      diagnostics: [{ file: '/home/u/.sssd-inspector/catalog.json', line: 0, message: 'option catalog override skipped: malformed — falling back to the catalog embedded in the binary', severity: 0 }],
    }));
    render(<Studio />);
    await waitFor(() => expect(screen.getByText(/option catalog override skipped/)).toBeInTheDocument());
    expect(screen.getByText('Skipped catalog override')).toBeInTheDocument();
  });


  it('survives a payload with null arrays, as the Go bridge sends it', async () => {
    // encoding/json emits null for a nil slice, so an installation with NO
    // custom rules delivers "rules": null even though the generated model says
    // rules: RuleInfo[]. The Studio must render that, not crash on .length.
    const { makeInventory } = await import('./helpers');
    const payload = { ...makeInventory(), rules: null, diagnostics: null };
    backend.listDefinitions.mockResolvedValue(payload as unknown as ReturnType<typeof makeInventory>);

    render(<Studio />);

    expect(await screen.findByText('Discovery inventory')).toBeInTheDocument();
    // The count badge still renders, and no "Loaded rules" table is invented
    // out of a null array.
    expect(screen.getByText(/rules loaded/)).toBeInTheDocument();
    expect(screen.queryByText('Loaded rules')).toBeNull();
    expect(screen.getByRole('button', { name: 'Install catalog (user)' })).toBeInTheDocument();
  });

  it('shows next_steps.yaml locations and their entry count', async () => {
    backend.listDefinitions.mockResolvedValue(makeInventory({
      next_steps_count: 1,
      files: [
        { path: '/home/u/.sssd-inspector/next_steps.yaml', kind: 'next-steps', scope: 'user', exists: true, is_dir: false, writable: true, rule_count: 0, article_count: 0, next_steps_count: 1, size_bytes: 96 } as unknown as ReturnType<typeof makeInventory>['files'][number],
      ],
    }));
    render(<Studio />);
    await waitFor(() => expect(screen.getByText('/home/u/.sssd-inspector/next_steps.yaml')).toBeInTheDocument());
    expect(screen.getByText('next-steps')).toBeInTheDocument();
    expect(screen.getByText(/next-step entries/)).toBeInTheDocument();
  });

  it('survives a completely empty inventory payload', async () => {
    const { makeInventory } = await import('./helpers');
    const payload = {
      user_root: '/home/u/.sssd-inspector',
      system_root: '/etc/sssd-inspector',
      files: null, rules: null, rule_count: 0, article_count: 0, diagnostics: null,
    };
    backend.listDefinitions.mockResolvedValue(payload as unknown as ReturnType<typeof makeInventory>);

    render(<Studio />);
    expect(await screen.findByText('Discovery inventory')).toBeInTheDocument();
    expect(screen.getByText('Rule editor')).toBeInTheDocument();
    expect(screen.getByText(/KB articles/)).toBeInTheDocument();
  });

  it('installs a catalog override for the user scope and refreshes', async () => {
    const user = userEvent.setup();
    render(<Studio />);
    await waitFor(() => expect(backend.getCatalogInfo).toHaveBeenCalled());
    const listCalls = backend.listDefinitions.mock.calls.length;

    await user.click(screen.getByRole('button', { name: 'Install catalog (user)' }));

    await waitFor(() => expect(backend.openCatalogFile).toHaveBeenCalled());
    expect(backend.installCatalog).toHaveBeenCalledWith('/tmp/catalog.json', 'user');
    const result = await screen.findByTestId('catalog-install-result');
    expect(result).toHaveTextContent('Installed to /home/u/.sssd-inspector/catalog.json');
    expect(result).toHaveTextContent('catalog.json.bak');
    // The inventory must be reloaded, or the panel would keep showing the
    // catalog that was in effect before the install.
    await waitFor(() => expect(backend.listDefinitions.mock.calls.length).toBeGreaterThan(listCalls));
  });

  it('installs for the system scope when asked', async () => {
    const user = userEvent.setup();
    render(<Studio />);
    await user.click(await screen.findByRole('button', { name: 'Install for system' }));
    expect(backend.installCatalog).toHaveBeenCalledWith('/tmp/catalog.json', 'system');
  });

  it('does nothing when the file chooser is cancelled', async () => {
    const user = userEvent.setup();
    backend.openCatalogFile.mockResolvedValue('');
    render(<Studio />);
    await user.click(await screen.findByRole('button', { name: 'Install catalog (user)' }));
    await waitFor(() => expect(backend.openCatalogFile).toHaveBeenCalled());
    expect(backend.installCatalog).not.toHaveBeenCalled();
    expect(screen.queryByTestId('catalog-install-result')).toBeNull();
  });

  it('reports a refused install instead of claiming success', async () => {
    const user = userEvent.setup();
    backend.installCatalog.mockResolvedValue({ path: '/home/u/.sssd-inspector/catalog.json', scope: 'user', saved: false, bytes: 0, backup: '', validation: { label: 'invalid', valid: false, rule_count: 0, rules: [], diagnostics: [] } });
    render(<Studio />);
    await user.click(await screen.findByRole('button', { name: 'Install catalog (user)' }));
    const result = await screen.findByTestId('catalog-install-result');
    expect(result).toHaveTextContent('Not installed');
    expect(result).toHaveClass('studio-verdict-invalid');
  });

  it('surfaces an install failure from the service', async () => {
    const user = userEvent.setup();
    backend.installCatalog.mockRejectedValue(new Error('/tmp/catalog.json cannot be used as a catalog override: contains no options'));
    render(<Studio />);
    await user.click(await screen.findByRole('button', { name: 'Install catalog (user)' }));
    await waitFor(() => expect(screen.getByTestId('status-message')).toHaveTextContent('contains no options'));
    expect(screen.queryByTestId('catalog-install-result')).toBeNull();
  });

  it('opens the definitions folder of the chosen scope', async () => {
    const user = userEvent.setup();

    render(<Studio />);
    await user.click(screen.getByRole('button', { name: 'Open user folder' }));
    expect(backend.openDefinitionsRoot).toHaveBeenCalledWith('user');
    await user.click(screen.getByRole('button', { name: 'Open system folder' }));
    expect(backend.openDefinitionsRoot).toHaveBeenCalledWith('system');
  });

  it('reports a folder it cannot open instead of failing silently', async () => {
    const user = userEvent.setup();
    backend.openDefinitionsRoot.mockRejectedValue(
      new Error('cannot create /etc/sssd-inspector: permission denied'),
    );

    render(<Studio />);
    await user.click(screen.getByRole('button', { name: 'Open system folder' }));

    await waitFor(() => expect(screen.getByTestId('status-message')).toHaveTextContent('permission denied'));
  });

  it('re-reads the inventory on demand, so an edit made outside the app shows up', async () => {
    const user = userEvent.setup();
    render(<Studio />);
    await screen.findByText('legacy-rc4');
    const before = backend.listDefinitions.mock.calls.length;

    await user.click(screen.getByRole('button', { name: 'Reload' }));

    await waitFor(() => expect(backend.listDefinitions.mock.calls.length).toBeGreaterThan(before));
    // The catalog travels with the inventory: a half-refreshed panel would mix
    // the new file list with the previous release description.
    expect(backend.getCatalogInfo.mock.calls.length).toBeGreaterThan(1);
  });

  it('disables Reload while one is in flight, so a double click cannot race', async () => {
    const user = userEvent.setup();
    let release: () => void = () => undefined;
    render(<Studio />);
    await screen.findByRole('button', { name: 'Reload' });

    // Hold open only the reload triggered by the click: the mount already
    // resolved, otherwise the button would never become clickable again.
    backend.listDefinitions.mockImplementationOnce(
      () => new Promise((resolve) => { release = () => resolve(makeInventory()); }),
    );
    await user.click(screen.getByRole('button', { name: 'Reload' }));

    expect(screen.getByRole('button', { name: 'Reloading…' })).toBeDisabled();
    release();
    await waitFor(() => expect(screen.getByRole('button', { name: 'Reload' })).toBeEnabled());
  });

  it('ignores a stale reload that resolves after a newer one', async () => {
    const user = userEvent.setup();
    render(<Studio />);
    await screen.findByText('legacy-rc4');

    let releaseStale!: () => void;
    backend.listDefinitions
      .mockImplementationOnce(() => new Promise((resolve) => {
        releaseStale = () => resolve(makeInventory({ user_root: '/stale-root' }));
      }))
      .mockResolvedValueOnce(makeInventory({ user_root: '/fresh-root' }));

    await user.click(screen.getByRole('button', { name: 'Reload' }));
    await waitFor(() => expect(screen.getByRole('button', { name: 'Reloading…' })).toBeDisabled());

    // Saving triggers a second reload while the manual one is still pending.
    await user.click(screen.getByRole('button', { name: 'Save' }));
    expect(await screen.findByText('/fresh-root')).toBeInTheDocument();

    await act(async () => { releaseStale(); });

    expect(screen.getByText('/fresh-root')).toBeInTheDocument();
    expect(screen.queryByText('/stale-root')).toBeNull();
  });

  it('keeps the previous inventory visible when a reload fails', async () => {
    const user = userEvent.setup();
    render(<Studio />);
    await screen.findByText('legacy-rc4');

    backend.listDefinitions.mockRejectedValue(new Error('definitions service unreachable'));
    await user.click(screen.getByRole('button', { name: 'Reload' }));

    // A failed reload must not blank the panel: the user would read "no rules
    // loaded" as fact when the truth is "I could not look".
    expect(screen.getByText('legacy-rc4')).toBeInTheDocument();
    expect(screen.getByText('definitions service unreachable')).toBeInTheDocument();
  });
});

describe('DefinitionsStudio — rule editor', () => {
  it('keeps Save and Validate disabled before the initial read finishes', async () => {
    let release!: () => void;
    backend.readRuleYaml.mockImplementationOnce(() => new Promise((resolve) => {
      release = () => resolve({
        path: '/home/u/.sssd-inspector/rules.yaml',
        scope: 'user',
        exists: true,
        bytes: 10,
        content: 'rules:\n  - name: "x"\n',
      });
    }));
    render(<Studio />);

    expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled();
    expect(screen.getByRole('button', { name: 'Validate' })).toBeDisabled();
    expect(screen.getByLabelText('rules.yaml')).toBeDisabled();
    expect(screen.getByText('Loading the document…')).toBeInTheDocument();

    await waitFor(() => expect(backend.readRuleYaml).toHaveBeenCalledWith('user'));
    await act(async () => { release(); });
    await waitFor(() => expect(screen.getByRole('button', { name: 'Save' })).toBeEnabled());
    expect(screen.getByRole('button', { name: 'Validate' })).toBeEnabled();
  });

  it('loads the current document of the selected scope', async () => {
    render(<Studio />);
    await waitFor(() => expect(backend.readRuleYaml).toHaveBeenCalledWith('user'));
    // getByDisplayValue does not match a <textarea> whose value was set by
    // state after mount, so read the value off the element directly.
    const editor = await screen.findByLabelText('rules.yaml') as HTMLTextAreaElement;
    expect(editor.value).toBe('rules:\n  - name: "x"\n');
  });

  it('reloads when the scope changes, so the editor never mixes scopes', async () => {
    const user = userEvent.setup();
    render(<Studio />);
    await waitFor(() => expect(backend.readRuleYaml).toHaveBeenCalledWith('user'));
    await user.click(screen.getByRole('radio', { name: /System/ }));
    await waitFor(() => expect(backend.readRuleYaml).toHaveBeenCalledWith('system'));
  });

  it('renders the verdict returned by the Go validator', async () => {
    const user = userEvent.setup();
    backend.validateRuleYaml.mockResolvedValue(makeValidation(false));
    render(<Studio />);
    await user.click(await screen.findByRole('button', { name: 'Validate' }));
    await waitFor(() => expect(screen.getByTestId('rule-verdict')).toHaveTextContent('Not valid'));
    expect(screen.getByText(/missing patterns or message/)).toBeInTheDocument();
  });

  it('reports a refused save as refused, with the diagnostics', async () => {
    const user = userEvent.setup();
    backend.saveRuleYaml.mockResolvedValue({ path: '/home/u/.sssd-inspector/rules.yaml', scope: 'user', saved: false, bytes: 0, validation: makeValidation(false) });
    render(<Studio />);
    await user.click(await screen.findByRole('button', { name: 'Save' }));
    await waitFor(() => expect(screen.getByTestId('rule-verdict')).toHaveTextContent('Not valid'));
    expect(screen.queryByTestId('save-result')).toBeNull();
  });

  it('confirms a successful save and refreshes the inventory', async () => {
    const user = userEvent.setup();
    render(<Studio />);
    const callsBefore = backend.listDefinitions.mock.calls.length;
    await user.click(await screen.findByRole('button', { name: 'Save' }));
    await waitFor(() => expect(screen.getByTestId('save-result')).toHaveTextContent('Saved to'));
    await waitFor(() => expect(backend.listDefinitions.mock.calls.length).toBeGreaterThan(callsBefore));
  });

  it('inserts a valid starter document the loader would accept', async () => {
    const user = userEvent.setup();
    backend.readRuleYaml.mockResolvedValue({ path: '/home/u/.sssd-inspector/rules.yaml', scope: 'user', exists: false, bytes: 0, content: '' });
    render(<Studio />);
    await user.click(await screen.findByRole('button', { name: 'Insert template' }));
    const editor = screen.getByLabelText('rules.yaml') as HTMLTextAreaElement;
    expect(editor.value).toContain('rules:');
    expect(editor.value).toContain('severity: warning');
  });

  it('keeps an unsaved rules.yaml draft across document switches', async () => {
    const user = userEvent.setup();
    backend.readNextStepsYaml.mockResolvedValue({
      path: '/home/u/.sssd-inspector/next_steps.yaml',
      scope: 'user',
      exists: true,
      bytes: 15,
      content: 'next_steps: []\n',
    });
    render(<Studio />);
    const editor = await screen.findByLabelText('rules.yaml') as HTMLTextAreaElement;
    await waitFor(() => expect(editor.value).toBe('rules:\n  - name: "x"\n'));

    await user.clear(editor);
    await user.type(editor, 'rules: draft');
    await user.click(screen.getByRole('radio', { name: /Next steps \(next_steps\.yaml\)/ }));
    const nextEditor = await screen.findByLabelText('next_steps.yaml') as HTMLTextAreaElement;
    await waitFor(() => expect(nextEditor.value).toBe('next_steps: []\n'));

    await user.click(screen.getByRole('radio', { name: /Rules \(rules\.yaml\)/ }));
    const rulesEditor = await screen.findByLabelText('rules.yaml') as HTMLTextAreaElement;
    await waitFor(() => expect(backend.readRuleYaml).toHaveBeenCalledTimes(2));
    await waitFor(() => expect(rulesEditor.value).toBe('rules: draft'));
    expect(screen.getByText(/unsaved changes/)).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(backend.saveRuleYaml).toHaveBeenCalledWith('rules: draft', 'user'));
  });

  it('keeps an unsaved rules.yaml draft across scope switches', async () => {
    const user = userEvent.setup();
    const userDoc = {
      path: '/home/u/.sssd-inspector/rules.yaml',
      scope: 'user',
      exists: true,
      bytes: 25,
      content: 'rules:\n  - name: "user"\n',
    };
    const systemDoc = {
      path: '/etc/sssd-inspector/rules.yaml',
      scope: 'system',
      exists: true,
      bytes: 27,
      content: 'rules:\n  - name: "system"\n',
    };
    backend.readRuleYaml
      .mockResolvedValueOnce(userDoc)
      .mockResolvedValueOnce(systemDoc)
      .mockResolvedValueOnce(userDoc);
    render(<Studio />);
    const editor = await screen.findByLabelText('rules.yaml') as HTMLTextAreaElement;
    await waitFor(() => expect(editor.value).toBe(userDoc.content));

    await user.clear(editor);
    await user.type(editor, 'rules: draft');
    await user.click(screen.getByRole('radio', { name: /System/ }));
    await waitFor(() => expect(editor.value).toBe(systemDoc.content));

    await user.click(screen.getByRole('radio', { name: /User/ }));
    await waitFor(() => expect(backend.readRuleYaml).toHaveBeenLastCalledWith('user'));
    await waitFor(() => expect(editor.value).toBe('rules: draft'));
    expect(screen.getByText(/unsaved changes/)).toBeInTheDocument();
  });
});

describe('DefinitionsStudio — next steps editor', () => {
  const switchToNextSteps = async (user: ReturnType<typeof userEvent.setup>) => {
    render(<Studio />);
    await waitFor(() => expect(backend.readRuleYaml).toHaveBeenCalledWith('user'));
    await user.click(screen.getByRole('radio', { name: /Next steps \(next_steps\.yaml\)/ }));
    await waitFor(() => expect(backend.readNextStepsYaml).toHaveBeenCalledWith('user'));
  };

  it('loads next_steps.yaml when next steps is selected', async () => {
    backend.readNextStepsYaml.mockResolvedValue({
      path: '/home/u/.sssd-inspector/next_steps.yaml',
      scope: 'user',
      exists: true,
      bytes: 15,
      content: 'next_steps: []\n',
    });
    const user = userEvent.setup();
    await switchToNextSteps(user);
    const editor = await screen.findByLabelText('next_steps.yaml') as HTMLTextAreaElement;
    expect(editor.value).toBe('next_steps: []\n');
    expect(screen.getByText(/Editing .*next_steps\.yaml/)).toBeInTheDocument();
  });

  it('validates next_steps through the Go validator and shows the entry count', async () => {
    backend.validateNextStepsYaml.mockResolvedValue(makeNextStepsValidation(false, 0, [
      { file: '<editor>', line: 7, message: 'next steps for rule "custom:x": step #1 has invalid risk "danger", skipped', severity: 0 },
    ]));
    const user = userEvent.setup();
    await switchToNextSteps(user);
    await user.click(screen.getByRole('button', { name: 'Validate' }));
    await waitFor(() => expect(screen.getByTestId('rule-verdict')).toHaveTextContent('Not valid'));
    expect(screen.getByTestId('rule-verdict')).toHaveTextContent('0 next-step entry(ies) would load');
    expect(screen.getByText(/invalid risk/)).toBeInTheDocument();
  });

  it('saves next_steps.yaml and refreshes the inventory', async () => {
    backend.readNextStepsYaml.mockResolvedValue({
      path: '/home/u/.sssd-inspector/next_steps.yaml',
      scope: 'user',
      exists: true,
      bytes: 16,
      content: 'next_steps: []\n\n',
    });
    const user = userEvent.setup();
    render(<Studio />);
    await waitFor(() => expect(backend.readRuleYaml).toHaveBeenCalledWith('user'));
    await user.click(screen.getByRole('radio', { name: /Next steps \(next_steps\.yaml\)/ }));
    await waitFor(() => expect(backend.readNextStepsYaml).toHaveBeenCalledWith('user'));
    const callsBefore = backend.listDefinitions.mock.calls.length;

    await user.click(screen.getByRole('button', { name: 'Save' }));

    await waitFor(() => expect(backend.saveNextStepsYaml).toHaveBeenCalledWith('next_steps: []\n\n', 'user'));
    expect(backend.saveRuleYaml).not.toHaveBeenCalled();
    await waitFor(() => expect(screen.getByTestId('save-result')).toHaveTextContent('next_steps.yaml'));
    await waitFor(() => expect(backend.listDefinitions.mock.calls.length).toBeGreaterThan(callsBefore));
  });

  it('inserts a valid next-steps starter document', async () => {
    const user = userEvent.setup();
    await switchToNextSteps(user);
    await user.click(screen.getByRole('button', { name: 'Insert template' }));
    const editor = screen.getByLabelText('next_steps.yaml') as HTMLTextAreaElement;
    expect(editor.value).toContain('next_steps:');
    expect(editor.value).toContain('rule_id:');
    expect(editor.value).toContain('risk: "read-only"');
  });

  it('clears the rules document while next_steps.yaml loads', async () => {
    let release!: () => void;
    backend.readNextStepsYaml.mockImplementationOnce(async () => {
      await new Promise<void>((resolve) => { release = resolve; });
      return {
        path: '/home/u/.sssd-inspector/next_steps.yaml',
        scope: 'user',
        exists: true,
        bytes: 16,
        content: 'next_steps: []\n\n',
      };
    });
    const user = userEvent.setup();
    await switchToNextSteps(user);

    const editor = screen.getByLabelText('next_steps.yaml') as HTMLTextAreaElement;
    expect(editor.value).toBe('');
    expect(editor).toBeDisabled();
    expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled();
    expect(screen.getByRole('button', { name: 'Validate' })).toBeDisabled();

    release();
    await waitFor(() => expect(editor.value).toBe('next_steps: []\n\n'));
    expect(editor).toBeEnabled();
    expect(screen.getByRole('button', { name: 'Save' })).toBeEnabled();
  });

  it('ignores a stale rules.yaml response after switching to next_steps.yaml', async () => {
    const staleContent = 'rules:\n  - name: "stale-rule"\n';
    let releaseRules!: () => void;
    backend.readRuleYaml.mockImplementationOnce(() => new Promise((resolve) => {
      releaseRules = () => resolve({
        path: '/home/u/.sssd-inspector/rules.yaml',
        scope: 'user',
        exists: true,
        bytes: staleContent.length,
        content: staleContent,
      });
    }));
    backend.readNextStepsYaml.mockResolvedValueOnce({
      path: '/home/u/.sssd-inspector/next_steps.yaml',
      scope: 'user',
      exists: true,
      bytes: 16,
      content: 'next_steps: []\n\n',
    });
    const user = userEvent.setup();
    render(<Studio />);
    await waitFor(() => expect(backend.readRuleYaml).toHaveBeenCalledWith('user'));
    expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled();

    await user.click(screen.getByRole('radio', { name: /Next steps \(next_steps\.yaml\)/ }));
    const editor = await screen.findByLabelText('next_steps.yaml') as HTMLTextAreaElement;
    await waitFor(() => expect(editor.value).toBe('next_steps: []\n\n'));

    await act(async () => { releaseRules(); });

    expect(editor.value).toBe('next_steps: []\n\n');
    expect(screen.queryByText(/stale-rule/)).toBeNull();
    expect(screen.getByText(/Editing .*next_steps\.yaml/)).toBeInTheDocument();
  });

  it('does not overwrite a document with text typed while it is loading', async () => {
    let release!: () => void;
    backend.readNextStepsYaml.mockImplementationOnce(async () => {
      await new Promise<void>((resolve) => { release = resolve; });
      return {
        path: '/home/u/.sssd-inspector/next_steps.yaml',
        scope: 'user',
        exists: true,
        bytes: 16,
        content: 'next_steps: []\n\n',
      };
    });
    const user = userEvent.setup();
    await switchToNextSteps(user);
    const editor = screen.getByLabelText('next_steps.yaml') as HTMLTextAreaElement;
    expect(editor).toBeDisabled();

    await user.type(editor, 'next_steps: typed');
    expect(editor.value).toBe('');

    release();
    await waitFor(() => expect(editor.value).toBe('next_steps: []\n\n'));
    expect(editor.value).toBe('next_steps: []\n\n');
    expect(editor).toBeEnabled();
  });

  it('ignores a stale read rejection after switching document', async () => {
    let rejectRules!: (error: Error) => void;
    backend.readRuleYaml.mockImplementationOnce(() => new Promise((_, reject) => {
      rejectRules = reject;
    }));
    backend.readNextStepsYaml.mockResolvedValueOnce({
      path: '/home/u/.sssd-inspector/next_steps.yaml',
      scope: 'user',
      exists: true,
      bytes: 16,
      content: 'next_steps: []\n\n',
    });
    const user = userEvent.setup();
    render(<Studio />);
    await waitFor(() => expect(backend.readRuleYaml).toHaveBeenCalledWith('user'));

    await user.click(screen.getByRole('radio', { name: /Next steps \(next_steps\.yaml\)/ }));
    const editor = await screen.findByLabelText('next_steps.yaml') as HTMLTextAreaElement;
    await waitFor(() => expect(editor.value).toBe('next_steps: []\n\n'));

    await act(async () => { rejectRules(new Error('stale read failed')); });

    expect(screen.queryByTestId('status-message')).toBeNull();
    expect(screen.queryByText(/stale read failed/)).toBeNull();
    expect(editor.value).toBe('next_steps: []\n\n');
    expect(editor).toBeEnabled();
    expect(screen.getByRole('button', { name: 'Save' })).toBeEnabled();
  });

  it('does not clear docLoading when a stale read settles before the current read', async () => {
    let releaseRules!: () => void;
    let releaseNextSteps!: () => void;
    backend.readRuleYaml.mockImplementationOnce(() => new Promise((resolve) => {
      releaseRules = () => resolve({
        path: '/home/u/.sssd-inspector/rules.yaml',
        scope: 'user',
        exists: true,
        bytes: 25,
        content: 'rules:\n  - name: "stale"\n',
      });
    }));
    backend.readNextStepsYaml.mockImplementationOnce(() => new Promise((resolve) => {
      releaseNextSteps = () => resolve({
        path: '/home/u/.sssd-inspector/next_steps.yaml',
        scope: 'user',
        exists: true,
        bytes: 16,
        content: 'next_steps: []\n\n',
      });
    }));
    const user = userEvent.setup();
    render(<Studio />);
    await waitFor(() => expect(backend.readRuleYaml).toHaveBeenCalledWith('user'));

    await user.click(screen.getByRole('radio', { name: /Next steps \(next_steps\.yaml\)/ }));
    await waitFor(() => expect(backend.readNextStepsYaml).toHaveBeenCalledWith('user'));
    const editor = screen.getByLabelText('next_steps.yaml') as HTMLTextAreaElement;
    expect(screen.getByText('Loading the document…')).toBeInTheDocument();

    await act(async () => { releaseRules(); });

    expect(screen.getByText('Loading the document…')).toBeInTheDocument();
    expect(editor).toBeDisabled();
    expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled();
    expect(screen.getByRole('button', { name: 'Validate' })).toBeDisabled();

    await act(async () => { releaseNextSteps(); });
    await waitFor(() => expect(editor.value).toBe('next_steps: []\n\n'));
    expect(editor).toBeEnabled();
    expect(screen.getByRole('button', { name: 'Save' })).toBeEnabled();
  });

  it('ignores a stale next_steps.yaml response after the scope changes', async () => {
    const staleDoc = {
      path: '/home/u/.sssd-inspector/next_steps.yaml',
      scope: 'user',
      exists: true,
      bytes: 16,
      content: 'next_steps: []\n\n',
    };
    const systemContent = 'next_steps:\n  - rule_id: "system"\n';
    let releaseStale!: () => void;
    backend.readNextStepsYaml
      .mockImplementationOnce(() => new Promise((resolve) => { releaseStale = () => resolve(staleDoc); }))
      .mockResolvedValueOnce({
        path: '/etc/sssd-inspector/next_steps.yaml',
        scope: 'system',
        exists: true,
        bytes: systemContent.length,
        content: systemContent,
      });
    const user = userEvent.setup();
    await switchToNextSteps(user);

    await user.click(screen.getByRole('radio', { name: /System/ }));
    const editor = screen.getByLabelText('next_steps.yaml') as HTMLTextAreaElement;
    await waitFor(() => expect(editor.value).toBe(systemContent));

    await act(async () => { releaseStale(); });

    expect(editor.value).toBe(systemContent);
    expect(screen.getByText(/Editing \/etc\/sssd-inspector\/next_steps\.yaml/)).toBeInTheDocument();
  });

  it('ignores a stale validation result after switching document', async () => {
    let releaseValidation!: () => void;
    backend.readNextStepsYaml.mockResolvedValueOnce({
      path: '/home/u/.sssd-inspector/next_steps.yaml',
      scope: 'user',
      exists: true,
      bytes: 16,
      content: 'next_steps: []\n\n',
    });
    backend.validateRuleYaml.mockImplementationOnce(() => new Promise((resolve) => {
      releaseValidation = () => resolve(makeValidation(false));
    }));
    const user = userEvent.setup();
    render(<Studio />);
    const rulesEditor = await screen.findByLabelText('rules.yaml') as HTMLTextAreaElement;
    await waitFor(() => expect(rulesEditor.value).toBe('rules:\n  - name: "x"\n'));

    await user.click(screen.getByRole('button', { name: 'Validate' }));
    await waitFor(() => expect(backend.validateRuleYaml).toHaveBeenCalled());
    await user.click(screen.getByRole('radio', { name: /Next steps \(next_steps\.yaml\)/ }));
    const nextEditor = await screen.findByLabelText('next_steps.yaml') as HTMLTextAreaElement;
    await waitFor(() => expect(nextEditor.value).toBe('next_steps: []\n\n'));

    await act(async () => { releaseValidation(); });

    expect(screen.queryByTestId('rule-verdict')).toBeNull();
    expect(nextEditor.value).toBe('next_steps: []\n\n');
  });

  it('ignores a stale save result after switching scope', async () => {
    const systemContent = 'rules:\n  - name: "system"\n';
    backend.readRuleYaml
      .mockResolvedValueOnce({
        path: '/home/u/.sssd-inspector/rules.yaml',
        scope: 'user',
        exists: true,
        bytes: 25,
        content: 'rules:\n  - name: "user"\n',
      })
      .mockResolvedValueOnce({
        path: '/etc/sssd-inspector/rules.yaml',
        scope: 'system',
        exists: true,
        bytes: systemContent.length,
        content: systemContent,
      });
    let releaseSave!: () => void;
    backend.saveRuleYaml.mockImplementationOnce(() => new Promise((resolve) => {
      releaseSave = () => resolve({
        path: '/home/u/.sssd-inspector/rules.yaml',
        scope: 'user',
        saved: true,
        bytes: 25,
        validation: makeValidation(true),
      });
    }));
    const user = userEvent.setup();
    render(<Studio />);
    const editor = await screen.findByLabelText('rules.yaml') as HTMLTextAreaElement;
    await waitFor(() => expect(editor.value).toBe('rules:\n  - name: "user"\n'));

    await user.click(screen.getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(backend.saveRuleYaml).toHaveBeenCalled());
    await user.click(screen.getByRole('radio', { name: /System/ }));
    await waitFor(() => expect(editor.value).toBe(systemContent));

    await act(async () => { releaseSave(); });

    expect(screen.queryByTestId('save-result')).toBeNull();
    expect(editor.value).toBe(systemContent);
    expect(screen.getByText(/Editing \/etc\/sssd-inspector\/rules\.yaml/)).toBeInTheDocument();
  });

  it('does not show an empty path when the new document cannot be read', async () => {
    backend.readNextStepsYaml.mockRejectedValueOnce(new Error('permission denied'));
    const user = userEvent.setup();
    await switchToNextSteps(user);

    await waitFor(() => expect(screen.getByTestId('status-message')).toHaveTextContent('permission denied'));
    expect(screen.getByText(/No document loaded in the user scope — a save creates it/)).toBeInTheDocument();
    expect(screen.queryByText(/a save creates\s*$/)).toBeNull();
  });

  it('keeps Save and Validate disabled after a read error until a reload succeeds', async () => {
    backend.readNextStepsYaml.mockRejectedValueOnce(new Error('permission denied'));
    const user = userEvent.setup();
    await switchToNextSteps(user);

    await waitFor(() => expect(screen.getByTestId('status-message')).toHaveTextContent('permission denied'));
    expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled();
    expect(screen.getByRole('button', { name: 'Validate' })).toBeDisabled();

    backend.readNextStepsYaml.mockResolvedValueOnce({
      path: '/home/u/.sssd-inspector/next_steps.yaml',
      scope: 'user',
      exists: true,
      bytes: 16,
      content: 'next_steps: []\n\n',
    });
    await user.click(screen.getByRole('button', { name: 'Reload from disk' }));

    await waitFor(() => {
      const editor = screen.getByLabelText('next_steps.yaml') as HTMLTextAreaElement;
      expect(editor.value).toBe('next_steps: []\n\n');
    });
    expect(screen.getByRole('button', { name: 'Save' })).toBeEnabled();
    expect(screen.getByRole('button', { name: 'Validate' })).toBeEnabled();
  });

  it('keeps the editor disabled after a read error until a reload succeeds', async () => {
    backend.readNextStepsYaml.mockRejectedValueOnce(new Error('permission denied'));
    const user = userEvent.setup();
    await switchToNextSteps(user);

    await waitFor(() => expect(screen.getByTestId('status-message')).toHaveTextContent('permission denied'));
    const editor = screen.getByLabelText('next_steps.yaml') as HTMLTextAreaElement;
    expect(editor).toBeDisabled();
    await user.type(editor, 'typed after error');
    expect(editor.value).toBe('');

    backend.readNextStepsYaml.mockResolvedValueOnce({
      path: '/home/u/.sssd-inspector/next_steps.yaml',
      scope: 'user',
      exists: true,
      bytes: 16,
      content: 'next_steps: []\n\n',
    });
    await user.click(screen.getByRole('button', { name: 'Reload from disk' }));
    await waitFor(() => expect(editor.value).toBe('next_steps: []\n\n'));
    expect(editor).toBeEnabled();
  });

  it('keeps Save and Validate disabled after a failed scope switch until a reload succeeds', async () => {
    const systemContent = 'rules:\n  - name: "system"\n';
    backend.readRuleYaml
      .mockResolvedValueOnce({
        path: '/home/u/.sssd-inspector/rules.yaml',
        scope: 'user',
        exists: true,
        bytes: 25,
        content: 'rules:\n  - name: "user"\n',
      })
      .mockRejectedValueOnce(new Error('permission denied'))
      .mockResolvedValueOnce({
        path: '/etc/sssd-inspector/rules.yaml',
        scope: 'system',
        exists: true,
        bytes: systemContent.length,
        content: systemContent,
      });
    const user = userEvent.setup();
    render(<Studio />);
    const editor = await screen.findByLabelText('rules.yaml') as HTMLTextAreaElement;
    await waitFor(() => expect(editor.value).toBe('rules:\n  - name: "user"\n'));

    await user.click(screen.getByRole('radio', { name: /System/ }));
    await waitFor(() => expect(screen.getByTestId('status-message')).toHaveTextContent('permission denied'));
    expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled();
    expect(screen.getByRole('button', { name: 'Validate' })).toBeDisabled();

    await user.click(screen.getByRole('button', { name: 'Reload from disk' }));
    await waitFor(() => expect(editor.value).toBe(systemContent));
    expect(screen.getByRole('button', { name: 'Save' })).toBeEnabled();
    expect(screen.getByRole('button', { name: 'Validate' })).toBeEnabled();
  });
});

describe('DefinitionsStudio — dry run', () => {
  it('refuses to run without a target', async () => {
    const user = userEvent.setup();
    render(<Studio />);
    await user.click(await screen.findByRole('button', { name: 'Run dry-run' }));
    expect(backend.testRulesAgainst).not.toHaveBeenCalled();
    expect(screen.getByText(/Select a supportconfig file or directory/)).toBeInTheDocument();
  });

  it('shows which rules fire and which do not, with the evidence line', async () => {
    const user = userEvent.setup();
    backend.testRulesAgainst.mockResolvedValue(makeDryRun());
    render(<Studio />);
    const input = screen.getByLabelText('Supportconfig archive or directory');
    await user.type(input, '/tmp/sc.txz');
    await user.click(screen.getByRole('button', { name: 'Run dry-run' }));
    await waitFor(() => expect(screen.getByTestId('dry-run-fired')).toHaveTextContent('fires'));
    expect(screen.getByTestId('dry-run-silent')).toHaveTextContent('does not fire');
    expect(screen.getByText('ldap_default_authtok = rc4-hmac')).toBeInTheDocument();
  });
});

