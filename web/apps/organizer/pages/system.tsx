// System: what looks after the server and the competition's data, apart
// from the competition's own setup. Backups (17.5) and exports (2.12); what
// is sent compressed (22.8); the device-health thresholds (19.3); the
// account's password (21.8); the program's own update (1.9).
import { useEffect, useState } from 'preact/hooks';
import { t } from '../../../shared/i18n';
import { useDraft, usePoll, useStore } from '../../../shared/store';
import { bearer } from '../../../shared/net';
import { Button, Confirm, Field, Modal } from '../../../shared/ui';
import type { Thresholds } from '../../../shared/orgtypes';
import { api, download, saveSettings, state, token } from '../org';
import { numberFrom, Setting } from '../setting';

interface BackupStatus {
  config: { location: string; interval: number; keep: number };
  last?: { path: string; at: string; last_seq: number; size: number; scheduled: boolean };
  last_error?: string; next_due?: string; kept: number; running: boolean;
}

export function SystemPage() {
  const s = useStore(state);
  const comp = s.manage!.competition;
  const settings = (comp && comp.settings) || {};
  const setSetting = (key: string, value: unknown) => saveSettings({ [key]: value });
  return (
    <div class="page system" data-testid="system">
      {comp ? <BackupCard settings={settings} /> : null}
      {comp ? (
        <section class="card" data-testid="compression">
          <h2>{t('org.setup.compression')}</h2>
          <p class="muted">{t('org.setup.compression.text')}</p>
          {(['compress_files', 'compress_websocket', 'compress_relay'] as const).map((key) => (
            <Setting key={key} label={t('org.setting.' + key)} value={settings[key] === false ? 'off' : 'on'} kind="toggle" onSave={(v) => setSetting(key, v === 'on')} testid={'setting-' + key.replace('_', '-')} />
          ))}
        </section>
      ) : null}
      <ThresholdsEditor />
      <AccountCard name={s.user} />
      <UpdateCard />
    </div>
  );
}

/**
 * The competition's data kept safe (17.5) and taken away (2.12): a backup now
 * and the last one taken, the exports, and the schedule's settings, which are
 * saved together (20.19).
 */
function BackupCard(props: { settings: Record<string, unknown> }) {
  const [status, setStatus] = useState<BackupStatus | null>(null);
  const [message, setMessage] = useState('');
  const [browsing, setBrowsing] = useState(false);
  const saved = {
    location: String(props.settings.backup_location || ''),
    interval: String(props.settings.backup_interval_minutes ?? 15),
    keep: String(props.settings.backup_keep ?? 96),
  };
  const [location, setLocation] = useDraft(saved.location);
  const [interval, setInterval] = useDraft(saved.interval);
  const [keep, setKeep] = useDraft(saved.keep);
  const changed = location !== saved.location || interval !== saved.interval || keep !== saved.keep;
  const valid = numberFrom(interval, 0) && numberFrom(keep, 1);
  const load = async () => { const r = await api<BackupStatus>('GET', '/api/backup'); if (r.ok) setStatus(r.data); };
  usePoll(load, 10000);
  const now = async () => {
    setMessage('…');
    const r = await api<{ path: string; last_seq: number } & { error?: string }>('POST', '/api/backup');
    setMessage(r.ok ? t('org.backup.done', { path: r.data.path, n: r.data.last_seq }) : (r.data.error || t('org.backup.failed')));
    void load();
  };
  const save = () => saveSettings({ backup_location: location, backup_interval_minutes: Number(interval), backup_keep: Number(keep) });
  return (
    <section class="card backups" data-testid="backups">
      <h2>{t('org.backup.title')}</h2>
      <div class="row-fields">
        <Button kind="primary" disabled={!saved.location} onClick={() => void now()} testid="backup-now">{t('org.backup.now')}</Button>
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

      <h3>{t('org.setup.exports')}</h3>
      <div class="row-fields">
        <Button onClick={() => void download('/api/export/competition-file', 'competition.yaml')} testid="export-file">{t('org.setup.export.file')}</Button>
        <Button onClick={() => void download('/api/export/log', 'competition-log.zip')} testid="export-log">{t('org.setup.export.log')}</Button>
      </div>
      <p class="muted">{t('org.setup.exports.text')}</p>
      <p class="muted" data-testid="exports-elsewhere">{t('org.system.exports.elsewhere')} <a href="#results">{t('org.nav.results')}</a> · <a href="#audit">{t('org.nav.audit')}</a> · <a href="#timing">{t('org.nav.timing')}</a></p>

      <h3>{t('org.backup.settings')}</h3>
      <p class="muted">{t('org.backup.text')}</p>
      <div class="backup-location">
        <Field label={t('org.setting.backup_location')}>
          <input type="text" value={location} onInput={(e) => setLocation(e.currentTarget.value)} data-testid="setting-backup-location" /></Field>
        <Button onClick={() => setBrowsing(true)} testid="setting-backup-browse">{t('org.backup.browse')}</Button>
      </div>
      <div class="row-fields">
        <Field label={t('org.setting.backup_interval_minutes')}>
          <input type="number" min={0} value={interval} onInput={(e) => setInterval(e.currentTarget.value)} data-testid="setting-backup-interval" /></Field>
        <Field label={t('org.setting.backup_keep')}>
          <input type="number" min={1} value={keep} onInput={(e) => setKeep(e.currentTarget.value)} data-testid="setting-backup-keep" /></Field>
      </div>
      <div class="actions"><Button kind="primary" disabled={!changed || !valid} onClick={() => void save()} testid="setting-backup-save">{t('org.setup.save')}</Button></div>
      {browsing ? <FolderDialog from={location.trim()} onChoose={(path) => { setLocation(path); setBrowsing(false); }} onClose={() => setBrowsing(false)} /> : null}
    </section>
  );
}

