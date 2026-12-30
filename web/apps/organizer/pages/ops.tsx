// Operations (task 41; Requirement 19, 4.10, 14.5): every ring at a glance,
// every device with its figures and rating, the alert list with remedies,
// device actions (identify, message, reload, release, move to a seat or a
// ring), standby placement, display modes, health history, the readiness
// check and Ready? requests; and on each ring's card when its floor and the
// ring finish, its breaks and its schedule (26.1, 26.7). Pause and resume
// are in the header, on every page; the health thresholds are on the Settings
// page.
import { useEffect, useState } from 'preact/hooks';
import { t, textOr } from '../../../shared/i18n';
import { useDraft, useStore } from '../../../shared/store';
import { Button, seatLabel } from '../../../shared/ui';
import type { Alert, Device, HealthStatus, OpsRing, RingEstimate } from '../../../shared/orgtypes';
import { ago, api, command, deviceLabel, dismissNote, notes, openAlerts as countOpen, state, sync } from '../org';
import { useReadiness, worstOf } from '../readiness';
import { ReleaseSeat, SeatAssign } from '../assign';
import { RelayList } from '../relays';
import { clock, lasting, secs, useTiming } from '../timingdata';
import { RingFinish } from '../ringtimes';

function ms(ns: number): string { return (ns / 1e6).toFixed(0) + ' ms'; }

const tabs = ['rings', 'devices', 'alerts', 'readiness'] as const;
type Tab = typeof tabs[number];

/**
 * `tab` is what the address names after the page (`#ops/readiness`), so that
 * another page can lead to a tab and Back returns to the one before (20.14).
 */
export function OpsPage(props: { tab?: string }) {
  const s = useStore(state);
  const ops = s.ops!;
  const m = s.manage!;
  const tab: Tab = (tabs as readonly string[]).includes(props.tab || '') ? props.tab as Tab : 'rings';
  const setTab = (x: Tab) => { location.hash = x === 'rings' ? 'ops' : 'ops/' + x; };
  const health = new Map((ops.health || []).map((h) => [h.device, h]));
  const devices = m.devices || [];
  // The estimates are the ring cards': nothing is asked for them while another tab is open.
  const timing = useTiming(tab === 'rings');
  const estimates = new Map(((timing && timing.estimates) || []).map((e) => [e.ring, e]));
  const relays = (ops.relays || []).filter((k) => !k.revoked);
  const alerts = (ops.alerts || []);
  const openAlerts = countOpen(ops);
  return (
    <div class="page ops" data-testid="ops">
      <div class="row-fields tabs">
        {tabs.map((x) => (
          <Button key={x} kind={tab === x ? 'primary' : 'plain'} onClick={() => setTab(x)} testid={'ops-tab-' + x}>{t('org.ops.tab.' + x)}{x === 'alerts' && openAlerts ? ` (${openAlerts})` : ''}</Button>
        ))}
      </div>
      {tab === 'rings' ? (ops.rings || []).map((r) => <RingCard key={r.ring.id} ring={r} health={health} estimate={estimates.get(r.ring.id)} at={timing ? timing.at : ''} />) : null}
      {tab === 'rings' && relays.length ? (
        <section class="card" data-testid="ops-relays">
          <div class="row-fields">
            <h2>{t('org.ops.relays')}</h2>
            {/* The keys are issued and revoked on the Settings page (25.5). */}
            <a href="#settings/relays" data-testid="ops-relays-manage">{t('org.ops.relays.manage')}</a>
          </div>
          <RelayList relays={relays} testid={(id) => 'ops-relay-' + id} />
        </section>
      ) : null}
      {tab === 'devices' ? <DeviceList statuses={ops.health || []} devices={devices} rings={ops.rings || []} /> : null}
      {tab === 'alerts' ? <AlertList alerts={alerts} rings={ops.rings || []} /> : null}
      {tab === 'readiness' ? <ReadinessPanel rings={ops.rings || []} /> : null}
    </div>
  );
}

