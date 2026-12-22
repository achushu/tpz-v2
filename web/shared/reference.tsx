// The reference charts (reference-charts-design.md): the sidebar both ring-side
// applications show them in, the chart of a table's codes for an event's style
// (8.11) and the cards of one code and of one declared element (11.16).
//
// Nothing here decides anything. Which codes a chart lists is the ruleset
// definition's to say (3.10, shared/ruleset.ts), every code stays accepted
// whatever a chart lists (8.2), and no row fills a box: a chart is read.
import { useEffect, useRef, useState } from 'preact/hooks';
import type { ComponentChildren } from 'preact';
import { nameOf, t } from './i18n';
import { appliesTo, codeHint, findCode, referenceCodes, styleGroupOf } from './ruleset';
import { Button } from './ui';
import type { CodeEntry, Definition, Element } from './types';

/**
 * Whether the screen is wide enough for a sidebar beside the content: at
 * least `min` pixels wide and, where asked, in landscape. On a narrower
 * screen a sidebar that is shown takes the whole screen.
 */
export function useWide(min: number, landscape?: boolean): boolean {
  const read = () => window.innerWidth >= min && (!landscape || window.innerWidth > window.innerHeight);
  const [wide, setWide] = useState(read);
  useEffect(() => {
    const on = () => setWide(read());
    window.addEventListener('resize', on);
    return () => window.removeEventListener('resize', on);
  }, [min, landscape]);
  return wide;
}

/** Whether the screen is at most `max` pixels high: too short for the code pad under the marks (8.13). */
export function useShort(max: number): boolean {
  const [short, setShort] = useState(() => window.innerHeight <= max);
  useEffect(() => {
    const on = () => setShort(window.innerHeight <= max);
    window.addEventListener('resize', on);
    return () => window.removeEventListener('resize', on);
  }, [max]);
  return short;
}

function readShown(key: string): boolean | null {
  try { const v = localStorage.getItem(key); return v === '1' ? true : v === '0' ? false : null; } catch { return null; }
}
function writeShown(key: string, on: boolean): void {
  try { localStorage.setItem(key, on ? '1' : '0'); } catch { /* no storage: the choice lasts the page */ }
}

/**
 * Keeps what stays in place while the page is scrolled (a reference sidebar,
 * the head judge's event order) clear of what its application's shell keeps at
 * the edges of the window: the header at the top and the notices, when there
 * are any, at the bottom. Both stay in view too and are drawn over what passes
 * under them, so a column that kept its place at the window's own edge would
 * have its top under the header. Their heights are measured (the header wraps
 * to a second line on a narrow screen and with a long name) and given to the
 * element's styles as `--edge-top` and `--edge-bottom`.
 *
 * The bottom has the page's margins under the element as well: the padding and
 * borders of what holds it, up to the shell. At the end of the page that much
 * lies between the window's edge and the end of what the element stands in,
 * and one taller than what is left would be pushed up under the header.
 */
export function useShellEdges(side: { current: HTMLElement | null }): void {
  useEffect(() => {
    const el = side.current;
    const shell = el ? el.closest('.shell') : null;
    if (!el || !shell) return;
    const edge = (selector: string): HTMLElement | null => {
      for (const child of Array.from(shell.children)) if (child.matches(selector)) return child as HTMLElement;
      return null;
    };
    const sizes = typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(() => measure());
    let watched: HTMLElement[] = [];
    const measure = () => {
      const edges = [edge('header'), edge('.notices')];
      el.style.setProperty('--edge-top', (edges[0] ? edges[0].getBoundingClientRect().height : 0) + 'px');
      let under = edges[1] ? edges[1].getBoundingClientRect().height : 0;
      for (let a = el.parentElement; a && a !== shell; a = a.parentElement) {
        const c = getComputedStyle(a);
        under += (parseFloat(c.paddingBottom) || 0) + (parseFloat(c.borderBottomWidth) || 0) + (parseFloat(c.marginBottom) || 0);
      }
      el.style.setProperty('--edge-bottom', under + 'px');
      // The notices come and go: what is watched for its size is what is there now.
      const now = edges.filter((x): x is HTMLElement => !!x);
      if (sizes && (now.length !== watched.length || now.some((x, i) => x !== watched[i]))) {
        sizes.disconnect();
        now.forEach((x) => sizes.observe(x));
        watched = now;
      }
    };
    measure();
    const children = new MutationObserver(measure);
    children.observe(shell, { childList: true });
    window.addEventListener('resize', measure);
    return () => {
      if (sizes) sizes.disconnect();
      children.disconnect();
      window.removeEventListener('resize', measure);
    };
  }, []);
}

/** Whether an application's sidebar opens shown beside the content on a wide screen: as it was last left. */
export function startsShown(app: 'device' | 'head'): boolean {
  const kept = readShown('tpz-reference-' + app);
  return kept === null ? true : kept;
}

