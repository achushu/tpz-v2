// Setup (2.1, 1.4): the competition's name, theme and labels; the settings
// that steer the day (join code, auto-advance, head judge abandonment,
// timing defaults; the displays' own are on the Display page); what is sent
// compressed (22.1, 25.13); pause and resume (19.10);
// exports (2.12, 17.5); the account's password (21.8); the program's own
// update (1.9); the reset to before any event was judged (13.10).
import { useEffect, useState } from 'preact/hooks';
import { t } from '../../../shared/i18n';
import { usePoll, useStore } from '../../../shared/store';
import { bearer } from '../../../shared/net';
import { themes } from '../../../shared/theme';
import { Button, Confirm } from '../../../shared/ui';
import { api, command, download, labelCategories, state, token } from '../org';
import { Setting } from '../setting';

interface BackupStatus {
  config: { location: string; interval: number; keep: number };
  last?: { path: string; at: string; last_seq: number; size: number; scheduled: boolean };
  last_error?: string; next_due?: string; kept: number; running: boolean;
}

export function SetupPage() {
  const s = useStore(state);
  const m = s.manage!;
  const comp = m.competition;
  const [name, setName] = useState(comp ? comp.name : '');
  const [theme, setTheme] = useState(comp ? comp.theme : 'red');
  const settings = (comp && comp.settings) || {};
  const [labelText, setLabelText] = useState<Record<string, string>>({});

  const create = () => void command('competition.create', 'competition', { name, theme });
  const update = (patch: Record<string, unknown>) => void command('competition.update', 'competition', patch);
  const setSetting = (key: string, value: unknown) => update({ settings: { [key]: value } });
  const status = comp ? comp.status : '';

  return (
    <div class="page setup" data-testid="setup">
      <AddressCard />
      <section class="card">
        <h2>{t('org.setup.competition')}</h2>
        <div class="row-fields">
          <label class="field"><span>{t('org.setup.name')}</span><input type="text" value={name} onInput={(e) => setName((e.target as HTMLInputElement).value)} data-testid="comp-name" /></label>
          <label class="field"><span>{t('org.setup.theme')}</span>
            <select value={theme} onChange={(e) => setTheme((e.target as HTMLSelectElement).value)} data-testid="comp-theme">{themes.map((x) => <option key={x} value={x}>{x}</option>)}</select></label>
          {!comp ? <Button kind="primary" disabled={!name.trim()} onClick={create} testid="comp-create">{t('org.setup.create')}</Button>
            : <Button kind="primary" disabled={!name.trim()} onClick={() => update({ name, theme })} testid="comp-save">{t('org.setup.save')}</Button>}
        </div>
        {comp ? (
          <div class="row-fields">
            <span class="muted">{t('org.setup.status')}: <strong data-testid="comp-status">{status}</strong></span>
            {status !== 'running' ? <Button onClick={() => void command('competition.status', 'competition', { status: 'running' })} testid="status-running">{t('org.setup.resume')}</Button> : null}
            {status === 'running' ? <Button onClick={() => void command('competition.status', 'competition', { status: 'paused' })} testid="status-paused">{t('org.setup.pause')}</Button> : null}
            {status !== 'finished' && status !== 'setup' ? <Button onClick={() => void command('competition.status', 'competition', { status: 'finished' })} testid="status-finished">{t('org.setup.finish')}</Button> : null}
          </div>
        ) : null}
      </section>
      {comp ? (
        <section class="card">
          <h2>{t('org.setup.labels')}</h2>
          <p class="muted">{t('org.setup.labels.text')}</p>
          {labelCategories.map(({ key: c, field }) => (
            <div class="row-fields" key={c}>
              <label class="field"><span>{t('org.label.' + field)}</span>
                <input type="text" value={labelText[c] !== undefined ? labelText[c] : (m.labels[c] || []).join(', ')} onInput={(e) => setLabelText({ ...labelText, [c]: (e.target as HTMLInputElement).value })} data-testid={'labels-' + field} /></label>
              <Button onClick={() => { const values = (labelText[c] !== undefined ? labelText[c] : (m.labels[c] || []).join(', ')).split(',').map((x) => x.trim()).filter(Boolean); void command('labels.set', 'labels/' + c, { category: c, values }); }} testid={'labels-save-' + field}>{t('org.setup.save')}</Button>
            </div>
          ))}
        </section>
      ) : null}
      {comp ? (
        <section class="card">
          <h2>{t('org.setup.settings')}</h2>
          <Setting label={t('org.setting.join_code')} value={String(settings.join_code || '')} onSave={(v) => setSetting('join_code', v)} testid="setting-join-code" />
          <Setting label={t('org.setting.auto_advance')} value={settings.auto_advance === false ? 'off' : 'on'} kind="toggle" onSave={(v) => setSetting('auto_advance', v === 'on')} testid="setting-auto-advance" />
          <Setting label={t('org.setting.auto_advance_seconds')} value={String(settings.auto_advance_seconds ?? 8)} kind="number" onSave={(v) => setSetting('auto_advance_seconds', Number(v))} testid="setting-auto-advance-seconds" />
          {/* How long a judge's device holds a score before sending it, for Undo (7.10): 0 to 10 whole seconds, 0 for none. */}
          <Setting label={t('org.setting.score_undo_seconds')} value={String(settings.score_undo_seconds ?? 2)} kind="number" min={0} max={10} whole onSave={(v) => setSetting('score_undo_seconds', Number(v))} testid="setting-score-undo" />
          <Setting label={t('org.setting.head_judge_abandon_seconds')} value={String(settings.head_judge_abandon_seconds ?? 120)} kind="number" onSave={(v) => setSetting('head_judge_abandon_seconds', Number(v))} testid="setting-abandon" />
          <Setting label={t('org.setting.default_cycle_seconds')} value={String(settings.default_cycle_seconds ?? 150)} kind="number" min={1} onSave={(v) => setSetting('default_cycle_seconds', Number(v))} testid="setting-cycle" />
          <Setting label={t('org.setting.timing_outlier_seconds')} value={String(settings.timing_outlier_seconds ?? 900)} kind="number" min={1} onSave={(v) => setSetting('timing_outlier_seconds', Number(v))} testid="setting-outlier" />
        </section>
      ) : null}
      {comp ? (
        <section class="card" data-testid="compression">
          <h2>{t('org.setup.compression')}</h2>
          <p class="muted">{t('org.setup.compression.text')}</p>
          {(['compress_files', 'compress_websocket', 'compress_relay'] as const).map((key) => (
            <Setting key={key} label={t('org.setting.' + key)} value={settings[key] === false ? 'off' : 'on'} kind="toggle" onSave={(v) => setSetting(key, v === 'on')} testid={'setting-' + key.replace('_', '-')} />
          ))}
        </section>
      ) : null}
      {comp ? (
        <section class="card">
          <h2>{t('org.setup.exports')}</h2>
          <div class="row-fields">
            <Button onClick={() => void download('/api/export/competition-file', 'competition.yaml')} testid="export-file">{t('org.setup.export.file')}</Button>
            <Button onClick={() => void download('/api/export/log', 'competition-log.zip')} testid="export-log">{t('org.setup.export.log')}</Button>
          </div>
          <p class="muted">{t('org.setup.exports.text')}</p>
        </section>
      ) : null}
      {comp ? <BackupCard settings={settings} setSetting={setSetting} /> : null}
      <AccountCard name={s.user} />
      <UpdateCard />
      {comp ? <ResetCard name={comp.name} /> : null}
    </div>
  );
}

