// Import (task 36; 2.3–2.6, 2.8, 2.14): a competition file, or a CSV mapped
// to fields and turned into one; the check and the preview, which are made as
// soon as there is a competition file; the preview with field-level changes,
// errors with their source rows, and conflicts resolved as "same record" or
// "different record", in a table that is folded away until it is asked for;
// nothing changes until confirmed. The values new to the label lists
// are given with how many records have each, so that a misspelt one is seen
// before it is applied. The first import into a
// competition with no records is previewed as counts by record type, not as
// a row for each record it creates. It is all one card, which grows in the
// order of the steps (2.3): the file, its columns when it is a CSV, the check
// and the preview with its confirmation, and where to go next. The card is a
// part of the competition's own page, and the address `#import` opens that
// page at it.
import { useState } from 'preact/hooks';
import { t } from '../../../shared/i18n';
import { saveBlob } from '../../../shared/net';
import { useStore } from '../../../shared/store';
import { Button, Field as FormField } from '../../../shared/ui';
import type { ImportItem, ImportPreview } from '../../../shared/orgtypes';
import { api, labelCategories, newID, online, state } from '../org';
import { buildFile, fields, normalize, parseCSV, proposeMapping, type Field, type Problem } from '../csv';

type Resolution = 'same' | 'different';

/** The options of a preview and of its import, as the server reads them. */
interface Options { Resolutions: Record<string, Resolution>; ContinueWithErrors: boolean; Source: string }

