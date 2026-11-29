// Attaching a real source file as the analyzed patch.
//
// This is the only place the dashboard writes anything: the file is handed to
// the server, which stores it in the workspace and answers with a brand-new
// target. Selecting that target is what makes the whole pipeline run again —
// evidence, determinism, exports and the simulator all key off the target path,
// so nothing can be left showing a report from the previous file.

import { useCallback, useState } from 'react';
import { api, errorInfo } from '../api/client.js';
import { useSession } from '../state/session.jsx';

/** The analyzer's language table. Anything else parses to zero findings. */
export const SOURCE_EXTENSIONS = [
  '.js', '.jsx', '.mjs', '.ts', '.tsx', '.py', '.go', '.java', '.cs',
  '.cpp', '.cc', '.c', '.h', '.rs', '.rb', '.php',
];

/** A file the server would accept, judged the same way it does. */
export function isSourceFile(file) {
  const name = String(file?.name || '').toLowerCase();
  return SOURCE_EXTENSIONS.some((extension) => name.endsWith(extension));
}

// Nothing was ever analyzed under this name, so there is no captured report to
// fall back on: attaching genuinely needs the analyzer. The message names the
// cause and the two ways to fix it, because "needs a live analyzer" on its own
// reads like the dashboard is broken.
export const FIXTURE_ATTACH_MESSAGE =
  'Attaching a file needs a live analyzer, and this server started without one. '
  + 'Run `make engine-deps` and restart the server, or use `make docker-web`, '
  + 'which ships the analyzer.';

/** The first line of the server's engine failure, if it recorded one. */
function engineCause(engine) {
  const detail = String(engine?.detail || '').trim();
  if (!detail) return '';
  const lines = detail.split('\n').map((line) => line.trim()).filter(Boolean);
  // A Python traceback ends with the exception, which is the useful line.
  return lines.length > 0 ? lines[lines.length - 1] : '';
}

/**
 * useAttach uploads the files the current mode allows and makes the result the
 * analyzed target.
 *
 * One file is a single patch. Two files are one patch made of two files, which
 * is also the pair the Overview can score against each other: the server stores
 * both in one directory, so the combined report sees duplicates across them.
 */
export function useAttach() {
  const { state, dispatch } = useSession();
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);

  const limit = state.uploadMode === 'pair' ? 2 : 1;

  // Clicking "+ file" without an analyzer cannot succeed, so answer on the spot
  // instead of opening the OS dialog for a pick that is about to be refused.
  const explainUnavailable = useCallback(() => {
    if (!state.engine || state.engine.mode === 'engine') return false;
    const cause = engineCause(state.engine);
    setError(cause ? `${FIXTURE_ATTACH_MESSAGE} (${cause})` : FIXTURE_ATTACH_MESSAGE);
    return true;
  }, [state.engine]);

  const attach = useCallback(async (files) => {
    const picked = Array.from(files || []);
    if (picked.length === 0) return;
    if (picked.length > limit) {
      setError(limit === 1
        ? 'One-file mode takes a single file. Switch to two-file mode to compare a pair.'
        : 'Two files at most: a pair is one patch made of two files.');
      return;
    }
    if (limit === 2 && picked.length === 1) {
      setError('Two-file mode needs both files. Pick them together, or switch to one-file mode.');
      return;
    }

    const unsupported = picked.find((file) => !isSourceFile(file));
    if (unsupported) {
      setError(`${unsupported.name} is not a source file the analyzer can parse.`);
      return;
    }
    if (state.engine && state.engine.mode !== 'engine') {
      const cause = engineCause(state.engine);
      setError(cause ? `${FIXTURE_ATTACH_MESSAGE} (${cause})` : FIXTURE_ATTACH_MESSAGE);
      return;
    }

    setBusy(true);
    setError('');
    try {
      const uploaded = await api.upload(picked);
      // Re-read the list rather than splicing the response in: the server owns
      // the ordering and the shape.
      const list = await api.targets();
      dispatch({
        type: 'attached',
        target: uploaded.target,
        targets: Array.isArray(list.targets) ? list.targets : [{ ...uploaded.target }],
      });
    } catch (uploadError) {
      const info = errorInfo(uploadError);
      setError(info.detail ? `${info.message} — ${info.detail}` : info.message);
    } finally {
      setBusy(false);
    }
  }, [dispatch, limit, state.engine]);

  return { attach, error, busy, clearError: () => setError(''), explainUnavailable, limit };
}
