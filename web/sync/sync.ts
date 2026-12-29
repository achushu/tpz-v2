// Shared client sync module (design §2.8, §6; Requirements 16, 17.3, 20.8,
// 22.6, 22.7). Every browser application uses it: connect and say hello,
// subscribe to views and repair gaps, send commands and keep them queued on
// the device until acknowledged, estimate server time, heartbeat with health
// figures, show the connection indicator and the notice area, and handle
// sleep and wake. The protocol is docs/protocol.md.
//
// Browser baseline is Chrome 88 (D16): no API newer than that without a
// guarded fallback. The wake lock is used only where the browser offers it.

export type ActorKind = 'seat' | 'user' | 'device' | 'system';

export interface Identity { id: string; secret: string }

export interface ServerTime { run: string; mono: number; wall: string }

export interface Answer {
  id: string; accepted: boolean; seq?: number;
  code?: string; field?: string; message?: string; details?: unknown;
}

/** Why a command was not accepted, as it is shown: the server's message, or else its code. */
export function rejection(a: Answer): string {
  return a.message || a.code || 'rejected';
}

export interface Notice { id: number; kind: string; text?: string; created: string }

export interface Outbound {
  type: string;
  device?: Identity; actor?: { kind: ActorKind; id: string }; seat?: string; ring?: string;
  server?: ServerTime; run?: string;
  answer?: Answer;
  view?: string; revision?: number; snapshot?: boolean; data?: unknown;
  t?: number; message?: string; notice?: Notice;
}

export interface Figures {
  unacked: number; queued: number; applied: Record<string, number>;
  reconnects: number; reloads: number; since_load: number; errors: number;
  wall_offset: number; wall_jump?: number;
  app_version: string; visible: boolean; wake_lock: boolean;
  battery?: number; charging?: boolean;
  browser?: string; os?: string; screen?: string;
}

/** An instant in server time as the client estimated it (design §6.4). */
export interface Instant { run: string; mono: number; wall: string; uncertainty: number }

export type Connection = 'connecting' | 'connected' | 'not-ready' | 'offline' | 'replaced';

/**
 * The outcome of the last heartbeat, for the connection indicator's detail:
 * the round trip of the latest reply and when it came (device wall time, ms),
 * both null before the first; lost when the newest heartbeats went unanswered
 * or there is no connection.
 */
export interface Ping { ms: number | null; at: number | null; lost: boolean }

export interface NoticeItem {
  id: string; source: 'organizer' | 'head-judge' | 'system'; severity: 'info' | 'warning' | 'error';
  text: string; kind?: string;
  /** 'until-read' clears when the user dismisses it; 'condition' clears when the condition does. */
  lifetime: 'until-read' | 'condition';
}

export interface Options {
  url: string;                       // ws://host:port/ws
  appVersion: string;
  role: 'device' | 'organizer' | 'display' | 'public';
  session?: string;                  // organizer session token
  display?: string;                  // ring id for a display
  label?: string;
  views: string[];
  /** Called with every view snapshot or update that applies. */
  onView: (view: string, data: unknown, revision: number) => void;
  onConnection?: (state: Connection) => void;
  onNotices?: (items: NoticeItem[]) => void;
  /** Loads the page again when the server asks for it; the window's own reload unless given. */
  reload?: () => void;
  /** A queued command was rejected on resend (16.8). */
  onRejectedResend?: (answer: Answer) => void;
  /**
   * The server issued a new identity in place of the one this device held
   * (4.6); called before the views are subscribed, so they may be changed.
   */
  onIdentityReplaced?: () => void;
  heartbeatMs?: number;             // default 3000
  storageKey?: string;               // IndexedDB database name; default derived from url
}

interface Pending {
  id: string; kind: string; target: string; payload: unknown; queuedAt: number;
  resolve: (a: Answer) => void;
}

const digits = (n: number) => n.toString();

/** The client's monotonic reading as an integer (microseconds), echoed by the server. */
const monoMicros = () => Math.round(performance.now() * 1000);

