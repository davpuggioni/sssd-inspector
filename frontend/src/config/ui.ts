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
    COMPARE: 'Compare',
    EXPORT_PDF: '📄 Export PDF',
    EXPORT_TXT: '📝 Export TXT',
    EXPORT_HTML: '🌐 Export HTML',
    ZOOM_IN: 'A+',
    ZOOM_OUT: 'A-',
  },
  PLACEHOLDERS: {
    FILE_PATH: 'Select or paste path to supportconfig.txz...',
    LOG_DIR: 'Select or paste path to a directory of *.log files...',
    COMPARE_B: 'Select or paste path to the second supportconfig...',
  },
  TOOLTIPS: {
    ANONYMIZE:
      'Redacts addresses, host names, accounts, domains, DNs and sssd.conf identity values from the report; the bind password is always hidden',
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
  { key: 'compare', label: 'Compare', hint: 'Differential analysis between two supportconfigs (-compare)' },
] as const;

export type AnalysisMode = (typeof ANALYSIS_MODES)[number]['key'];

/**
 * How the primary input reads in each mode. One map instead of a ternary per
 * attribute: in compare mode the field is the first of two supportconfigs, so it
 * must say "A" or the reader cannot tell the two identical inputs apart.
 */
export const MODE_INPUTS: Record<AnalysisMode, { label: string; placeholder: string }> = {
  supportconfig: { label: 'Supportconfig path', placeholder: UI.PLACEHOLDERS.FILE_PATH },
  logdir: { label: 'SSSD log directory path', placeholder: UI.PLACEHOLDERS.LOG_DIR },
  compare: { label: 'Supportconfig A path', placeholder: UI.PLACEHOLDERS.FILE_PATH },
};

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
