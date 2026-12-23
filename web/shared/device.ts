// The device controller every ring-side application shares: it runs the
// sync module for the device role, subscribes to the right views for the
// seat the device holds now (join before a seat, the ring after one), and
// keeps the application state in one store. Nothing here depends on which
// application is running: the seat kind decides what the page renders.
import { Sync } from '../sync/sync';
import type { Answer, Connection, NoticeItem, Ping } from '../sync/sync';
import { appVersion, storageKey, wsURL } from './net';
import { Store } from './store';
import { applyTheme } from './theme';
import type { JoinInfo, JudgedView, MeView, RingView } from './types';

export interface DeviceState {
  connection: Connection;
  me: MeView | null;
  ring: RingView | null;
  /** A judge's own scores beside the event's published results (7.12); null for any other seat. */
  judged: JudgedView | null;
  join: JoinInfo | null;
  notices: NoticeItem[];
  unsent: number;
  /** The seat this device last held, remembered across reloads (4.8, 4.9). */
  rememberedSeat: string | null;
  /** Last rejected resends, for the sender's own view (16.8). */
  rejected: Answer[];
  /** A brief highlight of the position label after a change (4.4). */
  highlight: string | null;
  /** The ring of the seat this device just left, so the join screen opens on it. */
  leftRing: string | null;
}

export const state = new Store<DeviceState>({
  connection: 'connecting', me: null, ring: null, judged: null, join: null, notices: [], unsent: 0,
  rememberedSeat: readRemembered(), rejected: [], highlight: null, leftRing: null,
});

function readRemembered(): string | null {
  try { return localStorage.getItem('tpz-seat'); } catch { return null; }
}
function remember(seat: string | null): void {
  try { if (seat) localStorage.setItem('tpz-seat', seat); else localStorage.removeItem('tpz-seat'); } catch { /* none */ }
}

let instance: Sync | null = null;

/** Starts the controller once per page; returns the sync module. */
export function start(label?: string): Sync {
  if (instance) return instance;
  const sync = new Sync({
    url: wsURL, appVersion, role: 'device', label, views: ['me', 'join'], storageKey: storageKey(),
    onView: (view, data) => {
      if (view === 'me') onMe(data as MeView);
      else if (view === 'ring') { applyTheme((data as RingView).theme); state.update((s) => ({ ...s, ring: data as RingView })); }
      else if (view === 'judged') state.update((s) => ({ ...s, judged: data as JudgedView }));
      else if (view === 'join') { applyTheme((data as JoinInfo).theme); state.update((s) => ({ ...s, join: data as JoinInfo })); }
    },
    onConnection: (c) => state.update((s) => ({ ...s, connection: c, unsent: sync.unsent() })),
    onNotices: (items) => state.update((s) => ({ ...s, notices: items })),
    onRejectedResend: (a) => state.update((s) => ({ ...s, rejected: s.rejected.concat(a).slice(-5) })),
    // The tablet came from another competition at this address: it is a new
    // device here, so nothing of the seat it held there is kept and the join
    // screen follows, which claims the seat of a scanned code as usual (4.7).
    onIdentityReplaced: () => {
      remember(null);
      lastPosition = null;
      lastRing = null;
      sync.setViews(['me', 'join']);
      state.update((s) => ({ ...s, me: null, ring: null, judged: null, join: null, rememberedSeat: null, rejected: [], highlight: null, leftRing: null }));
    },
  });
  instance = sync;
  window.setInterval(() => {
    const n = sync.unsent();
    if (n !== state.get().unsent) state.update((s) => ({ ...s, unsent: n }));
  }, 500);
  void sync.start();
  return sync;
}

export function sync(): Sync {
  if (!instance) throw new Error('device controller not started');
  return instance;
}

let lastPosition: string | null = null;
let lastRing: string | null = null;

function onMe(me: MeView): void {
  const seat = me.seat ? me.seat.id : null;
  const prev = state.get();
  const judge = !!me.seat && me.seat.kind === 'judge';
  // Views follow the seat: the ring once seated, with a judge's own earlier
  // results, the join screen otherwise.
  instance!.setViews(judge ? ['me', 'ring', 'judged'] : seat ? ['me', 'ring'] : ['me', 'join']);
  if (seat && !leaving) remember(seat);
  instance!.seated(seat && !me.replaced ? seat : '');
  state.update((s) => ({ ...s, me, ring: seat ? s.ring : null, judged: judge ? s.judged : null }));
  if (seat && me.seat && prev.me && prev.me.seat && prev.me.seat.ring !== me.seat.ring) {
    instance!.notice({ id: 'ring-change', source: 'organizer', severity: 'info', lifetime: 'until-read',
      text: 'ring-change:' + (me.ring_name || me.seat.ring) });
  }
  lastRing = me.seat ? me.seat.ring : null;
}

/** Watches the ring view for a panel position change and raises the notice plus highlight (4.4). */
state.subscribe((s) => {
  const pos = s.ring ? (s.ring.position || '') : null;
  if (pos === null) return;
  const changed = lastPosition !== null && pos !== lastPosition;
  lastPosition = pos;
  if (!changed) return;
  // Outside the subscriber, so the update does not re-enter it.
  window.setTimeout(() => {
    instance!.notice({ id: 'position-change', source: 'organizer', severity: 'info', lifetime: 'until-read', text: 'position-change:' + pos });
    state.update((x) => ({ ...x, highlight: pos }));
    window.setTimeout(() => state.update((x) => ({ ...x, highlight: null })), 4000);
  }, 0);
});

/** Leaves the remembered seat behind (after a release or a replaced screen). */
export function forgetSeat(): void {
  remember(null);
  state.update((s) => ({ ...s, rememberedSeat: null }));
}

let leaving = false;

/**
 * The judge leaves the seat this device holds, to choose another: the seat
 * is released and the join screen follows, opened on the ring just left. The
 * seat is forgotten first, so that the release shows the join screen and not
 * the "no longer holds a seat" one; a refused release puts it back.
 */
export async function leaveSeat(): Promise<Answer> {
  const before = state.get();
  const seat = before.me && before.me.seat;
  if (!seat) return { id: '', accepted: true };
  leaving = true;
  forgetSeat();
  state.update((s) => ({ ...s, leftRing: seat.ring }));
  const a = await sync().command('seat.release', seat.id, { seat: seat.id });
  leaving = false;
  if (a.accepted) {
    remember(null);
  } else {
    remember(seat.id);
    state.update((s) => ({ ...s, rememberedSeat: before.rememberedSeat, leftRing: null }));
  }
  return a;
}

/** What the connection indicator shows on hover: this device's id and the last ping. */
export interface ConnectionInfo { device: string; ping: Ping }

export function connectionInfo(): ConnectionInfo {
  const me = state.get().me;
  const held = instance ? instance.identityHeld() : null;
  return {
    device: (me && me.device) || (held && held.id) || '',
    ping: instance ? instance.ping() : { ms: null, at: null, lost: true },
  };
}

export { lastRing };
