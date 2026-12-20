import { useEffect, useRef, useState } from 'preact/hooks';
import { language, t } from '../../shared/i18n';
import { connectionInfo, state, sync } from '../../shared/device';
import { useStore, useTick } from '../../shared/store';
import { between } from '../../shared/time';
import { Join, Replaced } from '../../shared/join';
import { LeaveButton } from '../../shared/leave';
import { Button, Confirm, ConnectionBadge, Identify, NoticeArea, seatLabel, useScrollTop } from '../../shared/ui';
import type { Order, RingView, ViewSeat } from '../../shared/types';
import { RoutineCard } from './routine';
import { Reference, useFocusRules } from './reference';
import { Sidebar, useShellEdges, useWide } from '../../shared/reference';
import { definition, rulesetsLoaded } from '../../shared/ruleset';
import { PublishDialog, type PublishRequest } from './publish';
import { rejection } from '../../sync/sync';

export function HeadApp() {
  const s = useStore(state);
  useStore(language);
  const me = s.me;
  const seat = me && me.seat;
  useEffect(() => {
    if (seat && seat.kind !== 'head') location.replace('/');
  }, [seat && seat.kind]);
  const dismiss = (id: string) => sync().dismiss(id);
  // A new competitor on the floor starts at the top of the page.
  useScrollTop(s.ring && s.ring.current ? s.ring.current.map((r) => r.entry).join(' ') : '');

  if (s.connection === 'replaced' || (me && me.replaced && !seat)) {
    return <Replaced home="/head" />;
  }
  if (!seat) {
    return (
      <div class="shell">
        <Join info={s.join} connection={s.connection} unsent={s.unsent} ring={s.leftRing} />
        <NoticeArea notices={s.notices} dismiss={dismiss} />
      </div>
    );
  }
  const ring = s.ring;
  return (
    <div class="shell head" data-testid="head" data-seat={seat.id}>
      <header>
        <div><span class="k">{t('shell.ring')}</span><span class="v" data-testid="hdr-ring">{me!.ring_name || seat.ring}</span></div>
        <div><span class="k">{t('shell.seat')}</span><span class="v">{t('head.title')}</span></div>
        <div><span class="k">{t('shell.event')}</span><span class="v" data-testid="hdr-event">{ring && ring.current && ring.current[0] ? ring.current[0].event.name : '—'}</span></div>
        {/* The header names the competitors and says nothing of a routine's state (11.13). */}
        <div class="competitor"><span class="k">{t('shell.competitor')}</span><span class="v">
          {ring && ring.current && ring.current.length ? ring.current.map((r, i) => (
            <span key={r.entry}>
              {i ? ' · ' : ''}<span data-testid="hdr-competitor">{r.competitor.name}</span>
            </span>
          )) : <span data-testid="hdr-competitor">—</span>}
        </span></div>
        <span class="spacer" />
        <ConnectionBadge connection={s.connection} unsent={s.unsent} info={connectionInfo} />
        <LeaveButton seat={t('head.title')} />
      </header>
      <main>{ring ? <HeadBody ring={ring} /> : <p class="muted">{t('join.opening')}</p>}</main>
      <NoticeArea notices={s.notices} dismiss={dismiss} answerReady={() => sync().sendNotice('ready')} />
      <Identify label={me!.label || ''} notices={s.notices} dismiss={dismiss} />
    </div>
  );
}

// Whether the event order leaves out the events already completed: the head
// judge's choice, kept on the device across reloads.
const hideKey = 'tpz-hide-completed';
function readHide(): boolean {
  try { return localStorage.getItem(hideKey) === '1'; } catch { return false; }
}
function writeHide(on: boolean): void {
  try { if (on) localStorage.setItem(hideKey, '1'); else localStorage.removeItem(hideKey); } catch { /* none */ }
}

