// Shared pieces of every application: the always-visible header (20.3), the
// connection indicator (16.4), the notice area (design §6.7, 20.8), the
// single-step confirmation dialog (20.4), the keypad (7.9) and the language
// switch (20.5).
import type { ComponentChildren } from 'preact';
import { useEffect, useRef, useState } from 'preact/hooks';
import type { Connection, NoticeItem, Ping } from '../sync/sync';
import { language, languages, loadLanguage, t } from './i18n';
import { Store, useStore, useTick } from './store';
import { formatDuration } from './time';
import type { Range, Routine } from './types';

export function Button(props: { onClick?: () => void; kind?: 'primary' | 'danger' | 'plain' | 'big'; disabled?: boolean; children: ComponentChildren; testid?: string; class?: string }) {
  return (
    <button type="button" class={`btn ${props.kind || 'plain'} ${props.class || ''}`} disabled={props.disabled} onClick={props.onClick} data-testid={props.testid}>
      {props.children}
    </button>
  );
}

/**
 * The connection indicator (16.4). With `info`, hovering it (or focusing it,
 * on a touch screen by a tap) shows the device's id and the last ping, read
 * afresh every second while shown.
 */
export function ConnectionBadge(props: { connection: Connection; unsent: number; info?: () => { device: string; ping: Ping } }) {
  const [open, setOpen] = useState(false);
  useTick(1000, open);
  const info = open && props.info ? props.info() : null;
  const tip = props.info ? { onMouseEnter: () => setOpen(true), onMouseLeave: () => setOpen(false), onFocus: () => setOpen(true), onBlur: () => setOpen(false), tabIndex: 0 } : {};
  return (
    <span class={`conn conn-${props.connection} ${props.info ? 'has-tip' : ''}`} data-testid="connection" data-state={props.connection} {...tip}>
      {t('connection.' + props.connection)}
      {props.unsent > 0 ? <em data-testid="unsent"> · {t('connection.unsent', { n: props.unsent })}</em> : null}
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

/** The notice area: never modal, never focused, never a sound (20.8). */
export function NoticeArea(props: { notices: NoticeItem[]; dismiss: (id: string) => void; answerReady?: () => void; readyAnswered?: boolean }) {
  if (!props.notices.length) return null;
  return (
    <div class="notices" data-testid="notices" aria-live="polite">
      {props.notices.map((n) => (
        <div class={`notice ${n.severity} ${n.kind || ''}`} key={n.id} data-testid={'notice-' + (n.kind || n.id)}>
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

/** One-step confirmation (20.4): states the effect, one tap. */
export function Confirm(props: { title?: string; text: string; yes: string; no?: string; danger?: boolean; onYes: () => void; onNo: () => void; children?: ComponentChildren; testid?: string }) {
  return (
    <div class="modal" data-testid={props.testid || 'confirm'}>
      <div class="dialog">
        {props.title ? <h2>{props.title}</h2> : null}
        <p>{props.text}</p>
        {props.children}
        <div class="actions">
          <Button onClick={props.onNo} testid="confirm-no">{props.no || t('head.cancel')}</Button>
          <Button kind={props.danger ? 'danger' : 'primary'} onClick={props.onYes} testid="confirm-yes">{props.yes}</Button>
        </div>
      </div>
    </div>
  );
}

export function LanguageSwitch() {
  const l = useStore(language);
  return (
    <select class="lang" value={l} onChange={(e) => void loadLanguage((e.target as HTMLSelectElement).value as 'en' | 'zh')} aria-label={t('language')} data-testid="language">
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

// A pair puts one keypad per routine on the screen (23.5), and a hardware
// keyboard has no place of its own on it: its keys go to one keypad only, the
// one last touched or focused, or else the first on the screen that can take
// a value. A keypad that stops taking values gives the keyboard up, so that a
// judge types one score, submits it and types the other.
type Pad = { el: HTMLElement | null; disabled: boolean };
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
 * Score keypad (7.9): touch keys and a hardware keyboard both edit the value,
 * which is shown large; the submit control is separate and distinct. With more
 * than one keypad on the screen the keyboard edits one of them, which is
 * marked (23.5).
 */
export function Keypad(props: { value: string; onChange: (v: string) => void; range: Range; onSubmit: () => void; submitLabel: string; disabled?: boolean; valid: boolean; testid?: string }) {
  const places = decimals(props.range.increment);
  const pad = useRef<Pad>({ el: null, disabled: !!props.disabled }).current;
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
  pad.disabled = !!props.disabled;
  if (pad.disabled && chosenPad === pad) chosenPad = null;
  useEffect(changed, [pad.disabled]);
  const choose = () => {
    if (props.disabled || chosenPad === pad) return;
    chosenPad = pad;
    changed();
  };
  const keyboard = keyboardPad() === pad;
  const press = (k: string) => {
    if (props.disabled) return;
    if (k === 'C') return props.onChange('');
    if (k === '⌫') return props.onChange(props.value.slice(0, -1));
    if (k === '.' && (props.value.includes('.') || props.value === '')) return;
    if (k !== '.' && props.value.includes('.') && props.value.split('.')[1].length >= places) return;
    if (props.value.replace('.', '').length >= 5) return;
    props.onChange(props.value + k);
  };
  // The key handler reads this render's value and state through a reference:
  // a handler attached again after each render is a frame behind, and a
  // quickly typed digit would then be added to the value before the last one.
  const live = useRef({ press, props });
  live.current = { press, props };
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.target instanceof HTMLInputElement || e.target instanceof HTMLTextAreaElement || e.target instanceof HTMLSelectElement) return;
      if (keyboardPad() !== pad) return;
      const now = live.current;
      if (/^[0-9.]$/.test(e.key)) { now.press(e.key); e.preventDefault(); }
      else if (e.key === 'Backspace') { now.press('⌫'); e.preventDefault(); }
      else if (e.key === 'Escape') now.press('C');
      else if (e.key === 'Enter' && now.props.valid && !now.props.disabled) { now.props.onSubmit(); e.preventDefault(); }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, []);
  const keys = ['7', '8', '9', '4', '5', '6', '1', '2', '3', 'C', '0', '.'];
  return (
    <div class={`keypad ${keyboard && pads.length > 1 ? 'keyboard' : ''}`} data-testid={props.testid || 'keypad'} data-keyboard={keyboard ? 'true' : 'false'}
      ref={(el) => { pad.el = el; }} onPointerDown={choose} onFocusCapture={choose}>
      <div class="value" data-testid="value">{props.value || ' '}</div>
      <div class="keys">
        {keys.map((k) => <button type="button" key={k} class={`key ${k === 'C' ? 'clear' : ''}`} disabled={props.disabled} onClick={() => press(k)} data-key={k}>{k === 'C' ? t('score.clear') : k}</button>)}
        <button type="button" class="key back" disabled={props.disabled} onClick={() => press('⌫')} data-key="back">{t('score.backspace')}</button>
      </div>
      <Button kind="primary" class="submit" disabled={props.disabled || !props.valid} onClick={props.onSubmit} testid="submit">{props.submitLabel}</Button>
    </div>
  );
}

/** A score as the panel shows it: at the increment's places (7.1). */
export function formatScore(value: string, range?: Range | null): string {
  if (!range || !/^-?\d+(\.\d+)?$/.test(value)) return value;
  return Number(value).toFixed(decimals(range.increment));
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

export function useNow(ms = 100): number {
  const [n, set] = useState(0);
  useEffect(() => { const id = window.setInterval(() => set((x) => x + 1), ms); return () => window.clearInterval(id); }, [ms]);
  return n;
}
