// Settings (20.13, 20.19): those of the whole competition, then what looks
// after the server, each card under an address of its own
// (`#settings/backups`). Only what works out times and standings without
// steering the judging is elsewhere: the planned starts, the timing estimates
// and the all-around, each on its own page. Relay keys (25.5) and the account's
// password (21.8) are not settings and act at once with their own buttons.
// Before there is a competition only the last is here.
import { useEffect, useState } from 'preact/hooks';
import { t, textOr } from '../../../shared/i18n';
import { usePoll, useStore } from '../../../shared/store';
import { themes } from '../../../shared/theme';
import { Button, Field, Modal } from '../../../shared/ui';
import type { Thresholds } from '../../../shared/orgtypes';
import { api, download, send, showError, state } from '../org';
import { figure, flag, outcome, SaveCard, Setting, useCard, useSettingsCard } from '../setting';
import type { CardField, Fields } from '../setting';
import { useScrollTo } from '../address';
import { RelayList } from '../relays';

type Settings = Record<string, unknown>;

/** `part` is the card the address names, which is brought into view. */
export function SettingsPage(props: { part?: string }) {
  const s = useStore(state);
  const comp = s.manage!.competition;
  useScrollTo(props.part ? 'settings-' + props.part : '');
  const settings = (comp && comp.settings) || {};
  return (
    <div class="page settings" data-testid="settings">
      {comp ? [
        <CompetitionCard key="competition" name={comp.name} theme={comp.theme} />,
        <JoinCodeCard key="join-code" settings={settings} />,
        <JudgingCard key="judging" settings={settings} />,
        <DisplayCard key="display" settings={settings} />,
        <CompressionCard key="compression" settings={settings} />,
        <PublicCard key="public" settings={settings} />,
        <RelayKeysCard key="relays" />,
        <BackupCard key="backups" settings={settings} />,
        <ThresholdsCard key="thresholds" />,
      ] : null}
      <AccountCard name={s.user} />
    </div>
  );
}

function CompetitionCard(props: { name: string; theme: string }) {
  const card = useCard('competition', t('org.setup.competition'), {
    name: { label: t('org.setup.name'), value: props.name, required: true },
    theme: { label: t('org.setup.theme'), value: props.theme, options: themes.map((x) => ({ value: x, label: textOr('theme.' + x, x) })) },
  }, async (changed, v) => outcome(await send('competition.update', 'competition', Object.fromEntries(changed.map((key) => [key, v[key]]))), changed));
  return (
    <SaveCard card={card} id="settings-competition" testid="competition">
      <div class="form-grid">
        <Setting card={card} name="name" testid="comp-name" />
        <Setting card={card} name="theme" testid="comp-theme" />
      </div>
    </SaveCard>
  );
}

/** The code a device gives to take a seat (4.14). */
function JoinCodeCard(props: { settings: Settings }) {
  const card = useSettingsCard('join-code', t('org.rings.join_code'), { join_code: { label: t('org.rings.join_code.code'), value: String(props.settings.join_code || '') } });
  return (
    <SaveCard card={card} id="settings-join-code" testid="join-code-card">
      <p class="muted">{t('org.rings.join_code.text')}</p>
      <div class="form-grid"><Setting card={card} name="join_code" testid="join-code" placeholder={t('org.rings.join_code.none')} /></div>
    </SaveCard>
  );
}

function JudgingCard(props: { settings: Settings }) {
  const s = props.settings;
  const card = useSettingsCard('judging', t('org.setup.settings'), {
    auto_advance: flag(s, 'auto_advance', true),
    auto_advance_seconds: figure(s, 'auto_advance_seconds', 8),
    // How long a judge's device holds a score before sending it, for Undo (7.10): 0 to 10 whole seconds, 0 for none.
    score_undo_seconds: figure(s, 'score_undo_seconds', 2, { min: 0, max: 10, whole: true }),
    head_judge_abandon_seconds: figure(s, 'head_judge_abandon_seconds', 120),
  });
  return (
    <SaveCard card={card} id="settings-judging" testid="judging-settings">
      <Setting card={card} name="auto_advance" testid="setting-auto-advance" />
      <div class="form-grid">
        <Setting card={card} name="auto_advance_seconds" testid="setting-auto-advance-seconds" />
        <Setting card={card} name="score_undo_seconds" testid="setting-score-undo" />
        <Setting card={card} name="head_judge_abandon_seconds" testid="setting-abandon" />
      </div>
    </SaveCard>
  );
}