/** Scheduled and on-demand backups (17.5): location, interval, the last one taken. */
function BackupCard(props: { settings: Record<string, unknown>; setSetting: (key: string, value: unknown) => void }) {
  const [status, setStatus] = useState<BackupStatus | null>(null);
  const [message, setMessage] = useState('');
  const load = async () => { const r = await api<BackupStatus>('GET', '/api/backup'); if (r.ok) setStatus(r.data); };
  usePoll(load, 10000);
  const now = async () => {
    setMessage('…');
    const r = await api<{ path: string; last_seq: number } & { error?: string }>('POST', '/api/backup');
    setMessage(r.ok ? t('org.backup.done', { path: r.data.path, n: r.data.last_seq }) : (r.data.error || t('org.backup.failed')));
    void load();
  };
  const interval = props.settings.backup_interval_minutes;
  return (
    <section class="card" data-testid="backups">
      <h2>{t('org.backup.title')}</h2>
      <p class="muted">{t('org.backup.text')}</p>
      <Setting label={t('org.setting.backup_location')} value={String(props.settings.backup_location || '')} onSave={(v) => props.setSetting('backup_location', v)} testid="setting-backup-location" />
      <Setting label={t('org.setting.backup_interval_minutes')} value={String(interval === undefined ? 15 : interval)} kind="number" onSave={(v) => props.setSetting('backup_interval_minutes', Number(v))} testid="setting-backup-interval" />
      <Setting label={t('org.setting.backup_keep')} value={String(props.settings.backup_keep ?? 96)} kind="number" min={1} onSave={(v) => props.setSetting('backup_keep', Number(v))} testid="setting-backup-keep" />
      <div class="row-fields">
        <Button kind="primary" disabled={!props.settings.backup_location} onClick={() => void now()} testid="backup-now">{t('org.backup.now')}</Button>
        <span class="muted" data-testid="backup-message">{message}</span>
      </div>
      {status ? (
        <p class="muted small" data-testid="backup-status">
          {status.last ? t('org.backup.last', { time: new Date(status.last.at).toLocaleTimeString(), path: status.last.path, n: status.last.last_seq }) : t('org.backup.none')}
          {status.last_error ? ' · ' + t('org.backup.error', { error: status.last_error }) : ''}
          {status.next_due ? ' · ' + t('org.backup.next', { time: new Date(status.next_due).toLocaleTimeString() }) : ' · ' + t('org.backup.off')}
          {' · ' + t('org.backup.kept', { n: status.kept })}
        </p>
      ) : null}
    </section>
  );
}

