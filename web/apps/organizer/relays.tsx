// The relays (25.5, 25.14, 20.14) as the organizer's pages list them: each key's
// name, when its relay last fetched the feed and how far behind it is. The
// operations view shows the list as status; Results → Public shows the same
// list where the keys are issued, with Revoke.
import { t } from '../../shared/i18n';
import { Button } from '../../shared/ui';
import type { RelayStatus } from '../../shared/orgtypes';
import { ago } from './org';

export function RelayList(props: { relays: RelayStatus[]; /** Given where keys are managed: revokes one. */ onRevoke?: (id: string) => void; testid: (id: string) => string }) {
  return (
    <table class="board small">
      <thead><tr><th>{t('results.relays.name')}</th><th>{t('results.relays.last_fetch')}</th><th>{t('results.relays.behind')}</th><th /></tr></thead>
      <tbody>
        {props.relays.map((k) => (
          <tr key={k.id} data-testid={props.testid(k.id)} class={k.revoked ? 'retired' : ''}>
            <td>{k.name}{k.revoked ? ' · ' + t('results.relays.revoked') : ''}</td>
            <td>{k.last_fetch ? <span>{new Date(k.last_fetch).toLocaleTimeString()} <small class="muted">{ago(k.last_fetch)}</small></span> : t('results.relays.never')}</td>
            <td>{k.last_fetch ? k.behind : ''}</td>
            <td>
              {k.revoked ? null : k.stopped ? <span class="rating failing">{t('results.relays.stopped')}</span> : k.last_fetch ? <span class="rating good">{t('results.relays.fetching')}</span> : null}
              {props.onRevoke && !k.revoked ? <Button onClick={() => props.onRevoke!(k.id)} testid="key-revoke">{t('results.relays.revoke')}</Button> : null}
            </td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}
