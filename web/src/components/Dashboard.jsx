import { useEffect, useRef } from 'react';
import { api } from '../api/client.js';
import { storeTheme, TABS, useCurrentTarget, useSession } from '../state/session.jsx';
import { ErrorBlock, Loading, Pill, StateBlock } from './ui.jsx';
import { GlobalControls } from './controls.jsx';
import { OverviewView } from '../views/OverviewView.jsx';
import { EvidenceView } from '../views/EvidenceView.jsx';
import { DeterminismView } from '../views/DeterminismView.jsx';
import { ExportsView } from '../views/ExportsView.jsx';

const VIEWS = {
  overview: OverviewView,
  evidence: EvidenceView,
  determinism: DeterminismView,
  exports: ExportsView,
};

const BOOT_MESSAGE = 'Reading targets and probing the analyzer…';

/**
 * useBoot reads the target list once. It owns the one piece of state that cannot
 * come from a user action: which patches exist in this workspace.
 */
function useBoot() {
  const { dispatch } = useSession();

  useEffect(() => {
    let cancelled = false;
    const controller = new AbortController();

    api.targets(controller.signal)
      .then((payload) => {
        if (cancelled) return;
        const targets = Array.isArray(payload.targets) ? payload.targets : [];
        // The risky patch is the one worth opening on: it is the demo that has
        // something to explain.
        const preferred = targets.find((target) => target.path.endsWith('patch_b'));
        dispatch({
          type: 'booted',
          targets,
          engine: payload.engine || null,
          target: preferred?.path || targets[0]?.path || '',
        });
      })
      .catch((error) => {
        if (cancelled || error.name === 'AbortError') return;
        dispatch({
          type: 'boot-failed',
          error: { message: error.message, detail: error.detail || '' },
        });
      });

    return () => {
      cancelled = true;
      controller.abort();
    };
  }, [dispatch]);
}

/** AppHeader carries the brand, the global knobs and the engine indicator. */
function AppHeader() {
  const { state, dispatch } = useSession();
  const engine = state.engine;

  return (
    <header className="topbar">
      <div className="brand">
        <svg className="brand-mark" viewBox="0 0 24 24" aria-hidden="true">
          <rect x="1.5" y="1.5" width="21" height="21" rx="4" fill="none" stroke="currentColor" strokeWidth="1.6" />
          <path
            d="M7 12.5l3.2 3.2L17 9"
            fill="none"
            stroke="currentColor"
            strokeWidth="1.8"
            strokeLinecap="round"
            strokeLinejoin="round"
          />
        </svg>
        <span className="brand-name">DupeSeek</span>
        <span className="brand-sub">CI says green. We seek the dupes.</span>
      </div>

      <GlobalControls />

      <div className="topbar-right">
        {engine ? (
          <Pill tone={engine.mode === 'engine' ? 'ok' : 'warn'} dot title={engine.detail || engine.command}>
            {engine.mode === 'engine' ? 'live analyzer' : 'captured fixtures'}
          </Pill>
        ) : (
          <Pill dot>engine: probing…</Pill>
        )}
        <button
          type="button"
          className="icon-btn"
          title="Toggle light / dark"
          aria-label="Toggle light or dark theme"
          onClick={() => dispatch({ type: 'theme', theme: state.theme === 'dark' ? 'light' : 'dark' })}
        >
          ◐
        </button>
      </div>
    </header>
  );
}

function Tabs() {
  const { state, dispatch } = useSession();
  return (
    <nav className="tabs" role="tablist" aria-label="Dashboard sections">
      {TABS.map((tab) => (
        <button
          type="button"
          className="tab"
          role="tab"
          id={`tab-${tab.id}`}
          aria-controls="panel"
          aria-selected={state.tab === tab.id}
          tabIndex={state.tab === tab.id ? 0 : -1}
          key={tab.id}
          onClick={() => dispatch({ type: 'tab', tab: tab.id })}
        >
          <span className="step">{tab.step}</span>
          {tab.label}
        </button>
      ))}
    </nav>
  );
}

function StatusBar() {
  const { state } = useSession();
  const current = useCurrentTarget();
  // An attached patch is named by its file, not by the storage path the server
  // chose for it.
  const target = state.targets.find((entry) => entry.path === current)?.label || current;

  return (
    <footer className="statusbar">
      {state.status ? <span>{state.status}</span> : null}
      <span title={current}>
        target: <b>{target || '—'}</b>
      </span>
      <span className="sep">|</span>
      <span>
        fail-on: <b>{state.failOn}</b>
      </span>
      <span className="sep">|</span>
      <span title={state.customRules ? 'A sandbox rules document is applied to this session' : 'The repository rules.json is in effect'}>
        rules: <b>{state.customRules ? state.customRulesLabel || 'sandbox' : 'rules.json'}</b>
      </span>
      {state.engine ? (
        <>
          <span className="sep">|</span>
          <span>
            engine: <b>{state.engine.mode === 'engine' ? 'python analyzer' : 'fixtures'}</b>
          </span>
        </>
      ) : null}
      <span className="sep">|</span>
      <span>offline · no telemetry · no network</span>
    </footer>
  );
}

/** Dashboard is the whole shell: chrome, panel and status bar. */
export function Dashboard() {
  useBoot();
  const { state } = useSession();
  const panelRef = useRef(null);

  // The theme lives on <html> so the CSS variables reach the whole document.
  useEffect(() => {
    document.documentElement.dataset.theme = state.theme;
    storeTheme(state.theme);
  }, [state.theme]);

  // Moving focus into the panel on a tab change keeps keyboard users in place
  // instead of dropping them back to the top of the document.
  const firstRender = useRef(true);
  useEffect(() => {
    if (firstRender.current) {
      firstRender.current = false;
      return;
    }
    panelRef.current?.focus({ preventScroll: true });
  }, [state.tab]);

  return (
    <>
      <a className="skip-link" href="#panel">Skip to content</a>
      <div className="chrome">
        <AppHeader />
        <Tabs />
      </div>

      <main id="panel" className="panel" role="tabpanel" tabIndex={-1} ref={panelRef}>
        {/* The key is the tab: React remounts the wrapper on every tab change,
            which is what lets one CSS animation play for each transition. */}
        <div className="view-transition" key={state.tab}>
          <Panel />
        </div>
      </main>

      <StatusBar />
    </>
  );
}

/** Panel picks between the two states that precede a view: booting, and broken. */
function Panel() {
  const { state } = useSession();

  if (state.bootError) {
    return (
      <ErrorBlock
        title={state.bootError.message}
        detail={state.bootError.detail}
        hint="Start the server with: make web"
      />
    );
  }
  if (state.bootEmpty) {
    return (
      <StateBlock
        title="No analyzable target found"
        description="The server found no benchmarks/* or greenci/testdata/patch_* directory in the workspace."
      />
    );
  }
  if (!state.ready) return <Loading message={BOOT_MESSAGE} />;

  const View = VIEWS[state.tab] || OverviewView;
  return <View />;
}
