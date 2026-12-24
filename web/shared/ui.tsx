// Shared pieces of every application: the always-visible header (20.3), the
// connection indicator (16.4), the notice area (design §6.7, 20.8), the
// single-step confirmation dialog (20.4), the keypad (7.9) and the language
// switch (20.5).
import type { ComponentChildren } from 'preact';
import { useEffect, useLayoutEffect, useRef, useState } from 'preact/hooks';
import type { Connection, NoticeItem, Ping } from '../sync/sync';
import { language, languages, loadLanguage, t } from './i18n';
import { Store, useStore, useTick } from './store';
import { formatDuration } from './time';
import type { Range, Routine } from './types';

export function Button(props: { onClick?: () => void; kind?: 'primary' | 'danger' | 'plain' | 'big'; disabled?: boolean; children: ComponentChildren; testid?: string; class?: string;
  /** -1 leaves the button out of the Tab order, where Tab goes from one box to the next (8.12). */
  tabIndex?: number; title?: string }) {
  return (
    <button type="button" class={`btn ${props.kind || 'plain'} ${props.class || ''}`} disabled={props.disabled} onClick={props.onClick} data-testid={props.testid} tabIndex={props.tabIndex} title={props.title}>
      {props.children}
    </button>
  );
}

/** A form control under its label, or beside it when inline. */
export function Field(props: { label: string; inline?: boolean; children: ComponentChildren }) {
  return <label class={props.inline ? 'field inline' : 'field'}><span>{props.label}</span>{props.children}</label>;
}

/**
 * The warning triangle: beside a code that is not among the event's (8.11,
 * 11.16) and beside a score outside the guide (7.7). The words it stands for
 * are not on the screen: they are its label, for a pointer held over it and
 * for a screen reader. Drawn, not a character, so that it does not depend on a
 * device's fonts (D16).
 */
export function WarnSign(props: { label: string; testid: string; class?: string; size?: number }) {
  const size = props.size || 16;
  return (
    <span class={props.class || 'warn-sign'} role="img" aria-label={props.label} title={props.label} data-testid={props.testid}>
      <svg viewBox="0 0 16 16" width={size} height={size} aria-hidden="true">
        <path d="M8 1.8 14.8 14H1.2z" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linejoin="round" />
        <path d="M8 6.2v3.9" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" />
        <circle cx="8" cy="12" r=".9" fill="currentColor" />
      </svg>
    </span>
  );
}

/**
 * The connection indicator (16.4). With `info`, hovering it (or focusing it,
 * on a touch screen by a tap) shows the device's id and the last ping, read
 * afresh every second while shown. An application that queues nothing gives
 * no count of what is unsent.
 */
export function ConnectionBadge(props: { connection: Connection; unsent?: number; info?: () => { device: string; ping: Ping } }) {
  const [open, setOpen] = useState(false);
  useTick(1000, open);
  const info = open && props.info ? props.info() : null;
  const tip = props.info ? { onMouseEnter: () => setOpen(true), onMouseLeave: () => setOpen(false), onFocus: () => setOpen(true), onBlur: () => setOpen(false), tabIndex: 0 } : {};
  return (
    <span class={`conn conn-${props.connection} ${props.info ? 'has-tip' : ''}`} data-testid="connection" data-state={props.connection} {...tip}>
      {t('connection.' + props.connection)}
      {props.unsent ? <em data-testid="unsent"> · {t('connection.unsent', { n: props.unsent })}</em> : null}
      {info ? (
        <span class="conn-tip" role="tooltip" data-testid="connection-tip">
          <span data-testid="tip-device">{t('connection.tip.device', { id: info.device || '—' })}</span>
          <span data-testid="tip-ping" data-lost={info.ping.lost ? 'true' : 'false'}>{pingText(info.ping)}</span>
        </span>
      ) : null}
    </span>
  );
}

function pingText(p: Ping): string {
  if (p.ms === null || p.at === null) return t(p.lost ? 'connection.tip.ping.lost' : 'connection.tip.ping.none');
  const ms = Math.round(p.ms);
  // Without a reply the useful figure is how long ago the last one came, and
  // the tip is read afresh every second, so it counts up while shown.
  if (p.lost) return t('connection.tip.ping.lost-since', { ms, ago: formatDuration(Math.max(0, Date.now() - p.at) * 1e6) });
  return t('connection.tip.ping', { ms, time: new Date(p.at).toLocaleTimeString() });
}

/** How long a notice that dismisses itself stays (20.8). */
export const noticeSeconds = 10;