/**
 * The account's password (21.8): the signed-in organizer sets a new one by
 * giving the current one. The server ends the account's other sessions; this
 * one stays. A forgotten password is not for this page: it is set at the
 * server machine with `tpz passwd`.
 */
function AccountCard(props: { name: string }) {
  const [current, setCurrent] = useState('');
  const [password, setPassword] = useState('');
  const [repeat, setRepeat] = useState('');
  const [message, setMessage] = useState<{ text: string; ok: boolean } | null>(null);
  const [busy, setBusy] = useState(false);
  const ready = !!current && !!password && !!repeat && !busy;
  const change = async () => {
    if (!ready) return;
    if (password.length < 8) { setMessage({ text: t('org.account.short'), ok: false }); return; }
    if (password !== repeat) { setMessage({ text: t('org.account.mismatch'), ok: false }); return; }
    setBusy(true); setMessage(null);
    const r = await api<{ error?: string }>('POST', '/api/password', { current, password });
    setBusy(false);
    if (!r.ok) { setMessage({ text: r.status === 403 ? t('org.account.wrong') : (r.data.error || ''), ok: false }); return; }
    setCurrent(''); setPassword(''); setRepeat('');
    setMessage({ text: t('org.account.done'), ok: true });
  };
  const field = (label: string, value: string, set: (v: string) => void, autocomplete: string, testid: string) => (
    <label class="field"><span>{t(label)}</span>
      <input type="password" value={value} autocomplete={autocomplete} onInput={(e) => { set((e.target as HTMLInputElement).value); setMessage(null); }}
        onKeyDown={(e) => { if (e.key === 'Enter') void change(); }} data-testid={testid} /></label>
  );
  return (
    <section class="card" data-testid="account">
      <h2>{t('org.account.title')}</h2>
      <p class="muted">{t('org.account.text', { name: props.name })}</p>
      <div class="row-fields">
        {field('org.account.current', current, setCurrent, 'current-password', 'account-current')}
        {field('org.account.new', password, setPassword, 'new-password', 'account-new')}
        {field('org.account.repeat', repeat, setRepeat, 'new-password', 'account-repeat')}
        <Button kind="primary" disabled={!ready} onClick={() => void change()} testid="account-change">{t('org.account.change')}</Button>
      </div>
      {message ? <p class={message.ok ? 'muted' : 'error'} data-testid="account-message" data-ok={message.ok ? 'yes' : 'no'}>{message.text}</p> : null}
    </section>
  );
}

