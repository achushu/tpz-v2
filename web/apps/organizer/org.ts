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
import type { CompetitorRecord, GuideGroup, ManageView, OpsView } from '../../shared/orgtypes';
import type { ResultsView } from '../../shared/results';
import { appVersion, bearer, download as downloadFile, sessionToken, setSessionToken, storageKey, wsURL } from '../../shared/net';

/** One command of an undo. `or` is sent in its place when the server answers that the record it would remove is used. */
export interface Step { kind: string; target: string; payload: Record<string, unknown>; or?: Step }

/** What takes a change back (13.9): its compensating commands, in the order they are sent. */
export interface Undo { label: string; steps: Step[] }

export interface OrgState {
  connection: Connection;
  user: string;
  ops: OpsView | null;
  manage: ManageView | null;
  results: ResultsView | null;
  notices: NoticeItem[];
  undo: Undo[];
  /** Why the last undo needs a confirmation, while it waits for one, and the fields confirmed once it is given. */
  undoAsks: { text: string; agreed: string[] } | null;
  /** Last error from a command, shown in the page; a card not saved has its own notice. */
  error: string;
}

export const state = new Store<OrgState>({ connection: 'connecting', user: '', ops: null, manage: null, results: null, notices: [], undo: [], undoAsks: null, error: '' });

/** The guides (20.13), or that the last try to fetch them failed; null before the first has ended. */
export const guides = new Store<GuideGroup[] | 'failed' | null>(null);

/** Fetches the guides at the first connection that gives them, before their page is opened: it is read while the server is away too. */
async function loadGuides(): Promise<void> {
  if (Array.isArray(guides.get())) return;
  const r = await api<GuideGroup[]>('GET', '/guides.json');
  // One given up late takes nothing away from what a later one brought.
  if (r.ok) guides.set(r.data);
  else if (!Array.isArray(guides.get())) guides.set('failed');
}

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
      if (c === 'connected') void loadGuides();
    },
    onNotices: (items) => state.update((s) => ({ ...s, notices: items })),
    reload,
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
  if (r.status === 401) { setToken(''); reload(); }
}

// ---- the cards of the pages, and what is not saved in them (20.19) ----

/** The cards that hold unsaved changes, by their identifier, each with the name the organizer knows it by. */
export const unsaved = new Store<Record<string, { title: string; discard: () => void }>>({});

/** The question asked before unsaved cards go, while it is open: their names, and what each answer does. */
export const leaving = new Store<{ titles: string[]; leave: () => void; stay: () => void } | null>(null);

/**
 * Goes on with `go`, which takes these cards off the page (null for every
 * card), once the organizer has agreed to lose what is not saved in them.
 * `stay` is for what has to be put back when they do not.
 */
export function leave(cards: string[] | null, go: () => void, stay?: () => void): void {
  const held = unsaved.get();
  const lost = Object.keys(held).filter((id) => !cards || cards.includes(id));
  if (!lost.length) { leaving.set(null); go(); return; }
  leaving.set({
    titles: lost.map((id) => held[id].title),
    leave: () => { leaving.set(null); discardCards(lost); go(); },
    stay: () => { leaving.set(null); if (stay) stay(); },
  });
}

/** Puts back what the server holds in these cards. */
export function discardCards(ids: string[]): void {
  const held = unsaved.get();
  ids.forEach((id) => { if (held[id]) held[id].discard(); });
}

let reloading = false;

/** Loads the page again by the application's own doing, which asks nothing about unsaved cards. */
export function reload(): void { reloading = true; location.reload(); }

// Closing the tab or going to another site: the browser's own warning is all there can be.
window.addEventListener('beforeunload', (e) => {
  if (reloading || !Object.keys(unsaved.get()).length) return;
  e.preventDefault();
  e.returnValue = '';
});

/** A notification of the application's own at the bottom of the screen: a save made, a save not made, a field changed elsewhere, what the readiness check found. `link` leads to the page where it is dealt with. */
export interface Note { id: string; severity: 'info' | 'warning'; text: string; link?: { href: string; text: string } }

export const notes = new Store<Note[]>([]);

export function notify(n: Note): void { notes.update((l) => l.filter((x) => x.id !== n.id).concat(n)); }

export function dismissNote(id: string): void { if (notes.get().some((x) => x.id === id)) notes.update((l) => l.filter((x) => x.id !== id)); }

let savedTimer = 0;

