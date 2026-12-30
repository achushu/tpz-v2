import { useEffect, useRef, useState } from 'preact/hooks';
import { language, t, textOr } from '../../shared/i18n';
import { useStore } from '../../shared/store';
import { Button, Confirm, ConnectionBadge, LanguageSwitch, Modal, NoticeArea } from '../../shared/ui';
import { keepPlace } from './address';
import { api, clearError, command, dismissNote, keepChange, leave, leaving, notes, online, openAlerts, pendingTies, state, sync, undoLast, unsaved } from './org';
import type { Undo } from './org';
import { announceReadiness } from './readiness';
import { SetupPage } from './pages/setup';
import { RosterPage } from './pages/roster';
import { EventsPage } from './pages/events';
import { RingsPage } from './pages/rings';
import { OpsPage } from './pages/ops';
import { AuditPage } from './pages/audit';
import { TimingPage } from './pages/timing';
import { ResultsPage } from './pages/results';
import { SettingsPage } from './pages/settings';
import { GuidesPage } from './pages/guides';
import { AboutPage } from './pages/about';

// The pages by what the organizer is doing: preparing the competition,
// running the day, reading its results, and last the settings of the competition
// and the server, the guides and what the program is. Every page is one click
// away whatever page is open. The last group needs no heading. The import and
// the rulesets are parts of the competition's page, `setup`: `#import` and
// `#rulesets` open that page at them. What follows a page's name in the address
// (`#settings/backups`, `#events/<event key>`, `#guides/<guide>/<place>`) is the
// page's own to read (20.14).
const groups: { id: string; label?: string; pages: string[] }[] = [
  { id: 'prepare', label: 'org.nav.group.prepare', pages: ['setup', 'roster', 'events', 'rings'] },
  { id: 'run', label: 'org.nav.group.run', pages: ['ops', 'timing'] },
  { id: 'results', label: 'org.nav.group.results', pages: ['results', 'audit'] },
  { id: 'settings', pages: ['settings', 'guides', 'about'] },
];

/**
 * The page the application opens on when the address names none: where the
 * work is at the competition's status. Before judging it is the
 * competition's own page, while it runs or is paused the operations view,
 * and once it is finished the results.
 */
export function openingPage(status: string): string {
  return status === 'running' || status === 'paused' ? 'ops' : status === 'finished' ? 'results' : 'setup';
}

/** The browser tab the guides open in beside an unsaved card. */
const guidesTab = 'tpz-guides';

/** The page an address names ('' when it names none) and what follows it: the page's name ends at the first stroke, and a record's identifier after it may hold more. */
function parse(address: string): { page: string; part: string } {
  const cut = address.indexOf('/');
  const first = cut < 0 ? address : address.slice(0, cut);
  if (first === 'rulesets' || first === 'import') return { page: 'setup', part: first };
  return { page: first, part: cut < 0 ? '' : address.slice(cut + 1) };
}

/** The cards an address takes off the page drawn, null for all of them: those of another page or tab go, and an event's when another event is named. */
function cardsGone(from: { page: string; part: string }, to: { page: string; part: string }): string[] | null {
  if (from.page !== to.page) return null;
  if (to.page === 'results' || to.page === 'ops') return from.part === to.part ? [] : null;
  if (to.page !== 'events') return [];
  const m = state.get().manage;
  const named = ((m && m.events) || []).find((e) => e.key === to.part);
  return named ? Object.keys(unsaved.get()).filter((id) => id.startsWith('event:') && id !== 'event:' + named.id) : [];
}

/** The cards of the records an undo would remove, a ring's on *Seats & layouts* among them: one retired keeps its card while it is unsaved, one removed cannot. */
function cardsRemoved(undo: Undo): string[] {
  return undo.steps.filter((x) => x.or).flatMap(({ kind, target }) => { const card = kind.replace('.delete', ':') + target; return [card, card.replace('ring:', 'ring-seats:')]; });
}

/** The number this entry of the browser's history was given, or null for one not seen before. */
function entryNumber(): number | null {
  const s = history.state as { entry?: number } | null;
  return s && typeof s.entry === 'number' ? s.entry : null;
}

/**
 * The address the page is drawn from, and the number of its entry in the
 * browser's history. A change of address is told of only once it has happened,
 * and the browser does not say whether a link, Back or a typed address made it.
 * So where it would take unsaved cards away (20.19) the page stays as it is
 * drawn and the organizer is asked, and to stay is to step back to the entry of
 * the history that was drawn. The entries are numbered for this: one without a
 * number is new and follows the last seen. A page a new entry leads to opens at
 * its top, before it brings the part named into view; Back and Forward are left
 * to the browser, and to the guides.
 * `opening` is the page drawn when an address names none.
 */