interface UpdateInfo {
  available: boolean; local: boolean; version: string; previous?: string;
  last?: { at: string; from: string; to: string; outcome: string; detail?: string };
}
interface UpdatePreview {
  digest: string; from: string; to: string; to_built: string; older: boolean;
  added: string[]; replaced: string[]; removed: string[];
  store_format: number; converts: boolean; refused?: string; judging: string[];
}

/**
 * The program's own update (1.8–1.10, 21.7): the organizer chooses an update
 * package, the server verifies it and says what it would change, and on
 * confirmation the server installs it and restarts by itself. Only the
 * server machine's own browser may do this, and a routine being judged
 * needs a second look. The page asks for the outcome until the server is
 * back, then loads the new version's applications.
 */
function UpdateCard() {
  const [info, setInfo] = useState<UpdateInfo | null>(null);
  const [file, setFile] = useState<File | null>(null);
  const [preview, setPreview] = useState<UpdatePreview | null>(null);
  const [message, setMessage] = useState('');
  const [busy, setBusy] = useState(false);
  const [asking, setAsking] = useState(false);
  const [restarting, setRestarting] = useState('');
  const load = async (): Promise<UpdateInfo | null> => {
    try {
      const r = await api<UpdateInfo>('GET', '/api/update');
      if (!r.ok) return null;
      setInfo(r.data);
      return r.data;
    } catch { return null; } // the server is away while it restarts
  };
  useEffect(() => { void load(); }, []);
  if (!info) return null;

  const check = async () => {
    if (!file) return;
    setBusy(true); setPreview(null); setMessage(t('org.update.checking'));
    try {
      const r = await fetch('/api/update/package', { method: 'POST', headers: { 'Content-Type': 'application/zip', ...bearer(token()) }, body: file });
      const data = (await r.json()) as UpdatePreview & { error?: string };
      if (r.ok) { setPreview(data); setMessage(''); } else setMessage(data.error || t('org.update.failed'));
    } catch { setMessage(t('org.update.failed')); }
    setBusy(false);
  };
  const apply = async () => {
    if (!preview) return;
    setAsking(false); setBusy(true); setMessage('');
    const asked = Date.now();
    const r = await api<{ error?: string }>('POST', '/api/update/apply', { digest: preview.digest, confirm_judging: preview.judging.length > 0 });
    if (!r.ok) { setBusy(false); setMessage((r.data && r.data.error) || t('org.update.failed')); return; }
    setRestarting(preview.to);
    for (let i = 0; i < 180; i++) {
      await new Promise((done) => window.setTimeout(done, 1000));
      const now = await load();
      // The outcome is written by the server machine, whose clock this page shares (21.7).
      if (now && now.last && new Date(now.last.at).getTime() > asked - 2000) {
        setRestarting(''); setBusy(false); setPreview(null); setFile(null);
        if (now.last.outcome === 'updated') window.setTimeout(() => location.reload(), 1500);
        return;
      }
    }
    setRestarting(''); setBusy(false); setMessage(t('org.update.lost'));
  };
  const last = info.last;
  return (
    <section class="card" data-testid="update">
      <h2>{t('org.update.title')}</h2>
      <p class="muted">{t('org.update.text')}</p>
      {last ? (
        <p class={last.outcome === 'updated' ? 'muted small' : 'error small'} data-testid="update-last" data-outcome={last.outcome}>
          {t('org.update.outcome.' + last.outcome, { from: last.from, to: last.to, time: new Date(last.at).toLocaleString() })}{last.detail ? ' ' + last.detail : ''}
        </p>
      ) : null}
      {info.previous ? <p class="muted small" data-testid="update-previous">{t('org.update.previous', { version: info.previous })}</p> : null}
      {!info.available ? <p class="muted" data-testid="update-unavailable">{t('org.update.unavailable')}</p>
        : !info.local ? <p class="muted" data-testid="update-remote">{t('org.update.remote')}</p>
        : restarting ? <p data-testid="update-restarting">{t('org.update.restarting', { to: restarting })}</p>
        : (
          <div>
            <div class="row-fields">
              <input type="file" accept=".zip" onChange={(e) => { const f = (e.target as HTMLInputElement).files; setFile(f && f.length ? f[0] : null); setPreview(null); setMessage(''); }} data-testid="update-file" />
              <Button disabled={busy || !file} onClick={() => void check()} testid="update-check">{t('org.update.check')}</Button>
              <span class="muted" data-testid="update-message">{message}</span>
            </div>
            {preview ? (
              <div data-testid="update-preview">
                <p><strong data-testid="update-version">{t('org.update.version', { to: preview.to, built: new Date(preview.to_built).toLocaleString(), from: preview.from })}</strong></p>
                <p class="muted" data-testid="update-changes">{t('org.update.changes', { replaced: preview.replaced.length, added: preview.added.length, removed: preview.removed.length })}</p>
                {preview.older ? <p class="warn" data-testid="update-older">{t('org.update.older')}</p> : null}
                {preview.converts ? <p class="warn" data-testid="update-converts">{t('org.update.converts')}</p> : null}
                {!preview.store_format ? <p class="warn" data-testid="update-unknown-format">{t('org.update.unknown_format')}</p> : null}
                {preview.judging.length ? <p class="warn" data-testid="update-judging">{t('org.update.judging', { rings: preview.judging.join(', ') })}</p> : null}
                {preview.refused ? <p class="error" data-testid="update-refused">{preview.refused}</p> : null}
                <Button kind="danger" disabled={busy || !!preview.refused} onClick={() => setAsking(true)} testid="update-apply">{t('org.update.apply')}</Button>
              </div>
            ) : null}
          </div>
        )}
      {asking && preview ? (
        <Confirm title={t('org.update.confirm.title')} text={t('org.update.confirm.text', { to: preview.to })} yes={t('org.update.apply')} danger onYes={() => void apply()} onNo={() => setAsking(false)} testid="update-confirm">
          {preview.judging.length ? <p class="warn">{t('org.update.judging', { rings: preview.judging.join(', ') })}</p> : null}
        </Confirm>
      ) : null}
    </section>
  );
}