/**
 * What the ring displays and the venue board show (14.10): the result screen
 * and how long it is held; of the routine on the floor the running time (6.1)
 * and what the panels have decided so far (14.11); and the displays' language
 * (20.5). A ring's display mode is not a setting: it is set ring by ring on
 * Operations (14.5).
 */
function DisplayCard(props: { settings: Settings }) {
  const s = props.settings;
  const card = useSettingsCard('display', t('org.display.title'), {
    display_result_seconds: figure(s, 'display_result_seconds', 20, { min: 1 }),
    display_show_scores: flag(s, 'display_show_scores', true),
    display_randomize_scores: flag(s, 'display_randomize_scores', true),
    display_show_rank: flag(s, 'display_show_rank', true),
    display_show_timer: flag(s, 'display_show_timer', false),
    display_live_deductions: flag(s, 'display_live_deductions', false),
    display_live_difficulty: flag(s, 'display_live_difficulty', false),
    display_language: { label: t('org.setting.display_language'), value: String(s.display_language || 'en'), options: [{ value: 'en', label: 'English' }, { value: 'zh', label: '中文' }] },
  });
  return (
    <SaveCard card={card} id="settings-display" testid="display-settings">
      <h3>{t('org.display.result')}</h3>
      <p class="muted">{t('org.display.result.text')}</p>
      <div class="form-grid"><Setting card={card} name="display_result_seconds" testid="setting-display-seconds" /></div>
      <Setting card={card} name="display_show_scores" testid="setting-display-scores" />
      <Setting card={card} name="display_randomize_scores" testid="setting-display-randomize" />
      <Setting card={card} name="display_show_rank" testid="setting-display-rank" />
      <h3>{t('org.display.floor')}</h3>
      <p class="muted">{t('org.display.floor.text')}</p>
      <Setting card={card} name="display_show_timer" testid="setting-display-timer" />
      <Setting card={card} name="display_live_deductions" testid="setting-display-live-deductions" />
      <Setting card={card} name="display_live_difficulty" testid="setting-display-live-difficulty" />
      <h3>{t('org.display.language')}</h3>
      <div class="form-grid"><Setting card={card} name="display_language" testid="setting-display-language" /></div>
    </SaveCard>
  );
}

/** What is sent compressed (22.8). */
function CompressionCard(props: { settings: Settings }) {
  const keys = ['compress_files', 'compress_websocket', 'compress_relay'];
  const card = useSettingsCard('compression', t('org.setup.compression'), Object.fromEntries(keys.map((key) => [key, flag(props.settings, key, true)])));
  return (
    <SaveCard card={card} id="settings-compression" testid="compression">
      <p class="muted">{t('org.setup.compression.text')}</p>
      {keys.map((key) => <Setting key={key} card={card} name={key} testid={'setting-' + key.replace('_', '-')} />)}
    </SaveCard>
  );
}

/** The public results and the feed the relays fetch (25.1-25.5). */
function PublicCard(props: { settings: Settings }) {
  const s = props.settings;
  const card = useSettingsCard('public', t('results.public'), {
    public_results: flag(s, 'public_results', false, 'results.public.results'),
    public_feed: flag(s, 'public_feed', false, 'results.public.feed'),
    public_name_format: { label: t('results.public.names'), value: String(s.public_name_format || 'full'), options: ['full', 'first-initial', 'bib'].map((f) => ({ value: f, label: t('results.public.names.' + f) })) },
    public_show_inputs: flag(s, 'public_show_inputs', false, 'results.public.inputs'),
  });
  return (
    <SaveCard card={card} id="settings-public" testid="public-settings">
      <div class="row-fields"><Setting card={card} name="public_results" testid="public-results" /><span class="muted small">{t('results.public.results.text')}</span></div>
      <div class="row-fields"><Setting card={card} name="public_feed" testid="public-feed" /><span class="muted small">{t('results.public.feed.text')}</span></div>
      <Setting card={card} name="public_show_inputs" testid="public-inputs" />
      <div class="form-grid"><Setting card={card} name="public_name_format" testid="public-names" /></div>
      <p class="muted small">{t('results.public.bib_only')}</p>
    </SaveCard>
  );
}