/**
 * Clock estimate (design §6.4): the sample with the least round trip anchors
 * server time to performance.now(); a gap ends it as a fresh estimate. This
 * mirrors the Go reference in internal/clock, which has no held estimate:
 * that is this client's allowance for timed marks through a network gap.
 *
 * An anchor stands for anchorMaxAgeMs at most (MaxAge in the reference). The
 * device's timer and the server's do not run at the same rate, so an estimate
 * is wrong by as much as they have parted since its anchor: with the one
 * anchor of a day that never lost a heartbeat, a second or two by the
 * evening, in judges' marks that must agree within three.
 */
export class ClockEstimator {
  private anchor: Anchor | null = null;
  /** The estimate set aside at a network gap, with both device clocks as they read then. */
  private held: { anchor: Anchor; perf: number; wall: number } | null = null;

  add(send: number, recv: number, server: ServerTime): void {
    const rtt = recv - send;
    const a = this.anchor;
    if (!a || a.server.run !== server.run || rtt <= a.recv - a.send || recv - a.recv > anchorMaxAgeMs) {
      this.anchor = { send, recv, server };
      this.held = null;
    }
  }

  /** Discards the estimate: the device may have slept, so nothing kept can be trusted. */
  reset(): void { this.anchor = null; this.held = null; }

  /**
   * Sets the estimate aside when the network drops or a heartbeat goes
   * unanswered. It is no longer fresh, so now() gives nothing, but
   * heldNow() still does: the monotonic timer keeps running through a
   * network gap, and its drift over one is an accepted risk (8.1).
   */
  hold(): void {
    if (this.anchor) this.held = { anchor: this.anchor, perf: performance.now(), wall: Date.now() };
    this.anchor = null;
  }

  ready(): boolean { return this.anchor !== null; }

  /** Server time now, or null without an estimate (6.6). */
  now(clientMono = performance.now()): Instant | null {
    return this.anchor ? at(this.anchor, clientMono) : null;
  }

  /**
   * Server time now from the fresh estimate, or from the one held through a
   * network gap. A held estimate is dropped if the device's two clocks have
   * stopped agreeing since it was set aside: the monotonic timer paused (the
   * device slept) or the wall clock was changed, and the two cannot be told apart.
   */
  heldNow(clientMono = performance.now()): Instant | null {
    if (this.anchor) return at(this.anchor, clientMono);
    const h = this.held;
    if (!h) return null;
    const apart = (Date.now() - h.wall) - (performance.now() - h.perf);
    if (Math.abs(apart) > heldToleranceMs) { this.held = null; return null; }
    return at(h.anchor, clientMono);
  }

  /** Offset of the device's wall clock from server wall time, in ms. */
  offsetMs(): number {
    const a = this.anchor;
    if (!a) return 0;
    const atRecv = Date.now() - (performance.now() - a.recv);
    return atRecv - new Date(a.server.wall).getTime();
  }
}

interface Anchor { send: number; recv: number; server: ServerTime }

/** How far the wall and monotonic clocks may part before a held estimate is dropped. */
const heldToleranceMs = 2000;

/**
 * How long an anchor stands before the next sample replaces it whatever its
 * round trip. In a minute two timers part by a few milliseconds at most, less
 * than half the round trip that the sample may be wrong by; and a better
 * sample replaces that one with the next heartbeat.
 */
export const anchorMaxAgeMs = 60000;

/**
 * How many heartbeats in a row may go unanswered before the client gives the
 * connection up and connects again: nine seconds or so of silence. A
 * connection whose other end has gone without saying so reads as open for as
 * long as the device's network stack waits, minutes sometimes, and what is
 * written to it meanwhile reaches the server at once if it returns. Fewer,
 * and a server that is slow for a few seconds has every device connect again.
 */
const missedBeforeReconnect = 3;

function at(a: Anchor, clientMono: number): Instant {
  const rtt = a.recv - a.send;
  const elapsedMs = clientMono - (a.send + rtt / 2);
  const mono = a.server.mono + Math.round(elapsedMs * 1e6);
  const wall = new Date(new Date(a.server.wall).getTime() + elapsedMs).toISOString();
  return { run: a.server.run, mono, wall, uncertainty: Math.round((rtt / 2) * 1e6) };
}

/** The on-device queue of unacknowledged commands (design §6.3), in IndexedDB. */
class Queue {
  private db: IDBDatabase | null = null;
  private memory = new Map<string, Pending>();

  constructor(private name: string) {}

