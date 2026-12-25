// The built-in CSV import's competition file (2.3), without a browser: what a
// host's spreadsheet may hold in a cell is written so that the server reads
// the same text back. The file is checked by the real program (`tpz check`),
// which is the parser and the schema an import goes through.
import { expect, test } from '@playwright/test';
import { spawnSync } from 'node:child_process';
import { mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { buildFile, parseCSV, proposeMapping, toYAML } from '../apps/organizer/csv';
import { binary } from './server';

// Written plain: ordinary names, in any script.
const plain = ['Northgate Wushu', 'José Ñandú', '李娜', 'St. Mary', 'Lakeside/North', 'Team_7', 'Wu-Tang'];
// Written quoted: what YAML would read as something else, or not at all.
const quoted = [
  '0x10', '0o17', '007', '12', '1e3', '.5', '-3', '+4', '1_000', '.inf', '.NaN', '2012-01-05', '2012-01-05T10:00:00Z',
  'true', 'False', 'null', 'Null', '~', 'yes', 'No', 'on', 'OFF', 'y', 'N',
  'a: b', 'a #b', '- dash', '? key', "O'Brien", 'Li "Tiger" Wei', '[x]', '{x}', '&anchor', '*alias', '!tag', '|', '>', '%dir', '@at', '`tick',
  'a,b', 'C:\\path', 'tab\there', 'line\nbreak', 'line\r\nbreak', 'next\u0085line', 'sep\u2028arator', 'bom\ufeffinside', 'del\u007f', '？ full width', '9 Dragons',
];

const cell = (s: string): string => '"' + s.replace(/"/g, '""') + '"';

test('a scalar is plain only when it is certain to be read back as itself', () => {
  for (const s of plain) expect(toYAML({ v: s })).toBe('v: ' + s);
  for (const s of quoted) {
    const line = toYAML({ v: s });
    expect(line.startsWith('v: "'), `${JSON.stringify(s)} is written ${line}`).toBe(true);
    // One line, printable ASCII apart from ordinary letters, and the text it was.
    expect(line).not.toMatch(/[\u0000-\u001f\u007f-\u009f\u2028\u2029\ufeff]/);
    expect(JSON.parse(line.slice(3))).toBe(s);
  }
  // A value of the document that is not text stays what it is.
  expect(toYAML({ version: 1, ok: true })).toBe('version: 1\nok: true');
});

test('a spreadsheet with awkward cells becomes a file the program accepts', () => {
  const teams = [...plain, ...quoted];
  const csv = 'Name,Event,School\n' + teams.map((team, i) => [`Competitor ${i + 1}`, 'Beginner Changquan', team].map(cell).join(',')).join('\n') + '\n'
    // A line break inside a quoted cell (a name typed on two lines), and a name YAML would read as a number.
    + [cell('Mei\nChen'), cell('Beginner Changquan'), cell('Northgate')].join(',') + '\n'
    + [cell('1234'), cell('Beginner Changquan'), cell('Northgate')].join(',') + '\n';
  const rows = parseCSV(csv);
  expect(rows.length).toBe(teams.length + 3);
  const out = buildFile(rows, proposeMapping(rows[0]), { ringKey: 'ring-1', ringName: 'Ring 1', rulesetID: 'uswu-ten-point', rulesetVersion: 2, source: 'awkward.csv', byRow: true });
  expect(out.problems).toEqual([]);
  expect(out.counts).toEqual({ competitors: teams.length + 2, events: 1, entries: teams.length + 2 });

  const dir = mkdtempSync(join(tmpdir(), 'tpz-csv-'));
  try {
    const file = join(dir, 'awkward.yaml');
    writeFileSync(file, out.yaml);
    const r = spawnSync(binary, ['check', file], { encoding: 'utf8' });
    expect(r.status, r.stdout + r.stderr).toBe(0);
    expect(r.stdout).toContain(`${teams.length + 2} competitors`);
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});