/**
 * Reset (13.10): back to before any event was judged, after a confirmation
 * that states the effect. The setup stays; the audit trail keeps the rest.
 */
function ResetCard(props: { name: string }) {
  const [asking, setAsking] = useState(false);
  const [done, setDone] = useState(false);
  const reset = async () => {
    setAsking(false);
    const a = await command('competition.reset', 'competition', { confirm: 'confirmed' });
    setDone(a.accepted);
  };
  return (
    <section class="card danger-zone" data-testid="reset">
      <h2>{t('org.setup.reset.title')}</h2>
      <p class="muted">{t('org.setup.reset.text')}</p>
      <div class="row-fields">
        <Button kind="danger" onClick={() => { setDone(false); setAsking(true); }} testid="reset-competition">{t('org.setup.reset.button')}</Button>
        {done ? <span class="muted" data-testid="reset-done">{t('org.setup.reset.done')}</span> : null}
      </div>
      {asking ? <Confirm title={t('org.setup.reset.title')} text={t('org.setup.reset.confirm', { name: props.name })} yes={t('org.setup.reset.yes')} danger onYes={() => void reset()} onNo={() => setAsking(false)} testid="reset-confirm" /> : null}
    </section>
  );
}

/** The address clients open and its scannable code (1.3). */
function AddressCard() {
  const [info, setInfo] = useState<{ address: string; code: string; version: string } | null>(null);
  useEffect(() => { void api<{ address: string; code: string; version: string }>('GET', '/api/address').then((r) => { if (r.ok) setInfo(r.data); }); }, []);
  if (!info) return null;
  return (
    <section class="card address-card" data-testid="address">
      <h2>{t('org.address.title')}</h2>
      <div class="row-fields">
        <img src={info.code} alt="" class="address-code" />
        <div>
          <p><strong data-testid="address-url">{info.address}</strong></p>
          <p class="muted small">{t('org.address.text')}</p>
          <p class="muted small">{t('org.address.version', { version: info.version })}</p>
        </div>
      </div>
    </section>
  );
}
