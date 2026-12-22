// Ruleset definitions as the applications need them: fetched from
// /api/ruleset once per version and cached (3.7: no per-ruleset client code,
// the definition drives the views).
import { Store } from './store';
import type { CodeEntry, CodeTable, Definition, MarkTimeline, RulesetRef } from './types';

const defs = new Map<string, Definition>();
const loading = new Map<string, Promise<Definition | null>>();
/** Bumped when a definition arrives, so views re-render. */
export const rulesetsLoaded = new Store(0);

export function refKey(ref: RulesetRef): string { return `${ref.id}/${ref.version}`; }

export function definition(ref: RulesetRef | undefined): Definition | null {
  if (!ref) return null;
  const d = defs.get(refKey(ref));
  if (!d && !loading.has(refKey(ref))) void load(ref);
  return d || null;
}

export async function load(ref: RulesetRef): Promise<Definition | null> {
  const key = refKey(ref);
  const have = loading.get(key);
  if (have) return have;
  const p = (async () => {
    try {
      const r = await fetch(`/api/ruleset/${encodeURIComponent(ref.id)}/${ref.version}`);
      if (!r.ok) return null;
      const d = (await r.json()) as Definition;
      defs.set(key, d);
      rulesetsLoaded.update((n) => n + 1);
      return d;
    } catch {
      loading.delete(key);
      return null;
    }
  })();
  loading.set(key, p);
  return p;
}

export function styleGroupOf(def: Definition, style: string | undefined): string {
  if (!style || !def['style-groups']) return '';
  for (const g of Object.keys(def['style-groups'])) if (def['style-groups'][g].includes(style)) return g;
  return '';
}

/** A code's value, grade and names for a style group, as ruleset.CodeEntry.For. */
export function codeFor(e: CodeEntry, styleGroup: string): { value: string; grade: string; names: Record<string, string> } {
  let value = e.value, grade = e.grade || '', names = e.names || {};
  const v = e['by-style'] && e['by-style'][styleGroup];
  if (v) {
    if (v.value) value = v.value;
    if (v.grade) grade = v.grade;
    if (v.names && Object.keys(v.names).length) names = v.names;
  }
  return { value, grade, names };
}

/**
 * A code's short name for a style group, as ruleset.CodeEntry.ShortFor (3.11):
 * the group's own before the general one, language by language. Empty where
 * the table gives none; it holds only the languages the table wrote.
 */
export function shortFor(e: CodeEntry, styleGroup: string): Record<string, string> {
  const v = e['by-style'] && e['by-style'][styleGroup];
  return { ...(e.short || {}), ...((v && v.short) || {}) };
}

/**
 * A name with its short one laid over it (3.11): the short name in the
 * languages the table wrote one in, the longer name in any other. Give the
 * result to `nameOf`; a short name is never read through `nameOf` alone where
 * it stands in for a name, since that would show its English to a reader whose
 * language has only the longer one.
 */
export function shortOver(names: Record<string, string> | null | undefined, short: Record<string, string> | null | undefined): Record<string, string> {
  return { ...(names || {}), ...(short || {}) };
}

/** A deduction code's name for a style group, by its short one where the table has one (11.14). */
export function codeName(e: CodeEntry, styleGroup: string): Record<string, string> {
  return shortOver(codeFor(e, styleGroup).names, shortFor(e, styleGroup));
}

/**
 * The hint for a code once entered (8.2): its short name where the table
 * gives one (3.11); else the technique it belongs to, which a judge
 * recognises sooner than the deduction's wording, for the style group where
 * the table gives one, else the general one; the code's name where the rules
 * name no technique.
 */
export function codeHint(e: CodeEntry, styleGroup: string): Record<string, string> {
  const v = e['by-style'] && e['by-style'][styleGroup];
  const long = v && v.technique && Object.keys(v.technique).length ? v.technique
    : e.technique && Object.keys(e.technique).length ? e.technique
      : codeFor(e, styleGroup).names;
  return shortOver(long, shortFor(e, styleGroup));
}

/**
 * Whether a code of a table applies to an event style, as
 * ruleset.Definition.CodeApplies has it (3.10): an event with no style, and a
 * style of a group the table names in all-codes, take every code; otherwise
 * the style's group must be one the code's by-style names, where it names any,
 * and the style one of the code's styles, where it has them. The rule is the
 * definition's; this reads it. It says what a reference chart lists, and
 * restricts nothing: every code of the table is accepted (8.2).
 */
export function appliesTo(def: Definition, table: CodeTable, e: CodeEntry, style: string | undefined): boolean {
  if (!style) return true;
  const group = styleGroupOf(def, style);
  if ((table['all-codes'] || []).includes(group)) return true;
  const by = e['by-style'];
  if (by && Object.keys(by).length && !by[group]) return false;
  const styles = e.styles || [];
  return !styles.length || styles.includes(style);
}

/** One heading of a reference chart and its codes; `names` is null for the codes under no heading. */
export interface ReferenceSection { names: Record<string, string> | null; rows: { entry: CodeEntry; applies: boolean }[] }

/**
 * A table's codes as a reference chart lists them (8.11): under the table's
 * sections, in their order, each code with whether it applies to the event's
 * style. A code under no section comes under a last heading with no name, and
 * a table without sections is one list.
 */
