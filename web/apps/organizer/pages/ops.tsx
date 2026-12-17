// Operations (task 41; Requirement 19, 4.10, 14.5): every ring at a glance,
// every device with its figures and rating, the alert list with remedies,
// device actions (identify, message, reload, release, move to a seat or a
// ring), standby placement, display modes, health history, thresholds,
// pause and resume, the readiness check and Ready? requests.
import { useEffect, useState } from 'preact/hooks';
import { t } from '../../../shared/i18n';
import { useDraft, usePoll, useStore } from '../../../shared/store';
import { Button, seatLabel } from '../../../shared/ui';
import type { Alert, Device, HealthStatus, OpsRing, Readiness, Thresholds } from '../../../shared/orgtypes';
import { api, command, state, sync } from '../org';

function ms(ns: number): string { return (ns / 1e6).toFixed(0) + ' ms'; }
function ago(iso: string): string {
  const d = (Date.now() - new Date(iso).getTime()) / 1000;
  if (!isFinite(d) || d < 0) return '';
  if (d < 90) return Math.round(d) + ' s';
  if (d < 5400) return Math.round(d / 60) + ' min';
  return (d / 3600).toFixed(1) + ' h';
}

export function OpsPage() {
  const s = useStore(state);
  const ops = s.ops!;
  const m = s.manage!;
  const [tab, setTab] = useState<'rings' | 'devices' | 'alerts' | 'readiness' | 'thresholds'>('rings');
  const health = new Map((ops.health || []).map((h) => [h.device, h]));
  const devices = m.devices || [];
  const deviceLabel = (id: string) => { const d = devices.find((x) => x.id === id); return d ? d.label : id; };
  const alerts = (ops.alerts || []);
  const openAlerts = alerts.filter((a) => !a.cleared).length;
  return (
    <div class="page ops" data-testid="ops">
      <div class="row-fields tabs">
        {(['rings', 'devices', 'alerts', 'readiness', 'thresholds'] as const).map((x) => (
          <Button key={x} kind={tab === x ? 'primary' : 'plain'} onClick={() => setTab(x)} testid={'ops-tab-' + x}>{t('org.ops.tab.' + x)}{x === 'alerts' && openAlerts ? ` (${openAlerts})` : ''}</Button>
        ))}
        <span class="spacer" />
        <span class="muted" data-testid="paused">{ops.paused ? t('shell.paused') : ''}</span>
        {ops.paused ? <Button onClick={() => void command('competition.status', 'competition', { status: 'running' })} testid="ops-resume">{t('org.setup.resume')}</Button>
          : <Button onClick={() => void command('competition.status', 'competition', { status: 'paused' })} testid="ops-pause">{t('org.setup.pause')}</Button>}
      </div>
      {tab === 'rings' ? (ops.rings || []).map((r) => <RingCard key={r.ring.id} ring={r} health={health} deviceLabel={deviceLabel} devices={devices} />) : null}
      {tab === 'rings' && (ops.relays || []).length ? (
        <section class="card" data-testid="ops-relays">
          <h2>{t('org.ops.relays')}</h2>
          <table class="board small"><tbody>
            {(ops.relays || []).filter((k) => !k.revoked).map((k) => (
              <tr key={k.id} data-testid={'ops-relay-' + k.id}>
                <td>{k.name}</td>
                <td class="muted">{k.last_fetch ? ago(k.last_fetch) : t('results.relays.never')}</td>
                <td class="muted">{k.last_fetch ? t('results.relays.behind') + ': ' + k.behind : ''}</td>
                <td>{k.stopped ? <span class="rating failing">{t('results.relays.stopped')}</span> : k.last_fetch ? <span class="rating good">{t('results.relays.fetching')}</span> : null}</td>
              </tr>
            ))}
          </tbody></table>
        </section>
      ) : null}
      {tab === 'devices' ? <DeviceList statuses={ops.health || []} devices={devices} rings={ops.rings || []} /> : null}
      {tab === 'alerts' ? <AlertList alerts={alerts} rings={ops.rings || []} /> : null}
      {tab === 'readiness' ? <ReadinessPanel rings={ops.rings || []} /> : null}
      {tab === 'thresholds' ? <ThresholdsEditor /> : null}
    </div>
  );
}