function usePage(opening: () => string): { address: string; entry: number } {
  const [at, setAt] = useState(() => ({ address: location.hash.replace('#', ''), entry: entryNumber() || 0 }));
  const drawn = useRef(at);
  useEffect(() => {
    let seen = drawn.current.entry;
    // A tab opened from this one starts with a copy of what it keeps, and with a history of its own.
    if (entryNumber() === null) { keepPlace(seen, null); history.replaceState({ entry: seen }, ''); }
    const named = (a: string) => { const p = parse(a); return { ...p, page: p.page || opening() }; };
    const on = () => {
      const to = location.hash.replace('#', '');
      let entry = entryNumber();
      const fresh = entry === null;
      if (entry === null) { entry = seen + 1; keepPlace(entry, null); history.replaceState({ entry }, ''); }
      seen = entry;
      const now = entry;
      const draw = () => {
        if (fresh && named(to).page !== named(drawn.current.address).page) window.scrollTo(0, 0);
        drawn.current = { address: to, entry: now };
        setAt(drawn.current);
      };
      if (now === drawn.current.entry && to === drawn.current.address) { leaving.set(null); return; }
      leave(cardsGone(named(drawn.current.address), named(to)), draw, () => history.go(drawn.current.entry - now));
    };
    window.addEventListener('hashchange', on);
    on(); // the address may have changed since the page was drawn, before this listened
    return () => window.removeEventListener('hashchange', on);
  }, []);
  return at;
}

export function App(props: { user: string; onSignOut: () => void }) {
  const s = useStore(state);
  useStore(language);
  const live = online();
  const signOut = () => leave(null, () => void api('POST', '/api/logout').then(props.onSignOut));
  const open = s.ops && s.manage;
  const comp = s.manage ? s.manage.competition : null;
  // Chosen once, when the views arrive: a status changed afterwards (Pause in
  // the header) does not take the organizer off the page they are on.
  const opening = useRef('');
  if (open && !opening.current) opening.current = openingPage(comp ? comp.status : '');
  const at = usePage(() => opening.current || 'setup');
  const named = parse(at.address);
  const part = named.part;
  const page = named.page || opening.current || 'setup';
  // What waits for the organizer is flagged on the tab where it is dealt
  // with (20.15): a ring whose seats cannot run one of its events' rulesets
  // (4.3), the alerts that are open (19.5), the ties left to resolve (15.2,
  // 24.4).
  const seatsNeeded = !!s.manage && (s.manage.rings || []).some((r) => r.status === 'active' && (r.layouts || []).some((l) => !l.valid));
  const badges: Record<string, { text: string; title: string } | undefined> = {
    rings: seatsNeeded ? { text: '!', title: t('org.nav.rings.attention') } : undefined,
    ops: badge(openAlerts(s.ops), 'org.nav.ops.attention'),
    results: badge(pendingTies(s.results).total, 'org.nav.results.attention'),
  };
  // While a card is unsaved the guides open in a tab of their own (20.19),
  // always the same one, and the card stays. A new tab could not load without
  // the server, and that tab itself has no other to open them in.
  const apart = Object.keys(useStore(unsaved)).length > 0 && live && window.name !== guidesTab;
  return (
    <div class={`org ${live ? '' : 'offline'}`} data-testid="organizer" data-page={page}>
      <header class="org-head">
        <div class="org-bar">
          {/* The product's name leads back to the home page (20.12), as it stands at the left of that page's header. */}
          <a class="brand" href="/" onClick={leaveFor} data-testid="brand">{t('app.title')}</a>
          {comp ? <span class="competition" data-testid="org-competition">{comp.name}</span> : null}
          {comp ? <StatusControls status={comp.status} live={live} /> : null}
          <span class="spacer" />
          {s.undo.length ? <Button onClick={() => leave(cardsRemoved(s.undo[s.undo.length - 1]), () => void undoLast())} testid="undo" disabled={!live}>{t('org.undo', { what: s.undo[s.undo.length - 1].label })}</Button> : null}
          <ConnectionBadge connection={s.connection} />
          <LanguageSwitch />
          <span class="muted">{props.user}</span>
          <Button onClick={signOut} testid="sign-out">{t('org.signout')}</Button>
        </div>
        <nav>
          {groups.map((g) => (
            <div class="nav-group" key={g.id} data-testid={'nav-group-' + g.id}>
              <span class="nav-group-name">{g.label ? t(g.label) : '\u00a0'}</span>
              <div class="nav-links">
                {g.pages.map((p) => { const b = badges[p]; const tab = apart && p === 'guides'; return <a key={p} href={'#' + p} target={tab ? guidesTab : undefined} class={page === p ? 'on' : ''} data-testid={'nav-' + p}>{t('org.nav.' + p)}{tab ? <span role="img" title={t('org.nav.guides.tab')} aria-label={t('org.nav.guides.tab')} data-testid="nav-guides-tab"> ↗</span> : null}{b ? <span class="nav-badge" title={b.title} aria-label={b.title} data-testid={'nav-' + p + '-badge'}>{b.text}</span> : null}</a>; })}
              </div>
            </div>
          ))}
        </nav>
      </header>
      {!live ? <div class="offline-banner" data-testid="offline-banner">{t('org.offline')}</div> : null}
      {s.error ? <div class="error-banner" data-testid="error"><span>{s.error}</span><Button onClick={clearError}>{t('notice.dismiss')}</Button></div> : null}
      <main class="org-main">
        {!open ? <p class="muted">{t('join.opening')}</p> :
          !comp && (page === 'roster' || page === 'events' || page === 'rings') ? <p data-testid="no-competition"><a href="#import">{t('org.none')}</a></p> :
          page === 'setup' ? <SetupPage part={part} /> :
          page === 'roster' ? <RosterPage /> :
          page === 'events' ? <EventsPage part={part} /> :
          page === 'rings' ? <RingsPage part={part} /> :
          page === 'ops' ? <OpsPage tab={part} /> :
          page === 'results' ? <ResultsPage tab={part} /> :
          page === 'audit' ? <AuditPage part={part} /> :
          page === 'timing' ? <TimingPage /> :
          page === 'settings' ? <SettingsPage part={part} /> :
          page === 'guides' ? <GuidesPage part={part} entry={at.entry} /> :
          page === 'about' ? <AboutPage /> : <SetupPage />}
      </main>
      {s.undoAsks && s.undo.length ? (
        <Confirm title={t('org.undo', { what: s.undo[s.undo.length - 1].label })} text={s.undoAsks.text} yes={t('head.confirm')} danger testid="undo-confirm"
          onYes={() => void undoLast(s.undoAsks!.agreed)} onNo={keepChange} />
      ) : null}
      <LeaveDialog />
      <div class="org-notes">
        <Notes />
        <NoticeArea notices={s.notices} dismiss={(id) => sync().dismiss(id)} />
      </div>
    </div>
  );
}

