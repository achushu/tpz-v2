// Import (task 36; 2.3–2.6, 2.8, 2.14): a competition file, or a CSV mapped
// to fields and turned into one; the check; the preview with field-level
// changes, errors with their source rows, and conflicts resolved as "same
// record" or "different record"; nothing changes until confirmed. The first
// import into a competition with no records is previewed as counts by record
// type, not as a row for each record it creates. The page is the steps in
// their order (2.3): the file, its columns when it is a CSV, the check and
// the preview, the apply, and where to go next.
import { useState } from 'preact/hooks';
import { t } from '../../../shared/i18n';
import { saveBlob } from '../../../shared/net';
import { useStore } from '../../../shared/store';
import { Button } from '../../../shared/ui';
import type { ImportItem, ImportPreview } from '../../../shared/orgtypes';
import { api, newID, online, slug, state } from '../org';
import { buildFile, fields, parseCSV, proposeMapping, type Field, type Problem } from '../csv';

type Resolution = 'same' | 'different';

export function ImportPage() {
  const s = useStore(state);
  const [source, setSource] = useState('');
  const [fileName, setFileName] = useState('');
  const [preview, setPreview] = useState<ImportPreview | null>(null);
  const [canApply, setCanApply] = useState(false);
  const [resolutions, setResolutions] = useState<Record<string, Resolution>>({});
  const [cont, setCont] = useState(false);
  const [checkProblems, setCheckProblems] = useState<{ Record: string; Key: string; Path: string; Message: string; Line: number }[] | null>(null);
  const [busy, setBusy] = useState(false);
  const [done, setDone] = useState('');
  const [error, setError] = useState('');
  // The source is in sight until a file is chosen: pasting one is the other way to give it.
  const [showSource, setShowSource] = useState(true);
  // CSV
  const [csvRows, setCsvRows] = useState<string[][] | null>(null);
  const [mapping, setMapping] = useState<Field[]>([]);
  const [csvOpts, setCsvOpts] = useState({ ringKey: 'ring-1', ringName: 'Ring 1', ruleset: 'uswu-ten-point/1' });
  const [csvProblems, setCsvProblems] = useState<Problem[]>([]);
  const rulesets = (s.manage && s.manage.rulesets) || [];

  const load = (f: File) => {
    const r = new FileReader();
    r.onload = () => {
      const text = String(r.result || '');
      setFileName(f.name); setPreview(null); setCheckProblems(null); setDone(''); setError(''); setShowSource(false);
      if (/\.csv$/i.test(f.name)) {
        const rows = parseCSV(text);
        setCsvRows(rows); setMapping(proposeMapping(rows[0] || [])); setSource('');
      } else {
        setCsvRows(null); setSource(text);
      }
    };
    r.readAsText(f);
  };

  const convert = () => {
    if (!csvRows) return;
    const [id, version] = csvOpts.ruleset.split('/');
    const out = buildFile(csvRows, mapping, { ringKey: csvOpts.ringKey, ringName: csvOpts.ringName, rulesetID: id, rulesetVersion: Number(version), source: fileName, byRow: true });
    setSource(out.yaml); setCsvProblems(out.problems); setPreview(null); setCheckProblems(null);
  };

  // A check that could not be made is an error, never a file without problems.
  const check = async () => {
    setBusy(true); setError(''); setCheckProblems(null);
    const r = await api<{ problems: { Record: string; Key: string; Path: string; Message: string; Line: number }[]; error?: string }>('POST', '/api/check', { source });
    setBusy(false);
    if (!r.ok) { setError(r.data.error || 'refused'); return; }
    setCheckProblems(r.data.problems || []);
  };
  const plan = async () => {
    setBusy(true); setError(''); setDone('');
    const r = await api<{ preview: ImportPreview; can_apply: boolean; error?: string }>('POST', '/api/import/preview', { source, options: optionsForServer() });
    setBusy(false);
    if (!r.ok) { setError((r.data as { error?: string }).error || 'refused'); setPreview(null); return; }
    setPreview(r.data.preview); setCanApply(r.data.can_apply);
  };
  const optionsForServer = () => ({ Resolutions: resolutions, ContinueWithErrors: cont, Source: fileName });
  const apply = async () => {
    setBusy(true); setError('');
    const r = await api<{ preview: ImportPreview; error?: string }>('POST', '/api/import/apply', { source, id: newID('import'), options: optionsForServer() });
    setBusy(false);
    if (!r.ok) { setError(r.data.error || 'refused'); return; }
    const c = r.data.preview.counts || {};
    setDone(t('org.import.done', { create: c.create || 0, change: c.change || 0, skip: c.skip || 0 }));
    setPreview(null);
  };
  const downloadYAML = () => {
    saveBlob(new Blob([source], { type: 'application/yaml' }), fileName.replace(/\.csv$/i, '') + '.yaml');
  };
  // The steps are numbered as they stand: a competition file has no columns to map.
  let n = 0;

  return (
    <div class="page import" data-testid="import">
      <section class="card" data-testid="import-step-file">
        <h2>{t('org.import.step.file', { n: ++n })}</h2>
        <p class="muted">{t('org.import.text')}</p>
        <div class="row-fields">
          <input type="file" accept=".yaml,.yml,.csv,.txt" onChange={(e) => { const f = (e.target as HTMLInputElement).files![0]; if (f) load(f); }} data-testid="import-file" />
          <span class="muted">{fileName}</span>
        </div>
        <details class="import-source" open={showSource} onToggle={(e) => setShowSource((e.target as HTMLDetailsElement).open)} data-testid="import-source-fold">
          <summary>{t('org.import.source.edit')}</summary>
          <textarea value={source} onInput={(e) => { setSource((e.target as HTMLTextAreaElement).value); setPreview(null); setCheckProblems(null); }} rows={10} data-testid="import-source" spellcheck={false} aria-label={t('org.import.source')} />
        </details>
      </section>

      {csvRows ? (
        <section class="card" data-testid="csv-mapping">
          <h2>{t('org.import.step.map', { n: ++n })}</h2>
          <p class="muted">{t('org.import.csv.text')}</p>
          <p class="muted" data-testid="csv-key-rule">{t('org.import.csv.key')}</p>
          <table class="mapping">
            <thead><tr><th>{t('org.import.csv.column')}</th><th>{t('org.import.csv.sample')}</th><th>{t('org.import.csv.field')}</th></tr></thead>
            <tbody>
              {(csvRows[0] || []).map((h, i) => (
                <tr key={i}>
                  <td>{h}</td>
                  <td class="muted">{csvRows[1] ? csvRows[1][i] : ''}</td>
                  <td><select value={mapping[i]} onChange={(e) => setMapping(mapping.map((m, j) => (j === i ? (e.target as HTMLSelectElement).value as Field : m)))} data-testid={'map-' + i}>
                    {fields.map((f) => <option key={f} value={f}>{t('org.field.' + f)}</option>)}
                  </select></td>
                </tr>
              ))}
            </tbody>
          </table>
          <div class="row-fields">
            <label class="field"><span>{t('org.import.csv.ring')}</span><input type="text" value={csvOpts.ringName} onInput={(e) => { const v = (e.target as HTMLInputElement).value; setCsvOpts({ ...csvOpts, ringName: v, ringKey: slug(v) || 'ring' }); }} data-testid="csv-ring" /></label>
            <label class="field"><span>{t('org.import.csv.ruleset')}</span>
              <select value={csvOpts.ruleset} onChange={(e) => setCsvOpts({ ...csvOpts, ruleset: (e.target as HTMLSelectElement).value })} data-testid="csv-ruleset">
                {rulesets.map((r) => <option key={r.id + r.version} value={`${r.id}/${r.version}`}>{r.name} ({r.id} v{r.version})</option>)}
              </select></label>
            <Button kind="primary" onClick={convert} testid="csv-convert">{t('org.import.csv.convert')}</Button>
            {source ? <Button onClick={downloadYAML} testid="import-download">{t('org.import.download')}</Button> : null}
          </div>
          {source ? <p class="ok" data-testid="csv-converted">{t('org.import.csv.converted')}</p> : null}
          {csvProblems.length ? <ul class="problems" data-testid="csv-problems">{csvProblems.map((p, i) => <li key={i}>{t('org.import.row', { row: p.row })}: {p.message}</li>)}</ul> : null}
        </section>
      ) : null}

      <section class={'card' + (source.trim() ? '' : ' waiting')} data-testid="import-step-check">
        <h2>{t('org.import.step.check', { n: ++n })}</h2>
        <div class="row-fields">
          <Button disabled={!source.trim() || busy} onClick={() => void check()} testid="import-check">{t('org.import.check')}</Button>
          <Button kind="primary" disabled={!source.trim() || busy || !online()} onClick={() => void plan()} testid="import-preview">{t('org.import.preview')}</Button>
          {!source.trim() ? <span class="muted">{t(csvRows ? 'org.import.waits.convert' : 'org.import.waits.file')}</span> : null}
        </div>
        {checkProblems ? (
          <div data-testid="check-result">
            {checkProblems.length === 0 ? <p class="ok">{t('org.import.check.ok')}</p> : (
              <ul class="problems">{checkProblems.map((p, i) => <li key={i}>{p.Line ? `line ${p.Line}: ` : ''}{p.Record ? `${p.Record} ${p.Key}: ` : ''}{p.Path ? p.Path + ': ' : ''}{p.Message}</li>)}</ul>
            )}
          </div>
        ) : null}
        {error ? <p class="error" data-testid="import-error">{error}</p> : null}
      </section>

      {preview ? (
        <section class="card" data-testid="preview">
          <h2>{t('org.import.step.apply', { n: ++n })}</h2>
          {preview.first ? <FirstSummary preview={preview} /> : (
            <p data-testid="preview-counts">
              {['create', 'change', 'skip', 'conflict', 'error'].map((a) => <span key={a} class={'count ' + a}>{t('org.import.action.' + a)}: {preview.counts[a] || 0} </span>)}
            </p>
          )}
          {preview.problems && preview.problems.length ? <ul class="problems">{preview.problems.map((p, i) => <li key={i}>{p}</li>)}</ul> : null}
          {preview.new_labels && Object.keys(preview.new_labels).length ? <p class="muted">{t('org.import.new_labels')}: {Object.keys(preview.new_labels).map((k) => `${k}: ${preview.new_labels![k].join(', ')}`).join('; ')}</p> : null}
          {listed(preview).length ? <table class="preview-table">
            <thead><tr><th>{t('org.import.col.kind')}</th><th>{t('org.import.col.key')}</th><th>{t('org.import.col.name')}</th><th>{t('org.import.col.action')}</th><th>{t('org.import.col.detail')}</th></tr></thead>
            <tbody>
              {listed(preview).map((it) => (
                <tr key={it.kind + it.key} class={'action-' + it.action} data-testid={'item-' + it.kind + '-' + it.key} data-action={it.action}>
                  <td>{it.kind}</td><td>{it.key}</td><td>{it.name}</td>
                  <td>{t('org.import.action.' + it.action)}</td>
                  <td>
                    {it.changes && it.changes.length ? <ul class="changes">{it.changes.map((c) => <li key={c.field}>{c.field}: {c.from || '—'} → {c.to || '—'}</li>)}</ul> : null}
                    {it.reason ? <span class={it.action === 'error' ? 'bad' : 'muted'}>{it.reason}</span> : null}
                    {it.resembles ? (
                      <span class="resolve">
                        {t('org.import.resembles', { name: it.resembles.name, key: it.resembles.key })}
                        <select value={resolutions[it.kind + '/' + it.key] || ''} onChange={(e) => setResolutions({ ...resolutions, [it.kind + '/' + it.key]: (e.target as HTMLSelectElement).value as Resolution })} data-testid={'resolve-' + it.key}>
                          <option value="">{t('org.import.resolve.choose')}</option>
                          <option value="same">{t('org.import.resolve.same')}</option>
                          <option value="different">{t('org.import.resolve.different')}</option>
                        </select>
                      </span>
                    ) : null}
                  </td>
                </tr>
              ))}
            </tbody>
          </table> : null}
          <div class="row-fields">
            <label><input type="checkbox" checked={cont} onChange={(e) => setCont((e.target as HTMLInputElement).checked)} data-testid="import-continue" /> {t('org.import.continue')}</label>
            <Button onClick={() => void plan()} disabled={busy} testid="import-replan">{t('org.import.replan')}</Button>
            <Button kind="primary" disabled={busy || !canApply || !online()} onClick={() => void apply()} testid="import-apply">{t('org.import.apply')}</Button>
          </div>
        </section>
      ) : null}

      {done ? (
        <section class="card" data-testid="import-finished">
          <p class="ok" data-testid="import-done">{done}</p>
          {/* What the file brought is looked over on the boards, and the seats are next. */}
          <p data-testid="import-next">{t('org.import.next')} <a href="#events">{t('org.nav.events')}</a> · <a href="#roster">{t('org.nav.roster')}</a> · <a href="#rings">{t('org.nav.rings')}</a></p>
        </section>
      ) : null}
    </div>
  );
}