/** Says for three seconds that a card was saved. */
export function notifySaved(): void {
  notify({ id: 'saved', severity: 'info', text: t('org.card.saved') });
  window.clearTimeout(savedTimer);
  savedTimer = window.setTimeout(() => dismissNote('saved'), 3000);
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
 * with it. A rejection is returned and no more, for a card's save, which shows
 * it at the card (20.19).
 */
export async function send(kind: string, target: string, payload: unknown, undo?: Undo): Promise<Answer> {
  if (!online()) return { id: '', accepted: false, code: 'offline', message: 'Offline: the admin application does not queue changes.' };
  const a = await sync().command(kind, target, payload);
  if (a.accepted && undo) offerUndo(undo);
  return a;
}

/** Sends a command as `send` does, and shows a rejection as the page's error. */
export async function command(kind: string, target: string, payload: unknown, undo?: Undo): Promise<Answer> {
  const before = state.get().error;
  return shown(await send(kind, target, payload, undo), before);
}

/** Shows what became of a command: a rejection as the page's error, which was `before` when it was sent. */
function shown(a: Answer, before: string): Answer {
  // An error raised since this was sent belongs to something later, and stays.
  if (a.accepted) state.update((s) => ({ ...s, error: s.error === before ? '' : s.error }));
  else if (a.code !== 'needs-confirmation') showError(rejection(a));
  return a;
}

/** Offers the undo of a change that took more than one command, or whose undo names what the server answered. */
export function offerUndo(undo: Undo): void { state.update((s) => ({ ...s, undo: s.undo.concat(undo).slice(-20) })); }

/**
 * Creates a record and returns its identifier, which the server assigns, or ''
 * when it was refused. With `undo` as its label the record can be taken back.
 */
export async function create(kind: string, payload: Record<string, unknown>, undo?: string): Promise<string> {
  const a = await command(kind, '', payload);
  const id = a.accepted && a.details ? (a.details as { target?: string }).target || '' : '';
  if (id && undo) offerUndo({ label: undo, steps: [takeBack(kind.replace('.create', '') as Added, id)] });
  return id;
}

type Added = 'ring' | 'event' | 'competitor' | 'entry';

/** The step that takes an added record back (13.9): it is removed, or, used since, an entry is withdrawn and anything else retired. */
export function takeBack(record: Added, id: string): Step {
  return { kind: record + '.delete', target: id, payload: { id },
    or: { kind: record + '.update', target: id, payload: { id, status: record === 'entry' ? 'withdrawn' : 'retired' } } };
}

/** Sets settings of the competition, from the card they are edited in. */
export function saveSettings(patch: Record<string, unknown>, undo?: Undo): Promise<Answer> {
  return send('competition.update', 'competition', { settings: patch }, undo);
}

/**
 * Takes the latest change back (13.9). A command that needs a confirmation, as
 * undoing a move of a published entry does (13.4, 13.6), is asked about, and
 * what is left of the undo stays the latest; `agreed` names the questions the
 * organizer said yes to, by the field each is about, so that one of many like
 * commands is asked about once. What to do with a routine's inputs (3.6) has no
 * yes, and an undo discards none: it is refused. A record that turns out to be
 * used is not removed but retired or withdrawn, and that refusal is not shown.
 */
export async function undoLast(agreed: string[] = []): Promise<void> {
  const u = state.get().undo[state.get().undo.length - 1];
  if (!u) return;
  state.update((s) => ({ ...s, undo: s.undo.slice(0, -1), undoAsks: null }));
  for (const [n, first] of u.steps.entries()) {
    const before = state.get().error;
    let step = first;
    let a = await send(step.kind, step.target, step.payload);
    if (a.code === 'in-use' && step.or) { step = step.or; a = await command(step.kind, step.target, step.payload); } else shown(a, before);
    const about = a.field || '';
    if (a.code === 'needs-confirmation' && agreed.includes(about)) a = await command(step.kind, step.target, { ...step.payload, confirm: 'confirmed' });
    if (a.accepted) continue;
    const asks = a.code === 'needs-confirmation' && about !== 'ruleset' ? { text: a.message || u.label, agreed: agreed.concat(about) } : null;
    if (asks || a.code === 'offline') state.update((s) => ({ ...s, undo: s.undo.concat({ ...u, steps: u.steps.slice(n) }), undoAsks: asks }));
    else showError(rejection(a));
    return;
  }
}

/** The organizer left the last change as it is: the undo stays available. */
export function keepChange(): void { state.update((s) => ({ ...s, undoAsks: null })); }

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

/** A download of an organizer endpoint, with the token sent as a header, under the server's name for it unless given one. */
export function download(path: string, filename?: string): Promise<void> {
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

/** A device's label as the organizer's pages name it, or its identifier when it has none. */
export function deviceLabel(id: string): string {
  const m = state.get().manage;
  const d = ((m && m.devices) || []).find((x) => x.id === id);
  return d ? d.label : id;
}

/** How long ago a time was, in the unit that fits: seconds, minutes or hours. */
export function ago(iso: string): string {
  const d = (Date.now() - new Date(iso).getTime()) / 1000;
  if (!isFinite(d) || d < 0) return '';
  if (d < 90) return Math.round(d) + ' s';
  if (d < 5400) return Math.round(d / 60) + ' min';
  return (d / 3600).toFixed(1) + ' h';
}

/** The alerts that are open (19.5), as the header's badge and the operations view count them. */
export function openAlerts(ops: OpsView | null): number {
  return ((ops && ops.alerts) || []).filter((a) => !a.cleared).length;
}

/** The ties left to the organizer (15.2, 24.4): of the events, of the all-around groups, and together. */
export function pendingTies(results: ResultsView | null): { events: number; allAround: number; total: number } {
  const events = ((results && results.events) || []).filter((e) => e && e.pending_tie).length;
  const allAround = ((results && results.all_around && results.all_around.groups) || []).filter((g) => g.pending_tie).length;
  return { events, allAround, total: events + allAround };
}

/**
 * The key of a new entry: its event's and its competitor's, as in a
 * competition file. One already used, by an entry since moved elsewhere, is
 * left to the server to replace, and so is that of a competitor just added
 * whose key the server made.
 */
export function entryKey(event: { key: string }, competitor: { key: string }): string {
  if (!competitor.key) return '';
  const key = event.key + '/' + competitor.key;
  const m = state.get().manage;
  return ((m && m.events) || []).some((o) => (o.entries || []).some((x) => x.key === key)) ? '' : key;
}

/**
 * The key of a new record, made from its name. One already used, by a retired
 * record too, is left to the server to replace.
 */
export function newKey(among: 'rings' | 'events' | 'competitors', name: string): string {
  const key = slug(name);
  const m = state.get().manage;
  return ((m && m[among]) || [] as { key: string }[]).some((x) => x.key === key) ? '' : key;
}

/** Enters a competitor in an event, last in its order (13.1). */
export function enter(event: { id: string; key: string }, competitor: CompetitorRecord): Promise<string> {
  return create('entry.create', { key: entryKey(event, competitor), event: event.id, competitor: competitor.id }, t('org.undo.enter', { name: competitor.name }));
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