export function Import() {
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
  // CSV
  const [csvRows, setCsvRows] = useState<string[][] | null>(null);
  const [mapping, setMapping] = useState<Field[]>([]);
  const [csvOpts, setCsvOpts] = useState({ ringKey: 'ring-1', ringName: 'Ring 1', ruleset: 'uswu-ten-point/2' });
  const [csvProblems, setCsvProblems] = useState<Problem[]>([]);
  const rulesets = (s.manage && s.manage.rulesets) || [];

  const load = (f: File) => {
    const r = new FileReader();
    r.onload = () => {
      const text = String(r.result || '');
      setFileName(f.name); setPreview(null); setCheckProblems(null); setDone(''); setError('');
      // What was decided about the file before is not said of this one.
      setResolutions({}); setCont(false); setCsvProblems([]);
      if (/\.csv$/i.test(f.name)) {
        const rows = parseCSV(text);
        setCsvRows(rows); setMapping(proposeMapping(rows[0] || [])); setSource('');
      } else {
        setCsvRows(null); setSource(text);
        void checkAndPlan(text, { Resolutions: {}, ContinueWithErrors: false, Source: f.name });
      }
    };
    r.readAsText(f);
  };

  const convert = () => {
    if (!csvRows) return;
    const [id, version] = csvOpts.ruleset.split('/');
    const out = buildFile(csvRows, mapping, { ringKey: csvOpts.ringKey, ringName: csvOpts.ringName, rulesetID: id, rulesetVersion: Number(version), source: fileName, byRow: true });
    setSource(out.yaml); setCsvProblems(out.problems); setPreview(null); void checkAndPlan(out.yaml, options());
  };

  const options = (): Options => ({ Resolutions: resolutions, ContinueWithErrors: cont, Source: fileName });
  // A check that could not be made is an error, never a file without problems, and nothing is previewed after it.
  const checkAndPlan = async (file: string, opts: Options) => {
    setBusy(true); setError(''); setCheckProblems(null);
    const r = await api<{ problems: { Record: string; Key: string; Path: string; Message: string; Line: number }[]; error?: string }>('POST', '/api/check', { source: file });
    if (!r.ok) { setBusy(false); setError(r.data.error || 'refused'); return; }
    setCheckProblems(r.data.problems || []);
    await plan(file, opts);
  };
  const plan = async (file: string, opts: Options) => {
    setBusy(true); setError(''); setDone('');
    const r = await api<{ preview: ImportPreview; can_apply: boolean; error?: string }>('POST', '/api/import/preview', { source: file, options: opts });
    setBusy(false);
    if (!r.ok) { setError(r.data.error || 'refused'); return; }
    setPreview(r.data.preview); setCanApply(r.data.can_apply);
  };
  const apply = async () => {
    setBusy(true); setError('');
    const r = await api<{ preview: ImportPreview; error?: string }>('POST', '/api/import/apply', { source, id: newID('import'), options: options() });
    setBusy(false);
    if (!r.ok) { setError(r.data.error || 'refused'); return; }
    const c = r.data.preview.counts || {};
    setDone(t('org.import.done', { create: c.create || 0, change: c.change || 0, skip: c.skip || 0 }));
    setPreview(null);
  };
  const downloadYAML = () => {
    saveBlob(new Blob([source], { type: 'application/yaml' }), fileName.replace(/\.csv$/i, '') + '.yaml');
  };
  // What concerns the file as a whole is in the check's list already, but for what only the preview finds.
  const problems = ((preview && preview.problems) || []).filter((p) => !(checkProblems || []).some((c) => p.includes(c.Message)));

  return (
    <section class="card" data-testid="import" id="import">
      <h2>{t('org.import.title')}</h2>
      <p class="muted">{t('org.import.text')}</p>
      <div class="row-fields">
        {/* Emptied when it is opened, so that the same file, corrected, can be chosen again. */}
        <input type="file" accept=".yaml,.yml,.csv,.txt" disabled={busy} onClick={(e) => { e.currentTarget.value = ''; }} onChange={(e) => { const f = e.currentTarget.files![0]; if (f) load(f); }} data-testid="import-file" />
        <span class="muted">{fileName}</span>
      </div>

      {csvRows ? (
        <div data-testid="csv-mapping">
          <h3>{t('org.import.csv.title')}</h3>
          <p class="muted">{t('org.import.csv.text')}</p>
          <p class="muted" data-testid="csv-key-rule">{t('org.import.csv.key')}</p>
          <table class="mapping">
            <thead><tr><th>{t('org.import.csv.column')}</th><th>{t('org.import.csv.sample')}</th><th>{t('org.import.csv.field')}</th></tr></thead>
            <tbody>
              {(csvRows[0] || []).map((h, i) => (
                <tr key={i}>
                  <td>{h}</td>
                  <td class="muted">{csvRows[1] ? csvRows[1][i] : ''}</td>
                  <td><select value={mapping[i]} onChange={(e) => setMapping(mapping.map((m, j) => (j === i ? e.currentTarget.value as Field : m)))} data-testid={'map-' + i}>
                    {fields.map((f) => <option key={f} value={f}>{t('org.field.' + f)}</option>)}
                  </select></td>
                </tr>
              ))}
            </tbody>
          </table>
          <div class="row-fields">
            <FormField label={t('org.import.csv.ring')}><input type="text" value={csvOpts.ringName} onInput={(e) => { const v = e.currentTarget.value; setCsvOpts({ ...csvOpts, ringName: v, ringKey: normalize(v) || 'ring' }); }} data-testid="csv-ring" /></FormField>
            <FormField label={t('org.import.csv.ruleset')}>
              <select value={csvOpts.ruleset} onChange={(e) => setCsvOpts({ ...csvOpts, ruleset: e.currentTarget.value })} data-testid="csv-ruleset">
                {rulesets.map((r) => <option key={r.id + r.version} value={`${r.id}/${r.version}`}>{r.name} ({r.id} v{r.version})</option>)}
              </select></FormField>
            <Button kind="primary" disabled={busy} onClick={convert} testid="csv-convert">{t('org.import.csv.convert')}</Button>
            {source ? <Button onClick={downloadYAML} testid="import-download">{t('org.import.download')}</Button> : null}
          </div>
          {source ? <p class="ok" data-testid="csv-converted">{t('org.import.csv.converted')}</p> : null}
          {csvProblems.length ? <ul class="problems" data-testid="csv-problems">{csvProblems.map((p, i) => <li key={i}>{t('org.import.row', { row: p.row })}: {t(p.text, p.params)}</li>)}</ul> : null}
        </div>
      ) : null}

      {checkProblems ? (
        <div data-testid="check-result">
          {checkProblems.length === 0 && problems.length === 0 ? <p class="ok">{t('org.import.check.ok')}</p> : (
            <ul class="problems">{checkProblems.map((p, i) => <li key={i}>{p.Line ? `line ${p.Line}: ` : ''}{p.Record ? `${p.Record} ${p.Key}: ` : ''}{p.Path ? p.Path + ': ' : ''}{p.Message}</li>)}{problems.map((p) => <li key={p}>{p}</li>)}</ul>
          )}
        </div>
      ) : null}

      {/* A file that cannot be read has its problems above and no records to show. */}
      {preview && preview.items && preview.items.length ? (
        <div data-testid="preview">
          <h3>{t('org.import.preview')}</h3>
          {preview.first ? <FirstSummary preview={preview} /> : (
            <p data-testid="preview-counts">
              {['create', 'change', 'skip', 'conflict', 'error'].map((a) => <span key={a} class={'count ' + a}>{t('org.import.action.' + a)}: {preview.counts[a] || 0} </span>)}
            </p>
          )}
          {preview.new_labels && Object.keys(preview.new_labels).length ? <p class="muted" data-testid="new-labels">{t('org.import.new_labels')}: {labelCategories.filter(({ key }) => preview.new_labels![key]).map(({ key, field }) => t('org.label.' + field) + ': ' + preview.new_labels![key].map((l) => `${l.value} (${l.records})`).join(', ')).join('; ')}</p> : null}
          {listed(preview).length ? <details class="source-fold" data-testid="preview-changes">
            <summary>{t('org.import.changes')}</summary>
            <table class="preview-table">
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
                          {/* An answer is previewed before it is applied: it may bring other changes, or none that can be made. */}
                          <select value={resolutions[it.kind + '/' + it.key] || ''} disabled={busy} onChange={(e) => { setResolutions({ ...resolutions, [it.kind + '/' + it.key]: e.currentTarget.value as Resolution }); setCanApply(false); }} data-testid={'resolve-' + it.key}>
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
            </table>
          </details> : null}
          <div class="row-fields">
            <label><input type="checkbox" checked={cont} onChange={(e) => setCont(e.currentTarget.checked)} data-testid="import-continue" /> {t('org.import.continue')}</label>
            <Button onClick={() => void plan(source, options())} disabled={busy} testid="import-replan">{t('org.import.replan')}</Button>
            <Button kind="primary" disabled={busy || !canApply || !online()} onClick={() => void apply()} testid="import-apply">{t('org.import.apply')}</Button>
          </div>
        </div>
      ) : null}
      {error ? <p class="error" data-testid="import-error">{error}</p> : null}

      {done ? (
        <div data-testid="import-finished">
          <p class="ok" data-testid="import-done">{done}</p>
          {/* What the file brought is looked over on the boards, and the seats are next. */}
          <p data-testid="import-next">{t('org.import.next')} <a href="#events">{t('org.nav.events')}</a> · <a href="#roster">{t('org.nav.roster')}</a> · <a href="#rings">{t('org.nav.rings')}</a></p>
        </div>
      ) : null}
    </section>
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
