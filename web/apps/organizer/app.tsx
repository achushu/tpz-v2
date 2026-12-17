import { useEffect, useState } from 'preact/hooks';
import { language, t } from '../../shared/i18n';
import { useStore } from '../../shared/store';
import { Button, Confirm, ConnectionBadge, LanguageSwitch, NoticeArea } from '../../shared/ui';
import { api, clearError, keepChange, online, state, sync, undoLast } from './org';
import { SetupPage } from './pages/setup';
import { ImportPage } from './pages/import';
import { RosterPage } from './pages/roster';
import { EventsPage } from './pages/events';
import { RingsPage } from './pages/rings';
import { RulesetsPage } from './pages/rulesets';
import { OpsPage } from './pages/ops';
import { DisplayPage } from './pages/display';
import { AuditPage } from './pages/audit';
import { TimingPage } from './pages/timing';
import { ResultsPage } from './pages/results';

const pages: { id: string; label: string }[] = [
  { id: 'setup', label: 'org.nav.setup' }, { id: 'import', label: 'org.nav.import' }, { id: 'roster', label: 'org.nav.roster' },
  { id: 'events', label: 'org.nav.events' }, { id: 'rings', label: 'org.nav.rings' }, { id: 'rulesets', label: 'org.nav.rulesets' },
  { id: 'ops', label: 'org.nav.ops' }, { id: 'display', label: 'org.nav.display' }, { id: 'results', label: 'org.nav.results' }, { id: 'audit', label: 'org.nav.audit' }, { id: 'timing', label: 'org.nav.timing' },
];

export function usePage(): [string, (p: string) => void] {
  const [page, setPage] = useState(location.hash.replace('#', '') || 'setup');
  useEffect(() => {
    const on = () => setPage(location.hash.replace('#', '') || 'setup');
    window.addEventListener('hashchange', on);
    on(); // the address may have changed since the page was drawn, before this listened
    return () => window.removeEventListener('hashchange', on);
  }, []);
  return [page, (p) => { location.hash = p; }];
}

export function App(props: { user: string; onSignOut: () => void }) {
  const s = useStore(state);
  useStore(language);
  const [page] = usePage();
  const live = online();
  const signOut = async () => { await api('POST', '/api/logout'); props.onSignOut(); };
  const open = s.ops && s.manage;
  // A ring whose seats cannot run one of its events' rulesets (4.3) is
  // flagged on the tab where that is fixed.
  const seatsNeeded = !!s.manage && (s.manage.rings || []).some((r) => r.status === 'active' && (r.layouts || []).some((l) => !l.valid));
  return (
    <div class={`org ${live ? '' : 'offline'}`} data-testid="organizer" data-page={page}>
      <header class="org-head">
        <span class="brand">{t('app.title')}</span>
        <nav>
          {pages.map((p) => <a key={p.id} href={'#' + p.id} class={page === p.id ? 'on' : ''} data-testid={'nav-' + p.id}>{t(p.label)}{p.id === 'rings' && seatsNeeded ? <span class="nav-badge" title={t('org.nav.rings.attention')} aria-label={t('org.nav.rings.attention')} data-testid="nav-rings-badge">!</span> : null}</a>)}
        </nav>
        <span class="spacer" />
        {s.undo.length ? <Button onClick={() => void undoLast()} testid="undo" disabled={!live}>{t('org.undo', { what: s.undo[s.undo.length - 1].label })}</Button> : null}
        <ConnectionBadge connection={s.connection} />
        <LanguageSwitch />
        <span class="muted">{props.user}</span>
        <Button onClick={() => void signOut()} testid="sign-out">{t('org.signout')}</Button>
      </header>
      {!live ? <div class="offline-banner" data-testid="offline-banner">{t('org.offline')}</div> : null}
      {s.error ? <div class="error-banner" data-testid="error"><span>{s.error}</span><Button onClick={clearError}>{t('notice.dismiss')}</Button></div> : null}
      <main class="org-main">
        {!open ? <p class="muted">{t('join.opening')}</p> :
          page === 'setup' ? <SetupPage /> :
          page === 'import' ? <ImportPage /> :
          page === 'roster' ? <RosterPage /> :
          page === 'events' ? <EventsPage /> :
          page === 'rings' ? <RingsPage /> :
          page === 'rulesets' ? <RulesetsPage /> :
          page === 'ops' ? <OpsPage /> :
          page === 'display' ? <DisplayPage /> :
          page === 'results' ? <ResultsPage /> :
          page === 'audit' ? <AuditPage /> :
          page === 'timing' ? <TimingPage /> : <SetupPage />}
      </main>
      {s.undoAsks && s.undo.length ? (
        <Confirm title={t('org.undo', { what: s.undo[s.undo.length - 1].label })} text={s.undoAsks} yes={t('head.confirm')} danger testid="undo-confirm"
          onYes={() => void undoLast('confirmed')} onNo={keepChange} />
      ) : null}
      <NoticeArea notices={s.notices} dismiss={(id) => sync().dismiss(id)} />
    </div>
  );
}
