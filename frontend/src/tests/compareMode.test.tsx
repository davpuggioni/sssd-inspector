// compareMode.test.tsx — differential analysis (-compare) in the window.
//
// The mode has two inputs instead of one, and the CLI's rules apply to both:
// two supportconfig paths, archive or directory. These tests drive the real
// shell and pin the wiring — the second input only exists in this mode, both
// paths are validated, the right binding is called, and the diff reaches the
// screen.
import { describe, expect, it, vi, beforeEach } from 'vitest';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { mockBackend } from './helpers';

const backend = mockBackend();
vi.mock('../api/backend', () => backend);

const { App } = await import('../App');

beforeEach(() => {
  Object.assign(backend, mockBackend());
});

async function switchToCompare(user: ReturnType<typeof userEvent.setup>) {
  await user.selectOptions(screen.getByLabelText('Analysis mode'), 'compare');
}

// compareTwoArchives fills both inputs and runs the diff: what every test
// that inspects a finished comparison needs first.
async function compareTwoArchives(user: ReturnType<typeof userEvent.setup>, anonymize = false) {
  render(<App />);
  await switchToCompare(user);
  if (anonymize) {
    await user.click(screen.getByRole('checkbox', { name: /Anonymize PII/ }));
  }
  await user.type(screen.getByLabelText('Supportconfig A path'), '/tmp/a.txz');
  await user.type(screen.getByLabelText('Supportconfig B path'), '/tmp/b.txz');
  await user.click(screen.getByRole('button', { name: 'Compare' }));
}

describe('App — compare mode', () => {
  it('shows the second path input only in compare mode', async () => {
    const user = userEvent.setup();
    render(<App />);
    expect(screen.queryByLabelText('Supportconfig B path')).toBeNull();

    await switchToCompare(user);
    expect(screen.getByLabelText('Supportconfig B path')).toBeInTheDocument();

    await user.selectOptions(screen.getByLabelText('Analysis mode'), 'supportconfig');
    expect(screen.queryByLabelText('Supportconfig B path')).toBeNull();
  });

  it('requires both paths before calling the backend', async () => {
    const user = userEvent.setup();
    render(<App />);
    await switchToCompare(user);
    await user.type(screen.getByLabelText('Supportconfig A path'), '/tmp/a.txz');
    await user.click(screen.getByRole('button', { name: 'Compare' }));

    expect(backend.compare).not.toHaveBeenCalled();
    expect(screen.getByTestId('status-message')).toHaveTextContent('two supportconfigs');
  });

  it('applies the archive rules to the second path too', async () => {
    const user = userEvent.setup();
    render(<App />);
    await switchToCompare(user);
    await user.type(screen.getByLabelText('Supportconfig A path'), '/tmp/a.txz');
    await user.type(screen.getByLabelText('Supportconfig B path'), '/tmp/notes.txt');
    await user.click(screen.getByRole('button', { name: 'Compare' }));

    expect(backend.compare).not.toHaveBeenCalled();
    expect(screen.getByTestId('status-message')).toHaveTextContent('Supportconfig B');
  });

  it('compares the two archives and renders the delta', async () => {
    const user = userEvent.setup();
    await compareTwoArchives(user);

    await waitFor(() => expect(backend.compare).toHaveBeenCalledWith('/tmp/a.txz', '/tmp/b.txz', false));
    expect(backend.analyze).not.toHaveBeenCalled();

    expect(await screen.findByRole('heading', { name: 'Comparison Report' })).toBeInTheDocument();
    expect(screen.getByText('+18')).toBeInTheDocument();
    expect(screen.getByText('Resolver slow')).toBeInTheDocument();
    expect(screen.getByText('Weak cipher negotiated')).toBeInTheDocument();
    expect(screen.getByText('1111222233334444')).toBeInTheDocument();
    expect(screen.getByText('5555666677778888')).toBeInTheDocument();
  });

  it('does not store a comparison as the last session', async () => {
    const user = userEvent.setup();
    await compareTwoArchives(user, true);

    await waitFor(() => expect(backend.compare).toHaveBeenCalledWith('/tmp/a.txz', '/tmp/b.txz', true));
    // A comparison is not a ReportData: there is nothing the session could
    // restore, and the store must not be asked to try.
    expect(backend.saveLastSession).not.toHaveBeenCalled();
  });

  it('exports the differential JSON the CLI writes', async () => {
    const user = userEvent.setup();
    await compareTwoArchives(user);
    await screen.findByRole('heading', { name: 'Comparison Report' });

    await user.click(screen.getByRole('button', { name: 'Export diff JSON' }));

    await waitFor(() => expect(backend.saveCompareJson).toHaveBeenCalledTimes(1));
    expect(backend.saveCompareJson).toHaveBeenCalledWith(expect.objectContaining({ score_delta: 18 }));
    expect(screen.getByTestId('status-message')).toHaveTextContent('Comparison JSON saved to: compare_report.json');
  });

  it('exports the differential text the CLI prints', async () => {
    const user = userEvent.setup();
    await compareTwoArchives(user);
    await screen.findByRole('heading', { name: 'Comparison Report' });

    await user.click(screen.getByRole('button', { name: 'Export diff TXT' }));

    await waitFor(() => expect(backend.saveCompareTxt).toHaveBeenCalledTimes(1));
    expect(backend.saveCompareTxt).toHaveBeenCalledWith(
      expect.objectContaining({ score_delta: 18 }),
      '/tmp/a.txz',
      '/tmp/b.txz',
    );
    expect(screen.getByTestId('status-message')).toHaveTextContent('Comparison TXT saved to: compare_report.txt');
  });

  it('redacts both input paths from an anonymized diff TXT export', async () => {
    const user = userEvent.setup();
    await compareTwoArchives(user, true);
    await screen.findByRole('heading', { name: 'Comparison Report' });

    await user.click(screen.getByRole('button', { name: 'Export diff TXT' }));

    await waitFor(() => expect(backend.saveCompareTxt).toHaveBeenCalledTimes(1));
    expect(backend.saveCompareTxt).toHaveBeenCalledWith(
      expect.objectContaining({ score_delta: 18 }),
      'archive',
      'archive',
    );
  });

  it('browses the second path with its own dialog button', async () => {
    const user = userEvent.setup();
    backend.openFileBrowser.mockResolvedValueOnce('/tmp/b.txz');
    render(<App />);
    await switchToCompare(user);
    await user.click(screen.getByTitle('Select the second supportconfig to compare'));

    await waitFor(() => expect(screen.getByLabelText('Supportconfig B path')).toHaveValue('/tmp/b.txz'));
    expect(screen.getByLabelText('Supportconfig A path')).toHaveValue('');
  });
});
