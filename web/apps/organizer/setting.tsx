// The one way the organizer's pages save (20.19): card by card. Whatever is
// changed in a card, chosen or typed, waits for the card's Save. `useCard`
// holds what is changed and not saved, `SaveCard` draws the card with its
// Discard and Save, and `Setting` draws one of its fields.
//
// A field holds a draft only while it differs from what the server has, so an
// untouched one follows the server, and only the fields changed are sent. The
// draft is kept with the server's value it was begun from: when that is no
// longer the server's, the field was changed elsewhere, and the organizer is
// told what to.
import type { ComponentChildren } from 'preact';
import { useEffect, useLayoutEffect, useRef, useState } from 'preact/hooks';
import { t } from '../../shared/i18n';
import { Button, Field } from '../../shared/ui';
import { rejection } from '../../sync/sync';
import type { Answer } from '../../sync/sync';
import { dismissNote, notify, notifySaved, saveSettings, unsaved } from './org';

export type Value = string | boolean;

/** What a number may be: no less than `min`, no more than `max`, and whole where it must be. */
export interface Figure { min: number; max?: number; whole?: boolean }

/**
 * A field of a card, with what the server has for it. A yes or no is a box, a
 * field with `options` a list, one with `figure` a number, one with `instant`
 * a date and time, and any other text.
 */
export interface CardField {
  label: string;
  value: Value;
  figure?: Figure;
  instant?: boolean;
  options?: { value: string; label: string }[];
  /** The text may not be empty. */
  required?: boolean;
  /** A value in words, where the field's kind does not say it. */
  show?: (v: Value) => string;
}

export type Fields = Record<string, CardField>;

/** What became of a save: the fields the server took, and why it did not take the others. */
export interface Outcome { saved: string[]; refused?: string }

/**
 * What became of a save made in one command. A question the organizer
 * answered no to (3.6, 13.4) saved nothing, and there is nothing to say of it.
 * `part` names what the command saves, where a save takes several.
 */
export function outcome(a: Answer, keys: string[], part = ''): Outcome {
  if (a.accepted) return { saved: keys };
  return { saved: [], refused: a.code === 'needs-confirmation' ? undefined : (part ? part + ': ' : '') + rejection(a) };
}

/** What became of a save that took several commands. */
export function together(parts: Outcome[]): Outcome {
  return { saved: parts.flatMap((o) => o.saved), refused: parts.map((o) => o.refused).filter(Boolean).join('; ') || undefined };
}

export interface Card {
  id: string;
  title: string;
  fields: Fields;
  /** A field as the card shows it: what was entered, or what the server has. */
  value: (key: string) => Value;
  set: (key: string, v: Value) => void;
  /** The fields that differ from what the server has. */
  changed: string[];
  /** Whether there is something to save and all of it is valid. */
  ready: boolean;
  /** Why the last save was not taken, until the card is saved or discarded. */
  refused: string;
  save: () => void;
  discard: () => void;
}

interface Held { drafts: Record<string, { value: Value; from: Value }>; elsewhere: string[]; told: string; sending: Record<string, Value> | null; refused: string; fields: Fields }

/**
 * Whether a field may be saved with this value. An emptied box is not zero,
 * which for some settings means at once or never. The server checks the same,
 * and this is only the earlier word.
 */
function validValue(f: CardField, v: Value): boolean {
  if (f.required) return String(v).trim() !== '';
  // A date box takes a year of more than four digits, which is no date; an empty one clears it.
  if (f.instant) return !v || !isNaN(new Date(String(v)).getTime());
  if (!f.figure) return true;
  const n = Number(v);
  return String(v).trim() !== '' && isFinite(n) && n >= f.figure.min && (f.figure.max === undefined || n <= f.figure.max) && (!f.figure.whole || n % 1 === 0);
}

