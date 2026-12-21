// Text catalogs (20.5): every user-visible string lives in text/<lang>.json,
// fetched once; the language is chosen per device and survives reloads.
import { Store } from './store';

export type Lang = 'en' | 'zh';
export const languages: Lang[] = ['en', 'zh'];

const catalogs: Partial<Record<Lang, Record<string, string>>> = {};
export const language = new Store<Lang>(readStored());

function readStored(): Lang {
  try {
    const l = localStorage.getItem('tpz-language');
    if (l === 'en' || l === 'zh') return l;
  } catch { /* no storage */ }
  return 'en';
}

export async function loadLanguage(l: Lang): Promise<void> {
  if (!catalogs[l]) {
    const r = await fetch(`/text/${l}.json`, { cache: 'no-cache' });
    catalogs[l] = (await r.json()) as Record<string, string>;
  }
  try { localStorage.setItem('tpz-language', l); } catch { /* no storage */ }
  document.documentElement.lang = l === 'zh' ? 'zh-CN' : 'en';
  language.set(l);
}

/** The text for a key, with {name} placeholders filled; the key itself when missing. */
export function t(key: string, params?: Record<string, string | number>): string {
  const c = catalogs[language.get()] || catalogs.en;
  let s = (c && c[key]) || (catalogs.en && catalogs.en[key]) || key;
  if (params) for (const k of Object.keys(params)) s = s.split('{' + k + '}').join(String(params[k]));
  return s;
}

/**
 * The text for a key, or `fallback` where no catalog has it: for a value the
 * server names (a status, a rating, a kind), which may be one this page has
 * no text for and is then shown as it came.
 */
export function textOr(key: string, fallback: string): string {
  const c = catalogs[language.get()];
  return (c && c[key]) || (catalogs.en && catalogs.en[key]) || fallback;
}

/** A name from a per-language map, in the device's language or any (20.5). */
export function nameOf(names: Record<string, string> | undefined, fallback = ''): string {
  if (!names) return fallback;
  return names[language.get()] || names.en || Object.values(names)[0] || fallback;
}
