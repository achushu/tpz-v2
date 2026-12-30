// The built-in CSV import (2.3): a CSV parser, the column mapping, the
// record-key rule (design §8.3) and a competition file written as YAML, so
// that a host's spreadsheet follows the same path as every other source.

export function parseCSV(text: string): string[][] {
  const rows: string[][] = [];
  let row: string[] = [];
  let field = '';
  let quoted = false;
  for (let i = 0; i < text.length; i++) {
    const c = text[i];
    if (quoted) {
      if (c === '"') {
        if (text[i + 1] === '"') { field += '"'; i++; } else quoted = false;
      } else field += c;
    } else if (c === '"') quoted = true;
    else if (c === ',') { row.push(field); field = ''; }
    else if (c === '\n' || c === '\r') {
      if (c === '\r' && text[i + 1] === '\n') i++;
      row.push(field); field = '';
      if (row.some((x) => x.trim() !== '')) rows.push(row);
      row = [];
    } else field += c;
  }
  row.push(field);
  if (row.some((x) => x.trim() !== '')) rows.push(row);
  return rows;
}

/** The fields a column may map to. */
export const fields = ['ignore', 'first_name', 'last_name', 'name', 'bib', 'team', 'gender', 'age_group', 'experience', 'contact', 'event', 'ring', 'style', 'declared'] as const;
export type Field = typeof fields[number];

/** Recognised headers (2.3): the mapping is proposed from them. */
export const known: Record<string, Field> = {
  'first name': 'first_name', 'firstname': 'first_name', 'given name': 'first_name',
  'last name': 'last_name', 'lastname': 'last_name', 'surname': 'last_name', 'family name': 'last_name',
  'name': 'name', 'competitor': 'name', 'athlete': 'name',
  'bib': 'bib', 'number': 'bib', 'registration': 'bib', 'reg': 'bib', 'id': 'bib',
  'team': 'team', 'school': 'team', 'club': 'team',
  'gender': 'gender', 'sex': 'gender',
  'age': 'age_group', 'age group': 'age_group', 'division': 'age_group',
  'experience': 'experience', 'level': 'experience',
  'contact': 'contact', 'email': 'contact', 'phone': 'contact',
  'event': 'event', 'category': 'event',
  'ring': 'ring', 'style': 'style', 'nandu': 'declared', 'declared': 'declared', 'difficulty': 'declared',
};

export function proposeMapping(header: string[]): Field[] {
  return header.map((h) => known[h.trim().toLowerCase()] || 'ignore');
}

/**
 * The normalised name a record key is made of (design §8.3): lower case without
 * accents, the letters and digits of every script kept and everything else a
 * hyphen. Taking the accents off takes Korean and kana apart, and the last step
 * puts them together again.
 */
export function normalize(s: string): string {
  return s.normalize('NFD').replace(/[\u0300-\u036f]/g, '').toLowerCase().replace(/[^\p{L}\p{M}\p{N}]+/gu, '-').replace(/^-|-$/g, '').normalize('NFC');
}

export interface CSVOptions {
  ringKey: string; ringName: string; rulesetID: string; rulesetVersion: number; source: string;
  /** Whether consecutive rows with the same event form one event in row order (true) or events are sorted by name. */
  byRow: boolean;
}

/** Something said of a row of the CSV: a key of the text catalogs, with what it names. */
export interface Problem { row: number; text: string; params?: Record<string, string> }

/**
 * Builds a competition file from the rows and mapping. The record-key rule:
 * a competitor's key is the bib when a bib column is mapped and filled,
 * otherwise the normalised name plus team; an event's key is the ring key
 * plus the normalised event name; an entry's key is event/competitor.
 *
 * Rows that give one key are one record, under the name of the first. A row
 * with another name than that is listed (2.3), once for each name: names are the
 * same when they differ in case and spacing only, and not when they differ in
 * accents, which the key leaves out.
 */