/** A field's value in words. */
function shown(f: CardField, v: Value): string {
  if (f.show) return f.show(v);
  if (typeof v === 'boolean') return t(v ? 'org.card.on' : 'org.card.off');
  const option = f.options && f.options.find((o) => o.value === v);
  return option ? option.label : !v ? '—' : f.instant ? new Date(v).toLocaleString() : v;
}

/**
 * The drafts of one card. `id` tells it from every other card, and a hook
 * whose id changes begins afresh, so that a page can hold the drafts of the
 * one card open on it; with an empty id there is no card. `fields` may follow
 * from what is entered, which it is then given to read. `save` is given the
 * fields to save and every value as the card shows it.
 */
export function useCard(id: string, title: string, fields: Fields | ((draft: (key: string) => Value | undefined) => Fields), save: (changed: string[], values: Record<string, Value>) => Promise<Outcome>): Card {
  const [, redraw] = useState(0);
  const again = () => redraw((n) => n + 1);
  const ref = useRef<{ id: string; held: Held }>({ id: '', held: fresh() });
  if (ref.current.id !== id) ref.current = { id, held: fresh() };
  const h = ref.current.held;
  h.fields = typeof fields === 'function' ? fields((key) => (h.drafts[key] ? h.drafts[key].value : undefined)) : fields;

  // What the server has now, against what each draft was begun from.
  for (const key of Object.keys(h.drafts)) {
    const d = h.drafts[key];
    const f = h.fields[key];
    if (!f || d.value === f.value) { delete h.drafts[key]; continue; }
    // While a field is being saved, the value that arrives is the one saved.
    if (d.from === f.value || (h.sending && key in h.sending)) continue;
    d.from = f.value;
    if (!h.elsewhere.includes(key)) h.elsewhere.push(key);
  }
  h.elsewhere = h.elsewhere.filter((key) => h.drafts[key]);
  const changed = Object.keys(h.drafts);
  if (!changed.length && !h.sending) h.refused = '';
  const value = (key: string): Value => (h.drafts[key] ? h.drafts[key].value : h.fields[key].value);

  const forget = () => {
    if (unsaved.get()[id]) unsaved.update((all) => { const { [id]: _, ...rest } = all; return rest; });
    dismissNote('refused:' + id); dismissNote('elsewhere:' + id);
  };
  const discard = () => {
    h.drafts = {}; h.refused = ''; h.told = '';
    forget(); again();
  };
  useLayoutEffect(() => {
    if (!id) return;
    if (!changed.length) { h.told = ''; if (!h.sending) forget(); return; }
    const listed = unsaved.get()[id];
    if (!listed || listed.title !== title) unsaved.update((all) => ({ ...all, [id]: { title, discard } }));
    const text = h.elsewhere.length ? t('org.card.elsewhere', { card: title, fields: h.elsewhere.map((key) => t('org.card.elsewhere.field', { field: h.fields[key].label, value: shown(h.fields[key], h.fields[key].value) })).join('; ') }) : '';
    if (text !== h.told) {
      h.told = text;
      if (text) notify({ id: 'elsewhere:' + id, severity: 'warning', text }); else dismissNote('elsewhere:' + id);
    }
  });
  useEffect(() => (id ? forget : undefined), [id]);

  const ready = !!changed.length && !h.sending && changed.every((key) => validValue(h.fields[key], value(key)));
  const saveNow = async () => {
    if (!ready) return;
    const values: Record<string, Value> = {};
    for (const key of Object.keys(h.fields)) values[key] = value(key);
    h.sending = {};
    for (const key of changed) h.sending[key] = values[key];
    again();
    let o: Outcome;
    try { o = await save(changed, values); } catch (e) { o = { saved: [], refused: String(e) }; }
    h.sending = null;
    for (const key of o.saved) {
      const d = h.drafts[key];
      if (d && d.value === values[key]) delete h.drafts[key];
      else if (d && h.fields[key]) d.from = h.fields[key].value; // edited again meanwhile
    }
    h.refused = o.refused || '';
    if (o.refused) notify({ id: 'refused:' + id, severity: 'warning', text: t('org.card.refused', { card: title, reason: o.refused }) });
    else if (o.saved.length) { dismissNote('refused:' + id); notifySaved(); }
    again();
  };
  return {
    id, title, fields: h.fields, value, changed, ready, refused: h.refused, discard, save: () => void saveNow(),
    set: (key, v) => {
      if (v === h.fields[key].value) delete h.drafts[key];
      else h.drafts[key] = { value: v, from: h.fields[key].value };
      again();
    },
  };
}

