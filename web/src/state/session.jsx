import { createContext, useContext, useMemo, useReducer } from 'react';

/** @typedef {'overview'|'evidence'|'determinism'|'exports'} TabId */

// Session state holds only what the user is asking for: the knobs the CLI
// exposes, the rules sandbox and the boot status. Responses live in the
// resource cache, keyed by these values, so nothing here can go stale.

export const DEFAULT_CONTEXT_LINES = 1;
export const DEFAULT_VERIFY_RUNS = 5;
export const VERIFY_RUN_CHOICES = [2, 3, 5, 7, 10];
export const CONTEXT_CHOICES = [0, 1, 2, 3];
export const FAIL_ON_CHOICES = ['none', 'low', 'medium', 'high', 'critical'];

export const TABS = [
  { id: 'overview', step: '01', label: 'Overview' },
  { id: 'evidence', step: '02', label: 'Evidence' },
  { id: 'determinism', step: '03', label: 'Determinism' },
  { id: 'exports', step: '04', label: 'Exports & Rules' },
];

const THEME_STORAGE_KEY = 'greenci.theme';

export function readStoredTheme() {
  try {
    return localStorage.getItem(THEME_STORAGE_KEY);
  } catch {
    return null; // private mode
  }
}

export function storeTheme(theme) {
  try {
    localStorage.setItem(THEME_STORAGE_KEY, theme);
  } catch {
    // private mode: the theme simply does not persist
  }
}

export function preferredTheme() {
  return window.matchMedia?.('(prefers-color-scheme: light)').matches ? 'light' : 'dark';
}

export const initialState = {
  /** @type {TabId} */
  tab: 'overview',
  theme: readStoredTheme() || preferredTheme(),
  // ready gates every request: no view may fire with an empty target.
  ready: false,
  bootError: null,
  bootEmpty: false,
  /** @type {{path: string, label: string, kind: string, engine_ready: boolean, files?: string[]}[]} */
  targets: [],
  /** @type {{available: boolean, mode: 'engine'|'fixture', command: string, detail?: string}|null} */
  engine: null,
  // A single target: one patch, one report, one upload.
  target: '',
  // How many files the next attach carries: one patch, or two files analyzed as
  // one patch (which is also the pair a comparison can be run on).
  /** @type {'single'|'pair'} */
  uploadMode: 'single',
  // A two-file patch can be read two ways: one report over both files, or the
  // two files scored against each other. Only the Overview hero changes.
  /** @type {'combined'|'split'} */
  compareMode: 'combined',
  failOn: 'none',
  context: DEFAULT_CONTEXT_LINES,
  runs: DEFAULT_VERIFY_RUNS,
  /** Parsed sandbox rules sent as custom_rules. Null = the repository file. */
  customRules: null,
  /** Label for the rules pill: a file name, or "sandbox". */
  customRulesLabel: '',
  /** Entry point selected in the change simulator. */
  simulateEntry: '',
  status: '',
  sandbox: '',
};

/** @typedef {typeof initialState} SessionState */

export function sessionReducer(state, action) {
  switch (action.type) {
    case 'booted':
      return {
        ...state,
        ready: true,
        bootError: null,
        bootEmpty: action.targets.length === 0,
        targets: action.targets,
        engine: action.engine || null,
        target: action.target,
        simulateEntry: '',
      };
    case 'boot-failed':
      return { ...state, ready: false, bootError: action.error };
    case 'tab':
      return state.tab === action.tab ? state : { ...state, tab: action.tab };
    case 'theme':
      return { ...state, theme: action.theme };
    // Switching the patch resets the simulator choice: it names an entry point
    // inside one specific patch.
    case 'target':
      return { ...state, target: action.value, simulateEntry: '', compareMode: 'combined' };
    // An attached file becomes the selected target: a new path is what
    // invalidates every cached report, so the whole pipeline runs again against
    // the file the user just dropped.
    case 'attached':
      return {
        ...state,
        targets: action.targets,
        target: action.target.path,
        simulateEntry: '',
        compareMode: 'combined',
        status: `attached ${action.target.label} — re-running the pipeline`,
      };
    case 'fail-on':
      return { ...state, failOn: action.value };
    case 'upload-mode':
      return state.uploadMode === action.value ? state : { ...state, uploadMode: action.value };
    case 'compare-mode':
      return state.compareMode === action.value ? state : { ...state, compareMode: action.value };
    case 'context':
      return { ...state, context: action.value };
    case 'runs':
      return { ...state, runs: action.value };
    case 'simulate-entry':
      return { ...state, simulateEntry: action.value };
    case 'rules':
      return {
        ...state,
        customRules: action.rules,
        customRulesLabel: action.rules ? action.label || '' : '',
        sandbox: '',
        status: action.status || state.status,
      };
    case 'sandbox':
      return { ...state, sandbox: action.message, status: action.status || state.status };
    case 'status':
      return { ...state, status: action.status };
    default:
      return state;
  }
}

const SessionContext = createContext(null);

export function SessionProvider({ children }) {
  const [state, dispatch] = useReducer(sessionReducer, initialState);
  const value = useMemo(() => ({ state, dispatch }), [state]);
  return <SessionContext.Provider value={value}>{children}</SessionContext.Provider>;
}

export function useSession() {
  const context = useContext(SessionContext);
  if (!context) throw new Error('useSession must be used inside <SessionProvider>');
  return context;
}

/** useCurrentTarget is the patch every view looks at. */
export function useCurrentTarget() {
  const { state } = useSession();
  return state.target;
}

/** useCurrentTargetEntry is the full descriptor of the selected target. */
export function useCurrentTargetEntry() {
  const { state } = useSession();
  return state.targets.find((entry) => entry.path === state.target) || null;
}

/**
 * useComparisonSides returns the two files of a two-file patch, each addressed
 * the way the API addresses one file, or null for every other target.
 *
 * The pair is what makes A-vs-B possible: the server analyzes these as two
 * single-file targets and compares the two reports.
 */
export function useComparisonSides() {
  const entry = useCurrentTargetEntry();
  const files = entry?.files || [];
  if (files.length !== 2) return null;
  return {
    a: `${entry.path}/${files[0]}`,
    b: `${entry.path}/${files[1]}`,
    labels: [files[0], files[1]],
  };
}