/**
 * The sidebar a reference chart stands in, at the right of the content. Only
 * its button shows and hides it: nothing typed, touched elsewhere or sent by
 * the server does, since a chart that came and went by itself would move what
 * is under the judge's finger.
 *
 * On a wide screen it is a column beside the content, shown at first and then
 * as it was last left on this device (`tpz-reference-<app>`). On a narrow one
 * it takes the whole screen when shown, so there it is hidden at every load
 * and what is chosen is not kept: a page that opened under its chart would
 * hide the mark button. Hidden, it is a strip holding the button.
 *
 * On a wide screen it keeps its place while the page is scrolled, shown or
 * hidden, between the shell's header and its notices (`useShellEdges`): the
 * whole chart and its button stay in view under a long page.
 */
export function Sidebar(props: { app: 'device' | 'head'; wide: boolean; show: string; hide: string; children: ComponentChildren; onShown?: (shown: boolean) => void;
  /** What stands under the chart in its column, which the chart makes room for: the code pad (8.13). */
  foot?: ComponentChildren }) {
  const key = 'tpz-reference-' + props.app;
  const [onWide, setOnWide] = useState(() => startsShown(props.app));
  const [onNarrow, setOnNarrow] = useState(false);
  const shown = props.wide ? onWide : onNarrow;
  const side = useRef<HTMLElement>(null);
  useShellEdges(side);
  const toggle = () => {
    if (props.wide) { setOnWide(!shown); writeShown(key, !shown); } else setOnNarrow(!shown);
    if (props.onShown) props.onShown(!shown);
  };
  return (
    <aside ref={side} class={`ref-side ${shown ? 'shown' : 'hidden'} ${props.wide ? 'wide' : 'narrow'} ${props.foot ? 'has-foot' : ''}`} data-testid="sidebar" data-shown={shown ? 'true' : 'false'}>
      <div class="ref-strip">
        <Button class="ref-toggle" onClick={toggle} testid="sidebar-toggle">
          <span class="ref-chevron" aria-hidden="true">{shown ? '›' : '‹'}</span>
          <span>{shown ? props.hide : props.show}</span>
        </Button>
      </div>
      {shown ? (
        <div class="ref-column">
          <div class="ref-body" data-testid="sidebar-body">{props.children}</div>
          {props.foot}
        </div>
      ) : null}
    </aside>
  );
}

/**
 * The warning sign at the right of the name of a code that is not among the
 * event's codes (8.11, 11.16), which is shown in the warning colour with it:
 * in a chart, on a code's card, and beside the code in the A judge's mark.
 * The words it stands for are not on the screen: they are its label, for a
 * pointer held over it and for a screen reader. Drawn, not a character, so
 * that it does not depend on a device's fonts (D16).
 */
export function OutsideSign(props: { code: string; testid: string }) {
  const label = t('ref.not-among', { code: props.code });
  return (
    <span class="ref-warn-icon" role="img" aria-label={label} title={label} data-testid={props.testid}>
      <svg viewBox="0 0 16 16" width="16" height="16" aria-hidden="true">
        <path d="M8 1.8 14.8 14H1.2z" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linejoin="round" />
        <path d="M8 6.2v3.9" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" />
        <circle cx="8" cy="12" r=".9" fill="currentColor" />
      </svg>
    </span>
  );
}

/**
 * One row of a chart: the code and its name. The name is the short one a
 * judge knows the code by, as the hint of a typed code is (8.2): the
 * technique it belongs to, or the deduction's own name where the rules name
 * no technique. The deduction's full wording is left out: a chart is glanced
 * at, and the wording of a technique's errors runs to a paragraph. So is its
 * value: what a code takes off is the hint's to say beside a typed code, and
 * the explanation's of a deduction that stands (10.7).
 */
function CodeRow(props: { entry: CodeEntry; styleGroup: string; applies: boolean; match: boolean }) {
  const e = props.entry;
  const name = nameOf(codeHint(e, props.styleGroup));
  return (
    <div class={`ref-row ${props.applies ? '' : 'other'} ${props.match ? 'match' : ''}`} data-testid="ref-code" data-code={String(e.code)}
      data-applies={props.applies ? 'true' : 'false'} data-match={props.match ? 'true' : 'false'}>
      <b class="ref-code">{String(e.code)}</b>
      <span class="ref-technique">{name}</span>
    </div>
  );
}

/**
 * The chart of a deduction table's codes for an event's style (8.11): the
 * codes that apply, under the table's headings. It follows `typed`, what is in
 * the code box being typed into: the rows that begin with it are marked and
 * the first is scrolled to; a code of the table that is not among the event's
 * stands above the list, its name in the warning colour with a warning sign
 * at its right. "Show all codes" lists the whole
 * table, the codes of other styles greyed. A row is read, never chosen.
 *
 * Give it a `key` for the routine, so that "Show all codes" starts again with
 * each one.
 */
