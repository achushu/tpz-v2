// What a score judge sees of routines that are over: the ring's last result
// (7.8), and with it the event's earlier ones (7.12). Both show the
// same card: the competitor, the judge's own score, the panel's
// result and the difference. Never another judge's score, and nothing here is
// worked out: the server gives each number as it is shown.
import type { ComponentChildren } from 'preact';
import { useLayoutEffect, useRef, useState } from 'preact/hooks';
import { t } from '../../shared/i18n';
import { atPlaces, floorClass, floorLabel, formatScore } from '../../shared/ui';
import type { Comparison, JudgedResult, JudgedView, Range, Routine } from '../../shared/types';

/** A minus sign for a hyphen, as wide as the plus it stands over in the next card. */
const signed = (diff: string): string => diff.replace(/^-/, '\u2212');

/**
 * One routine as the judge judged it. A value that is undefined is not the
 * judge's to see and has no place on the card; an empty one was never given.
 * `testid` begins the test ids of the card and its values.
 */
export function ScoreCard(props: { testid: string; entry: string; name: string; floor?: string; own?: string; result?: string; diff?: string; final?: string }) {
  const cell = (label: string, value: string | undefined, id: string, big?: boolean) => (value === undefined ? null : (
    <div class={big ? 'own' : ''}><small>{label}</small><span class="n" data-testid={`${props.testid}-${id}`}>{value || '\u2014'}</span></div>
  ));
  return (
    <div class={`score-card ${floorClass(props)}`} data-testid={props.testid + '-card'} data-entry={props.entry}>
      <div class="name" title={props.name}>{props.floor ? <span class="floor-tag">{floorLabel(props.floor)}</span> : null}{props.name}</div>
      <div class="values">
        {cell(t('previous.you'), props.own, 'own', true)}
        {cell(t('previous.result'), props.result, 'panel')}
        {cell(t('previous.diff'), props.diff === undefined ? undefined : signed(props.diff), 'diff')}
        {cell(t('score.published.final'), props.final, 'final')}
      </div>
    </div>
  );
}

/**
 * The ring's last published routine (7.8), and with it its partner's when the
 * two were a pair and both are published (23.5), Front first. It stands until
 * the next publish. It may be of an earlier event, so it is no part of the list.
 */
export function LastResult(props: { last: Comparison; partner?: Comparison; range?: Range }) {
  const { last, partner } = props;
  const shown = partner ? (last.floor === 'back' ? [partner, last] : [last, partner]) : [last];
  return (
    <section class="comparison" data-testid="comparison">
      <h3>{t('score.published.last')}</h3>
      <div class="score-cards">
        {shown.map((c) => (
          <ScoreCard key={c.entry} testid="comparison" entry={c.entry} name={c.competitor} floor={c.floor}
            own={c.own && c.own.length ? c.own.map((v) => formatScore(v, props.range)).join(', ') : undefined}
            result={c.component ? atPlaces(c.component, c.places || 0) : undefined} diff={c.diff} final={c.result} />
        ))}
      </div>
    </section>
  );
}

// ---- the event's earlier results ----

type Order = 'recent' | 'oldest' | 'highest' | 'lowest';
const orders: Order[] = ['recent', 'oldest', 'highest', 'lowest'];
const orderKey = 'tpz-previous-order';

function readOrder(): Order {
  try { const v = localStorage.getItem(orderKey) as Order; return orders.includes(v) ? v : 'recent'; } catch { return 'recent'; }
}
function writeOrder(o: Order): void {
  try { localStorage.setItem(orderKey, o); } catch { /* no storage: the choice lasts the page */ }
}

/** The results in an order; the server sends them oldest first, and equal ones stand most recent first. */
function sorted(results: JudgedResult[], order: Order): JudgedResult[] {
  if (order === 'oldest') return results;
  const recent = results.slice().reverse();
  if (order === 'recent') return recent;
  const by = order === 'highest' ? -1 : 1;
  return recent.sort((a, b) => by * (Number(a.result || 0) - Number(b.result || 0)));
}

