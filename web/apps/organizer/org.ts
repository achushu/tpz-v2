// The organizer controller: the session, the sync module for the organizer
// role (views ops and manage), commands over the WebSocket, the HTTP
// endpoints, and the undo stack of compensating commands (13.9). The
// organizer application is the one client that disables its controls while
// offline, with the reason shown (16.4, design §6.3).
import { Sync } from '../../sync/sync';
import type { Answer, Connection, NoticeItem } from '../../sync/sync';
import { Store } from '../../shared/store';
import { applyTheme } from '../../shared/theme';
import type { ManageView, OpsView } from '../../shared/orgtypes';
import type { ResultsView } from '../../shared/results';

import { pageVersion } from '../../shared/device';

export const appVersion = pageVersion();
export const wsURL = (location.protocol === 'https:' ? 'wss://' : 'ws://') + location.host + '/ws';
const storageKey = 'tpz-organizer-' + location.host.replace(/[^a-z0-9]/gi, '_');

export interface Undo { label: string; kind: string; target: string; payload: unknown }

export interface OrgState {
  connection: Connection;
  user: string;
  ops: OpsView | null;
  manage: ManageView | null;
  results: ResultsView | null;
  notices: NoticeItem[];
  undo: Undo[];
  /** Last error from a command, shown in the page. */
  error: string;
}

export const state = new Store<OrgState>({ connection: 'connecting', user: '', ops: null, manage: null, results: null, notices: [], undo: [], error: '' });

export function token(): string {
  try { return localStorage.getItem('tpz-session') || ''; } catch { return ''; }
}
export function setToken(t: string): void {
  try { if (t) localStorage.setItem('tpz-session', t); else localStorage.removeItem('tpz-session'); } catch { /* none */ }
}

let instance: Sync | null = null;

export function start(user: string): Sync {
  if (instance) return instance;
  const sync = new Sync({
    url: wsURL, appVersion, role: 'organizer', session: token(), views: ['ops', 'manage', 'results'], storageKey,
    onView: (view, data) => {
      if (view === 'ops') state.update((s) => ({ ...s, ops: data as OpsView }));
      else if (view === 'manage') {
        const manage = data as ManageView;
        applyTheme(manage.competition && manage.competition.theme);
        state.update((s) => ({ ...s, manage }));
      }
      else if (view === 'results') state.update((s) => ({ ...s, results: data as ResultsView }));
    },
    onConnection: (c) => state.update((s) => ({ ...s, connection: c })),
    onNotices: (items) => state.update((s) => ({ ...s, notices: items })),
  });
  instance = sync;
  state.update((s) => ({ ...s, user }));
  void sync.start();
  return sync;
}

export function sync(): Sync {
  if (!instance) throw new Error('not started');
  return instance;
}

/** Whether controls are live: the organizer app disables them offline (16.4). */
export function online(): boolean {
  const c = state.get().connection;
  return c === 'connected' || c === 'not-ready';
}

/**
 * Sends a command; an undo (the compensating command) may be registered
 * with it. Rejections are returned and shown as the page's error.
 */
export async function command(kind: string, target: string, payload: unknown, undo?: Undo): Promise<Answer> {
  if (!online()) {
    const a: Answer = { id: '', accepted: false, code: 'offline', message: 'Offline: the admin application does not queue changes.' };
    state.update((s) => ({ ...s, error: a.message! }));
    return a;
  }
  const a = await sync().command(kind, target, payload);
  if (a.accepted) {
    state.update((s) => ({ ...s, error: '', undo: undo ? s.undo.concat(undo).slice(-20) : s.undo }));
  } else if (a.code !== 'needs-confirmation') {
    state.update((s) => ({ ...s, error: a.message || a.code || 'rejected' }));
  }
  return a;
}

/** Applies the latest compensating command (13.9). */
export async function undoLast(): Promise<void> {
  const u = state.get().undo[state.get().undo.length - 1];
  if (!u) return;
  state.update((s) => ({ ...s, undo: s.undo.slice(0, -1) }));
  await command(u.kind, u.target, u.payload);
}

export function clearError(): void { state.update((s) => ({ ...s, error: '' })); }

/** An HTTP call to the organizer endpoints with the session token. */
export async function api<T = unknown>(method: string, path: string, body?: unknown): Promise<{ ok: boolean; status: number; data: T }> {
  const r = await fetch(path, {
    method, headers: { 'Content-Type': 'application/json', Authorization: 'Bearer ' + token() },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  let data: unknown = null;
  const text = await r.text();
  try { data = text ? JSON.parse(text) : null; } catch { data = text; }
  return { ok: r.ok, status: r.status, data: data as T };
}

/** A download of an organizer endpoint, with the token sent as a header. */
export async function download(path: string, filename: string): Promise<void> {
  const r = await fetch(path, { headers: { Authorization: 'Bearer ' + token() } });
  const blob = await r.blob();
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url; a.download = filename; a.click();
  window.setTimeout(() => URL.revokeObjectURL(url), 1000);
}

export function newID(prefix: string): string {
  return prefix + '-' + Date.now().toString(36) + Math.random().toString(36).slice(2, 7);
}
