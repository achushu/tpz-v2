// Guides (20.13): the guides of docs/ as the build converted them
// (guides.mjs), beside their list and a search over all of them. They are
// fetched ahead (org.ts), so that they can be read while the server is away.
import { useEffect, useRef, useState } from 'preact/hooks';
import { language, t } from '../../../shared/i18n';
import type { Guide, GuideGroup } from '../../../shared/orgtypes';
import { useShellEdges } from '../../../shared/reference';
import { useStore } from '../../../shared/store';
import { Button } from '../../../shared/ui';
import { keepPlace, placeOf } from '../address';
import { guides } from '../org';

/** Brings a place of the guide into view; the stylesheet keeps it clear of the header. */
function show(anchor: string): void {
  const el = document.getElementById('guide-' + anchor);
  if (el) el.scrollIntoView();
}

/**
 * `part` is the guide and the place in it (`judge-guide/the-screen`), and
 * `entry` the number of the history's entry it is shown for (20.14).
 */
export function GuidesPage(props: { part: string; entry: number }) {
  const { part, entry } = props;
  const loaded = useStore(guides);
  useStore(language);
  const page = useRef<HTMLDivElement>(null);
  useShellEdges(page);
  const cut = part.indexOf('/');
  const anchor = cut < 0 ? '' : part.slice(cut + 1);
  const groups = Array.isArray(loaded) ? loaded : [];
  const all = groups.flatMap((g) => g.guides);
  const open = all.find((g) => g.id === (cut < 0 ? part : part.slice(0, cut))) || all[0];

  // The page puts the reader where they were, so the browser must not.
  useEffect(() => {
    history.scrollRestoration = 'manual';
    return () => { history.scrollRestoration = 'auto'; };
  }, []);
  useEffect(() => {
    if (!open) return;
    const place = placeOf(entry);
    if (place !== null) window.scrollTo(0, place);
    else if (anchor) show(anchor);
    else window.scrollTo(0, 0);
    // Where the entry is left is noted at popstate, when the address has changed and the page has
    // not, and at pagehide, when the application itself is left.
    const left = () => keepPlace(entry, window.scrollY);
    window.addEventListener('popstate', left);
    window.addEventListener('pagehide', left);
    return () => { window.removeEventListener('popstate', left); window.removeEventListener('pagehide', left); };
  }, [part, entry, !open]);

  // A place chosen again changes no address, and is brought into view all the same.
  const again = (e: MouseEvent) => {
    const link = (e.target as Element).closest('a');
    if (!link || link.hash !== location.hash || e.ctrlKey || e.metaKey || e.shiftKey) return;
    e.preventDefault();
    if (anchor) show(anchor); else window.scrollTo(0, 0);
  };

  return (
    <div class="guides" ref={page} onClick={again} data-testid="guides">
      {open ? (
        <>
          <Column groups={groups} open={open} />
          <div class="guide-page">
            {language.get() !== 'en' ? <p class="muted" data-testid="guides-english">{t('org.guides.english')}</p> : null}
            {/* The project's own files, converted at the build: nothing anybody typed is in it. */}
            <article class="card guide-text" lang="en" dangerouslySetInnerHTML={{ __html: open.html }} data-testid="guide-text" />
          </div>
          <Button class="guides-top" onClick={() => window.scrollTo(0, 0)} testid="guides-top">{t('org.guides.top')}</Button>
        </>
      ) : loaded === 'failed' ? <p data-testid="guides-missing">{t('org.guides.missing')}</p> : <p class="muted">{t('join.opening')}</p>}
    </div>
  );
}

/** The search box, and under it the list of the guides or, while something is typed, what is found. */
function Column(props: { groups: GuideGroup[]; open: Guide }) {
  const [typed, setTyped] = useState('');
  const sought = typed.trim().toLowerCase();
  return (
    <aside class="guide-column">
      <input type="search" value={typed} placeholder={t('org.guides.search')} aria-label={t('org.guides.search')} onInput={(e) => setTyped(e.currentTarget.value)} data-testid="guide-search" />
      {sought ? <Results groups={props.groups} sought={sought} /> : (
        <nav class="guide-list" aria-label={t('org.nav.guides')} data-testid="guide-list">
          {props.groups.map((g) => (
            <section key={g.id}>
              <h3>{t('org.guides.group.' + g.id)}</h3>
              <ul>
                {g.guides.map((x) => (
                  <li key={x.id}>
                    <a href={'#guides/' + x.id} aria-current={x === props.open ? 'page' : undefined}>{x.title}</a>
                    {x === props.open ? <ul>{x.sections.map((s) => <li key={s.id}><a href={`#guides/${x.id}/${s.id}`}>{s.title}</a></li>)}</ul> : null}
                  </li>
                ))}
              </ul>
            </section>
          ))}
        </nav>
      )}
    </aside>
  );
}

/** The headings and the words in bold that hold what is typed, under the name of their guide: the headings first. */
function Results(props: { groups: GuideGroup[]; sought: string }) {
  const found = props.groups.flatMap((g) => g.guides).map((guide) => {
    const terms = guide.terms.filter((x) => x.text.toLowerCase().includes(props.sought));
    return { guide, terms: terms.filter((x) => x.heading).concat(terms.filter((x) => !x.heading)) };
  }).filter((x) => x.terms.length);
  if (!found.length) return <p class="muted" data-testid="guide-nothing">{t('org.guides.nothing')}</p>;
  return (
    <div class="guide-list" data-testid="guide-results">
      {found.map(({ guide, terms }) => (
        <section key={guide.id}>
          <h3>{guide.title}</h3>
          <ul>
            {terms.map((x) => (
              <li key={x.id}>
                <a href={`#guides/${guide.id}/${x.id}`}>{x.heading ? <strong>{x.text}</strong> : x.text}{x.section ? <small>{x.section}</small> : null}</a>
              </li>
            ))}
          </ul>
        </section>
      ))}
    </div>
  );
}
