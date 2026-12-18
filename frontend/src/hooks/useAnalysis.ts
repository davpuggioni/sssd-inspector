// useAnalysis — the analysis flow: path input, browsing, run, exports, zoom and
// progress tracking. Keeps App.tsx free of imperative Wails plumbing.
import { useCallback, useEffect, useRef, useState } from 'react';
import { UI, ZOOM } from '../config/ui';
import type { AnalysisMode } from '../config/ui';
import { validateArchivePath, validateLogDirPath } from '../utils/fileValidation';
import * as backend from '../api/backend';
import type { ComparisonReport, ReportData } from '../api/backend';
import type { StatusApi } from './useStatus';

export interface ProgressState {
  message: string;
  percentage: number;
}

/** The differential report plus the two inputs it came from. */
export interface ComparisonState {
  report: ComparisonReport;
  pathA: string;
  pathB: string;
  /** True when the comparison was produced with PII anonymization. */
  anonymized?: boolean;
}

export interface AnalysisApi {
  /** What the path points at: a supportconfig, raw logs (-logdir) or a diff. */
  mode: AnalysisMode;
  setMode: (mode: AnalysisMode) => void;
  path: string;
  setPath: (value: string) => void;
  /** The second supportconfig, used only in compare mode. */
  comparePath: string;
  setComparePath: (value: string) => void;
  comparison: ComparisonState | null;
  anonymize: boolean;
  setAnonymize: (value: boolean) => void;
  busy: boolean;
  progress: ProgressState | null;
  report: ReportData | null;
  error: string | null;
  zoom: number;
  analyzeLabel: string;
  browse: () => void;
  browseSecond: () => void;
  run: () => void;
  acceptDroppedPath: (path: string) => void;
  zoomIn: () => void;
  zoomOut: () => void;
  exportPdf: () => void;
  exportTxt: () => void;
  exportHtml: () => void;
  exportJson: () => void;
  exportCompareJson: () => void;
  exportCompareTxt: () => void;
  /** When the shown report came from the on-disk session, its save time. */
  restoredAt: string | null;
}

const INITIAL_PROGRESS: ProgressState = { message: 'Starting analysis...', percentage: 0 };

function errorText(error: unknown): string {
  return error instanceof Error ? error.message : String(error);
}

/** What the current mode expects: raw logs are not archives, and vice versa. */
function validateForMode(mode: AnalysisMode, candidate: string) {
  return mode === 'logdir' ? validateLogDirPath(candidate) : validateArchivePath(candidate);
}

