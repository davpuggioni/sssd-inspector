// logDirMode.test.tsx — raw SSSD log mode (-logdir) in the window.
//
// The CLI has analyzed raw logs for a while; the window did not. These tests
// drive the real shell through the mode switch and pin the wiring: the right
// binding is called, the flags reach it, the directory dialog replaces the
// archive dialog, and an archive in the wrong mode is refused before any
// backend call.
import { describe, expect, it, vi, beforeEach } from 'vitest';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { makeReport, mockBackend } from './helpers';

const backend = mockBackend();
vi.mock('../api/backend', () => backend);

const { App } = await import('../App');

beforeEach(() => {
  Object.assign(backend, mockBackend());
});

async function switchToLogMode(user: ReturnType<typeof userEvent.setup>) {
  await user.selectOptions(screen.getByLabelText('Analysis mode'), 'logdir');
}

describe('App — raw SSSD log mode', () => {
  it('analyzes a log directory through AnalyzeLogDir', async () => {
    const user = userEvent.setup();
    render(<App />);
    await switchToLogMode(user);
    await user.type(screen.getByLabelText('SSSD log directory path'), '/var/log/sssd');
    await user.click(screen.getByRole('button', { name: 'Analyze' }));

    await waitFor(() => expect(backend.analyzeLogDir).toHaveBeenCalledWith('/var/log/sssd', false));
    expect(backend.analyze).not.toHaveBeenCalled();
    // The raw-log report reaches the screen like any other.
    expect(await screen.findByText('Analysis Report')).toBeInTheDocument();
    expect(screen.getAllByText(/N\/A \(raw log mode\)/).length).toBeGreaterThan(0);
  });

  it('passes the anonymize flag and remembers that run', async () => {
    const user = userEvent.setup();
    render(<App />);
    await switchToLogMode(user);
    await user.click(screen.getByRole('checkbox', { name: /Anonymize PII/ }));
    await user.type(screen.getByLabelText('SSSD log directory path'), '/var/log/sssd');
    await user.click(screen.getByRole('button', { name: 'Analyze' }));

    await waitFor(() => expect(backend.analyzeLogDir).toHaveBeenCalledWith('/var/log/sssd', true));
    await waitFor(() => expect(backend.saveLastSession).toHaveBeenCalled());
    expect(backend.saveLastSession).toHaveBeenCalledWith(expect.anything(), true, 'logdir');
  });

  it('reopens a saved raw-log session in raw-log mode', async () => {
    backend.loadLastSession.mockResolvedValueOnce({
      version: 1,
      saved_at: '2026-10-02T08:00:00Z',
      mode: 'logdir',
      report: makeReport({ timestamp: '2026-10-02 07:59:00', hostname: 'N/A (raw log mode)' }),
    });
    const user = userEvent.setup();
    render(<App />);

    expect(await screen.findByText(/Restored the last anonymized analysis/)).toBeInTheDocument();
    expect(screen.getByLabelText('Analysis mode')).toHaveValue('logdir');

    // The restored mode is not cosmetic: the next run stays on the raw-log
    // binding with the directory path, without touching the selector.
    await user.type(screen.getByLabelText('SSSD log directory path'), '/var/log/sssd');
    await user.click(screen.getByRole('button', { name: 'Analyze' }));
    await waitFor(() => expect(backend.analyzeLogDir).toHaveBeenCalledWith('/var/log/sssd', false));
    expect(backend.analyze).not.toHaveBeenCalled();
  });

  it('refuses an archive pasted in raw-log mode', async () => {
    const user = userEvent.setup();
    render(<App />);
    await switchToLogMode(user);
    await user.type(screen.getByLabelText('SSSD log directory path'), '/tmp/supportconfig.txz');
    await user.click(screen.getByRole('button', { name: 'Analyze' }));

    expect(backend.analyzeLogDir).not.toHaveBeenCalled();
    expect(backend.analyze).not.toHaveBeenCalled();
    expect(screen.getByTestId('status-message')).toHaveTextContent('switch the analysis mode to Supportconfig');
  });

  it('browses with the directory dialog in raw-log mode', async () => {
    const user = userEvent.setup();
    backend.openDirectoryBrowser.mockResolvedValueOnce('/var/log/sssd');
    render(<App />);
    await switchToLogMode(user);
    await user.click(screen.getByRole('button', { name: 'Browse...' }));

    await waitFor(() => expect(screen.getByLabelText('SSSD log directory path')).toHaveValue('/var/log/sssd'));
    expect(backend.openDirectoryBrowser).toHaveBeenCalled();
    expect(backend.openFileBrowser).not.toHaveBeenCalled();
  });

  it('asks for a log directory, not a supportconfig, when the path is empty', async () => {
    const user = userEvent.setup();
    render(<App />);
    await switchToLogMode(user);
    await user.click(screen.getByRole('button', { name: 'Analyze' }));

    expect(backend.analyzeLogDir).not.toHaveBeenCalled();
    expect(screen.getByTestId('status-message')).toHaveTextContent('directory of SSSD logs');
  });
});
