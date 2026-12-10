// The judge and timekeeper shell (task 28): the always-visible header with
// ring, seat, panel position, event and competitor (20.3); panel position
// changes with no action (4.4); standing by; nothing to do for this event
// (8.7); the replaced screen (4.9, 20.8); notices and the one-tap Ready
// answer (19.13); wake lock where offered (20.7); the page back at its top
// when the competitor on the floor changes. A device with no seat shows the
// home page (20.12), where a ring to judge at, a display or the admin panel
// is chosen and the language is set; a seated device shows the connection
// (with the device id and last ping on hover) and Leave, which frees the seat
// to choose another.
import { useEffect } from 'preact/hooks';
import { language, t } from '../../shared/i18n';
import { connectionInfo, forgetSeat, state, sync } from '../../shared/device';
import { useStore } from '../../shared/store';
import { Join } from '../../shared/join';
import { Button, ConnectionBadge, Identify, NoticeArea, floorClass, floorLabel, useScrollTop } from '../../shared/ui';
import { LeaveButton } from '../../shared/leave';
import { TimerPanel } from '../../shared/timer';
import type { RingView, Routine } from '../../shared/types';
import { ScoreEntry } from './score';
import { TimedMarks } from './marks';
import { ChecklistView } from './checklist';

export function App() {
  const s = useStore(state);
  useStore(language);
  const me = s.me;
  const seat = me && me.seat;

  // The head judge seat belongs to the head judge application.
  useEffect(() => {
    if (seat && seat.kind === 'head' && location.pathname !== '/head') location.replace('/head');
  }, [seat && seat.kind]);

  // A new competitor on the floor starts at the top of the page.
  useScrollTop(s.ring && s.ring.current ? s.ring.current.map((r) => r.entry).join(' ') : '');

  const dismiss = (id: string) => sync().dismiss(id);
  const answerReady = () => sync().sendNotice('ready');

  if (s.connection === 'replaced' || (me && me.replaced && !seat)) {
    return (
      <div class="blocking" data-testid="replaced">
        <h1>{t('shell.replaced')}</h1>
        <p>{t('shell.replaced.text')}</p>
        <Button kind="primary" onClick={() => { forgetSeat(); location.replace('/'); }}>{t('shell.rejoin')}</Button>
      </div>
    );
  }
  if (!seat) {
    // No seat: the home page, or the "no longer seated" screen for a
    // device that remembers one (released or moved away by the organizer).
    if (me && s.rememberedSeat && !me.standby && s.connection !== 'connecting') {
      return (
        <div class="blocking" data-testid="released">
          <h1>{t('shell.released')}</h1>
          <Button kind="primary" onClick={() => { forgetSeat(); }}>{t('shell.rejoin')}</Button>
        </div>
      );
    }
    return (
      <div class="shell">
        <Join info={s.join} connection={s.connection} unsent={s.unsent} standby={me ? me.standby : null} onStandby={standby} ring={s.leftRing} />
        <NoticeArea notices={s.notices} dismiss={dismiss} />
      </div>
    );
  }
  const ring = s.ring;
  return (
    <div class={`shell ${seat.kind}`} data-testid="shell" data-seat={seat.id}>
      <Header ring={ring} ringName={me!.ring_name || seat.ring} seatLabel={seatLabel(seat)} highlight={s.highlight} connection={s.connection} unsent={s.unsent} />
      <main>{ring ? <Body ring={ring} /> : <p class="muted">{t('join.opening')}</p>}</main>
      <NoticeArea notices={s.notices} dismiss={dismiss} answerReady={answerReady} />
      <Identify label={me!.label || ''} notices={s.notices} dismiss={dismiss} />
    </div>
  );
}

/** Stands by for the ring whose seats the device is looking at (4.10). */
function standby(ring: string): void {
  const me = state.get().me;
  void sync().command('device.standby', me ? me.device : '', { ring });
}

export function seatLabel(seat: { kind: string; number?: number }): string {
  if (seat.kind === 'head') return 'Head judge';
  if (seat.kind === 'timekeeper') return 'Timekeeper';
  return 'Judge ' + (seat.number || '');
}