/** The relays' keys, issued and revoked at once (25.5, 25.14). */
function RelayKeysCard() {
  const s = useStore(state);
  const [name, setName] = useState('');
  const [issued, setIssued] = useState<{ name: string; key: string } | null>(null);
  // The relays are the operations view's, which the server keeps current: a key issued or revoked
  // shows at once, and each relay's last fetch as it goes on.
  const issue = async () => {
    const r = await api<{ name: string; key: string; error?: string }>('POST', '/api/feed/keys', { name });
    if (r.ok) { setIssued(r.data); setName(''); } else showError(r.data.error || '');
  };
  const revoke = async (id: string) => {
    const r = await api<{ error?: string }>('POST', '/api/feed/keys/' + id + '/revoke');
    if (!r.ok) showError(r.data.error || '');
  };
  return (
    <section class="card" id="settings-relays" data-testid="relay-keys">
      <h2>{t('results.relays')}</h2>
      <p class="muted small">{t('results.relays.text')}</p>
      <div class="row-fields">
        <input type="text" placeholder={t('results.relays.name')} value={name} onInput={(e) => setName(e.currentTarget.value)} data-testid="key-name" />
        <Button kind="primary" disabled={!name.trim()} onClick={() => void issue()} testid="key-issue">{t('results.relays.issue')}</Button>
      </div>
      {issued ? <p class="issued" data-testid="key-issued">{t('results.relays.issued', { name: issued.name })} <code data-testid="key-value">{issued.key}</code></p> : null}
      <RelayList relays={(s.ops && s.ops.relays) || []} onRevoke={(id) => void revoke(id)} testid={(id) => 'relay-' + id} />
    </section>
  );
}

interface BackupStatus {
  config: { location: string; interval: number; keep: number };
  last?: { path: string; at: string; last_seq: number; size: number; scheduled: boolean };
  last_error?: string; next_due?: string; kept: number; running: boolean;
  /** Where backups go while no location is set. */
  default_location: string;
}

/**
 * The competition's data kept safe (17.5) and taken away (2.12): a backup now
 * and the last one taken, the exports, and the schedule's settings.
 */
function BackupCard(props: { settings: Settings }) {
  const [status, setStatus] = useState<BackupStatus | null>(null);
  const load = async () => { const r = await api<BackupStatus>('GET', '/api/backup'); if (r.ok) setStatus(r.data); };
  usePoll(load, 10000);
  if (!status) return <section class="card backups" id="settings-backups"><h2>{t('org.backup.title')}</h2></section>;
  return <Backups settings={props.settings} status={status} reread={load} />;
}