export function useAnalysis(status: StatusApi): AnalysisApi {
  const { show } = status;
  const [mode, setMode] = useState<AnalysisMode>('supportconfig');
  const [path, setPath] = useState('');
  const [comparePath, setComparePath] = useState('');
  const [anonymize, setAnonymize] = useState(false);
  const [busy, setBusy] = useState(false);
  const [progress, setProgress] = useState<ProgressState | null>(null);
  const [report, setReport] = useState<ReportData | null>(null);
  const [comparison, setComparison] = useState<ComparisonState | null>(null);
  const [restoredAt, setRestoredAt] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [zoom, setZoom] = useState(1.0);
  // Whether an analysis is in flight. A ref, not state: the progress event
  // handler must see the current value without being re-subscribed, and Wails
  // delivers events independently of the promise that ends the run.
  const runActive = useRef(false);
  // Once the user has started an analysis, a late session restore must not
  // replace its result with the report from the previous run.
  const analysisStarted = useRef(false);

  // Progress events: subscribed once, so a re-render can never double-subscribe.
  useEffect(() => backend.onAnalyzeProgress((message, percentage) => {
    // A late event must not resurrect the progress panel of a finished run:
    // the final 100% tick can be delivered after the promise already resolved,
    // and a stuck bar over a finished report looks like a hung application.
    if (!runActive.current) {
      return;
    }
    setProgress({ message, percentage });
  }), []);

  // Reopen the last analysis. The Go side only ever stores anonymized reports,
  // so what comes back is safe to show; a corrupt or foreign-version file
  // returns an error, which is surfaced instead of being mistaken for a cold
  // start (a cache that stopped working must not look empty).
  useEffect(() => {
    let cancelled = false;
    void backend.loadLastSession()
      .then((state) => {
        if (cancelled || analysisStarted.current) {
          return;
        }
        if (!state || !state.report || !state.report.timestamp) {
          return;
        }
        setReport(state.report);
        // The mode comes back with the report, so a raw-log analysis reopens
        // on the directory input. Anything else is the default: the Go side
        // only ever stores one of the two.
        setMode(state.mode === 'logdir' ? 'logdir' : 'supportconfig');
        setRestoredAt(state.saved_at ?? null);
      })
      .catch((err) => {
        if (cancelled || analysisStarted.current) {
          return;
        }
        show(`The saved analysis was ignored: ${errorText(err)}`, 'warning');
      });
    return () => { cancelled = true; };
  }, [show]);

  // Definitions skipped while loading are reported by the backend; without this
  // banner a dropped rule file would be invisible (M0 gate).
  useEffect(() => backend.onDefinitionsWarning((diagnostics) => {
    if (Array.isArray(diagnostics) && diagnostics.length > 0) {
      show(
        `${diagnostics.length} definition problem(s) — some rules/articles were skipped. See the report for details.`,
        'warning',
      );
    }
  }), [show]);

  const warnAboutExtension = useCallback((candidate: string) => {
    const validation = validateForMode(mode, candidate);
    if (!validation.isValid) {
      show(validation.message, 'warning');
    }
  }, [mode, show]);

  const pickAndWarn = useCallback((apply: (value: string) => void) => {
    void (async () => {
      try {
        // Raw-log mode points at a directory, which the archive file filter
        // cannot select.
        const selected = mode === 'logdir'
          ? await backend.openDirectoryBrowser()
          : await backend.openFileBrowser();
        if (selected) {
          apply(selected);
          warnAboutExtension(selected);
        }
      } catch (err) {
        show(`Failed to open file browser: ${errorText(err)}`, 'error');
      }
    })();
  }, [mode, show, warnAboutExtension]);

  const browse = useCallback(() => pickAndWarn(setPath), [pickAndWarn]);
  // Compare mode has two inputs, so it has two pickers: one button filling the
  // second path from a different directory is the whole point of the mode.
  const browseSecond = useCallback(() => pickAndWarn(setComparePath), [pickAndWarn]);

  const acceptDroppedPath = useCallback((dropped: string) => {
    setPath(dropped);
    warnAboutExtension(dropped);
  }, [warnAboutExtension]);

  const run = useCallback(() => {
    void (async () => {
      if (runActive.current) {
        return;
      }
      const target = path.trim();
      const second = comparePath.trim();
      const emptyMessage = mode === 'logdir'
        ? 'Please select a directory of SSSD logs to analyze'
        : mode === 'compare'
          ? 'Please select the two supportconfigs to compare'
          : 'Please select a supportconfig file to analyze';
      if (!target || (mode === 'compare' && !second)) {
        show(emptyMessage, 'warning');
        return;
      }
      const validation = validateForMode(mode, target);
      if (!validation.isValid) {
        show(validation.message, 'warning');
        return;
      }
      if (mode === 'compare') {
        // Both sides follow the archive rules the CLI applies to -compare.
        const secondValidation = validateArchivePath(second);
        if (!secondValidation.isValid) {
          show(`Supportconfig B: ${secondValidation.message}`, 'warning');
          return;
        }
      }

      analysisStarted.current = true;
      setBusy(true);
      runActive.current = true;
      setProgress(INITIAL_PROGRESS);
      setReport(null);
      setComparison(null);
      // Reset the shown view state once, here: both run types need it and the
      // previous report must not survive a failed run.
      setRestoredAt(null);
      setZoom(1.0);
      setError(null);
      try {
        if (mode === 'compare') {
          const diff = await backend.compare(target, second, anonymize);
          setComparison({ report: diff, pathA: target, pathB: second, anonymized: anonymize });
          show('Comparison completed successfully', 'success');
        } else {
          const result = mode === 'logdir'
            ? await backend.analyzeLogDir(target, anonymize)
            : await backend.analyze(target, anonymize);
          setReport(result);
          show('Analysis completed successfully', 'success');
          // Remember the run so a restart reopens it. Only an anonymized result
          // is persisted (enforced again in Go); a failure to save must not
          // invalidate a successful analysis, so it is only reported. A
          // comparison is not a ReportData, so there is nothing to restore.
          if (anonymize) {
            try {
              await backend.saveLastSession(result, true, mode);
            } catch (saveError) {
              show(`The analysis was not saved for the next session: ${errorText(saveError)}`, 'warning');
            }
          }
        }
      } catch (err) {
        const message = errorText(err);
        setError(message);
        show(`Analysis failed: ${message}`, 'error');
      } finally {
        runActive.current = false;
        setProgress(null);
        setBusy(false);
      }
    })();
  }, [anonymize, comparePath, mode, path, show]);

  const zoomIn = useCallback(() => {
    setZoom((current) => Math.min(ZOOM.MAX, Math.round((current + ZOOM.STEP) * 10) / 10));
  }, []);

  const zoomOut = useCallback(() => {
    setZoom((current) => Math.max(ZOOM.MIN, Math.round((current - ZOOM.STEP) * 10) / 10));
  }, []);

  // PDF export prints the report through the webview: the Go SavePDF binding
  // expects base64 data from a frontend PDF generator, so the print path
  // (window.print, as in M0) keeps the feature without extra dependencies.
  const exportPdf = useCallback(() => {
    if (!report) {
      return;
    }
    show('Preparing PDF export...', 'info');
    const stamp = new Date().toISOString().replace(/T/, '_').replace(/:/g, '-').split('.')[0];
    const originalTitle = document.title;
    document.title = `SSSD_Analysis_Report_${stamp}`;
    window.print();
    document.title = originalTitle;
  }, [report, show]);

  const saveWith = useCallback(
    (label: string, save: (data: ReportData) => Promise<string>) => {
      void (async () => {
        if (!report) {
          return;
        }
        show(`Exporting ${label} report...`, 'info');
        try {
          const saved = await save(report);
          if (saved === backend.CANCELLED) {
            show('Export cancelled', 'info');
          } else {
            show(`${label} report saved to: ${saved}`, 'success');
          }
        } catch (err) {
          show(`Failed to export ${label.toLowerCase()}: ${errorText(err)}`, 'error');
        }
      })();
    },
    [report, show],
  );

  // The diff has its own export because it is not a ReportData: it is the
  // document the CLI writes to compare_report.json.
  // The two diff exports share one path: same guard, same cancel branch,
  // same messages; only the serializer and its noun differ.
  const exportCompare = useCallback(
    (noun: string, save: (state: ComparisonState) => Promise<string>) => {
      void (async () => {
        if (!comparison) {
          return;
        }
        show(`Exporting comparison ${noun}...`, 'info');
        try {
          const saved = await save(comparison);
          if (saved === backend.CANCELLED) {
            show('Export cancelled', 'info');
          } else {
            show(`Comparison ${noun} saved to: ${saved}`, 'success');
          }
        } catch (err) {
          show(`Failed to export comparison ${noun}: ${errorText(err)}`, 'error');
        }
      })();
    },
    [comparison, show],
  );

  const exportCompareJson = useCallback(
    () => exportCompare('JSON', (state) => backend.saveCompareJson(state.report)),
    [exportCompare],
  );
  const exportCompareTxt = useCallback(
    () => exportCompare('TXT', (state) => backend.saveCompareTxt(
      state.report,
      state.anonymized ? 'archive' : state.pathA,
      state.anonymized ? 'archive' : state.pathB,
    )),
    [exportCompare],
  );

  const exportTxt = useCallback(() => saveWith('Text', backend.saveTxt), [saveWith]);
  const exportHtml = useCallback(() => saveWith('HTML', backend.saveHtml), [saveWith]);
  const exportJson = useCallback(() => saveWith('JSON', backend.saveJson), [saveWith]);

  const runLabel = mode === 'compare' ? UI.BUTTONS.COMPARE : UI.BUTTONS.ANALYZE;
  const analyzeLabel = busy
    ? progress && progress.percentage > 0 && progress.percentage < 100
      ? `${progress.percentage}% - ${progress.message}`
      : `${runLabel}...`
    : runLabel;

  return {
    mode, setMode, path, setPath, comparePath, setComparePath, comparison,
    anonymize, setAnonymize, busy, progress, report, error, zoom,
    analyzeLabel, browse, browseSecond, run, acceptDroppedPath, zoomIn, zoomOut, exportPdf, exportTxt, exportHtml,
    exportJson, exportCompareJson, exportCompareTxt, restoredAt,
  };
}