function fresh(): Held { return { drafts: {}, elsewhere: [], told: '', sending: null, refused: '', fields: {} }; }

/** A card whose fields are settings of the competition, each under its own key. */
export function useSettingsCard(id: string, title: string, fields: Fields): Card {
  return useCard(id, title, fields, async (changed, v) =>
    outcome(await saveSettings(Object.fromEntries(changed.map((key) => [key, fields[key].figure ? Number(v[key]) : v[key]]))), changed));
}

/** A setting that is a yes or no, with what it is until the organizer sets it. */
export function flag(settings: Record<string, unknown>, key: string, fallback: boolean, label = 'org.setting.' + key): CardField {
  return { label: t(label), value: typeof settings[key] === 'boolean' ? settings[key] as boolean : fallback };
}

/** A setting that is a number, with what it is until the organizer sets it. */
export function figure(settings: Record<string, unknown>, key: string, fallback: number, is: Figure = { min: 0 }, label = 'org.setting.' + key): CardField {
  return { label: t(label), value: String(settings[key] ?? fallback), figure: is };
}

/**
 * A card with its Save (20.19). While it holds something unsaved its border is
 * dashed and Discard stands beside Save. `head` stands beside the title. The
 * test ids of its controls begin with its own.
 */
export function SaveCard(props: { card: Card; testid: string; id?: string; class?: string; title?: ComponentChildren; head?: ComponentChildren; children?: ComponentChildren }) {
  const c = props.card;
  const dirty = c.changed.length > 0;
  return (
    <section class={`card ${props.class || ''} ${dirty ? 'unsaved' : ''}`} id={props.id} data-testid={props.testid} data-unsaved={dirty ? 'yes' : 'no'}>
      {props.title === null ? null : <div class="row-fields"><h2>{props.title || c.title}</h2>{props.head}</div>}
      {props.children}
      <div class="card-save">
        {c.refused ? <span class="error" data-testid={props.testid + '-refused'}>{c.refused}</span> : null}
        {dirty ? <Button onClick={c.discard} testid={props.testid + '-discard'}>{t('org.card.discard')}</Button> : null}
        <Button kind="primary" disabled={!c.ready} onClick={c.save} testid={props.testid + '-save'}>{t('org.setup.save')}</Button>
      </div>
    </section>
  );
}

/** One field of a card. */
export function Setting(props: { card: Card; name: string; testid: string; inline?: boolean; class?: string; placeholder?: string }) {
  const { card, name, testid } = props;
  const f = card.fields[name];
  const v = card.value(name);
  if (typeof v === 'boolean') return <label class="check"><input type="checkbox" checked={v} onChange={(e) => card.set(name, e.currentTarget.checked)} data-testid={testid} /> {f.label}</label>;
  return (
    <Field label={f.label} inline={props.inline}>
      {f.options ? (
        <select value={v} onChange={(e) => card.set(name, e.currentTarget.value)} data-testid={testid}>{f.options.map((o) => <option key={o.value} value={o.value}>{o.label}</option>)}</select>
      ) : (
        <input type={f.figure ? 'number' : f.instant ? 'datetime-local' : 'text'} step={f.figure ? 'any' : undefined} min={f.figure && f.figure.min} max={f.figure && f.figure.max} class={props.class} placeholder={props.placeholder}
          value={v} onInput={(e) => card.set(name, e.currentTarget.value)} data-testid={testid} />
      )}
    </Field>
  );
}