function Backups(props: { settings: Settings; status: BackupStatus; reread: () => Promise<void> }) {
  const { settings, status } = props;
  const [message, setMessage] = useState('');
  const [browsing, setBrowsing] = useState(false);
  const card = useSettingsCard('backups', t('org.backup.title'), {
    // Not set is the server's own folder; emptied is no backups.
    backup_location: { label: t('org.setting.backup_location'), value: typeof settings.backup_location === 'string' ? settings.backup_location : status.default_location },
    backup_interval_minutes: figure(settings, 'backup_interval_minutes', 15),
    backup_keep: figure(settings, 'backup_keep', 48, { min: 1 }),
  });
  const location = String(card.value('backup_location')).trim();
  const now = async () => {
    setMessage('…');
    const r = await api<{ path: string; last_seq: number } & { error?: string }>('POST', '/api/backup');
    setMessage(r.ok ? t('org.backup.done', { path: r.data.path, n: r.data.last_seq }) : (r.data.error || t('org.backup.failed')));
    void props.reread();
  };
  return (
    <SaveCard card={card} id="settings-backups" testid="backups" class="backups">
      <div class="row-fields">
        <Button disabled={!location || card.changed.includes('backup_location')} onClick={() => void now()} testid="backup-now">{t('org.backup.now')}</Button>
        <span class="muted" data-testid="backup-message">{message}</span>
      </div>
      <p class="muted small" data-testid="backup-status">
        {status.last ? t('org.backup.last', { time: new Date(status.last.at).toLocaleTimeString(), path: status.last.path, n: status.last.last_seq }) : t('org.backup.none')}
        {status.last_error ? ' · ' + t('org.backup.error', { error: status.last_error }) : ''}
        {status.next_due ? ' · ' + t('org.backup.next', { time: new Date(status.next_due).toLocaleTimeString() }) : ' · ' + t('org.backup.off')}
        {' · ' + t('org.backup.kept', { n: status.kept })}
      </p>

      <h3>{t('org.setup.exports')}</h3>
      <div class="row-fields">
        <Button onClick={() => void download('/api/export/competition-file')} testid="export-file">{t('org.setup.export.file')}</Button>
        <Button onClick={() => void download('/api/export/log')} testid="export-log">{t('org.setup.export.log')}</Button>
      </div>
      <p class="muted">{t('org.setup.exports.text')}</p>
      <p class="muted" data-testid="exports-elsewhere">{t('org.backup.exports.elsewhere')} <a href="#results">{t('org.nav.results')}</a> · <a href="#audit">{t('org.nav.audit')}</a> · <a href="#timing">{t('org.nav.timing')}</a></p>

      <h3>{t('org.backup.settings')}</h3>
      <p class="muted">{t('org.backup.text')}</p>
      <div class="backup-location">
        <Setting card={card} name="backup_location" testid="setting-backup-location" />
        <Button onClick={() => setBrowsing(true)} testid="setting-backup-browse">{t('org.backup.browse')}</Button>
      </div>
      <div class="form-grid">
        <Setting card={card} name="backup_interval_minutes" testid="setting-backup-interval" />
        <Setting card={card} name="backup_keep" testid="setting-backup-keep" />
      </div>
      {browsing ? <FolderDialog from={location} onChoose={(path) => { card.set('backup_location', path); setBrowsing(false); }} onClose={() => setBrowsing(false)} /> : null}
    </SaveCard>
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

const thresholdFields: { key: keyof Thresholds; seconds?: boolean }[] = [
  { key: 'heartbeat_interval', seconds: true }, { key: 'missed_failing', seconds: true }, { key: 'unacked_failing' }, { key: 'latency_degraded', seconds: true },
  { key: 'jitter_degraded', seconds: true }, { key: 'latency_rising', seconds: true }, { key: 'reconnects_degraded' }, { key: 'reloads_degraded' },
  { key: 'queued_degraded' }, { key: 'low_battery' }, { key: 'clock_jump', seconds: true }, { key: 'errors_degraded' }, { key: 'window', seconds: true },
];

/** The device-health thresholds (19.3, D18): set at the rehearsal, kept across restarts. They are not in the views, and are read again now and then. */
function ThresholdsCard() {
  const [th, setTh] = useState<Thresholds | null>(null);
  const load = async () => { const r = await api<Thresholds>('GET', '/api/ops/thresholds'); if (r.ok) setTh(r.data); };
  usePoll(load, 10000);
  if (!th) return <section class="card" id="settings-thresholds"><h2>{t('org.ops.thresholds')}</h2></section>;
  return <ThresholdFields thresholds={th} reread={load} />;
}

function ThresholdFields(props: { thresholds: Thresholds; reread: () => Promise<void> }) {
  const th = props.thresholds;
  const fields: Fields = Object.fromEntries(thresholdFields.map((f): [string, CardField] =>
    [f.key, { label: t('org.threshold.' + f.key) + (f.seconds ? ' (s)' : ''), value: String(f.seconds ? th[f.key] / 1e9 : th[f.key]), figure: { min: 0 } }]));
  const card = useCard('thresholds', t('org.ops.thresholds'), fields, async (changed, v) => {
    const patch: Record<string, number> = {};
    for (const f of thresholdFields) if (changed.includes(f.key)) patch[f.key] = f.seconds ? Math.round(Number(v[f.key]) * 1e9) : Number(v[f.key]);
    const r = await api<{ error?: string }>('PUT', '/api/ops/thresholds', patch);
    if (!r.ok) return { saved: [], refused: r.data.error };
    await props.reread();
    return { saved: changed };
  });
  return (
    <SaveCard card={card} id="settings-thresholds" testid="thresholds">
      <p class="muted">{t('org.ops.thresholds.text')}</p>
      <div class="form-grid">{thresholdFields.map((f) => <Setting key={f.key} card={card} name={f.key} testid={'threshold-' + f.key} />)}</div>
    </SaveCard>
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
    <section class="card" id="settings-account" data-testid="account">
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
