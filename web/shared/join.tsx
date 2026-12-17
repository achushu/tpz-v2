// The home page and the join screen (4.7, 20.12). The address opened with
// nothing after it is the home page: the product's name, the competition's
// name and the connection in its header, and four things to choose from — a
// ring to judge at, a ring's display or the venue board, the results page and
// the admin panel. The last three are links to their own applications; the
// first leads on to the ring's seats (each judge seat named with its panel
// position for the ring's event) and the join code if one is set. The language is chosen with
// the ring and the seat (20.5). A seat code's URL carries ring, seat and code,
// so a scanned device takes its seat with one tap. A backup device taking a
// held seat confirms once here (4.9); the device may also stand by for a ring
// (4.10).
import { useEffect, useState } from 'preact/hooks';
import { t } from './i18n';
import { Button, Confirm, ConnectionBadge, LanguageSwitch } from './ui';
import { usePoll } from './store';
import type { Connection } from '../sync/sync';
import type { JoinInfo, JoinRing, JoinSeat } from './types';
import { connectionInfo, forgetSeat, sync } from './device';
import { rejection } from '../sync/sync';

export function Join(props: { info: JoinInfo | null; connection: Connection; unsent: number; standby?: string | null; onStandby?: (ring: string) => void; ring?: string | null }) {
  const params = new URLSearchParams(location.search);
  // The ring in the address, or the one of the seat this device just left.
  const [ringID, setRing] = useState<string>(params.get('ring') || props.ring || '');
  const [code, setCode] = useState<string>(params.get('code') || '');
  const [pending, setPending] = useState<JoinSeat | null>(null);
  const [error, setError] = useState<string>('');
  const [busy, setBusy] = useState(false);
  const info = props.info;
  // Before there is a competition the server registers no device and so sends no join view; asked
  // directly it says that there is none. The page goes on by itself once there is one.
  const [none, setNone] = useState(false);
  usePoll(async () => {
    if (props.info) return;
    try {
      const r = await fetch('/api/join', { cache: 'no-store' });
      if (r.ok) setNone(!((await r.json()) as JoinInfo).competition);
    } catch { /* the connection's badge says so */ }
  }, 3000);
  const ring: JoinRing | undefined = info ? info.rings.find((r) => r.id === ringID) : undefined;

  const claim = async (seat: JoinSeat, confirm: boolean) => {
    setBusy(true); setError('');
    const payload: Record<string, unknown> = { seat: seat.id };
    if (code) payload.code = code;
    if (confirm) payload.confirm = 'confirmed';
    const a = await sync().command('seat.claim', seat.id, payload);
    setBusy(false);
    if (a.accepted) { history.replaceState(null, '', location.pathname); return; }
    if (a.code === 'needs-confirmation') { setPending(seat); return; }
    setError(rejection(a));
  };

  // One scan, one tap: a seat named in the URL is claimed at once (4.7).
  const seatParam = params.get('seat');
  useEffect(() => {
    if (!info || !seatParam || !ring) return;
    const seat = ring.seats.find((s) => s.id === seatParam);
    if (seat && !busy && !pending && !error) void claim(seat, false);
  }, [info ? 1 : 0, ringID]);

  const rings = info ? info.rings : [];
  return (
    <>
      <header class="home-head" data-testid="home-head">
        <span class="brand" data-testid="home-brand">{t('app.title')}</span>
        <span class="competition" data-testid="home-competition">{info ? info.competition : ''}</span>
        <ConnectionBadge connection={props.connection} unsent={props.unsent} info={connectionInfo} />
      </header>
      <main class="join" data-testid="join" data-stage={ring ? 'seats' : 'home'}>
        {info && props.standby ? <p class="standby-note" data-testid="standby-note">{t('join.standby.now', { ring: ringName(info, props.standby) })}</p> : null}
        {!ring ? (
          <>
            <section class="home-section" data-testid="home-judging">
              <div class="home-section-head">
                <h2>{t('home.judging')}</h2>
                <LanguageSwitch />
              </div>
              <p class="muted">{t('home.judging.text')}</p>
              {rings.length ? (
                <div class="choices">
                  {rings.map((r) => <Button key={r.id} kind="big" onClick={() => setRing(r.id)} testid={'ring-' + r.id}>{r.name}</Button>)}
                </div>
              ) : <p data-testid="home-no-rings">{t(info ? (info.competition ? 'join.no-rings' : 'join.nothing') : none ? 'join.nothing' : 'join.opening')}</p>}
            </section>
            <section class="home-section" data-testid="home-display">
              <div class="home-section-head"><h2>{t('home.display')}</h2></div>
              <p class="muted">{t('home.display.text')}</p>
              {rings.length ? (
                <div class="choices">
                  {rings.map((r) => <a key={r.id} class="btn big" href={'/display/' + encodeURIComponent(r.id)} data-testid={'home-display-' + r.id}>{r.name}</a>)}
                  <a class="btn big venue-link" href="/display/venue" data-testid="home-display-venue">{t('display.venue.board')}</a>
                </div>
              ) : <p>{t(info || none ? 'display.no-rings' : 'join.opening')}</p>}
            </section>
            {/* Always offered: the results page says so itself when results are not public (15.7). */}
            <section class="home-section" data-testid="home-results">
              <div class="home-section-head"><h2>{t('home.results')}</h2></div>
              <p class="muted">{t('home.results.text')}</p>
              <div class="choices">
                <a class="btn big" href="/results" data-testid="home-results-open">{t('results.open_app')}</a>
              </div>
            </section>
            <section class="home-section" data-testid="home-admin">
              <div class="home-section-head"><h2>{t('home.admin')}</h2></div>
              <p class="muted">{t('home.admin.text')}</p>
              <div class="choices">
                <a class="btn big" href="/admin" data-testid="home-admin-open">{t('home.admin.open')}</a>
              </div>
            </section>
          </>
        ) : (
          <section class="home-section" data-testid="join-seats">
            <div class="home-section-head">
              <h2>{ring.name} — {t('join.seat')}</h2>
              <LanguageSwitch />
            </div>
            {info!.join_code_required ? (
              <label class="field">
                <span>{t('join.code')}</span>
                <input type="text" value={code} onInput={(e) => setCode((e.target as HTMLInputElement).value)} inputMode="numeric" data-testid="join-code" />
                <small>{t('join.code.required')}</small>
              </label>
            ) : null}
            {!ring.seats.length ? <p data-testid="join-no-seats">{t('join.no-seats')}</p> : null}
            <div class="choices seats">
              {ring.seats.map((s) => (
                <Button key={s.id} kind="big" disabled={busy} onClick={() => void claim(s, false)} testid={'seat-' + s.id} class={s.held ? 'held' : 'free'}>
                  <span class="seat-label">{s.label}</span>
                  {s.position ? <span class="seat-position" data-testid={'seat-position-' + s.id}>{s.position === 'standby' ? t('shell.standby') : s.position}</span> : null}
                  <small>{s.held ? t('join.held') : t('join.free')}</small>
                </Button>
              ))}
            </div>
            {error ? <p class="error" data-testid="join-error">{t('join.rejected', { reason: error })}</p> : null}
            <div class="join-actions">
              {/* Back is the home page: the other rings, the displays, the results and the admin panel. */}
              <Button onClick={() => { setRing(''); setError(''); }} testid="join-back">{t('join.back')}</Button>
              {props.onStandby && !props.standby ? <Button onClick={() => props.onStandby!(ring.id)} testid="standby">{t('join.standby')}</Button> : null}
            </div>
          </section>
        )}
        {pending ? (
          <Confirm text={t('join.confirm.takeover', { seat: pending.label })} yes={t('join.confirm.yes')} no={t('join.confirm.no')} danger
            onYes={() => { const s = pending; setPending(null); void claim(s, true); }} onNo={() => setPending(null)} testid="takeover" />
        ) : null}
      </main>
    </>
  );
}

/**
 * The screen of a device whose seat another device took (4.9, 20.8): it says
 * so, and its one button forgets the seat and opens the join screen at `home`.
 */
export function Replaced(props: { home: string }) {
  return (
    <div class="blocking" data-testid="replaced">
      <h1>{t('shell.replaced')}</h1>
      <p>{t('shell.replaced.text')}</p>
      <Button kind="primary" onClick={() => { forgetSeat(); location.replace(props.home); }}>{t('shell.rejoin')}</Button>
    </div>
  );
}

function ringName(info: JoinInfo, id: string): string {
  const r = info.rings.find((x) => x.id === id);
  return r ? r.name : id;
}