  async open(): Promise<void> {
    if (typeof indexedDB === 'undefined') return;
    this.db = await new Promise<IDBDatabase | null>((resolve) => {
      const req = indexedDB.open(this.name, 1);
      req.onupgradeneeded = () => {
        const db = req.result;
        if (!db.objectStoreNames.contains('queue')) db.createObjectStore('queue', { keyPath: 'id' });
        if (!db.objectStoreNames.contains('kv')) db.createObjectStore('kv');
      };
      req.onsuccess = () => resolve(req.result);
      req.onerror = () => resolve(null);
    });
  }

  private store(mode: IDBTransactionMode, name: string): IDBObjectStore | null {
    if (!this.db) return null;
    return this.db.transaction(name, mode).objectStore(name);
  }

  async put(p: Pending): Promise<void> {
    this.memory.set(p.id, p);
    const st = this.store('readwrite', 'queue');
    if (!st) return;
    await request(st.put({ id: p.id, kind: p.kind, target: p.target, payload: p.payload, queuedAt: p.queuedAt }));
  }

  async remove(id: string): Promise<void> {
    this.memory.delete(id);
    const st = this.store('readwrite', 'queue');
    if (st) await request(st.delete(id));
  }

  /** Everything still queued, oldest first. */
  async all(): Promise<Omit<Pending, 'resolve'>[]> {
    const st = this.store('readonly', 'queue');
    if (!st) return Array.from(this.memory.values()).sort((a, b) => a.queuedAt - b.queuedAt);
    const rows = (await request(st.getAll())) as Omit<Pending, 'resolve'>[];
    return rows.sort((a, b) => a.queuedAt - b.queuedAt);
  }

  size(): number { return this.memory.size; }

  async get(key: string): Promise<unknown> {
    const st = this.store('readonly', 'kv');
    if (!st) return undefined;
    return request(st.get(key));
  }

  async set(key: string, value: unknown): Promise<void> {
    const st = this.store('readwrite', 'kv');
    if (st) await request(st.put(value, key));
  }
}

function request<T>(r: IDBRequest<T>): Promise<T> {
  return new Promise((resolve, reject) => {
    r.onsuccess = () => resolve(r.result);
    r.onerror = () => reject(r.error);
  });
}

/** The sync module: one per application instance. */
export class Sync {
  readonly clock = new ClockEstimator();
  private ws: WebSocket | null = null;
  private queue: Queue;
  private pending = new Map<string, Pending>();
  private revisions = new Map<string, number>();
  private identity: Identity | null = null;
  private state: Connection = 'connecting';
  private notices: NoticeItem[] = [];
  private backoffMs = 500;
  private reconnects = 0;
  private reloads = 0;
  private errors = 0;
  private wallJump = 0;
  private lastWall = { perf: performance.now(), wall: Date.now() };
  private heartbeatTimer: number | null = null;
  private lastPing: { ms: number; at: number } | null = null;
  private unanswered = 0;
  private wakeLock: { release(): Promise<void> } | null = null;
  private acquiring = false;
  private loadedAt = performance.now();
  private firstBeat = true;
  private stopped = false;
  private seq = 0;
  private welcomed = false;
  actor: { kind: ActorKind; id: string } | null = null;
  seat = '';
  ring = '';

  constructor(private opts: Options) {
    this.queue = new Queue(opts.storageKey || 'tpz-' + opts.url.replace(/[^a-z0-9]/gi, '_'));
    window.addEventListener('error', () => { this.errors++; });
    window.addEventListener('unhandledrejection', () => { this.errors++; });
    document.addEventListener('visibilitychange', () => {
      if (document.visibilityState === 'visible') this.onWake();
    });
  }

  /** Starts the module: opens the queue, restores the identity, connects. */
  async start(): Promise<void> {
    await this.queue.open();
    const stored = (await this.queue.get('identity')) as Identity | undefined;
    if (stored) this.identity = stored;
    // Each load of the page counts once (19.2). The count is kept on the
    // device until a heartbeat has carried it, so a page that reloads before
    // it ever connects is still counted when it does.
    const unreported = ((await this.queue.get('reloads')) as number | undefined) || 0;
    this.reloads = unreported + 1; // this load
    await this.queue.set('reloads', this.reloads);
    this.connect();
  }

  stop(): void {
    this.stopped = true;
    if (this.heartbeatTimer !== null) clearInterval(this.heartbeatTimer);
    this.ws?.close();
  }