function RingCard(props: { ring: OpsRing; health: Map<string, HealthStatus>; estimate?: RingEstimate; at: string }) {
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
          return (
            <div key={x.id} class={`seat ${x.device ? (x.connected ? 'connected' : '') : 'empty'} rating-${h ? h.rating : 'none'}`} data-testid={'ops-seat-' + x.id} data-rating={h ? h.rating : ''}>
              <span><i class="dot" />{seatLabel(x)}{x.position ? ` · ${x.position}` : ''}</span>
              <small>{x.device ? deviceLabel(x.device) : t('head.empty-seat')}{h && h.ready_at ? ' · ' + t('org.ops.ready_answered') : ''}</small>
              {h ? <small class="muted">{h.connected ? ms(h.rtt) : t('head.disconnected')}{h.signals && h.signals.length ? ' · ' + h.signals.join(', ') : ''}</small> : null}
            </div>
          );
        })}
      </div>
      {(r.standby || []).length ? <p class="muted">{t('org.rings.standby')}: {(r.standby || []).map((d) => d.label).join(', ')}</p> : null}
      {(r.pending_moves || []).length ? <p class="muted">{t('org.ops.pending_moves')}: {(r.pending_moves || []).map((p) => deviceLabel(p.device)).join(', ')}</p> : null}
      {(r.behind || []).length ? <p class="warn" data-testid="ops-behind">{t('org.ops.behind')}: {(r.behind || []).map((b, i) => [i ? ', ' : '', b.competitor, ' (', <EventLink key={b.entry} id={b.event} />, ')'])}</p> : null}
      <RingTiming ring={r.ring.id} estimate={props.estimate} at={props.at} />
      <div class="row-fields">
        <span>{t('org.ops.display')}</span>
        <select value={mode} onChange={(e) => setMode(e.currentTarget.value)} data-testid="display-mode">
          {['live', 'last-result', 'standings', 'blank'].map((x) => <option key={x} value={x}>{t('org.ops.mode.' + x)}</option>)}
        </select>
        {mode === 'blank' ? <input type="text" value={message} placeholder={t('org.ops.message')} onInput={(e) => setMessage(e.currentTarget.value)} data-testid="display-message" /> : null}
        <Button onClick={() => void command('display.mode', r.ring.id, { ring: r.ring.id, mode, message })} testid="display-mode-set">{t('org.ops.display.set')}</Button>
        <a href={'/display/' + r.ring.id} target="_blank" rel="noreferrer" class="muted">{t('org.ops.display.open')}</a>
      </div>
    </section>
  );
}

/** An event's name, leading to its card on the events board (20.14). */
function EventLink(props: { id: string }) {
  const e = (state.get().manage!.events || []).find((x) => x.id === props.id);
  return e ? <a href={'#events/' + e.key}>{e.name}</a> : null;
}