function Header(props: { ring: RingView | null; ringName: string; seatLabel: string; highlight: string | null; connection: 'connecting' | 'connected' | 'not-ready' | 'offline' | 'replaced'; unsent: number }) {
  const r = props.ring;
  const current = (r && r.current) || [];
  const position = r ? (r.position === 'standby' ? t('shell.standby') : r.position || '') : '';
  const names = current.map((x) => x.competitor.name + (x.floor ? ` (${floorLabel(x.floor)})` : '')).join(' · ');
  return (
    <header>
      <div><span class="k">{t('shell.ring')}</span><span class="v" data-testid="hdr-ring">{props.ringName}</span></div>
      <div><span class="k">{t('shell.seat')}</span><span class="v" data-testid="hdr-seat">{props.seatLabel}</span></div>
      {r && r.seat && r.seat.kind === 'judge' ? (
        <div class={`position ${props.highlight ? 'highlight' : ''}`}><span class="k">{t('shell.position')}</span><span class="v" data-testid="hdr-position">{position}</span></div>
      ) : null}
      <div><span class="k">{t('shell.event')}</span><span class="v" data-testid="hdr-event">{current[0] ? current[0].event.name : '—'}</span></div>
      <div class="competitor"><span class="k">{t('shell.competitor')}</span><span class="v" data-testid="hdr-competitor">{names || '—'}</span></div>
      <span class="spacer" />
      <ConnectionBadge connection={props.connection} unsent={props.unsent} info={connectionInfo} />
      <LeaveButton seat={props.seatLabel} />
    </header>
  );
}

function Body(props: { ring: RingView }) {
  const r = props.ring;
  const current = r.current || [];
  if (r.status === 'paused') return <p class="muted" data-testid="paused">{t('shell.paused')}</p>;
  if (!current.length) {
    return <div class="centered" data-testid="no-event"><h2>{t('shell.no-event')}</h2><p class="muted">{t('shell.no-event.text')}</p></div>;
  }
  if (r.seat && r.seat.kind === 'timekeeper') {
    return (
      <div class="timekeeper" data-testid="timekeeper">
        {current.length > 1 ? <Routines routines={current} render={() => null} /> : null}
        <TimerPanel routines={current} sync={sync()} limits={r.time_limits} big />
      </div>
    );
  }
  if (r.position === 'standby' || !r.position) {
    return <div class="centered" data-testid="standby"><h2>{t('shell.standby')}</h2><p class="muted">{t('shell.standby.text')}</p></div>;
  }
  if (!r.panel) {
    return <div class="centered" data-testid="nothing"><h2>{t('shell.nothing')}</h2><p class="muted">{t('shell.nothing.text', { event: current[0].event.name })}</p></div>;
  }
  const panel = r.panel;
  return (
    <Routines routines={current} render={(routine) => {
      if (panel.input === 'score') return <ScoreEntry routine={routine} panel={panel} position={r.position!} comparison={r.last_published} />;
      if (panel.input === 'timed-marks') return <TimedMarks routine={routine} panel={panel} position={r.position!} />;
      if (panel.input === 'checklist') return <ChecklistView routine={routine} panel={panel} position={r.position!} />;
      return <p>{panel.input}</p>;
    }} />
  );
}

/**
 * One routine, or a pair laid out as the judges see the floor: Front nearer
 * (23.5). A card names its competitor only in a pair, where it tells the two
 * apart; alone, the header already does (20.3) and the card keeps only the
 * routine's state once it is published or under review (12.2).
 */
export function Routines(props: { routines: Routine[]; render: (r: Routine) => preact.ComponentChildren }) {
  const pair = props.routines.length > 1;
  const ordered = pair ? [...props.routines].sort((a, b) => (a.floor === 'back' ? -1 : 1) - (b.floor === 'back' ? -1 : 1)) : props.routines;
  return (
    <div class={`routines ${pair ? 'pair' : ''}`}>
      {ordered.map((r) => {
        const state = r.state === 'published' ? <span class="state published" data-testid="routine-state">{t('shell.published')}</span>
          : r.review ? <span class="state review" data-testid="routine-state">{t('shell.review')}</span> : null;
        return (
          <section class={`routine ${floorClass(r)}`} key={r.entry} data-testid={'routine-' + r.entry} data-floor={r.floor || ''}>
            {pair ? (
              <div class="who" data-testid="who">
                {r.floor ? <span class="floor-tag">{floorLabel(r.floor)}</span> : null}
                <span class="name">{r.competitor.name}</span>
                {r.competitor.bib ? <span class="muted">#{r.competitor.bib}</span> : null}
                {r.competitor.team ? <span class="muted">{r.competitor.team}</span> : null}
                {state}
              </div>
            ) : state}
            {props.render(r)}
          </section>
        );
      })}
    </div>
  );
}