function HeadBody(props: { ring: RingView }) {
  const r = props.ring;
  const s = sync();
  const current = r.current || [];
  const [confirmMove, setConfirmMove] = useState<{ kind: string; entry?: string; message: string } | null>(null);
  const [publish, setPublish] = useState<PublishRequest | null>(null);
  const [error, setError] = useState('');
  const [hideDone, setHideDone] = useState(readHide);
  // The reference (11.16) is for a ruleset with code tables; one without has nothing to look up.
  useStore(rulesetsLoaded);
  // Beside the cards only where they keep their layout with it there: the event order, a card
  // whose three top panels stand in one row (11.12) and the reference need 1480 px between them.
  // On a narrower screen, a 1366 px laptop among them, it is hidden at first and takes the whole
  // screen when shown.
  const wide = useWide(1480);
  useFocusRules(current);
  const currentDef = current[0] ? definition(current[0].event.ruleset) : null;
  const reference = !!currentDef && Object.keys(currentDef['code-tables'] || {}).length > 0;

  // The run of show follows the cursor: when the current competitor changes and its row is scrolled
  // out of the list's view, the list jumps to it. A row already in view is left where it is.
  const orderBox = useRef<HTMLDivElement>(null);
  // The event order keeps its place beside the routines while the page is scrolled, under the header.
  const orderCard = useRef<HTMLElement>(null);
  useShellEdges(orderCard);
  const currentRows = (r.running_order || []).filter((o) => o.current).map((o) => o.entry).join(' ');
  useEffect(() => {
    const box = orderBox.current;
    if (!box) return;
    const rows = Array.from(box.querySelectorAll('.row.current'));
    const row = rows.find((x) => x.getAttribute('data-testid') === 'order-' + r.cursor.entry) || rows[0];
    if (!row) return;
    const view = box.getBoundingClientRect();
    const at = row.getBoundingClientRect();
    if (at.top >= view.top && at.bottom <= view.bottom) return;
    box.scrollTop += (at.top + at.bottom) / 2 - (view.top + view.bottom) / 2;
  }, [currentRows, r.cursor.entry, hideDone]);

  // Panel position changes at an event boundary are a notice, never a block (5.7).
  const lastSeats = useRef<{ event: string; seats: ViewSeat[] } | null>(null);
  useEffect(() => {
    const event = current[0] ? current[0].event.id : '';
    const prev = lastSeats.current;
    if (prev && prev.event !== event && event && r.seats) {
      const changed = r.seats.filter((x) => { const p = prev.seats.find((y) => y.id === x.id); return p && p.position !== x.position; });
      if (changed.length) {
        s.notice({ id: 'positions-' + event, source: 'system', severity: 'info', lifetime: 'until-read',
          text: t('head.position-changes', { seats: changed.map((x) => `${seatLabel(x)} → ${x.position || t('shell.standby')}`).join(', ') }) });
      }
    }
    if (r.seats) lastSeats.current = { event, seats: r.seats };
  }, [current[0] ? current[0].event.id : '']);

  // A judge's ask to reopen (7.11) is a notice the application raises itself from the view, which
  // also marks the position's Reopen: the two cannot disagree, and a device that takes this seat
  // over, or this page loaded again, shows a standing ask from its first view. It is raised when a
  // position enters a current routine's `reopen_asks` and cleared when it leaves (reopened,
  // published, the ring moved on). One the head judge dismissed is not raised again while that
  // ask stands, which `raised` remembers for the life of the page; the pulse stays.
  const raised = useRef<Set<string>>(new Set());
  const asks = current.map((x) => x.entry + ':' + (x.reopen_asks || []).join(',')).join(' ');
  useEffect(() => {
    const standing = new Set<string>();
    for (const routine of current) {
      for (const position of routine.reopen_asks || []) {
        const id = `ask-${routine.entry}-${position}`;
        standing.add(id);
        if (raised.current.has(id)) continue;
        raised.current.add(id);
        const seat = (r.seats || []).find((x) => x.position === position);
        const panel = (r.panels || []).find((p) => position.replace(/\d+$/, '') === p.id);
        const input = panel && panel.input === 'timed-marks' ? 'marks' : panel && panel.input === 'checklist' ? 'checklist' : 'score';
        s.notice({ id, source: 'system', severity: 'info', lifetime: 'until-read', kind: 'reopen-ask',
          text: t('notice.reopen-ask.' + input, { who: seat && seat.judge_name ? `${position} (${seat.judge_name})` : position }) });
      }
    }
    raised.current.forEach((id) => {
      if (standing.has(id)) return;
      raised.current.delete(id);
      s.clearNotice(id);
    });
  }, [asks]);

  const move = async (kind: string, entry?: string, confirm = false) => {
    setError('');
    const payload: Record<string, unknown> = { ring: r.ring.id, expect: r.cursor.entry || '' };
    if (entry) payload.entry = entry;
    if (confirm) payload.confirm = 'confirmed';
    const a = await s.command(kind, r.ring.id, payload);
    if (a.accepted) return;
    if (a.code === 'needs-confirmation') { setConfirmMove({ kind, entry, message: t('head.confirm.leave') }); return; }
    setError(rejection(a));
  };

  // Pairing is offered on the rows the server marks as valid partners of the current entry (23.1).
  const pairWith = async (partner: string) => {
    setError('');
    const a = await s.command('pair.form', r.ring.id, { ring: r.ring.id, partner, expect: r.cursor.entry || '' });
    if (!a.accepted) setError(rejection(a));
  };

  // Rows are numbered down the whole list, not per event: the number is the routine's place in the
  // ring's running order.
  const eventNames: Record<string, string> = {};
  for (const e of r.order_events || []) eventNames[e.id] = e.name;
  const byEvent: { event: string; name: string; rows: { n: number; o: Order }[] }[] = [];
  let place = 0;
  for (const o of r.running_order || []) {
    let g = byEvent[byEvent.length - 1];
    if (!g || g.event !== o.event) { g = { event: o.event, name: eventNames[o.event] || o.event, rows: [] }; byEvent.push(g); }
    place += 1;
    g.rows.push({ n: place, o });
  }
  // Hide completed events: an event whose every routine is published leaves the list with its
  // competitors, unless the ring's current routine is one of them. The rows that stay keep their
  // numbers, which are places in the whole order.
  const open: Record<string, boolean> = {};
  for (const o of r.running_order || []) if (o.state !== 'published' || o.current) open[o.event] = true;
  const shown = hideDone ? byEvent.filter((g) => open[g.event]) : byEvent;
  const hidden = new Set(byEvent.filter((g) => !open[g.event]).map((g) => g.event)).size;

  return (
    <div class={`head-layout ${reference && wide ? 'has-ref' : ''}`}>
      <aside class="card order-card" ref={orderCard} data-testid="order-card">
        <h3>{t('head.order')}</h3>
        <div class="nav">
          <Button onClick={() => void move('ring.previous')} testid="previous">{t('head.previous')}</Button>
          <Button kind="primary" disabled={!r.has_next} onClick={() => void move('ring.next')} testid="next">{t('head.next')}</Button>
        </div>
        <AdvanceNotice ring={r} />
        {/* Under Previous and Next: Hide completed events (5.11). The next event is not named here:
            Next calls its first entry and the list below shows it (5.7). */}
        <label class="order-hide">
          <input type="checkbox" checked={hideDone} onChange={(e) => { const on = (e.target as HTMLInputElement).checked; setHideDone(on); writeHide(on); }} data-testid="hide-completed" />
          <span>{t('head.order.hide-completed')}</span>
        </label>
        {!r.has_next ? <small data-testid="no-next">{t('head.no-next')}</small> : null}
        <div class="order" data-testid="order" ref={orderBox}>
          {hideDone && hidden ? <small class="muted" data-testid="order-hidden">{t('head.order.hidden', { n: hidden })}</small> : null}
          {shown.map((g) => (
            <div key={g.event}>
              <div class="event-head" data-testid="order-event">{g.name}</div>
              {g.rows.map(({ n, o }) => (
                <div class={`row ${o.current ? 'current' : ''} ${o.state === 'published' ? 'published' : ''}`} key={o.entry} data-testid={'order-' + o.entry} data-state={o.state}
                  onClick={() => { if (!o.current) void move('ring.goto', o.entry); }}>
                  <span class="n" data-testid="order-n">{n}</span>
                  <span>{o.competitor}</span>
                  <span class="spacer" />
                  {o.pairable ? (
                    <button type="button" class="btn pair" title={t('head.pair.with', { name: o.competitor })} data-testid={'order-pair-' + o.entry}
                      onClick={(e) => { e.stopPropagation(); void pairWith(o.entry); }}>{t('head.pair.form')}</button>
                  ) : null}
                  <small>{o.state === 'published' ? '✓' : ''}</small>
                </div>
              ))}
            </div>
          ))}
        </div>
      </aside>
      <section class="routines-col">
        {error ? <p class="error" data-testid="head-error">{error}</p> : null}
        {!current.length ? <p class="muted" data-testid="not-current">{t('head.not-current')}</p> : null}
        {current.map((routine) => (
          <RoutineCard key={routine.entry} ring={r} routine={routine} onPublish={(req) => setPublish(req)} />
        ))}
      </section>
      {reference ? (
        <Sidebar app="head" wide={wide} show={t('ref.reference')} hide={t('ref.reference.hide')}>
          <Reference ring={r} />
        </Sidebar>
      ) : null}
      {confirmMove ? (
        <Confirm text={confirmMove.message} yes={t('head.confirm.move')} onYes={() => { const c = confirmMove; setConfirmMove(null); void move(c.kind, c.entry, true); }} onNo={() => setConfirmMove(null)} testid="move-confirm" />
      ) : null}
      {publish ? <PublishDialog request={publish} routines={current} onClose={() => setPublish(null)} /> : null}
    </div>
  );
}

/**
 * Under the event order's Previous and Next, above Hide completed events (5.12): while the ring is about to move on
 * by itself (5.8), "Next competitor in N seconds.", or "Next
 * event in N seconds." when the move crosses into its next event (5.7), counted
 * down in server time to the instant the server gave. It is shown only then
 * — not once the head judge has moved or the count has run out — and keeps
 * its line when it is not, so that nothing under it shifts as it comes and
 * goes.
 */
function AdvanceNotice(props: { ring: RingView }) {
  const r = props.ring;
  const at = r.advance ? r.advance.at : null;
  const key = r.next_event ? 'head.order.advancing' : 'head.order.advancing.entry';
  useTick(250, !!at);
  const now = at ? sync().instant() : null;
  const left = at && now ? Math.ceil(between(now, at) / 1000) : 0;
  const shown = left > 0;
  return (
    <small class={`order-advance ${shown ? '' : 'idle'}`} data-testid="advance" data-shown={shown ? 'true' : 'false'} data-to={r.next_event ? 'event' : 'entry'} aria-hidden={shown ? undefined : 'true'}>
      {shown && left === 1 ? t(`${key}.one`) : t(key, { n: shown ? left : 0 })}
    </small>
  );
}