/** A press on a link out of the application, held back while a card is unsaved (20.19); one that opens a tab of its own is not. */
function leaveFor(ev: MouseEvent & { currentTarget: HTMLAnchorElement }): void {
  if (ev.ctrlKey || ev.metaKey || ev.shiftKey || ev.altKey) return;
  const { href } = ev.currentTarget;
  ev.preventDefault();
  leave(null, () => { location.href = href; });
}

/** The question before unsaved cards go (20.19), naming them. Every way out of the dialog but its one button stays. */
function LeaveDialog() {
  const asked = useStore(leaving);
  if (!asked) return null;
  return (
    <Modal onClose={asked.stay} testid="leave-dialog">
      <h2>{t('org.leave.title')}</h2>
      <ul data-testid="leave-cards">{asked.titles.map((x, i) => <li key={i}>{x}</li>)}</ul>
      <div class="actions">
        <Button onClick={asked.leave} testid="leave-go">{t('org.leave.go')}</Button>
        <Button kind="primary" onClick={asked.stay} testid="leave-stay">{t('org.leave.stay')}</Button>
      </div>
    </Modal>
  );
}

/** What the application says of the cards (20.19) and of the readiness check (19.12), in the look of the notices it stands above. */
function Notes() {
  const list = useStore(notes);
  return (
    <div class={list.length ? 'notices' : ''} aria-live="polite" data-testid="notes">
      {list.map((n) => (
        <div class={'notice ' + n.severity} key={n.id} data-testid={'note-' + n.id}>
          <span class="text">{n.text}</span>
          {n.link ? <a href={n.link.href} data-testid="note-link">{n.link.text}</a> : null}
          <Button onClick={() => dismissNote(n.id)} testid="note-dismiss">{t('notice.dismiss')}</Button>
        </div>
      ))}
    </div>
  );
}

/** A tab's badge for a count, none for nothing. */
function badge(n: number, title: string): { text: string; title: string } | undefined {
  return n ? { text: String(n), title: t(title, { n }) } : undefined;
}

/**
 * The competition's status and the commands that change it (19.10), in the
 * header so that they are at hand on every page and stand in one place.
 * Pausing and resuming are undone by each other; finishing asks first. When
 * judging starts or goes on, what the readiness check does not pass is said
 * (19.12), for as long as the competition runs.
 */
function StatusControls(props: { status: string; live: boolean }) {
  const [finishing, setFinishing] = useState(false);
  const set = async (status: string) => {
    const a = await command('competition.status', 'competition', { status });
    if (a.accepted && status === 'running') void announceReadiness();
  };
  const status = props.status;
  // Not dismissed for `running`: the view that says so can come after the notice.
  useEffect(() => { if (status !== 'running') dismissNote('readiness'); }, [status]);
  return (
    <span class="org-status" data-status={status}>
      <span class="status-name" data-testid="comp-status">{textOr('org.status.name.' + status, status)}</span>
      {status !== 'running' ? <Button disabled={!props.live} onClick={() => void set('running')} testid="status-running">{t(status === 'setup' ? 'org.status.start' : 'org.setup.resume')}</Button> : null}
      {status === 'running' ? <Button disabled={!props.live} onClick={() => void set('paused')} testid="status-paused">{t('org.setup.pause')}</Button> : null}
      {status !== 'finished' && status !== 'setup' ? <Button disabled={!props.live} onClick={() => setFinishing(true)} testid="status-finished">{t('org.setup.finish')}</Button> : null}
      {finishing ? (
        <Confirm title={t('org.status.finish.title')} text={t('org.status.finish.text')} yes={t('org.setup.finish')} testid="finish-confirm"
          onYes={() => { setFinishing(false); void set('finished'); }} onNo={() => setFinishing(false)} />
      ) : null}
    </span>
  );
}