// listed is the records the preview's table names one by one. A first
// import, into a competition with no rings, competitors, events or entries,
// only creates: the table then has what needs the admin's eye (errors, and a
// competition made by hand that the file renames) and the creates are
// counted by FirstSummary. The label values are in the line above the table.
function listed(p: ImportPreview): ImportItem[] {
  const items = p.items || [];
  if (!p.first) return items;
  return items.filter((it) => it.action !== 'create' && it.action !== 'skip' && it.kind !== 'labels');
}

// FirstSummary says what a first import will create: the competition by
// name, and the number of records of each type (2.4).
function FirstSummary({ preview }: { preview: ImportPreview }) {
  const created = (preview.items || []).filter((it) => it.action === 'create');
  const competition = created.filter((it) => it.kind === 'competition')[0];
  const errors = preview.counts.error || 0;
  return (
    <div data-testid="preview-first">
      <p>{t('org.import.first.text')}</p>
      <ul class="first-summary" data-testid="preview-created">
        {competition ? <li>{t('org.import.first.competition', { name: competition.name })}</li> : null}
        {['ring', 'competitor', 'event', 'entry'].map((kind) => (
          <li key={kind} data-testid={'created-' + kind}>{t('org.import.kind.' + kind)}: {created.filter((it) => it.kind === kind).length}</li>
        ))}
      </ul>
      {errors ? <p class="count error" data-testid="preview-first-errors">{t('org.import.first.errors', { count: errors })}</p> : null}
    </div>
  );
}