function DeviceList(props: { statuses: HealthStatus[]; devices: Device[]; rings: OpsRing[] }) {
  const [selected, setSelected] = useState<string>('');
  const [message, setMessage] = useState('');
  const [history, setHistory] = useState<{ device: string; samples: { at: string; rtt: number; visible: boolean; reconnects: number; reloads: number; battery?: number }[] } | null>(null);
  const seatOf = (device: string) => {
    for (const r of props.rings) for (const x of r.seats || []) if (x.device === device) return { ring: r.ring, seat: x };
    return null;
  };
  const standbyOf = (id: string) => { const d = props.devices.find((x) => x.id === id); return d && d.standby ? d.ring : ''; };
  const loadHistory = async (device: string) => {
    const r = await api<{ device: string; samples: { at: string; rtt: number; visible: boolean; reconnects: number; reloads: number; battery?: number }[] }>('GET', '/api/ops/history/' + device + '?since=' + encodeURIComponent(new Date(Date.now() - 24 * 3600e3).toISOString()));
    if (r.ok) setHistory(r.data);
  };
  // What can be done with the chosen device; drawn in the row under its own.
  const actions = () => (
    <div class="card device-actions" data-testid="device-action-panel">
      <h3>{deviceLabel(selected)}</h3>
      <div class="row-fields">
        <Button onClick={() => sync().sendNotice('identify', '', selected)} testid="act-identify">{t('org.ops.identify')}</Button>
        <input type="text" value={message} onInput={(e) => setMessage(e.currentTarget.value)} placeholder={t('org.ops.message')} data-testid="act-message-text" />
        <Button disabled={!message.trim()} onClick={() => { sync().sendNotice('message', message.trim(), selected); setMessage(''); }} testid="act-message">{t('org.ops.send')}</Button>
        <Button onClick={() => sync().sendNotice('reload', '', selected)} testid="act-reload">{t('org.ops.reload')}</Button>
        {seatOf(selected) ? <ReleaseSeat seat={seatOf(selected)!.seat.id} testid="act-release" /> : null}
        <Button onClick={() => void loadHistory(selected)} testid="act-history">{t('org.ops.history')}</Button>
      </div>
      <div class="row-fields">
        <SeatAssign device={selected} placeholder={t('org.ops.move_seat')} testids={{ choice: 'act-seat', when: 'act-when', go: 'act-seat-go' }}
          options={props.rings.flatMap((r) => (r.seats || []).map((x) => ({ value: x.id, label: `${r.ring.name} · ${seatLabel(x)}${x.device ? ' (' + t('join.held') + ')' : ''}` })))} />
        <MoveToRing device={selected} rings={props.rings} />
      </div>
      {history && history.device === selected ? (
        <table class="board small" data-testid="history">
          <thead><tr><th>{t('org.ops.time')}</th><th>{t('org.ops.latency')}</th><th>{t('org.ops.page')}</th><th>{t('org.ops.reconnects')}</th><th>{t('org.ops.battery')}</th></tr></thead>
          <tbody>{(history.samples || []).slice(-200).map((x, i) => <tr key={i}><td>{new Date(x.at).toLocaleTimeString()}</td><td>{ms(x.rtt)}</td><td>{x.visible ? '' : t('org.ops.background')}</td><td>{x.reconnects}/{x.reloads}</td><td>{x.battery !== undefined ? Math.round(x.battery * 100) + '%' : ''}</td></tr>)}</tbody>
        </table>
      ) : null}
    </div>
  );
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
            return [
              <tr key={h.device} class={`rating-${h.rating} ${selected === h.device ? 'open' : ''}`} data-testid={'device-' + h.device} data-rating={h.rating}>
                <td>{deviceLabel(h.device)} <small class="muted">{h.device.slice(0, 6)}</small></td>
                <td>{where ? `${where.ring.name} · ${seatLabel(where.seat)}${where.seat.position ? ' · ' + where.seat.position : ''}${where.seat.judge_name ? ' · ' + where.seat.judge_name : ''}` : sb ? t('org.rings.standby') : ''}</td>
                <td><span class={'rating ' + h.rating}>{textOr('org.rating.' + h.rating, h.rating)}</span>{h.signals && h.signals.length ? <small class="muted"> {h.signals.join(', ')}</small> : null}</td>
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
              </tr>,
              // The actions open in the row under the device's own, as an event's details do (20.18).
              selected === h.device ? <tr key={h.device + '/actions'} class="device-actions-row"><td colSpan={14}>{actions()}</td></tr> : null,
            ];
          })}
        </tbody>
      </table>
    </section>
  );
}

/**
 * When a ring's floor and the ring itself finish, its breaks, and the start
 * time of each entry and event still to come with what the estimate rests on
 * (26.1, 26.5, 26.7). The schedule is folded away until it is asked for.
 */
