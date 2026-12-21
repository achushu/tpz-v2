// One competitor chosen from all of them (13.1, 20.17): the list, and above a
// handful a box that narrows it by name, bib or team. An event's new entry
// and a merge's target are both chosen with it.
import { useState } from 'preact/hooks';
import { t } from '../../shared/i18n';
import type { CompetitorRecord } from '../../shared/orgtypes';

/** A competitor as a list names one: the name, the bib and the team that tell two of a name apart. */
export function competitorLabel(c: CompetitorRecord): string {
  return c.name + (c.bib ? ' #' + c.bib : '') + (c.team ? ' · ' + c.team : '');
}

// Below this many the list is read at a glance and needs no search.
const searchFrom = 9;

export function CompetitorChoice(props: { competitors: CompetitorRecord[]; value: string; onChange: (id: string) => void; placeholder: string; testid: string }) {
  const [search, setSearch] = useState('');
  const matches = (text: string) => {
    const want = text.trim().toLowerCase();
    return want ? props.competitors.filter((c) => (c.name + ' ' + c.bib + ' ' + c.team).toLowerCase().includes(want)) : props.competitors;
  };
  const shown = matches(search);
  // A search that leaves one competitor has chosen them; one that leaves out the chosen has let them go.
  const type = (text: string) => {
    setSearch(text);
    const left = matches(text);
    if (text.trim() && left.length === 1) props.onChange(left[0].id);
    else if (props.value && !left.some((c) => c.id === props.value)) props.onChange('');
  };
  return (
    <span class="choice">
      {props.competitors.length >= searchFrom ? (
        <input type="search" value={search} placeholder={t('org.choice.search')} aria-label={t('org.choice.search')} onInput={(e) => type((e.target as HTMLInputElement).value)} data-testid={props.testid + '-search'} />
      ) : null}
      <select value={props.value} onChange={(e) => props.onChange((e.target as HTMLSelectElement).value)} data-testid={props.testid}>
        <option value="">{props.placeholder}{search.trim() ? ` (${shown.length})` : ''}</option>
        {shown.map((c) => <option key={c.id} value={c.id}>{competitorLabel(c)}</option>)}
      </select>
    </span>
  );
}