  connection(): Connection { return this.state; }

  private setState(s: Connection): void {
    if (this.state === s) return;
    this.state = s;
    this.opts.onConnection?.(s);
    if (s === 'offline') {
      this.notice({ id: 'offline', source: 'system', severity: 'warning', lifetime: 'condition',
        text: 'Offline. Inputs are kept on this device and will be sent when the connection returns.' });
    } else if (s === 'connected') {
      this.clearNotice('offline');
    }
  }

  // ---- notices (design §6.7) ----

  notice(n: NoticeItem): void {
    this.notices = this.notices.filter((x) => x.id !== n.id).concat(n);
    this.opts.onNotices?.(this.notices);
  }

  clearNotice(id: string): void {
    const before = this.notices.length;
    this.notices = this.notices.filter((x) => x.id !== id);
    if (this.notices.length !== before) this.opts.onNotices?.(this.notices);
  }

  /** The user read a notice (lifetime until-read). */
  dismiss(id: string): void { this.clearNotice(id); }

  // ---- connection ----

  private connect(): void {
    if (this.stopped) return;
    this.setState(this.ws ? 'connecting' : 'connecting');
    const ws = new WebSocket(this.opts.url);
    this.ws = ws;
    this.welcomed = false;
    ws.onopen = () => {
      const hello: Record<string, unknown> = { type: 'hello', version: this.opts.appVersion };
      if (this.opts.role === 'organizer') hello.session = this.opts.session;
      else if (this.opts.role === 'display') hello.display = this.opts.display;
      else if (this.opts.role === 'public') hello.public = true;
      else { if (this.identity) hello.device = this.identity; if (this.opts.label) hello.label = this.opts.label; }
      ws.send(JSON.stringify(hello));
    };
    // A connection given up (see dropped) may still deliver what was on its
    // way: that belongs to no state this client holds any more.
    ws.onmessage = (ev) => { if (this.ws === ws) void this.onMessage(JSON.parse(ev.data as string) as Outbound); };
    ws.onclose = () => this.dropped(ws);
    ws.onerror = () => { /* onclose follows */ };
  }

  /**
   * The connection ended, or was given up for dead: the client is offline
   * and connects again after the backoff. It is called once for a
   * connection; the close of one already given up finds another in its place.
   */
  private dropped(ws: WebSocket): void {
    if (this.ws !== ws) return;
    this.ws = null;
    if (this.heartbeatTimer !== null) { clearInterval(this.heartbeatTimer); this.heartbeatTimer = null; }
    if (this.state !== 'replaced') this.setState('offline');
    // Timer taps need a fresh estimate after any outage; timed marks go on
    // with the held one and queue until the connection returns (design §6.4).
    this.clock.hold();
    if (this.stopped) return;
    // Capped backoff so a device waking after hours is not waiting out a long delay (§6.8).
    // Spread by a fifth either way: every device loses a restarted server
    // at the same instant, and without it they would all come back at the
    // same instants too, attempt after attempt.
    const delay = Math.round(this.backoffMs * (0.8 + 0.4 * Math.random()));
    this.backoffMs = Math.min(this.backoffMs * 2, 4000);
    this.reconnects++;
    window.setTimeout(() => this.connect(), delay);
  }

