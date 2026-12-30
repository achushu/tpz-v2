// The guides of docs/ for the organizer application's Guides page (20.13),
// converted when the client is built, so that no page and no server parses
// Markdown. `marked` reads the Markdown; what is here is particular to the
// guides: their groups, the anchors, the terms of the search, the links, and
// what stops the build because the page could not show it.
//
// This is JavaScript because tools/notices takes a package that a .ts file
// imports for a part of the program, which `marked` is not.
import { Marked, Renderer } from 'marked';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

/**
 * The guides in the order of the page. A new file in docs/ is given its group
 * here. protocol.md is left out: it is for whoever writes another client.
 */
const groups = [
  { id: 'day', guides: ['operator-guide', 'troubleshooting', 'head-judge-guide', 'judge-guide', 'timekeeper-guide'] },
  { id: 'prepare', guides: ['competition-setup', 'sample-competition', 'rehearsal'] },
  { id: 'data', guides: ['backup-and-swap', 'relay-host'] },
  { id: 'formats', guides: ['competition-file', 'converters', 'ruleset-format'] },
];

/** A heading's anchor, as the links in docs/ and the repository's own pages make it. */
const slug = (text) => text.toLowerCase().replace(/[^\p{L}\p{N}_\- ]/gu, '').replace(/ /g, '-');

/**
 * Converts one guide: its title, its HTML, its sections (the headings of the
 * second level), its terms for the search, and the places its links lead to,
 * as `<guide>` or `<guide>/<anchor>`.
 *
 * @param {string} id
 * @param {string} source
 */
export function render(id, source) {
  let title = '', section = '', bold = 0;
  /** @type {{ id: string; title: string }[]} */
  const sections = [];
  /** @type {{ id: string; text: string; heading: boolean; section: string }[]} */
  const terms = [];
  /** @type {string[]} */
  const links = [];
  const anchors = new Set();
  const stop = (why) => { throw new Error(`docs/${id}.md: ${why}`); };
  // The ids of the page are the anchors under a name of their own, so that they meet no other of the application.
  const anchor = (name) => {
    if (anchors.has(name)) stop(`two places have the anchor "${name}"`);
    anchors.add(name);
    return `id="guide-${name}"`;
  };

  const renderer = {
    heading({ tokens, depth }) {
      const text = this.parser.parseInline(tokens, this.parser.textRenderer);
      const name = slug(text);
      if (depth === 1) title = text;
      if (depth === 2) { sections.push({ id: name, title: text }); section = ''; }
      if (depth <= 3) terms.push({ id: name, text, heading: true, section });
      if (depth === 2) section = text;
      return `<h${depth} ${anchor(name)}>${this.parser.parseInline(tokens)}</h${depth}>\n`;
    },
    strong({ tokens }) {
      const name = `bold-${++bold}`;
      const text = this.parser.parseInline(tokens, this.parser.textRenderer).replace(/\s+/g, ' ');
      if (!terms.some((x) => !x.heading && x.section === section && x.text === text)) terms.push({ id: name, text, heading: false, section });
      return `<strong ${anchor(name)}>${this.parser.parseInline(tokens)}</strong>`;
    },
    link({ href, tokens }) {
      const words = this.parser.parseInline(tokens);
      if (/^\.\.\/(examples|tools)\//.test(href)) return words; // a file of the package, which the browser cannot open
      const to = href && /^(?:([\w-]+)\.md)?(?:#(.+))?$/.exec(href);
      if (!to) return stop(`a link leads to "${href}", which the page cannot open`);
      const place = (to[1] || id) + (to[2] ? '/' + to[2] : '');
      links.push(place);
      return `<a href="#guides/${place}">${words}</a>`;
    },
    table(token) {
      return `<div class="guide-wide">${Renderer.prototype.table.call(this, token)}</div>\n`;
    },
    html({ text }) {
      return stop(`${text.trim()} is HTML, which the browser would swallow: write it as code`);
    },
  };
  // In two steps: parse() would add to a mistake in a guide that it be reported to marked.
  const marked = new Marked({ renderer });
  const html = marked.parser(marked.lexer(source));
  return { id, title, html, sections, terms, links };
}

/**
 * All the guides of the folder `docs` in their groups, with the links between
 * them checked: what `guides.json` holds.
 *
 * @param {string} docs
 */
export function guides(docs) {
  const read = groups.map((g) => ({ id: g.id, guides: g.guides.map((id) => render(id, readFileSync(join(docs, id + '.md'), 'utf8'))) }));
  const all = read.flatMap((g) => g.guides);
  const places = new Set(all.flatMap((g) => [g.id, ...[...g.html.matchAll(/ id="guide-([^"]+)"/g)].map((m) => `${g.id}/${m[1]}`)]));
  for (const g of all) {
    const lost = g.links.find((to) => !places.has(to));
    if (lost) throw new Error(`docs/${g.id}.md: a link leads to ${lost}, which is not on the page`);
  }
  return read.map((g) => ({ id: g.id, guides: g.guides.map(({ links, ...guide }) => guide) }));
}