export function CodeChart(props: { def: Definition; table: string; style: string | undefined; typed?: string;
  /** Without a scrolling list of its own: what holds several charts scrolls them as one. */
  flat?: boolean }) {
  const { def, table, style } = props;
  const [all, setAll] = useState(false);
  const styleGroup = styleGroupOf(def, style);
  const sections = referenceCodes(def, table, style);
  const narrowed = sections.some((s) => s.rows.some((r) => !r.applies));
  const typed = (props.typed || '').trim().toLowerCase();
  const exact = typed ? findCode(def, table, typed) : null;
  const outside = exact ? sections.some((s) => s.rows.some((r) => r.entry === exact && !r.applies)) : false;
  const matches = (e: CodeEntry) => !!typed && (exact ? e === exact : String(e.code).toLowerCase().startsWith(typed));
  const body = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const list = body.current;
    if (!list) return;
    // The first row that matches comes to the top of the list, under its heading, so that
    // the rows after it, which match too, are the ones in view.
    const first = list.querySelector('[data-match="true"]');
    // A flat chart is scrolled by what holds it, under whatever that keeps at its top (a card).
    // Never scrollIntoView: it would scroll the page under the head judge as well.
    const scroller = props.flat ? list.closest('.ref-scroll') : list;
    if (!scroller) return;
    const pinned = props.flat ? scroller.querySelector('.ref-pinned') : null;
    const above = 34 + (pinned ? pinned.getBoundingClientRect().height : 0);
    if (first) scroller.scrollTop += first.getBoundingClientRect().top - scroller.getBoundingClientRect().top - above;
    else if (!typed) scroller.scrollTop = 0;
  }, [typed, all]);
  return (
    <div class={`ref-chart ${props.flat ? 'flat' : ''}`} data-testid="code-chart" data-table={table} data-all={all ? 'true' : 'false'}>
      {outside && exact ? (
        <p class="ref-outside" data-testid="ref-outside" data-code={String(exact.code)}>
          <b class="ref-code">{String(exact.code)}</b>
          <span class="ref-technique outside">{nameOf(codeHint(exact, styleGroup))}<OutsideSign code={String(exact.code)} testid="ref-outside-sign" /></span>
        </p>
      ) : null}
      <div class="ref-list" ref={body}>
        {sections.map((s, i) => {
          const rows = s.rows.filter((r) => all || r.applies);
          if (!rows.length) return null;
          return (
            <section key={i} class="ref-section">
              {s.names ? <h4>{nameOf(s.names)}</h4> : null}
              {rows.map((r) => <CodeRow key={String(r.entry.code)} entry={r.entry} styleGroup={styleGroup} applies={r.applies} match={matches(r.entry)} />)}
            </section>
          );
        })}
      </div>
      {narrowed ? (
        <Button class="small ref-all" onClick={() => setAll(!all)} testid="ref-show-all">{all ? t('ref.show-event') : t('ref.show-all')}</Button>
      ) : null}
    </div>
  );
}

/**
 * One deduction code (11.16): the code, its name as a chart's row has it (the
 * technique, or the deduction's name where the rules name none), in the
 * warning colour with a warning sign where it is not among the event's codes. Its value and what it counts on
 * when the head judge applies it are not said here: the explanation says
 * both of a deduction that stands (10.7).
 */
export function CodeCard(props: { def: Definition; table: string; entry: CodeEntry; style: string | undefined }) {
  const { def, entry } = props;
  const styleGroup = styleGroupOf(def, props.style);
  const name = nameOf(codeHint(entry, styleGroup));
  const t0 = def['code-tables'] && def['code-tables'][props.table];
  const applies = !t0 || appliesTo(def, t0, entry, props.style);
  return (
    <div class="ref-card" data-testid="code-card" data-code={String(entry.code)}>
      <div class="ref-card-head"><b class="ref-code">{String(entry.code)}</b></div>
      <div class={`ref-technique ${applies ? '' : 'outside'}`}>{name}{applies ? null : <OutsideSign code={String(entry.code)} testid="code-card-outside" />}</div>
    </div>
  );
}

/**
 * One declared element (11.16): its code, name and grade, and for a
 * connection what it adds. Its value is not shown: the grade says it. The techniques a connection joins, whose failure
 * fails it too (9.2), are not named: they stand on either side of it in the
 * matrix and in the declared difficulty.
 */
export function ElementCard(props: { element: Element }) {
  const e = props.element;
  const connection = e.class === 'connection';
  return (
    <div class="ref-card" data-testid="element-card" data-code={e.code}>
      <div class="ref-card-head"><b class="ref-code">{e.code}</b>{e.grade ? <span class="ref-value" data-testid="element-card-grade">{e.grade}</span> : null}</div>
      <div class="ref-technique">{nameOf(e.names, connection ? t('checklist.connection') : t('checklist.technique'))}</div>
      {connection && nameOf(e.short) ? <p>{t('ref.element.adds', { what: nameOf(e.short) })}</p> : null}
    </div>
  );
}
