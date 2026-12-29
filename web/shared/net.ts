// What every application needs to reach the server that served its page: the
// address of the sync gateway, the version the page was built as, a name for
// what the application keeps on the device, the organizer's session token,
// and a file saved from an endpoint. Nothing here holds any state.

/** The sync gateway of the server that served the page. */
export const wsURL = (location.protocol === 'https:' ? 'wss://' : 'ws://') + location.host + '/ws';

/** The version the server stamped into the page (19.2). */
export function pageVersion(): string {
  const m = document.querySelector('meta[name="tpz-version"]');
  const v = m ? m.getAttribute('content') || '' : '';
  return v && v !== '__TPZ_VERSION__' ? v : 'dev';
}

export const appVersion = pageVersion();

/**
 * The name of an application's own store on the device (the sync module's
 * queue): one per application and per server address, so that the ring-side
 * applications, which share theirs, and the others never read one another's.
 */
export function storageKey(app = ''): string {
  return 'tpz-' + (app ? app + '-' : '') + location.host.replace(/[^a-z0-9]/gi, '_');
}

/** The organizer's session token, kept on the device from the sign-in until the sign-out. */
export function sessionToken(): string {
  try { return localStorage.getItem('tpz-session') || ''; } catch { return ''; }
}

export function setSessionToken(token: string): void {
  try { if (token) localStorage.setItem('tpz-session', token); else localStorage.removeItem('tpz-session'); } catch { /* none */ }
}

/** The request header that carries a session token; none without a token. */
export function bearer(token: string): Record<string, string> {
  return token ? { Authorization: 'Bearer ' + token } : {};
}

/** Saves a blob as a file of the given name. */
export function saveBlob(blob: Blob, filename: string): void {
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url; a.download = filename; a.click();
  window.setTimeout(() => URL.revokeObjectURL(url), 1000);
}

/**
 * A file download of an endpoint, with the session token when there is one
 * (15.5). Without a name it is saved under the one the server gives it. An
 * endpoint that refuses saves nothing: its answer is an error, not the file.
 */
export async function download(path: string, filename: string | undefined, token: string): Promise<void> {
  const r = await fetch(path, { headers: bearer(token) });
  if (!r.ok) return;
  saveBlob(await r.blob(), filename || servedName(r));
}

/** The file name an answer gives; one that is not plain ASCII comes percent-encoded. */
function servedName(r: Response): string {
  const header = r.headers.get('Content-Disposition') || '';
  const encoded = /filename\*=utf-8''([^;]+)/i.exec(header);
  const plain = /filename="?([^";]+)"?/i.exec(header);
  return encoded ? decodeURIComponent(encoded[1]) : plain ? plain[1] : 'download';
}
