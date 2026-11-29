import { useArtefact, usePreview } from '../lib/pipeline.js';
import { truncate } from '../lib/format.js';
import {
  CopyButton,
  DownloadButton,
  ErrorBlock,
  Hint,
  Loading,
  Pill,
  SectionHead,
} from '../components/ui.jsx';
import { RulesSandbox } from './RulesSandbox.jsx';

/**
 * ExportsView hosts the artefacts a reviewer consumes: the review comment, the
 * two machine-readable reports, and the rules sandbox.
 */
export function ExportsView() {
  return (
    <div className="stack">
      <SectionHead
        title="Exports & Rules"
        lede="The artefacts a reviewer actually consumes — and a sandbox for the rules file, so a threshold can be tried without touching the repository."
      />
      <PreviewSection />
      <div className="grid grid-2">
        <ArtefactSection
          kind="sarif"
          title="SARIF 2.1.0"
          description="For the VS Code Problems panel and GitHub code scanning."
          filename="report.sarif"
        />
        <ArtefactSection
          kind="json"
          title="Canonical JSON"
          description="The bytes the SHA-256 is computed over."
          filename="report.json"
        />
      </div>
      <RulesSandbox />
    </div>
  );
}

function PreviewSection() {
  const preview = usePreview();

  if (preview.error) {
    return (
      <section className="card">
        <h2>GitHub review comment</h2>
        <ErrorBlock title="Could not build the preview" detail={preview.error.message} hint={preview.error.detail} />
      </section>
    );
  }

  if (!preview.data) {
    return (
      <section className="card">
        <h2>GitHub review comment</h2>
        <Loading message="Rendering the review comment…" />
      </section>
    );
  }

  const { markdown, html, sha256, source } = preview.data;

  return (
    <section className="card">
      <div className="spread" style={{ marginBottom: 12 }}>
        <h2 style={{ margin: 0 }}>GitHub review comment</h2>
        <div className="row">
          <Pill tone={source === 'engine' ? 'ok' : 'warn'} dot>
            {source === 'engine' ? 'live analyzer' : 'captured fixture'}
          </Pill>
          <CopyButton text={markdown} label="Copy Markdown" />
          <DownloadButton filename="review.md" body={markdown} contentType="text/markdown" label="Download review.md" />
        </div>
      </div>
      <p className="section-lede" style={{ marginBottom: 12 }}>
        Exactly what a bot would post on the pull request. The HTML below is rendered by the Go
        server, not by this page — the frontend never parses Markdown.
      </p>
      <div className="md-preview" dangerouslySetInnerHTML={{ __html: html }} />
      <div className="row" style={{ marginTop: 12 }}>
        <Hint>{`report sha256 ${sha256}`}</Hint>
      </div>
    </section>
  );
}

function ArtefactSection({ kind, title, description, filename }) {
  const artefact = useArtefact(kind);

  if (artefact.error) {
    return (
      <section className="card">
        <h2>{title}</h2>
        <ErrorBlock title={`Could not build ${title}`} detail={artefact.error.message} hint={artefact.error.detail} />
      </section>
    );
  }

  if (!artefact.data) {
    return (
      <section className="card">
        <h2>{title}</h2>
        <Loading message={`Rendering ${title}…`} />
      </section>
    );
  }

  return (
    <section className="card">
      <div className="spread" style={{ marginBottom: 10 }}>
        <h2 style={{ margin: 0 }}>{title}</h2>
        <div className="row">
          <CopyButton text={artefact.data} label="Copy" />
          <DownloadButton filename={filename} body={artefact.data} contentType="application/json" />
        </div>
      </div>
      <p className="note" style={{ margin: '0 0 10px' }}>{description}</p>
      <pre className="raw">{truncate(artefact.data)}</pre>
    </section>
  );
}