interface Listing { path: string; parent: string; top: boolean; folders: { name: string; path: string }[] }

/** A folder of the server chosen from its own (17.5), opened at `from`, or at the top when that cannot be opened. */
function FolderDialog(props: { from: string; onChoose: (path: string) => void; onClose: () => void }) {
  const [at, setAt] = useState<Listing | null>(null);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const open = async (path: string) => {
    setBusy(true); setError('');
    const r = await api<Listing & { error?: string }>('GET', '/api/folders?path=' + encodeURIComponent(path));
    setBusy(false);
    if (r.ok) setAt(r.data); else setError(r.data.error || '');
    return r.ok;
  };
  useEffect(() => { void open(props.from).then((ok) => { if (!ok && props.from) void open(''); }); }, []);
  return (
    <Modal onClose={props.onClose} testid="folder-dialog">
      <h2>{t('org.folder.title')}</h2>
      <div class="row-fields">
        <Button disabled={busy || !at || at.top} onClick={() => void open(at!.parent)} testid="folder-up">{t('org.folder.up')}</Button>
        <strong class="folder-path" data-testid="folder-path">{at ? at.path || t('org.folder.drives') : '…'}</strong>
      </div>
      <div class="folder-list" data-testid="folder-list">
        {at ? at.folders.map((f) => <button type="button" key={f.path} disabled={busy} onClick={() => void open(f.path)}>{f.name}</button>) : null}
        {at && !at.folders.length ? <p class="muted">{t('org.folder.none')}</p> : null}
      </div>
      {error ? <p class="error" data-testid="folder-error">{error}</p> : null}
      <div class="actions">
        <Button onClick={props.onClose} testid="folder-cancel">{t('head.cancel')}</Button>
        <Button kind="primary" disabled={busy || !at || !at.path} onClick={() => props.onChoose(at!.path)} testid="folder-choose">{t('org.folder.choose')}</Button>
      </div>
    </Modal>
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
    <Field label={t(label)}>
      <input type="password" value={value} autocomplete={autocomplete} onInput={(e) => { set(e.currentTarget.value); setMessage(null); }}
        onKeyDown={(e) => { if (e.key === 'Enter') void change(); }} data-testid={testid} /></Field>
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
  store_format: number; refused?: string; judging: string[];
}

/**
 * The program's own update (1.8–1.10, 21.7): the organizer chooses an update
 * package, the server verifies it at once and says which version it is, and
 * on confirmation the server installs it and restarts by itself. Only the
 * server machine's own browser may do this, and a routine being judged
 * needs a second look. The page asks for the outcome until the server is
 * back, then loads the new version's applications.
 */
function UpdateCard() {
  const [info, setInfo] = useState<UpdateInfo | null>(null);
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

  const check = async (file: File) => {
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
        setRestarting(''); setBusy(false); setPreview(null);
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
          {info.previous ? ' ' + t('org.update.previous', { version: info.previous }) : ''}
        </p>
      ) : null}
      {!info.available ? <p class="muted" data-testid="update-unavailable">{t('org.update.unavailable')}</p>
        : !info.local ? <p class="muted" data-testid="update-remote">{t('org.update.remote')}</p>
        : restarting ? <p data-testid="update-restarting">{t('org.update.restarting', { to: restarting })}</p>
        : (
          <div>
            <div class="row-fields">
              {/* Emptied when it is opened, so that choosing the same file again checks it again. */}
              <input type="file" accept=".zip" disabled={busy} onClick={(e) => { e.currentTarget.value = ''; setPreview(null); setMessage(''); }}
                onChange={(e) => { const f = e.currentTarget.files; if (f && f.length) void check(f[0]); }} data-testid="update-file" />
              <span class="muted" data-testid="update-message">{message}</span>
            </div>
            {preview ? (
              <div data-testid="update-preview">
                <p><strong data-testid="update-version">{t('org.update.version', { to: preview.to, built: new Date(preview.to_built).toLocaleString(), from: preview.from })}</strong></p>
                {preview.older ? <p class="warn" data-testid="update-older">{t('org.update.older')}</p> : null}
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

const thresholdFields: { key: keyof Thresholds; seconds?: boolean }[] = [
  { key: 'heartbeat_interval', seconds: true }, { key: 'missed_failing', seconds: true }, { key: 'unacked_failing' }, { key: 'latency_degraded', seconds: true },
  { key: 'jitter_degraded', seconds: true }, { key: 'latency_rising', seconds: true }, { key: 'reconnects_degraded' }, { key: 'reloads_degraded' },
  { key: 'queued_degraded' }, { key: 'low_battery' }, { key: 'clock_jump', seconds: true }, { key: 'errors_degraded' }, { key: 'window', seconds: true },
];

/** The device-health thresholds (19.3, D18): set at the rehearsal, kept across restarts. */
function ThresholdsEditor() {
  const [th, setTh] = useState<Thresholds | null>(null);
  const [saved, setSaved] = useState('');
  useEffect(() => { void api<Thresholds>('GET', '/api/ops/thresholds').then((r) => { if (r.ok) setTh(r.data); }); }, []);
  if (!th) return <p class="muted">…</p>;
  const save = async () => { const r = await api('PUT', '/api/ops/thresholds', th); setSaved(r.ok ? t('org.ops.thresholds.saved') : (r.data as { error: string }).error); };
  return (
    <section class="card" data-testid="thresholds">
      <h2>{t('org.ops.thresholds')}</h2>
      <p class="muted">{t('org.ops.thresholds.text')}</p>
      <div class="form-grid">
        {thresholdFields.map((f) => (
          <Field key={f.key} label={t('org.threshold.' + f.key) + (f.seconds ? ' (s)' : '')}>
            <input type="number" step="any" value={f.seconds ? th[f.key] / 1e9 : th[f.key]} onInput={(e) => { const v = Number(e.currentTarget.value); setTh({ ...th, [f.key]: f.seconds ? Math.round(v * 1e9) : v }); }} data-testid={'threshold-' + f.key} /></Field>
        ))}
      </div>
      <div class="row-fields"><Button kind="primary" onClick={() => void save()} testid="thresholds-save">{t('org.setup.save')}</Button><span class="muted">{saved}</span></div>
    </section>
  );
}