/**
 * Whether a notice goes by itself after a while (20.8): what the system says
 * of a change that has already happened to the device — a new panel position,
 * a new ring, the positions that changed at an event boundary. A message the
 * organizer wrote, the Ready question, a warning and an error stay until read.
 */
export function dismissesItself(n: NoticeItem): boolean {
  return n.lifetime === 'until-read' && n.severity === 'info' && n.kind !== 'ready' && n.kind !== 'message' && n.kind !== 'identify';
}

/**
 * The notice area: never modal, never focused, never a sound (20.8). A notice
 * that only tells of a change goes by itself after ten seconds, counted from
 * when it was first shown; one raised again under the same id starts afresh.
 */
export function NoticeArea(props: { notices: NoticeItem[]; dismiss: (id: string) => void; answerReady?: () => void; readyAnswered?: boolean }) {
  const timers = useRef<Record<string, { item: NoticeItem; timer: number }>>({}).current;
  const dismiss = useRef(props.dismiss);
  dismiss.current = props.dismiss;
  useEffect(() => {
    const shown: Record<string, NoticeItem> = {};
    props.notices.forEach((n) => { if (dismissesItself(n)) shown[n.id] = n; });
    for (const id of Object.keys(timers)) {
      if (shown[id] === timers[id].item) continue;
      window.clearTimeout(timers[id].timer);
      delete timers[id];
    }
    for (const id of Object.keys(shown)) {
      if (timers[id]) continue;
      timers[id] = { item: shown[id], timer: window.setTimeout(() => { delete timers[id]; dismiss.current(id); }, noticeSeconds * 1000) };
    }
  }, [props.notices]);
  useEffect(() => () => { for (const id of Object.keys(timers)) window.clearTimeout(timers[id].timer); }, []);
  if (!props.notices.length) return null;
  return (
    <div class="notices" data-testid="notices" aria-live="polite">
      {props.notices.map((n) => (
        <div class={`notice ${n.severity} ${n.kind || ''}`} key={n.id} data-testid={'notice-' + (n.kind || n.id)} data-timed={dismissesItself(n) ? 'true' : 'false'}>
          <span class="text">{noticeText(n)}</span>
          {n.kind === 'ready' && props.answerReady ? (
            <Button kind="primary" onClick={() => { props.answerReady!(); props.dismiss(n.id); }} testid="ready-answer">{t('notice.ready.answer')}</Button>
          ) : null}
          {n.lifetime === 'until-read' ? <Button onClick={() => props.dismiss(n.id)} testid="notice-dismiss">{t('notice.dismiss')}</Button> : null}
        </div>
      ))}
    </div>
  );
}

function noticeText(n: NoticeItem): string {
  if (n.kind === 'ready') return t('notice.ready.question');
  // A held score that was not sent (7.10): its text is the value, then the competitor.
  if (n.kind === 'score-dropped') { const i = n.text.indexOf('|'); return t('score.dropped', { value: n.text.slice(0, i), competitor: n.text.slice(i + 1) }); }
  if (n.kind === 'identify') return t('notice.identify');
  if (n.text.startsWith('position-change:')) return t('shell.position.changed', { position: n.text.slice(16) });
  if (n.text.startsWith('ring-change:')) return t('shell.ring.changed', { ring: n.text.slice(12) });
  if (n.id === 'offline') return t('connection.offline') + ' — ' + n.text;
  return n.text;
}

/** The identify flash: the device's label full-screen for a moment (19.7). */
export function Identify(props: { label: string; notices: NoticeItem[]; dismiss: (id: string) => void }) {
  const n = props.notices.find((x) => x.kind === 'identify');
  useEffect(() => {
    if (!n) return;
    const id = window.setTimeout(() => props.dismiss(n.id), 4000);
    return () => window.clearTimeout(id);
  }, [n && n.id]);
  if (!n) return null;
  return <div class="identify" data-testid="identify">{props.label || t('notice.identify')}</div>;
}

/**
 * A dialog over the page. A tap or click outside it, or Escape, closes it
 * (20.4): that is always the way out that changes nothing — Cancel, No or
 * Close. A press that began inside the dialog and ended outside it (text
 * selected with the mouse) does not count. With `x`, a cross at the top right
 * closes it too. With `form`, the dialog is one the organizer types into: a
 * click outside it leaves it open, so that a stray click does not lose what
 * was typed, and Escape and its own Cancel are the ways out.
 */