  private async onMessage(m: Outbound): Promise<void> {
    switch (m.type) {
      case 'welcome': {
        if (m.device && m.device.secret) {
          // A secret comes only with a new registration: if this device
          // presented an identity, the server did not know it (4.6).
          const replaced = this.identity !== null;
          this.identity = m.device;
          await this.queue.set('identity', m.device);
          if (replaced) await this.identityReplaced();
        }
        this.welcomed = true;
        this.clearNotice('refused');
        this.backoffMs = 500;
        this.actor = m.actor || null;
        this.seat = m.seat || '';
        this.ring = m.ring || '';
        // Fresh snapshots rather than cached state after any gap (§6.8).
        this.revisions.clear();
        this.send({ type: 'subscribe', views: this.opts.views });
        this.setState('not-ready');
        this.startHeartbeat();
        await this.resendQueue();
        await this.acquireWakeLock();
        break;
      }
      case 'answer': {
        const a = m.answer!;
        const p = this.pending.get(a.id);
        if (p) {
          this.pending.delete(a.id);
          await this.queue.remove(a.id);
          p.resolve(a);
        }
        break;
      }
      case 'view': {
        const last = this.revisions.get(m.view!) || 0;
        if (!m.snapshot && last !== 0 && m.revision !== last + 1) {
          // A gap: discard and ask for a snapshot (16.2).
          this.send({ type: 'snapshot', view: m.view });
          break;
        }
        this.revisions.set(m.view!, m.revision!);
        this.opts.onView(m.view!, m.data, m.revision!);
        break;
      }
      case 'clock': {
        const recv = performance.now();
        this.clock.add(m.t! / 1000, recv, m.server!);
        this.lastPing = { ms: Math.max(0, recv - m.t! / 1000), at: Date.now() };
        this.unanswered = 0;
        if (this.clock.ready() && this.state === 'not-ready') this.setState('connected');
        break;
      }
      case 'notice': {
        const n = m.notice!;
        if (n.kind === 'reload') { if (this.opts.reload) this.opts.reload(); else window.location.reload(); break; }
        if (n.kind === 'replaced') { this.setState('replaced'); break; }
        this.notice({ id: n.kind === 'ready' ? 'ready' : 'n' + n.id, source: 'organizer', severity: 'info', lifetime: 'until-read',
          kind: n.kind, text: n.text || n.kind });
        break;
      }
      case 'error': {
        this.errors++;
        // A connection refused is tried again every few seconds: one notice says so, and goes once it is let in.
        this.notice({ id: this.welcomed ? 'err' + this.seq++ : 'refused', source: 'system', severity: 'error', lifetime: 'until-read', text: m.message || 'The server refused a message.' });
        break;
      }
    }
  }

  private send(m: Record<string, unknown>): void {
    if (this.ws && this.ws.readyState === WebSocket.OPEN) this.ws.send(JSON.stringify(m));
  }

  // ---- commands and the queue (design §6.3) ----

  /**
   * Sends a command, keeping it on the device until acknowledged. Ring-side
   * controls stay live offline: the command is queued and shown as unsent;
   * the promise resolves with the server's one answer whenever it comes.
   */
  command(kind: string, target: string, payload: unknown): Promise<Answer> {
    const id = this.newID();
    return new Promise<Answer>((resolve) => {
      const p: Pending = { id, kind, target, payload, queuedAt: Date.now(), resolve };
      this.pending.set(id, p);
      void this.queue.put(p).then(() => {
        if (this.welcomed) this.send({ type: 'command', id, kind, target, payload });
      });
    });
  }

  /** How many commands are unsent or unacknowledged (shown as unsent, 16.7). */
  unsent(): number { return this.pending.size; }

  /** The device identity this module holds, once issued. */
  identityHeld(): Identity | null { return this.identity; }

  /** The last heartbeat's outcome, for the connection indicator's detail. */
  ping(): Ping {
    const open = this.ws !== null && this.ws.readyState === WebSocket.OPEN && this.welcomed;
    // One heartbeat is always in flight just after it is sent; two unanswered is a miss.
    const lost = !open || this.unanswered >= 2;
    return { ms: this.lastPing ? this.lastPing.ms : null, at: this.lastPing ? this.lastPing.at : null, lost };
  }

  /**
   * Changes the views subscribed to, for an application whose views depend
   * on the seat the device holds (join before a seat, the ring after one).
   * Fresh snapshots follow.
   */
  setViews(views: string[]): void {
    const same = views.length === this.opts.views.length && views.every((v, i) => v === this.opts.views[i]);
    if (same) return;
    this.opts.views = views;
    for (const v of Array.from(this.revisions.keys())) if (!views.includes(v)) this.revisions.delete(v);
    if (this.welcomed) this.send({ type: 'subscribe', views });
  }

  /** Sends a notice message: a device's Ready answer, the head judge's request, an organizer's notice (19.7, 19.13). */
  sendNotice(kind: string, text?: string, to?: string): void {
    const m: Record<string, unknown> = { type: 'notice', kind };
    if (text) m.text = text;
    if (to) m.to = to;
    this.send(m);
  }