function RingCard(props: { ring: OpsRing; health: Map<string, HealthStatus>; deviceLabel: (id: string) => string; devices: Device[] }) {
  const r = props.ring;
  // The controls stand at what the display is set to, whoever set it, until another is chosen.
  const [mode, setMode] = useDraft(r.display_mode);
  const [message, setMessage] = useDraft(r.display_message || '');
  return (
    <section class="card ring-card" data-testid={'ops-ring-' + r.ring.key}>
      <div class="row-fields">
        <h2>{r.ring.name}</h2>
        <span class="muted">{r.event ? r.event.name : t('shell.no-event')}</span>
        <span data-testid="ops-current">{(r.current || []).map((c) => c.competitor + (c.state === 'published' ? ' ✓' : '')).join(' · ')}{r.pair ? ' (' + t('org.ops.pair') + ')' : ''}</span>
        <span class="muted" data-testid="ops-progress">{t('org.ops.progress', { published: r.published, total: r.total })}</span>
        <span class="spacer" />
        <Button onClick={() => void api('POST', '/api/ops/ready/' + r.ring.id)} testid="ops-ready">{t('head.ready')}</Button>
      </div>
      <div class="seats-grid">
        {(r.seats || []).map((x) => {
          const h = x.device ? props.health.get(x.device) : undefined;
          const standby = x.device ? '' : '';
          return (
            <div key={x.id} class={`seat ${x.device ? (x.connected ? 'connected' : '') : 'empty'} rating-${h ? h.rating : 'none'}`} data-testid={'ops-seat-' + x.id} data-rating={h ? h.rating : ''}>
              <span><i class="dot" />{seatLabel(x)}{x.position ? ` · ${x.position}` : ''}</span>
              <small>{x.device ? props.deviceLabel(x.device) : t('head.empty-seat')}{h && h.ready_at ? ' · ' + t('org.ops.ready_answered') : ''}{standby}</small>
              {h ? <small class="muted">{h.connected ? ms(h.rtt) : t('head.disconnected')}{h.signals && h.signals.length ? ' · ' + h.signals.join(', ') : ''}</small> : null}
            </div>
          );
        })}
      </div>
      {(r.standby || []).length ? <p class="muted">{t('org.rings.standby')}: {(r.standby || []).map((d) => d.label).join(', ')}</p> : null}
      {(r.pending_moves || []).length ? <p class="muted">{t('org.ops.pending_moves')}: {(r.pending_moves || []).map((p) => props.deviceLabel(p.device)).join(', ')}</p> : null}
      <div class="row-fields">
        <span>{t('org.ops.display')}</span>
        <select value={mode} onChange={(e) => setMode((e.target as HTMLSelectElement).value)} data-testid="display-mode">
          {['live', 'last-result', 'standings', 'blank'].map((x) => <option key={x} value={x}>{t('org.ops.mode.' + x)}</option>)}
        </select>
        {mode === 'blank' ? <input type="text" value={message} placeholder={t('org.ops.message')} onInput={(e) => setMessage((e.target as HTMLInputElement).value)} data-testid="display-message" /> : null}
        <Button onClick={() => void command('display.mode', r.ring.id, { ring: r.ring.id, mode, message })} testid="display-mode-set">{t('org.ops.display.set')}</Button>
        <a href={'/display/' + r.ring.id} target="_blank" rel="noreferrer" class="muted">{t('org.ops.display.open')}</a>
      </div>
    </section>
  );
}