export function Modal(props: { onClose: () => void; testid?: string; class?: string; x?: string; form?: boolean; children?: ComponentChildren }) {
  const close = useRef(props.onClose);
  close.current = props.onClose;
  const pressed = useRef(false);
  // Before the dialog is painted, so that an Escape pressed as it appears is not lost.
  useLayoutEffect(() => {
    const onKey = (e: KeyboardEvent) => { if (e.key === 'Escape') close.current(); };
    document.addEventListener('keydown', onKey);
    return () => document.removeEventListener('keydown', onKey);
  }, []);
  return (
    <div class="modal" data-testid={props.testid}
      onMouseDown={(e) => { pressed.current = e.target === e.currentTarget; }}
      onClick={(e) => { if (e.target === e.currentTarget && pressed.current && !props.form) props.onClose(); pressed.current = false; }}>
      <div class={`dialog ${props.class || ''} ${props.x ? 'has-x' : ''}`}>
        {props.x ? <button type="button" class="dialog-x" onClick={props.onClose} aria-label={t('head.close')} title={t('head.close')} data-testid={props.x}>×</button> : null}
        {props.children}
      </div>
    </div>
  );
}

/** One-step confirmation (20.4): states the effect, one tap. Outside the dialog is No. */
export function Confirm(props: { title?: string; text: string; yes: string; no?: string; danger?: boolean; onYes: () => void; onNo: () => void; children?: ComponentChildren; testid?: string }) {
  return (
    <Modal onClose={props.onNo} testid={props.testid || 'confirm'}>
      {props.title ? <h2>{props.title}</h2> : null}
      <p>{props.text}</p>
      {props.children}
      <div class="actions">
        <Button onClick={props.onNo} testid="confirm-no">{props.no || t('head.cancel')}</Button>
        <Button kind={props.danger ? 'danger' : 'primary'} onClick={props.onYes} testid="confirm-yes">{props.yes}</Button>
      </div>
    </Modal>
  );
}

export function LanguageSwitch() {
  const l = useStore(language);
  return (
    <select class="lang" value={l} onChange={(e) => void loadLanguage(e.currentTarget.value as 'en' | 'zh')} aria-label={t('language')} data-testid="language">
      {languages.map((x) => <option value={x} key={x}>{t('language.' + x)}</option>)}
    </select>
  );
}

/** Floor position colours, the same on every device (23.5). */
export function floorClass(r: Routine | { floor?: string }): string {
  return r.floor === 'front' ? 'floor-front' : r.floor === 'back' ? 'floor-back' : '';
}

export function floorLabel(floor?: string): string {
  return floor === 'front' ? t('shell.front') : floor === 'back' ? t('shell.back') : '';
}

/**
 * A seat's name in the device's language (20.5): the head judge, the
 * timekeeper, or a judge by the seat's number. The one wording on every
 * screen that names a seat.
 */
export function seatLabel(seat: { kind: string; number?: number }): string {
  if (seat.kind === 'head') return t('seat.head');
  if (seat.kind === 'timekeeper') return t('seat.timekeeper');
  return t('seat.judge', { n: seat.number || '' });
}

// A pair puts one keypad per routine on the screen (23.5), and a hardware
// keyboard has no place of its own on it: its keys go to one keypad only, the
// one last touched or focused, or else the first on the screen that can take
// a value. A keypad that stops taking values gives the keyboard up, so that a
// judge types one score, submits it and types the other. A keypad whose score
// is held for the undo window (7.10) has stopped taking values too, so the
// partner's score can be typed at once; `held` says so, for Escape.
type Pad = { el: HTMLElement | null; disabled: boolean; held: boolean };
const pads: Pad[] = [];
const padsChanged = new Store(0);
let chosenPad: Pad | null = null;

function keyboardPad(): Pad | null {
  const open = pads.filter((p) => p.el && !p.disabled);
  if (chosenPad && open.indexOf(chosenPad) >= 0) return chosenPad;
  let first: Pad | null = null;
  let top = 0, left = 0;
  for (const p of open) {
    const r = p.el!.getBoundingClientRect();
    if (!first || r.top < top - 1 || (Math.abs(r.top - top) <= 1 && r.left < left)) { first = p; top = r.top; left = r.left; }
  }
  return first;
}

/**
 * The value a run of typed digits stands for (7.9): the decimal point is put
 * in for the judge, after as many leading digits as the range's highest
 * score allows — 9 is 9, then 9.5, then 9.57; where scores go up to 10, 1 and
 * 0 are 10 and a third digit makes 10.0. Null when the digits are more than
 * the range has places for. A value over the range is still shown, and the
 * range check refuses it.
 */