  private async resendQueue(): Promise<void> {
    const rows = await this.queue.all();
    for (const r of rows) {
      let p = this.pending.get(r.id);
      if (!p) {
        // Queued before a reload: the answer goes to the rejected-resend report.
        p = { ...r, resolve: (a) => { if (!a.accepted) this.rejectedResend(r.kind, a); } } as Pending;
        this.pending.set(r.id, p);
      } else {
        const original = p.resolve;
        const kind = r.kind;
        p.resolve = (a) => { if (!a.accepted) this.rejectedResend(kind, a); original(a); };
      }
      this.send({ type: 'command', id: r.id, kind: r.kind, target: r.target, payload: r.payload });
    }
  }

  /**
   * The server did not know the identity this device held and issued a new
   * one: the tablet was last used at another competition served on this
   * address. What was kept for the old identity belongs to that competition,
   * so the queued commands are dropped rather than resent into this one, and
   * the application is told to forget the seat it remembered.
   */
  private async identityReplaced(): Promise<void> {
    for (const r of await this.queue.all()) await this.queue.remove(r.id);
    const waiting = Array.from(this.pending.values());
    this.pending.clear();
    for (const p of waiting) {
      p.resolve({ id: p.id, accepted: false, code: 'identity-replaced', message: 'This device was not known to the server; it has joined as a new device.' });
    }
    this.opts.onIdentityReplaced?.();
  }

  /** A queued command was rejected on resend: shown here and raised to the head judge (16.8). */
  private rejectedResend(kind: string, a: Answer): void {
    this.opts.onRejectedResend?.(a);
    this.notice({ id: 'rej' + a.id, source: 'system', severity: 'warning', lifetime: 'until-read',
      text: `A queued ${kind} was not accepted after reconnecting: ${rejection(a)}` });
    if (this.opts.role === 'device') this.sendNotice('rejected', `${kind}: ${rejection(a)}`);
  }

  private newID(): string {
    const rnd = (typeof crypto !== 'undefined' && crypto.getRandomValues)
      ? Array.from(crypto.getRandomValues(new Uint8Array(6))).map((b) => b.toString(16).padStart(2, '0')).join('')
      : Math.random().toString(16).slice(2, 14);
    return (this.identity?.id || 'c') + '-' + digits(Date.now()) + '-' + rnd;
  }

  /** The current server time instant for a timer tap, or null while not ready (6.6, 22.7). */
  instant(): Instant | null { return this.state === 'connected' ? this.clock.now() : null; }

  /** Whether timer taps may be taken now. */
  ready(): boolean { return this.state === 'connected' && this.clock.ready(); }

  /**
   * Server time for what is only shown, a running clock or how long a result
   * has been up: the estimate, or the one held through a network gap; null
   * when there is none, as just after the device slept.
   */
  reading(): Instant | null { return this.clock.heldNow(); }

  /**
   * The seat the device holds now ('' for none), as its status view says:
   * one taken or given during a connection, which the welcome did not name.
   * A seated device keeps its screen on (20.7), and one that was replaced in
   * its seat and given another is not replaced any more (4.5, 20.10).
   */
  seated(seat: string): void {
    this.seat = seat;
    if (!seat) { if (this.wakeLock) void this.wakeLock.release().catch(() => undefined); return; }
    if (this.state === 'replaced') this.setState(this.clock.ready() ? 'connected' : 'not-ready');
    void this.acquireWakeLock();
  }

  /**
   * The server time instant for a timed mark, or null when there is no
   * estimate to give one. Unlike instant() it does not need the connection:
   * through a network gap the last estimate carries on, and the mark is
   * queued like any other command until the connection returns (8.1, 16.7).
   */
  markInstant(): Instant | null { return this.state === 'replaced' ? null : this.clock.heldNow(); }

  // ---- heartbeat and health (design §6.5) ----

  private startHeartbeat(): void {
    if (this.heartbeatTimer !== null) clearInterval(this.heartbeatTimer);
    // A new connection owes nothing for the heartbeats the last one lost.
    this.unanswered = 0;
    const interval = this.opts.heartbeatMs || 3000;
    const beat = () => {
      const ws = this.ws;
      if (ws && this.unanswered >= missedBeforeReconnect) {
        // Nothing has answered for that many heartbeats: the connection is
        // taken for dead, though it still reads as open. A browser can wait
        // long for the close of one that is, so the client does not.
        ws.close();
        this.dropped(ws);
        return;
      }
      if (this.unanswered > 0) this.onLate();
      this.unanswered++;
      this.detectWallJump();
      this.send({ type: 'heartbeat', t: monoMicros(), figures: this.figures() });
    };
    beat();
    this.heartbeatTimer = window.setInterval(beat, interval);
  }