function DeviceList(props: { statuses: HealthStatus[]; devices: Device[]; rings: OpsRing[] }) {
  const [selected, setSelected] = useState<string>('');
  const [message, setMessage] = useState('');
  const [history, setHistory] = useState<{ device: string; samples: { at: string; rtt: number; visible: boolean; reconnects: number; reloads: number; battery?: number }[] } | null>(null);
  const seatOf = (device: string) => {
    for (const r of props.rings) for (const x of r.seats || []) if (x.device === device) return { ring: r.ring, seat: x };
    return null;
  };
  const label = (id: string) => { const d = props.devices.find((x) => x.id === id); return d ? d.label : id; };
  const standbyOf = (id: string) => { const d = props.devices.find((x) => x.id === id); return d && d.standby ? d.ring : ''; };
  const loadHistory = async (device: string) => {
    const r = await api<{ device: string; samples: { at: string; rtt: number; visible: boolean; reconnects: number; reloads: number; battery?: number }[] }>('GET', '/api/ops/history/' + device + '?since=' + encodeURIComponent(new Date(Date.now() - 24 * 3600e3).toISOString()));
    if (r.ok) setHistory(r.data);
  };
  return (
    <section class="card" data-testid="device-list">
      <h2>{t('org.ops.devices')}</h2>
      <table class="board devices">
        <thead><tr>
          <th>{t('org.rings.device')}</th><th>{t('org.rings.seat')}</th><th>{t('org.ops.rating')}</th><th>{t('org.ops.conn')}</th><th>{t('org.ops.latency')}</th>
          <th>{t('org.ops.queue')}</th><th>{t('org.ops.reconnects')}</th><th>{t('org.ops.clock')}</th><th>{t('org.ops.version')}</th><th>{t('org.ops.page')}</th><th>{t('org.ops.battery')}</th><th>{t('org.ops.browser')}</th><th>{t('org.ops.errors')}</th><th />
        </tr></thead>
        <tbody>
          {props.statuses.map((h) => {
            const f = h.figures;
            const where = seatOf(h.device);
            const sb = standbyOf(h.device);
            return (
              <tr key={h.device} class={'rating-' + h.rating} data-testid={'device-' + h.device} data-rating={h.rating}>
                <td>{label(h.device)} <small class="muted">{h.device.slice(0, 6)}</small></td>
                <td>{where ? `${where.ring.name} · ${seatLabel(where.seat)}${where.seat.position ? ' · ' + where.seat.position : ''}${where.seat.judge_name ? ' · ' + where.seat.judge_name : ''}` : sb ? t('org.rings.standby') : ''}</td>
                <td><span class={'rating ' + h.rating}>{h.rating}</span>{h.signals && h.signals.length ? <small class="muted"> {h.signals.join(', ')}</small> : null}</td>
                <td>{h.connected ? t('head.connected') + (h.connected_since ? ' ' + ago(h.connected_since) : '') : t('head.disconnected') + ' ' + ago(h.last_seen)}</td>
                <td>{h.connected ? `${ms(h.rtt)} / ${ms(h.rtt_median)} ±${ms(h.jitter)} · ${t('org.ops.missed', { n: h.missed })}` : ''}</td>
                <td>{f ? `${f.unacked} / ${f.queued} / ${h.unconfirmed}` : ''}</td>
                <td>{f ? `${f.reconnects} / ${f.reloads} · ${ago(new Date(Date.now() - f.since_load / 1e6).toISOString())}` : ''}</td>
                <td>{f ? `${(f.wall_offset / 1e6).toFixed(0)} ms${f.wall_jump ? ' · jump ' + (f.wall_jump / 1e6).toFixed(0) + ' ms' : ''}` : ''}</td>
                <td>{f ? f.app_version : ''}</td>
                <td>{f ? `${f.visible ? t('org.ops.foreground') : t('org.ops.background')}${f.wake_lock ? ' · ' + t('shell.wake') : ''}` : ''}</td>
                <td>{f && f.battery !== undefined ? `${Math.round(f.battery * 100)}%${f.charging ? ' ⚡' : ''}` : ''}</td>
                <td class="muted small">{f && f.browser ? `${f.os || ''} ${f.screen || ''}` : ''}</td>
                <td>{f ? f.errors : ''}</td>
                <td><Button onClick={() => setSelected(selected === h.device ? '' : h.device)} testid="device-actions">{t('org.ops.actions')}</Button></td>
              </tr>
            );
          })}
        </tbody>
      </table>
      {selected ? (
        <div class="card device-actions" data-testid="device-action-panel">
          <h3>{label(selected)}</h3>
          <div class="row-fields">
            <Button onClick={() => sync().sendNotice('identify', '', selected)} testid="act-identify">{t('org.ops.identify')}</Button>
            <input type="text" value={message} onInput={(e) => setMessage((e.target as HTMLInputElement).value)} placeholder={t('org.ops.message')} data-testid="act-message-text" />
            <Button disabled={!message.trim()} onClick={() => { sync().sendNotice('message', message.trim(), selected); setMessage(''); }} testid="act-message">{t('org.ops.send')}</Button>
            <Button onClick={() => sync().sendNotice('reload', '', selected)} testid="act-reload">{t('org.ops.reload')}</Button>
            {seatOf(selected) ? <Button onClick={() => void command('seat.release', seatOf(selected)!.seat.id, { seat: seatOf(selected)!.seat.id })} testid="act-release">{t('org.rings.release')}</Button> : null}
            <Button onClick={() => void loadHistory(selected)} testid="act-history">{t('org.ops.history')}</Button>
          </div>
          <div class="row-fields">
            <MoveToSeat device={selected} rings={props.rings} />
            <MoveToRing device={selected} rings={props.rings} />
          </div>
          {history && history.device === selected ? (
            <table class="board small" data-testid="history">
              <thead><tr><th>{t('org.ops.time')}</th><th>{t('org.ops.latency')}</th><th>{t('org.ops.page')}</th><th>{t('org.ops.reconnects')}</th><th>{t('org.ops.battery')}</th></tr></thead>
              <tbody>{(history.samples || []).slice(-200).map((x, i) => <tr key={i}><td>{new Date(x.at).toLocaleTimeString()}</td><td>{ms(x.rtt)}</td><td>{x.visible ? '' : t('org.ops.background')}</td><td>{x.reconnects}/{x.reloads}</td><td>{x.battery !== undefined ? Math.round(x.battery * 100) + '%' : ''}</td></tr>)}</tbody>
            </table>
          ) : null}
        </div>
      ) : null}
    </section>
  );
}