export function scoreFromDigits(digits: string, range: Range): string | null {
  if (digits === '') return '';
  const places = decimals(range.increment);
  const max = Number(range.max);
  const whole = String(Math.floor(max)).length;
  // A leading zero is the whole of the integer part: 0 then 5 is 0.5.
  const longest = digits[0] === '0' ? 1 : Math.min(digits.length, whole);
  const at = (n: number) => digits.slice(0, n) + (digits.length > n ? '.' + digits.slice(n) : '');
  for (let n = longest; n >= 1; n--) {
    if (digits.length - n > places) break;
    if (Number(at(n)) <= max + 1e-9) return at(n);
  }
  return digits.length - 1 <= places ? at(1) : null;
}

/**
 * Score keypad (7.9): touch keys and a hardware keyboard both edit the value,
 * which is shown large with the backspace at its right; the submit control is
 * separate and distinct. Digits are all a judge types: the decimal point
 * comes and goes by itself (scoreFromDigits). A point typed on a hardware
 * keyboard is taken as typed, and the digits after it are then decimals.
 * Every key taken, touched or typed, shows on its key for a moment, and a key
 * refused shows on the value. With more than one keypad on the screen the
 * keyboard edits one of them, which is marked (23.5).
 *
 * With `hold` the score has been submitted and is held on the device for the
 * undo window (7.10): the keys and the submit control are disabled, a bar
 * drains across the submit control over the window, and an Undo control of
 * its own stands beside it. Undo is not Submit pressed again: a second tap
 * by a judge unsure of the first lands on the disabled Submit and does
 * nothing. Escape undoes where this is the one score held and no other
 * keypad is open; with a partner's keypad open the keyboard is that one's,
 * Escape clears it as ever, and the held score is undone by its button.
 *
 * With `warning` a triangle stands at the left of the value, in the space that
 * balances the backspace, so that nothing moves (7.7); the text is its label.
 * It blocks nothing. With `pulse` the submit control pulses, pressable or not,
 * and has that text as its title (7.13).
 */