function RingTiming(props: { ring: string; estimate?: RingEstimate; at: string }) {
  const e = props.estimate;
  const [adding, setAdding] = useState(false);
  const [brk, setBrk] = useState({ label: t('org.timing.break.default'), from: '', minutes: 45 });
  if (!e) return null;
  const add = async () => {
    const a = await command('ring.break', props.ring, { ring: props.ring, label: brk.label, from: new Date(brk.from).toISOString(), for: brk.minutes * 60e9 });
    if (a.accepted) setAdding(false);
  };
  return (
    <div class="ring-timing" data-testid={'timing-ring-' + props.ring}>
      <div class="row-fields">
        {e.floor_finish ? <span>{t('org.timing.floor_finish')}: <strong data-testid="floor-finish">{clock(e.floor_finish)}</strong></span> : null}
        {e.finish || e.length ? <RingFinish estimate={e} at={props.at} /> : <span class="muted">{t('org.timing.nothing_left')}</span>}
        {(e.breaks || []).map((b) => (
          <span key={b.id} class="mg-badge" data-testid="break">{b.label} {clock(b.from)} · {secs(b.for)}
            <button type="button" class="mg-badge-x" title={t('org.timing.break.remove')} aria-label={t('org.timing.break.remove')} onClick={() => void command('ring.break.remove', props.ring, { ring: props.ring, id: b.id })} data-testid="break-remove">×</button>
          </span>
        ))}
        {!adding ? <Button class="small" onClick={() => setAdding(true)} testid="break-new">{t('org.timing.add_break')}</Button> : null}
      </div>
      {adding ? (
        <div class="row-fields" data-testid="break-form">
          <input type="text" value={brk.label} aria-label={t('org.timing.break.label')} onInput={(ev) => setBrk({ ...brk, label: ev.currentTarget.value })} data-testid="break-label" />
          <input type="datetime-local" value={brk.from} aria-label={t('org.timing.break.from')} onInput={(ev) => setBrk({ ...brk, from: ev.currentTarget.value })} data-testid="break-from" />
          <label class="field inline"><input type="number" value={brk.minutes} min={1} onInput={(ev) => setBrk({ ...brk, minutes: Number(ev.currentTarget.value) })} data-testid="break-minutes" /><span>min</span></label>
          <Button kind="primary" disabled={!brk.from || !(brk.minutes > 0)} onClick={() => void add()} testid="break-add">{t('org.timing.add_break')}</Button>
          <Button onClick={() => setAdding(false)}>{t('head.cancel')}</Button>
        </div>
      ) : null}
      {(e.entries || []).length || (e.events || []).length ? (
        <details class="ring-schedule" data-testid="ring-schedule">
          <summary>{t('org.timing.schedule')}</summary>
          <div class="timing-cols">
            <div>
              <h3>{t('org.timing.entries')}</h3>
              <table class="board small"><tbody>
                {(e.entries || []).map((x) => <tr key={x.entry} class={x.changeover ? 'changeover' : ''}><td>{x.start ? clock(x.start) : ''}</td><td>{x.competitor}{x.paired ? ' (' + t('org.ops.pair') + ')' : ''}</td><td class="muted">{x.event_name}</td><td class="muted small">{x.basis} · {t('org.timing.samples', { n: x.samples })}</td></tr>)}
              </tbody></table>
            </div>
            <div>
              <h3>{t('org.timing.events')}</h3>
              <table class="board small"><tbody>
                {(e.events || []).map((x) => <tr key={x.event}><td>{x.start ? clock(x.start) : ''}</td><td>{x.event_name}</td><td>{lasting(x.length || 0)}</td><td class="muted small">{x.basis} · {t('org.timing.samples', { n: x.samples })}</td></tr>)}
              </tbody></table>
            </div>
          </div>
        </details>
      ) : null}
    </div>
  );
}

function MoveToRing(props: { device: string; rings: OpsRing[] }) {
  const [ring, setRing] = useState('');
  return (
    <span class="row-fields">
      <select value={ring} onChange={(e) => setRing(e.currentTarget.value)} data-testid="act-ring">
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
            <strong>{textOr('org.alert.kind.' + a.kind, a.kind)}</strong> {a.ring ? `· ${ringName(props.rings, a.ring)}` : ''} {a.seat ? `· ${a.seat}` : ''} <small class="muted">{new Date(a.raised).toLocaleTimeString()}{a.cleared ? ' · ' + t('org.ops.cleared') : ''}</small>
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
  const [rep, load] = useReadiness(5000);
  // The notice of what does not pass leads here (19.12), so none stands beside
  // the list, one that comes while it is open included.
  useStore(notes);
  useEffect(() => dismissNote('readiness'));
  const [ring, setRing] = useState('');
  const items = (rep && rep.items || []).filter((i) => !ring || !i.ring || i.ring === ring);
  const worst = worstOf(items);
  return (
    <section class="card" data-testid="readiness">
      <div class="row-fields">
        <h2>{t('org.ops.readiness')}</h2>
        <select value={ring} onChange={(e) => setRing(e.currentTarget.value)} data-testid="readiness-ring">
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