/**
 * The published routines of the events on the floor as the judge judged them
 * (7.12): one list, or for a pair of two events one for each (23.1). `rows` is
 * how many rows of cards are shown, as many to a row as fit; the rest are
 * counted. The limit comes after the sorting, so that the highest shown is the
 * highest of the whole event.
 */
export function PreviousResults(props: { judged: JudgedView | null; routines: Routine[]; rows: number }) {
  const [order, setOrder] = useState<Order>(readOrder);
  // The view of an event that has left the floor may stand here for a moment.
  const events = ((props.judged && props.judged.events) || []).filter((e) => e.results.length && props.routines.some((r) => r.event.id === e.id));
  if (!events.length) return null;
  const choose = (o: Order) => { setOrder(o); writeOrder(o); };
  // Nothing to sort by where the ruleset keeps the panel's result from the judge.
  const results = events.some((e) => e.results.some((r) => r.result));
  const shown: Order = results || order === 'oldest' ? order : 'recent';
  const several = new Set(props.routines.map((r) => r.event.id)).size > 1;
  const bar = (
    <div class="sort-bar">
      <SortButton testid="previous-sort-time" first="recent" second="oldest" order={shown} choose={choose} />
      {results ? <SortButton testid="previous-sort-result" first="highest" second="lowest" order={shown} choose={choose} /> : null}
    </div>
  );
  // One order for both lists of a pair, whose buttons then stand over both.
  return (
    <div class="previous" data-testid="previous">
      {events.length > 1 ? bar : null}
      {events.map((e) => (
        <EventResults key={e.id} title={several ? t('previous.title.of', { event: e.name }) : t('previous.title')} results={sorted(e.results, shown)} rows={props.rows}>
          {events.length > 1 ? null : bar}
        </EventResults>
      ))}
    </div>
  );
}

/**
 * One of the two orders: pressed, it is in force, and a touch turns it round; otherwise a touch changes to it.
 * The order by result has one name both ways, and its arrow says which.
 */
function SortButton(props: { testid: string; first: Order; second: Order; order: Order; choose: (o: Order) => void }) {
  const { first, second, order } = props;
  const on = order === first || order === second;
  const now = order === second ? second : first;
  return (
    <button type="button" class={`btn sort ${on ? 'on' : ''}`} aria-pressed={on} data-testid={props.testid} data-order={now}
      onClick={() => props.choose(on && now === first ? second : first)}>
      {t(first === 'highest' ? 'previous.ranking' : 'previous.' + now)}{on ? <span aria-hidden="true"> {now === first ? '\u2193' : '\u2191'}</span> : null}
    </button>
  );
}

/** The narrowest a card is, and the space between two (app.css, .score-cards). */
const cardWidth = 190, cardGap = 8;

function EventResults(props: { title: string; results: JudgedResult[]; rows: number; children?: ComponentChildren }) {
  const list = useRef<HTMLDivElement>(null);
  const [columns, setColumns] = useState(1);
  useLayoutEffect(() => {
    const el = list.current;
    if (!el) return;
    const measure = () => setColumns(Math.max(1, Math.floor((el.clientWidth + cardGap) / (cardWidth + cardGap))));
    measure();
    const size = new ResizeObserver(measure);
    size.observe(el);
    return () => size.disconnect();
  }, []);
  const shown = props.results.slice(0, props.rows * columns);
  const hidden = props.results.length - shown.length;
  return (
    <section data-testid="previous-event">
      <div class="previous-head">
        <h3 data-testid="previous-title">{props.title}{hidden ? ' ' + t('previous.hidden', { n: hidden }) : ''}</h3>
        {props.children}
      </div>
      <div class="score-cards" ref={list} style={{ gridTemplateColumns: `repeat(${columns}, minmax(0, 1fr))` }}>
        {shown.map((r) => <ScoreCard key={r.entry} testid="previous" entry={r.entry} name={r.competitor} own={r.own || ''} result={r.result} diff={r.result ? r.diff || '' : undefined} />)}
      </div>
    </section>
  );
}
