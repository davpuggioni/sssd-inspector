// ui.ts — the user-visible strings and the zoom limits.
//
// This replaces config/constants.js (320 lines of which the UI used nine
// entries) and config/FrontendConfig.js, neither of which the React app needs:
// nothing here is dynamic, and a value that is only read in one component
// belongs next to that component. Keep it typed and small — if a constant is
// used once, inline it and delete the entry.
export const UI = {
  APP_TITLE: 'SSSD Supportconfig Analyzer',
  BUTTONS: {
    BROWSE: 'Browse...',
    ANALYZE: 'Analyze',
    EXPORT_PDF: '📄 Export PDF',
    EXPORT_TXT: '📝 Export TXT',
    EXPORT_HTML: '🌐 Export HTML',
    ZOOM_IN: 'A+',
    ZOOM_OUT: 'A-',
  },
  PLACEHOLDERS: {
    FILE_PATH: 'Select or paste path to supportconfig.txz...',
    LOG_DIR: 'Select or paste path to a directory of *.log files...',
  },
  TOOLTIPS: {
    ANONYMIZE: 'Redacts IP Addresses and Domain Names from the report',
  },
} as const;

/**
 * What the analysis input is. The CLI has two entry points (-analyze and
 * -logdir) over two fundamentally different inputs — an archive layout and a
 * directory of raw logs — so the window offers the same split instead of
 * guessing from the path.
 */
export const ANALYSIS_MODES = [
  { key: 'supportconfig', label: 'Supportconfig', hint: 'Analyze a supportconfig archive or an extracted directory (-analyze)' },
  { key: 'logdir', label: 'SSSD logs', hint: 'Analyze raw SSSD log files in a directory (-logdir)' },
] as const;

export type AnalysisMode = (typeof ANALYSIS_MODES)[number]['key'];

/** Zoom bounds for the report view. */
export const ZOOM = {
  DEFAULT: 1.0,
  STEP: 0.1,
  MIN: 0.8,
  MAX: 1.5,
} as const;

/**
 * Archive formats the analyser accepts. Must stay in step with
 * constants.PatternSupportconfig in Go ("*.txz;*.tar.xz"), which is what the
 * open dialog offers and what extractIfArchive handles.
 */
export const SUPPORTED_EXTENSIONS = ['.txz', '.tar.xz'] as const;