export function buildFile(rows: string[][], mapping: Field[], opts: CSVOptions): { yaml: string; problems: Problem[]; counts: { competitors: number; events: number; entries: number } } {
  const problems: Problem[] = [];
  const idx = (f: Field) => mapping.indexOf(f);
  const get = (row: string[], f: Field) => { const i = idx(f); return i < 0 || i >= row.length ? '' : row[i].trim(); };
  const competitors = new Map<string, Record<string, unknown>>();
  const events = new Map<string, Record<string, unknown>>();
  const entries: Record<string, unknown>[] = [];
  const entryKeys = new Set<string>();
  const labels: Record<string, Set<string>> = { gender: new Set(), 'age-group': new Set(), experience: new Set() };
  const rings = new Map<string, string>();
  const names = new Map<string, { first: string; seen: Set<string> }>();
  const named = (row: number, text: string, key: string, name: string) => {
    const plain = name.normalize('NFC').toLowerCase().replace(/\s+/g, '');
    const earlier = names.get(text + key);
    if (!earlier) { names.set(text + key, { first: name, seen: new Set([plain]) }); return; }
    if (earlier.seen.has(plain)) return;
    earlier.seen.add(plain);
    problems.push({ row, text, params: { name, first: earlier.first, key } });
  };
  rows.slice(1).forEach((row, n) => {
    const line = n + 2;
    let name = get(row, 'name');
    if (!name) name = (get(row, 'first_name') + ' ' + get(row, 'last_name')).trim();
    const event = get(row, 'event');
    if (!name) { problems.push({ row: line, text: 'org.import.csv.no_name' }); return; }
    if (!event) { problems.push({ row: line, text: 'org.import.csv.no_event' }); return; }
    const bib = get(row, 'bib'), team = get(row, 'team');
    const gender = get(row, 'gender'), age = get(row, 'age_group'), exp = get(row, 'experience');
    const ringName = get(row, 'ring') || opts.ringName;
    const ringKey = get(row, 'ring') ? normalize(get(row, 'ring')) : opts.ringKey;
    if (!rings.has(ringKey)) rings.set(ringKey, ringName);
    named(line, 'org.import.csv.same_ring', ringKey, ringName);
    const ckey = bib ? normalize(bib) : normalize(name + (team ? ' ' + team : ''));
    named(line, 'org.import.csv.same_competitor', ckey, name);
    if (!competitors.has(ckey)) {
      const c: Record<string, unknown> = { key: ckey, name };
      if (bib) c.bib = bib;
      if (team) c.team = team;
      if (gender) { c.gender = gender; labels.gender.add(gender); }
      if (age) { c['age-group'] = age; labels['age-group'].add(age); }
      if (exp) { c.experience = exp; labels.experience.add(exp); }
      const contact = get(row, 'contact');
      if (contact) c.contact = contact;
      competitors.set(ckey, c);
    }
    const ekey = ringKey + '/' + normalize(event);
    named(line, 'org.import.csv.same_event', ekey, event);
    if (!events.has(ekey)) {
      const e: Record<string, unknown> = { key: ekey, name: event, ring: ringKey, ruleset: { id: opts.rulesetID, version: opts.rulesetVersion } };
      const style = get(row, 'style');
      if (style) e.style = style;
      const el: Record<string, string> = {};
      if (gender) el.gender = gender;
      if (age) el['age-group'] = age;
      if (exp) el.experience = exp;
      if (Object.keys(el).length) e.labels = el;
      events.set(ekey, e);
    }
    const key = ekey + '/' + ckey;
    if (entryKeys.has(key)) { problems.push({ row: line, text: 'org.import.csv.twice', params: { name, event } }); return; }
    entryKeys.add(key);
    const entry: Record<string, unknown> = { key, event: ekey, competitor: ckey };
    const declared = get(row, 'declared');
    if (declared) entry.declared = { sections: declared.split(';').map((s) => s.trim()) };
    entries.push(entry);
  });
  if (!rings.size) rings.set(opts.ringKey, opts.ringName);
  const doc: Record<string, unknown> = { format: 'tpz-competition', version: 1, source: opts.source };
  const lab: Record<string, string[]> = {};
  for (const k of Object.keys(labels)) if (labels[k].size) lab[k] = Array.from(labels[k]);
  if (Object.keys(lab).length) doc.labels = lab;
  doc.rings = Array.from(rings.entries()).map(([key, name]) => ({ key, name }));
  doc.competitors = Array.from(competitors.values());
  doc.events = opts.byRow ? Array.from(events.values()) : Array.from(events.values()).sort((a, b) => String(a.name).localeCompare(String(b.name)));
  doc.entries = entries;
  return { yaml: toYAML(doc), problems, counts: { competitors: competitors.size, events: events.size, entries: entries.length } };
}

/** A small YAML writer for the file's shape: maps, lists and scalars. */
export function toYAML(v: unknown, indent = 0): string {
  const pad = '  '.repeat(indent);
  if (Array.isArray(v)) {
    if (!v.length) return '[]';
    return v.map((item) => {
      if (item !== null && typeof item === 'object') {
        const body = toYAML(item, indent + 1);
        return pad + '- ' + body.replace(/^\s+/, '');
      }
      return pad + '- ' + scalar(item);
    }).join('\n');
  }
  if (v !== null && typeof v === 'object') {
    const keys = Object.keys(v as Record<string, unknown>);
    return keys.map((k) => {
      const val = (v as Record<string, unknown>)[k];
      if (val !== null && typeof val === 'object' && (Array.isArray(val) ? val.length : Object.keys(val as object).length)) {
        return pad + k + ':\n' + toYAML(val, indent + 1);
      }
      return pad + k + ': ' + (val !== null && typeof val === 'object' ? (Array.isArray(val) ? '[]' : '{}') : scalar(val));
    }).join('\n');
  }
  return pad + scalar(v);
}

/**
 * A scalar as YAML. A string is written plain only when it is certain to be
 * read back as the same string: it starts with a letter and holds nothing
 * but letters, digits, spaces and `_ . / -`, which is what names, teams and
 * keys nearly always are, and it is not a word YAML reads as something else.
 * Every other string is written as a JSON string, which is a YAML
 * double-quoted scalar: a list of what must be quoted is never complete (a
 * line break inside a spreadsheet cell, `0x10`, a date), and a list of what
 * need not be is short.
 */
function scalar(v: unknown): string {
  if (typeof v === 'number' || typeof v === 'boolean') return String(v);
  const s = String(v);
  if (/^\p{L}[\p{L}\p{N} _./-]*$/u.test(s) && !s.endsWith(' ') && !/^(true|false|null|yes|no|on|off|y|n)$/i.test(s)) return s;
  // JSON leaves a few characters as they are that YAML does not allow
  // unescaped, or reads as a line break.
  return JSON.stringify(s).replace(/[\u007f-\u009f\u2028\u2029\ufeff]/g, (c) => '\\u' + c.charCodeAt(0).toString(16).padStart(4, '0'));
}