  private figures(): Figures {
    const applied: Record<string, number> = {};
    this.revisions.forEach((v, k) => { applied[k] = v; });
    const f: Figures = {
      unacked: this.pending.size, queued: this.pending.size, applied,
      reconnects: this.reconnects, reloads: this.reloads, since_load: Math.round((performance.now() - this.loadedAt) * 1e6), errors: this.errors,
      wall_offset: Math.round(this.clock.offsetMs() * 1e6), wall_jump: this.wallJump ? Math.round(this.wallJump * 1e6) : undefined,
      app_version: this.opts.appVersion, visible: document.visibilityState === 'visible', wake_lock: this.wakeLock !== null,
    };
    if (this.reloads) void this.queue.set('reloads', 0).catch(() => { /* counted again with the next load */ });
    this.reconnects = 0; this.reloads = 0; this.wallJump = 0;
    const nav = navigator as Navigator & { getBattery?: () => Promise<{ level: number; charging: boolean }> };
    if (this.battery) { f.battery = this.battery.level; f.charging = this.battery.charging; }
    else if (nav.getBattery) { void nav.getBattery().then((b) => { this.battery = b; }); }
    if (this.firstBeat) {
      this.firstBeat = false;
      f.browser = navigator.userAgent; f.os = navigator.platform; f.screen = screen.width + 'x' + screen.height;
    }
    return f;
  }
  private battery: { level: number; charging: boolean } | null = null;

  /** Wall-clock jumps are detected by comparing the wall clock with performance.now() (19.4). */
  private detectWallJump(): void {
    const perf = performance.now(), wall = Date.now();
    const drift = (wall - this.lastWall.wall) - (perf - this.lastWall.perf);
    if (Math.abs(drift) > 1000) this.wallJump = drift;
    this.lastWall = { perf, wall };
  }

  // ---- wake handling (design §6.8) ----

  /**
   * A heartbeat was not answered before the next was due, on a connection
   * that is still open. Only the clock is in doubt: the estimate is no longer
   * fresh, so it is set aside for timed marks and timer taps are refused
   * until an answer comes. Nothing is asked for again. A connection delivers
   * in order, and a view that was lost shows as a gap in its revisions
   * (16.2); and an answer is late when the server is slow, which is no time
   * to have every device ask it for every view.
   */
  private onLate(): void {
    this.clock.hold();
    if (this.state === 'connected') this.setState('not-ready');
  }

  /**
   * The page is visible again, so the device may have slept: the estimate is
   * discarded, timer taps are refused, and the client asks for its views
   * afresh instead of trusting what it holds.
   */
  private onWake(): void {
    this.clock.reset();
    if (this.state === 'connected') this.setState('not-ready');
    if (this.ws && this.ws.readyState === WebSocket.OPEN) {
      // Fresh snapshots rather than cached state; the clock re-anchors with the next heartbeats.
      this.revisions.clear();
      this.send({ type: 'subscribe', views: this.opts.views });
      this.send({ type: 'heartbeat', t: monoMicros(), figures: this.figures() });
    } else if (this.ws) {
      this.ws.close();
    }
    void this.acquireWakeLock();
  }

  /** The screen wake lock, where the browser offers one (20.7); never required. */
  private async acquireWakeLock(): Promise<void> {
    const nav = navigator as Navigator & { wakeLock?: { request(type: 'screen'): Promise<{ release(): Promise<void>; addEventListener(t: string, f: () => void): void }> } };
    if (!nav.wakeLock || this.opts.role !== 'device' || !this.seat || this.wakeLock || this.acquiring) return;
    this.acquiring = true;
    try {
      const lock = await nav.wakeLock.request('screen');
      lock.addEventListener('release', () => { this.wakeLock = null; });
      this.wakeLock = lock;
      if (!this.seat) await lock.release(); // the seat was left meanwhile
    } catch {
      this.wakeLock = null; // unencrypted connection or unsupported: device settings keep it awake
    }
    this.acquiring = false;
  }
}