function MoveToSeat(props: { device: string; rings: OpsRing[] }) {
  const [seat, setSeat] = useState('');
  const [when, setWhen] = useState('now');
  return (
    <span class="row-fields">
      <select value={seat} onChange={(e) => setSeat((e.target as HTMLSelectElement).value)} data-testid="act-seat">
        <option value="">{t('org.ops.move_seat')}</option>
        {props.rings.flatMap((r) => (r.seats || []).map((x) => <option key={x.id} value={x.id}>{r.ring.name} · {seatLabel(x)}{x.device ? ' (' + t('join.held') + ')' : ''}</option>))}
      </select>
      <select value={when} onChange={(e) => setWhen((e.target as HTMLSelectElement).value)}><option value="now">{t('org.rings.now')}</option><option value="next-event">{t('org.rings.next_event')}</option></select>
      <Button disabled={!seat} onClick={() => { void command('seat.assign', seat, { seat, device: props.device, when }); setSeat(''); }} testid="act-seat-go">{t('org.rings.move')}</Button>
    </span>
  );
}

function MoveToRing(props: { device: string; rings: OpsRing[] }) {
  const [ring, setRing] = useState('');
  return (
    <span class="row-fields">
      <select value={ring} onChange={(e) => setRing((e.target as HTMLSelectElement).value)} data-testid="act-ring">
        <option value="">{t('org.ops.move_ring')}</option>
        {props.rings.map((r) => <option key={r.ring.id} value={r.ring.id}>{r.ring.name}</option>)}
      </select>
      <Button disabled={!ring} onClick={() => { void command('device.standby', props.device, { device: props.device, ring }); setRing(''); }} testid="act-ring-go">{t('org.ops.standby_in')}</Button>
    </span>
  );
}

/** A ring's name: whatever the server sends names a ring by its id. */
function ringName(rings: OpsRing[], id: string): string { const r = rings.find((x) => x.ring.id === id); return r ? r.ring.name : id; }

