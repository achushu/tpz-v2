// A panel position's seat as the head judge's screen names it wherever a
// position is listed: whether its device is connected (11.10), the position,
// and the seat's name with its judge's. A line of the time graph (11.14) and
// a row of the checklist matrix (11.15) are headed alike, with what the
// position has given so far beside the position.
import type { ComponentChildren } from 'preact';
import { seatLabel } from '../../shared/ui';
import type { ViewSeat } from '../../shared/types';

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