export function referenceCodes(def: Definition, table: string, style: string | undefined): ReferenceSection[] {
  const t = def['code-tables'] && def['code-tables'][table];
  if (!t) return [];
  const row = (entry: CodeEntry) => ({ entry, applies: appliesTo(def, t, entry, style) });
  const under: Record<string, boolean> = {};
  const out: ReferenceSection[] = [];
  for (const s of t.sections || []) {
    const rows: ReferenceSection['rows'] = [];
    for (const code of s.codes) {
      const entry = t.codes.find((c) => String(c.code) === String(code));
      if (entry && !under[String(entry.code)]) { under[String(entry.code)] = true; rows.push(row(entry)); }
    }
    out.push({ names: s.names, rows });
  }
  const rest = t.codes.filter((c) => !under[String(c.code)]).map(row);
  if (rest.length) out.push({ names: null, rows: rest });
  return out;
}

/**
 * A code among a table's entries as a person typed it: letters match in
 * either case (70a finds 70A), an exact match first. The entry's code is the
 * table's spelling, which is what gets sent and recorded.
 */
function foldFind(codes: CodeEntry[], code: string): CodeEntry | null {
  const exact = codes.find((c) => String(c.code) === code);
  if (exact) return exact;
  const lower = code.toLowerCase();
  return codes.find((c) => String(c.code).toLowerCase() === lower) || null;
}

/** Finds a deduction code in a table; null when the table has no such code. */
export function findCode(def: Definition, table: string, code: string): CodeEntry | null {
  const t = def['code-tables'] && def['code-tables'][table];
  if (!t || !code) return null;
  return foldFind(t.codes, code);
}

/**
 * Whether a longer code in the table starts with this one (letters in either
 * case): while it does, the judge may still be typing the longer code.
 */
export function codeHasLonger(def: Definition, table: string, code: string): boolean {
  const t = def['code-tables'] && def['code-tables'][table];
  if (!t || !code) return false;
  const lower = code.toLowerCase();
  return t.codes.some((c) => { const s = String(c.code).toLowerCase(); return s.length > lower.length && s.startsWith(lower); });
}

/** Whether a code of the table begins with this text or is it, letters in either case (8.13). */
export function codeBegins(def: Definition, table: string, text: string): boolean {
  const t = def['code-tables'] && def['code-tables'][table];
  if (!t) return false;
  const lower = text.toLowerCase();
  return t.codes.some((c) => String(c.code).toLowerCase().startsWith(lower));
}

/** The letters a table's codes are written with, in their own order: what a code pad has beside the digits (8.13). */
export function codeLetters(def: Definition, table: string): string[] {
  const t = def['code-tables'] && def['code-tables'][table];
  const out = new Set<string>();
  for (const c of (t && t.codes) || []) for (const ch of String(c.code).toUpperCase()) if (/[A-Z]/.test(ch)) out.add(ch);
  return Array.from(out).sort();
}

/** The ruleset's deduction tables in the server's order: predefined first, the rest by id. */
function deductionTables(def: Definition): string[] {
  const tables = def['code-tables'] || {};
  const out: string[] = [];
  for (const id of def.result.adjustments.predefined || []) if (tables[id] && !out.includes(id)) out.push(id);
  for (const id of Object.keys(tables).sort()) if (tables[id].kind === 'deduction' && !out.includes(id)) out.push(id);
  return out;
}

/**
 * A code in any of the ruleset's deduction tables, for the head judge's
 * adjustments (11.3), found as the server finds it: written exactly as given
 * in any table first, then in either case.
 */
export function findDeduction(def: Definition, code: string): CodeEntry | null {
  const found = findDeductionIn(def, code);
  return found ? found.entry : null;
}

/** findDeduction with the table the code was found in, which says what it counts on (11.3). */
export function findDeductionIn(def: Definition, code: string): { table: string; entry: CodeEntry } | null {
  if (!code) return null;
  const tables = def['code-tables'] || {};
  const ids = deductionTables(def);
  for (const id of ids) {
    const e = tables[id].codes.find((c) => String(c.code) === code);
    if (e) return { table: id, entry: e };
  }
  for (const id of ids) {
    const e = foldFind(tables[id].codes, code);
    if (e) return { table: id, entry: e };
  }
  return null;
}

/**
 * The head judge's own deduction tables, in the order a code is looked up in
 * them: those no panel's judges mark from, which is a table a panel names in
 * head-judge-codes and a table no panel is given (the IWUF choreography
 * codes, found through `predefined`).
 */
export function headJudgeTables(def: Definition): string[] {
  const marked = def.panels.filter((p) => p.input === 'timed-marks' && p.codes).map((p) => p.codes);
  return deductionTables(def).filter((id) => !marked.includes(id));
}

/** A timed-marks panel's agreement window in nanoseconds, as its marks' offsets are; 0 where it has none. */
export function agreementWindow(def: Definition, panel: string): number {
  const p = def.panels.find((x) => x.id === panel);
  const step = p && (p.aggregation || []).find((a) => a.kind === 'timed-agreement');
  return (step && step.window) || 0;
}

/**
 * The other positions' marks of a time line within the agreement window of
 * one of them, in time order: what the head judge compares that mark with
 * before correcting a code (11.16). The mark itself and its own position's
 * other marks are left out, since a mark agrees with marks of other
 * positions only (one for each position, 10.5). It lists what is near and
 * decides nothing: which deductions stand is the server's, in `deductions`.
 */
export function nearMarks(tl: MarkTimeline, mark: string, window: number): NonNullable<MarkTimeline['marks']> {
  const marks = tl.marks || [];
  const at = marks.find((m) => m.id === mark);
  if (!at) return [];
  return marks.filter((m) => m.position !== at.position && Math.abs(m.offset - at.offset) <= window);
}
