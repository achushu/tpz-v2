// Ruleset definitions as the applications need them: fetched from
// /api/ruleset once per version and cached (3.7: no per-ruleset client code,
// the definition drives the views).
import { Store } from './store';
import type { CodeEntry, Definition, RulesetRef } from './types';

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
 * The hint for a code once entered (8.2): the technique it belongs to, which
 * a judge recognises sooner than the deduction's wording, for the style
 * group where the table gives one, else the general one; the code's name
 * where the rules name no technique.
 */
export function codeHint(e: CodeEntry, styleGroup: string): Record<string, string> {
  const v = e['by-style'] && e['by-style'][styleGroup];
  if (v && v.technique && Object.keys(v.technique).length) return v.technique;
  if (e.technique && Object.keys(e.technique).length) return e.technique;
  return codeFor(e, styleGroup).names;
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
  if (!code) return null;
  const tables = def['code-tables'] || {};
  const ids = deductionTables(def);
  for (const id of ids) {
    const e = tables[id].codes.find((c) => String(c.code) === code);
    if (e) return e;
  }
  for (const id of ids) {
    const e = foldFind(tables[id].codes, code);
    if (e) return e;
  }
  return null;
}