export function Keypad(props: { value: string; onChange: (v: string) => void; range: Range; onSubmit: () => void; submitLabel: string; disabled?: boolean; valid: boolean; testid?: string;
  /** The score is held: the length of the undo window in milliseconds. */ hold?: { total: number }; onUndo?: () => void; undoLabel?: string; warning?: string; pulse?: string }) {
  const places = decimals(props.range.increment);
  const held = !!props.hold;
  const pad = useRef<Pad>({ el: null, disabled: !!props.disabled, held }).current;
  useStore(padsChanged);
  const changed = () => padsChanged.update((n) => n + 1);
  useEffect(() => {
    pads.push(pad);
    changed();
    return () => {
      pads.splice(pads.indexOf(pad), 1);
      if (chosenPad === pad) chosenPad = null;
      changed();
    };
  }, []);
  pad.disabled = !!props.disabled || held;
  pad.held = held;
  if (pad.disabled && chosenPad === pad) chosenPad = null;
  useEffect(changed, [pad.disabled]);
  const choose = () => {
    if (pad.disabled || chosenPad === pad) return;
    chosenPad = pad;
    changed();
  };
  const keyboard = keyboardPad() === pad;
  // The key last taken or refused, shown for a moment (7.9); `n` makes a
  // repeat of the same key show again.
  const [flash, setFlash] = useState<{ key: string; ok: boolean; n: number } | null>(null);
  const flashTimer = useRef(0);
  const show = (key: string, ok: boolean) => {
    setFlash((f) => ({ key, ok, n: f ? f.n + 1 : 1 }));
    window.clearTimeout(flashTimer.current);
    flashTimer.current = window.setTimeout(() => setFlash(null), 180);
  };
  useEffect(() => () => window.clearTimeout(flashTimer.current), []);
  // Set by a point typed on a keyboard: the value is then edited as typed.
  const typedPoint = useRef(false);
  if (!props.value.includes('.')) typedPoint.current = false;
  const edit = (k: string): string | null => {
    const v = props.value;
    if (k === 'C') return '';
    if (k === '.') {
      if (v === '' || v.includes('.') || places === 0) return null;
      typedPoint.current = true;
      return v + '.';
    }
    if (typedPoint.current) {
      if (k === 'back') return v.slice(0, -1);
      return v.split('.')[1].length >= places ? null : v + k;
    }
    const digits = v.replace('.', '');
    if (k === 'back') return digits === '' ? null : scoreFromDigits(digits.slice(0, -1), props.range);
    return scoreFromDigits(digits + k, props.range);
  };
  const press = (k: string) => {
    if (props.disabled || held) return;
    const next = edit(k);
    show(k, next !== null);
    if (next !== null) props.onChange(next);
  };
  // The key handler reads this render's value and state through a reference:
  // a handler attached again after each render is a frame behind, and a
  // quickly typed digit would then be added to the value before the last one.
  const live = useRef({ press, props });
  live.current = { press, props };
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.target instanceof HTMLInputElement || e.target instanceof HTMLTextAreaElement || e.target instanceof HTMLSelectElement) return;
      const now = live.current;
      if (pad.held) {
        if (e.key === 'Escape' && now.props.onUndo && keyboardPad() === null && pads.filter((p) => p.held).length === 1) { now.props.onUndo(); e.preventDefault(); }
        return;
      }
      if (keyboardPad() !== pad) return;
      if (/^[0-9.]$/.test(e.key)) { now.press(e.key); e.preventDefault(); }
      else if (e.key === 'Backspace') { now.press('back'); e.preventDefault(); }
      else if (e.key === 'Escape') now.press('C');
      else if (e.key === 'Enter' && now.props.valid && !now.props.disabled) { now.props.onSubmit(); e.preventDefault(); }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, []);
  const keys = ['7', '8', '9', '4', '5', '6', '1', '2', '3', 'C', '0'];
  const lit = (k: string) => (flash && flash.key === k && flash.ok ? 'pressed' : '');
  const off = props.disabled || held;
  return (
    <div class={`keypad ${keyboard && pads.length > 1 ? 'keyboard' : ''} ${held ? 'held' : ''}`} data-testid={props.testid || 'keypad'} data-keyboard={keyboard ? 'true' : 'false'} data-held={held ? 'true' : 'false'}
      ref={(el) => { pad.el = el; }} onPointerDown={choose} onFocusCapture={choose}>
      <div class={`value ${flash ? (flash.ok ? 'typed' : 'refused') : ''}`} data-flash={flash ? (flash.ok ? 'typed' : 'refused') : ''}>
        {props.warning ? <WarnSign label={props.warning} testid="outside-guide" class="warn-sign value-sign" size={36} /> : null}
        <span class="digits" data-testid="value">{props.value || ' '}</span>
        <button type="button" class={`key back ${lit('back')}`} disabled={off || props.value === ''} onClick={() => press('back')} data-key="back"
          aria-label={t('score.backspace.label')} title={t('score.backspace.label')}>{t('score.backspace')}</button>
      </div>
      <div class="keys">
        {keys.map((k) => <button type="button" key={k} class={`key ${k === 'C' ? 'clear' : ''} ${k === '0' ? 'zero' : ''} ${lit(k)}`} disabled={off} onClick={() => press(k)} data-key={k}>{k === 'C' ? t('score.clear') : k}</button>)}
      </div>
      <div class="submit-row">
        <Button kind="primary" class={`submit ${props.pulse ? 'nudge' : ''}`} title={props.pulse} disabled={off || !props.valid} onClick={props.onSubmit} testid="submit">
          {props.submitLabel}
          {props.hold ? <span class="drain" style={{ animationDuration: props.hold.total + 'ms' }} data-testid="undo-drain" /> : null}
        </Button>
        {held && props.onUndo ? <Button class="undo" onClick={props.onUndo} testid="undo">{props.undoLabel || ''}</Button> : null}
      </div>
    </div>
  );
}

/** A score as the panel shows it: at the increment's places (7.1). */
export function formatScore(value: string, range?: Range | null): string {
  return range ? atPlaces(value, decimals(range.increment)) : value;
}

/** A number as text with the decimal places given; what is no number stays as it is. */
export function atPlaces(value: string, places: number): string {
  return /^-?\d+(\.\d+)?$/.test(value) ? Number(value).toFixed(places) : value;
}

export function decimals(increment: string): number {
  const i = increment.indexOf('.');
  return i < 0 ? 0 : increment.length - i - 1;
}

/** Client-side range check, for earlier feedback only (7.2). */
export function inRange(value: string, r: Range): boolean {
  if (!/^\d+(\.\d+)?$/.test(value)) return false;
  const v = Number(value), min = Number(r.min), max = Number(r.max), inc = Number(r.increment);
  if (v < min - 1e-9 || v > max + 1e-9) return false;
  const steps = (v - min) / inc;
  return Math.abs(steps - Math.round(steps)) < 1e-6;
}

/**
 * Puts the page back at its top when `key` changes: a judge who scrolled
 * down one competitor's inputs starts the next competitor at the top (20.3).
 * Nothing moves when the screen first opens.
 */
export function useScrollTop(key: string): void {
  const last = useRef(key);
  useEffect(() => {
    if (last.current === key) return;
    last.current = key;
    window.scrollTo(0, 0);
  }, [key]);
}
