// The organizer controller: the session, the sync module for the organizer
// role (views ops and manage), commands over the WebSocket, the HTTP
// endpoints, and the undo stack of compensating commands (13.9). The
// organizer application is the one client that disables its controls while
// offline, with the reason shown (16.4, design §6.3).
import { Sync, rejection } from '../../sync/sync';
import type { Answer, Connection, NoticeItem } from '../../sync/sync';
import { t } from '../../shared/i18n';
import { Store } from '../../shared/store';
import { applyTheme } from '../../shared/theme';
import type { CompetitorRecord, ManageView, OpsView } from '../../shared/orgtypes';
import type { ResultsView } from '../../shared/results';
import { appVersion, bearer, download as downloadFile, sessionToken, setSessionToken, storageKey, wsURL } from '../../shared/net';

export interface Undo { label: string; kind: string; target: string; payload: unknown }

export interface OrgState {
  connection: Connection;
  user: string;
  ops: OpsView | null;
  manage: ManageView | null;
  results: ResultsView | null;
  notices: NoticeItem[];
  undo: Undo[];
  /** Why the last undo needs a confirmation, while it waits for one; '' otherwise. */
  undoAsks: string;
  /** Last error from a command, shown in the page. */
  error: string;
}

export const state = new Store<OrgState>({ connection: 'connecting', user: '', ops: null, manage: null, results: null, notices: [], undo: [], undoAsks: '', error: '' });

export const token = sessionToken;
export const setToken = setSessionToken;

let instance: Sync | null = null;

export function start(user: string): Sync {
  if (instance) return instance;
  const sync = new Sync({
    url: wsURL, appVersion, role: 'organizer', session: token(), views: ['ops', 'manage', 'results'], storageKey: storageKey('organizer'),
    onView: (view, data) => {
      if (view === 'ops') state.update((s) => ({ ...s, ops: data as OpsView }));
      else if (view === 'manage') {
        const manage = data as ManageView;
        applyTheme(manage.competition && manage.competition.theme);
        state.update((s) => ({ ...s, manage }));
      }
      else if (view === 'results') state.update((s) => ({ ...s, results: data as ResultsView }));
    },
    onConnection: (c) => {
      state.update((s) => ({ ...s, connection: c }));
      if (c === 'offline') void sessionEnded();
    },
    onNotices: (items) => state.update((s) => ({ ...s, notices: items })),
  });
  instance = sync;
  state.update((s) => ({ ...s, user }));
  void sync.start();
  return sync;
}

/**
 * A connection the server closed may be a session that ended: signed out in
 * another tab, or by a change of the account's password (21.4, 21.8). The
 * page then goes back to the sign-in. Only a session the server refuses is
 * forgotten, not one it could not be asked about.
 */
async function sessionEnded(): Promise<void> {
  const r = await api('GET', '/api/session');
  if (r.status === 401) { setToken(''); location.reload(); }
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
  const before = state.get().error;
  const a = await sync().command(kind, target, payload);
  if (a.accepted) {
    // An error raised since this was sent belongs to something later, and stays.
    state.update((s) => ({ ...s, error: s.error === before ? '' : s.error, undo: undo ? s.undo.concat(undo).slice(-20) : s.undo }));
  } else if (a.code !== 'needs-confirmation') {
    state.update((s) => ({ ...s, error: rejection(a) }));
  }
  return a;
}

/**
 * Applies the latest compensating command (13.9). One that needs a
 * confirmation, as undoing a move of a published entry does (13.4, 13.6),
 * stays the latest and is asked about; `confirm` is the organizer's yes.
 */
export async function undoLast(confirm?: 'confirmed'): Promise<void> {
  const u = state.get().undo[state.get().undo.length - 1];
  if (!u) return;
  state.update((s) => ({ ...s, undo: s.undo.slice(0, -1), undoAsks: '' }));
  const a = await command(u.kind, u.target, confirm ? { ...(u.payload as object), confirm } : u.payload);
  if (a.code === 'needs-confirmation') state.update((s) => ({ ...s, undo: s.undo.concat(u), undoAsks: a.message || u.label }));
  else if (a.code === 'offline') state.update((s) => ({ ...s, undo: s.undo.concat(u) }));
}

/** The organizer left the last change as it is: the undo stays available. */
export function keepChange(): void { state.update((s) => ({ ...s, undoAsks: '' })); }

export function showError(error: string): void { state.update((s) => ({ ...s, error })); }

export function clearError(): void { state.update((s) => ({ ...s, error: '' })); }

/**
 * An HTTP call to the organizer endpoints with the session token. It always
 * answers: a server that cannot be reached is status 0, and whatever failed
 * carries its reason in `data.error`, as the server's own errors do.
 */
export async function api<T = unknown>(method: string, path: string, body?: unknown): Promise<{ ok: boolean; status: number; data: T }> {
  let status = 0;
  let data: unknown = null;
  try {
    const r = await fetch(path, {
      method, headers: { 'Content-Type': 'application/json', ...bearer(token()) },
      body: body === undefined ? undefined : JSON.stringify(body),
    });
    const text = await r.text();
    try { data = text ? JSON.parse(text) : null; } catch { data = text; }
    if (r.ok) return { ok: true, status: r.status, data: data as T };
    status = r.status;
  } catch { /* unreachable, or lost on the way */ }
  if (!data || typeof (data as { error?: unknown }).error !== 'string') data = { error: status ? t('org.failed', { status }) : t('org.unreachable') };
  return { ok: false, status, data: data as T };
}

/**
 * A picture an organizer endpoint answers with, for an <img>, which cannot
 * send the token itself. It throws an error whose message is for the user.
 */
export async function picture(path: string): Promise<Blob> {
  let r: Response;
  try { r = await fetch(path, { headers: bearer(token()) }); } catch { throw new Error(t('org.unreachable')); }
  if (!r.ok) throw new Error(t('org.failed', { status: r.status }));
  return r.blob();
}

/** A download of an organizer endpoint, with the token sent as a header. */
export function download(path: string, filename: string): Promise<void> {
  return downloadFile(path, filename, token());
}

// The competitors of the manage view last asked about, by identifier.
let indexed: ManageView | null = null;
let byID = new Map<string, CompetitorRecord>();

/**
 * A competitor of the manage view by identifier. An entry of that view carries
 * its competitor's identifier only, and the record is here.
 */
export function competitorOf(id: string): CompetitorRecord | undefined {
  const m = state.get().manage;
  if (m !== indexed) {
    indexed = m;
    byID = new Map();
    for (const c of (m && m.competitors) || []) byID.set(c.id, c);
  }
  return byID.get(id);
}

/** The name of an entry's competitor, as the boards show it. */
export function competitorName(entry: { competitor: string }): string {
  const c = competitorOf(entry.competitor);
  return c ? c.name : '';
}

/**
 * The label categories (2.9). `key` is the category as the server names it, in
 * the competition's lists, an event's labels and the commands; `field` is the
 * competitor record's field, and the end of the category's text key.
 */
export const labelCategories = [
  { key: 'gender', field: 'gender' }, { key: 'age-group', field: 'age_group' }, { key: 'experience', field: 'experience' },
] as const;

/** A record key made from a name: its lower-case letters and digits, joined by hyphens. */
export function slug(name: string): string {
  return name.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '');
}

export function newID(prefix: string): string {
  return prefix + '-' + Date.now().toString(36) + Math.random().toString(36).slice(2, 7);
}
