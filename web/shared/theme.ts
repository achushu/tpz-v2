// The competition's theme (2.1, 20.6): the organizer sets it, the server
// sends it in every application's view, and each application keeps to it
// (14.8) by naming it on the page's root element, where the stylesheet's
// [data-theme] rules read it. The last theme seen is remembered on the
// device, so a page that is opened again starts in the competition's colours
// rather than the default's until its first view arrives.

/** The themes the stylesheet knows; the first is its default. */
export const themes = ['red', 'blue', 'green', 'dark'];

const storageKey = 'tpz-theme';

/**
 * Puts the page in a theme. A view that names none (no competition yet)
 * leaves the page as it is; a name the stylesheet does not know shows the
 * default.
 */
export function applyTheme(theme: string | null | undefined): void {
  if (!theme) return;
  const root = document.documentElement;
  if (root.getAttribute('data-theme') === theme) return;
  root.setAttribute('data-theme', theme);
  try { localStorage.setItem(storageKey, theme); } catch { /* no storage */ }
}

try { applyTheme(localStorage.getItem(storageKey)); } catch { /* no storage */ }