function AlertList(props: { alerts: Alert[]; rings: OpsRing[] }) {
  const dismiss = async (id: number) => { await api('POST', '/api/ops/alerts/' + id + '/dismiss'); };
  return (
    <section class="card" data-testid="alerts">
      <h2>{t('org.ops.alerts')}</h2>
      {props.alerts.length === 0 ? <p class="muted">{t('org.ops.alerts.none')}</p> : null}
      {props.alerts.map((a) => (
        <div key={a.id} class={`alert ${a.cleared ? 'cleared' : 'open'}`} data-testid={'alert-' + a.id}>
          <div>
            <strong>{a.kind}</strong> {a.ring ? `· ${ringName(props.rings, a.ring)}` : ''} {a.seat ? `· ${a.seat}` : ''} <small class="muted">{new Date(a.raised).toLocaleTimeString()}{a.cleared ? ' · ' + t('org.ops.cleared') : ''}</small>
            <div>{a.message}</div>
            {a.remedy ? <div class="muted">{t('org.ops.remedy')}: {a.remedy}</div> : null}
          </div>
          <Button onClick={() => void dismiss(a.id)} testid="alert-dismiss">{t('notice.dismiss')}</Button>
        </div>
      ))}
    </section>
  );
}

function ReadinessPanel(props: { rings: OpsRing[] }) {
  const [rep, setRep] = useState<Readiness | null>(null);
  const [ring, setRing] = useState('');
  const load = async () => { const r = await api<Readiness>('GET', '/api/ops/readiness'); if (r.ok) setRep(r.data); };
  usePoll(load, 5000);
  const items = (rep && rep.items || []).filter((i) => !ring || !i.ring || i.ring === ring);
  const worst = items.reduce((w, i) => (rank(i.verdict) > rank(w) ? i.verdict : w), 'pass');
  return (
    <section class="card" data-testid="readiness">
      <div class="row-fields">
        <h2>{t('org.ops.readiness')}</h2>
        <select value={ring} onChange={(e) => setRing((e.target as HTMLSelectElement).value)} data-testid="readiness-ring">
          <option value="">{t('org.ops.readiness.venue')}</option>
          {props.rings.map((r) => <option key={r.ring.id} value={r.ring.id}>{r.ring.name}</option>)}
        </select>
        <span class={'verdict ' + worst} data-testid="readiness-worst">{t('org.ops.verdict.' + worst)}</span>
        <Button onClick={() => void load()} testid="readiness-refresh">{t('org.ops.refresh')}</Button>
      </div>
      <table class="board">
        <tbody>{items.map((i, n) => <tr key={n} class={'verdict-' + i.verdict}><td>{i.ring ? ringName(props.rings, i.ring) : t('org.ops.server')}</td><td>{i.subject}</td><td><span class={'verdict ' + i.verdict}>{t('org.ops.verdict.' + i.verdict)}</span></td><td class="muted">{i.detail}</td></tr>)}</tbody>
      </table>
    </section>
  );
}

function rank(v: string): number { return v === 'fail' ? 3 : v === 'warn' ? 2 : v === 'check-manually' ? 1 : 0; }

const thresholdFields: { key: keyof Thresholds; seconds?: boolean }[] = [
  { key: 'heartbeat_interval', seconds: true }, { key: 'missed_failing', seconds: true }, { key: 'unacked_failing' }, { key: 'latency_degraded', seconds: true },
  { key: 'jitter_degraded', seconds: true }, { key: 'latency_rising', seconds: true }, { key: 'reconnects_degraded' }, { key: 'reloads_degraded' },
  { key: 'queued_degraded' }, { key: 'low_battery' }, { key: 'clock_jump', seconds: true }, { key: 'errors_degraded' }, { key: 'window', seconds: true },
];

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
          <label class="field" key={f.key}><span>{t('org.threshold.' + f.key)}{f.seconds ? ' (s)' : ''}</span>
            <input type="number" step="any" value={f.seconds ? th[f.key] / 1e9 : th[f.key]} onInput={(e) => { const v = Number((e.target as HTMLInputElement).value); setTh({ ...th, [f.key]: f.seconds ? Math.round(v * 1e9) : v }); }} data-testid={'threshold-' + f.key} /></label>
        ))}
      </div>
      <div class="row-fields"><Button kind="primary" onClick={() => void save()} testid="thresholds-save">{t('org.setup.save')}</Button><span class="muted">{saved}</span></div>
    </section>
  );
}
