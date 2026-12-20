// A panel position's seat as the head judge's screen names it wherever a
// position is listed: whether its device is connected (11.10), the position,
// and the seat's name with its judge's. A line of the time graph (11.14) and
// a row of the checklist matrix (11.15) are headed alike, with what the
// position has given so far beside the position.
import type { ComponentChildren } from 'preact';
import { t } from '../../shared/i18n';
import { seatLabel } from '../../shared/ui';
import type { Routine, ViewSeat } from '../../shared/types';

/** Whether the seat's device is connected (11.10). */
export function SeatDot(props: { seat: ViewSeat }) {
  return <i class={`dot ${props.seat.connected ? 'ok' : 'bad'}`} />;
}

/** The seat's name and, where one is given, its judge's. */
export function seatWho(seat: ViewSeat): string {
  return seatLabel(seat) + (seat.judge_name ? ` · ${seat.judge_name}` : '');
}

/** The heading of a position's line or row; its children say what the position has given. */
export function SeatWho(props: { seat: ViewSeat; class: string; children?: ComponentChildren }) {
  return (
    <span class={props.class}>
      <span>
        <SeatDot seat={props.seat} /> <b>{props.seat.position}</b>{' '}
        {props.children}
      </span>
      <small>{seatWho(props.seat)}</small>
    </span>
  );
}

/**
 * Whether a position's judge asks for its input to be reopened (7.11). The
 * view says who asks (`reopen_asks`), and nothing here remembers it.
 */
export function asksReopen(routine: Routine, position: string): boolean {
  return (routine.reopen_asks || []).indexOf(position) >= 0;
}

/**
 * The class of a position's panel, row or line while its judge asks (7.11):
 * the stylesheet frames it in the colour of the asked Reopen's border. It is
 * the one thing beside the button that shows an ask; no notice is raised.
 */
export function askedClass(routine: Routine, position: string): string {
  return asksReopen(routine, position) ? ' asked' : '';
}

/**
 * A position's Reopen (7.5, 8.8), wherever the head judge's screen draws it:
 * a score's panel, a row of the checklist matrix, a line of the time graph.
 * While the position's judge asks for it (7.11) the button pulses, and says
 * so to a pointer and a screen reader; pressed, it is the ordinary reopen,
 * and the pulse stops because the ask is answered.
 */
export function ReopenButton(props: { routine: Routine; position: string; onClick: () => void }) {
  const asked = asksReopen(props.routine, props.position);
  return (
    <button type="button" class={`btn plain small ${asked ? 'asked' : ''}`} onClick={props.onClick} data-testid={'reopen-' + props.position} data-asked={asked ? 'true' : 'false'}
      title={asked ? t('head.reopen.asked') : undefined} aria-label={asked ? `${t('head.reopen')}: ${t('head.reopen.asked')}` : undefined}>
      {t('head.reopen')}
    </button>
  );
}
