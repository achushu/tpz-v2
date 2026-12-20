"""Generate the shipped IWUF 2024 definitions from one source: v1's transcribed
tables (checked against ref/IWUF-2024-NANDU-TABLES.pdf and the 2024 rules) and
the per-style deduction wording parsed from the 2024 rules text. Both
definitions get identical tables, so they cannot drift."""
import io, json, re

SP = 'C:/Users/allen/Projects/tpzv2/tools/iwuf-tables/'
V1 = 'C:/Users/allen/Projects/ten-point-zero/app/judge/'
OUT = 'C:/Users/allen/Projects/tpzv2/internal/catalog/definitions/'

ded = json.load(io.open(V1 + 'iwuf2024_deductions.json', encoding='utf-8'))
nandu = json.load(io.open(V1 + 'iwuf2024_nandu.json', encoding='utf-8'))
conn = json.load(io.open(V1 + 'iwuf2024_nandu_connections.json', encoding='utf-8'))
bystyle = json.load(io.open(SP + 'deductions_by_style.json', encoding='utf-8'))
techniques = json.load(io.open(SP + 'techniques_by_style.json', encoding='utf-8'))
reference = json.load(io.open(SP + 'reference.json', encoding='utf-8'))
time_section = io.open(SP + 'time_section.yaml', encoding='utf-8').read().rstrip('\n')

# 312A is three kicks in the changquan table (front slap kick, slant kick,
# double front slap kick). It is named by the first alone, as the nanquan and
# taiji tables name it (organizer's decision, 3 December 2026).
nandu['changquan']['312A'].update(en='Jumping Front Slap Kick', zh='腾空飞脚')

# Version 2 of both definitions: the corrections of the rules audit of
# 19 December 2026 (specs/rules-audit-fix.md, task 86).
VERSION = 2

# Table 10-3-8 puts the nanquan 323B+324C in the D column, as Table 10-3-7 puts
# the changquan one; v1's table has it a grade lower. The wording stays the
# nanquan table's.
conn['nanquan']['323B+324C'].update(value=0.25, grade='D')

# Table 10-4-1 lists code 84 under "Compulsory Routines:", a heading v1's names
# leave out; codes 81 and 82 carry it already.
ded['84'].update(en='Compulsory Routines: ' + ded['84']['en'], zh='规定套路：' + ded['84']['zh'])

# Table 10-1-3, deduction standards (2.1.2): in one taiji routine each of fist,
# palm, sword fingers, hand techniques and body posture loses 0.3 at most,
# however often its error is marked.
TAIJI_LIMIT = {'01': '0.3', '02': '0.3', '04': '0.3', '05': '0.3', '06': '0.3'}

# Tables 10-1-4 and 10-1-5: the codes 90-97 of Duilian and Jiti (D13). 90-95 mean
# one thing in a Duilian routine and another in a Jiti routine, so each family
# has its own wording, and the general wording is the two joined, Duilian's
# first, which is what the group family reads. v1's names join them so too,
# except that its 90 also carries Jiti's 91 and 92.
STYLE_FAMILIES = ('changquan', 'nanquan', 'taiji', 'duilian', 'jiti')
for c in sorted(set(bystyle['duilian']) | set(bystyle['jiti'])):
    parts = [bystyle[g][c] for g in ('duilian', 'jiti') if c in bystyle[g]]
    ded[c].update(en='; '.join(x for b in parts for x in b['en']), zh='；'.join(x for b in parts for x in b['zh']))

TECHNIQUE_CODES = set(c for style in nandu.values() for c in style)

def connection_short(c, e):
    """What a connection adds to the technique before it, [en, zh]: the landing
    or stance it ends in, or the step limit between two techniques (None where
    the rules give none). The checklist shows it in place of the full name."""
    second = c.split('+', 1)[1]
    if e['en'].startswith('Throw + '):
        return ['Throw + Catch', '抛+接']
    if second in TECHNIQUE_CODES:
        en = re.search(r'\(within \d+ steps?\)', e['en'])
        zh = re.search(r'（\d+步内）', e['zh'])
        assert bool(en) == bool(zh), c
        return [en.group(0), zh.group(0)] if en else None
    return [e['en'].split(' + ', 1)[1], e['zh'].split('+', 1)[1]]

GROUP = {'changquan': 'changquan', 'nanquan': 'nanquan', 'taijiquan': 'taiji'}
ORDER = ['changquan', 'nanquan', 'taijiquan']

def q(s):
    return json.dumps(s, ensure_ascii=False)

def val(v):
    s = repr(v)
    return s

def code_key(c):
    m = re.match(r'(\d+)(.*)', c)
    return (int(m.group(1)), m.group(2)) if m else (999, c)

# --- A-judge deductions -------------------------------------------------------
def norm(s):
    return re.sub(r'[^0-9a-z\u4e00-\u9fff]', '', s.lower())

# Words the PDF text extraction split or garbled.
FIXES = {
    'exc luding': 'excluding', 'rang e': 'range', 'wi th': 'with', 'in wards': 'inwards',
    'tran sit': 'transit', 'le g': 'leg', 'horizont ally': 'horizontally', 'se cond': 'second',
    'Way Bǎi': 'Wài Bǎi', 'portions  of': 'portions of', 'top of  the': 'top of the', 'of  the': 'of the',
}

unmatched = []
def clean(text, v1_sentences, lang):
    """Prefer v1's hand-checked sentence when the PDF text matches it ignoring
    spacing and punctuation; otherwise tidy the PDF text."""
    n = norm(text)
    for s in v1_sentences:
        if norm(s) == n:
            return s
    tidy = re.sub(r'\s+', ' ', text).strip().rstrip('.')
    tidy = tidy.replace(' °', '°').replace('45 °', '45°')
    for broken, fixed in FIXES.items():
        tidy = tidy.replace(broken, fixed)
    if lang == 'zh':
        tidy = re.sub(r'\s+', '', tidy)
    unmatched.append((lang, tidy))
    return tidy

lines = []
def emit(s=''):
    lines.append(s)

def technique(pairs):
    """The technique names of a code, [zh, en] pairs in the table's order, as
    one text per language."""
    return '{ en: %s, zh: %s }' % (q('; '.join(p[1] for p in pairs)), q('；'.join(p[0] for p in pairs)))

def general_technique(c):
    """Every family's techniques for a code, each once, changquan first."""
    pairs = []
    for g in ('changquan', 'nanquan', 'taiji'):
        for p in techniques[g].get(c, []):
            if p not in pairs:
                pairs.append(p)
    return pairs

def a_deductions():
    emit('  a-deductions:')
    emit('    # Tables 10-1-1 to 10-1-3 (technique errors, worded per style family) and')
    emit('    # 10-1-6 (other errors) of the 2024 rules. The general wording covers every')
    emit('    # family; by-style gives the family\'s own wording where it differs.')
    emit('    # technique is the tables\' Technique Name column: the hint shown for a code.')
    emit('    # limit is the most a code takes off in one routine (Table 10-1-3, 2.1.2).')
    emit('    # 90-97 are the codes of Duilian and Jiti (Tables 10-1-4 and 10-1-5), worded')
    emit('    # for each; the general wording joins the two.')
    emit('    # styles, sections and all-codes are for the reference charts (3.10): the event')
    emit('    # styles a code applies to within its families, the headings, and the family')
    emit('    # that is shown every code. They change no result and restrict nothing.')
    emit('    kind: deduction')
    emit('    all-codes: [%s]' % ', '.join(reference['all-codes']))
    codes = sorted((c for c in ded if code_key(c)[0] < 80 and c != '00' or 90 <= code_key(c)[0] <= 97), key=code_key)
    emit('    sections:')
    under = set()
    for sec in reference['sections']:
        listed = [c for c in codes if sec['from'] <= code_key(c)[0] <= sec['to']]
        assert listed and not under & set(listed), sec
        under |= set(listed)
        emit('      - { names: { en: %s, zh: %s }, codes: [%s] }' % (q(sec['en']), q(sec['zh']), ', '.join(q(c) for c in listed)))
    assert under == set(codes), sorted(set(codes) - under)
    assert set(reference['styles']) <= set(codes), sorted(set(reference['styles']) - set(codes))
    emit('    codes:')
    for c in codes:
        e = ded[c]
        emit('      - code: %s' % q(c))
        emit('        value: %s' % q(val(e['value'])))
        emit('        names: { en: %s, zh: %s }' % (q(e['en']), q(e['zh'])))
        if general_technique(c):
            emit('        technique: %s' % technique(general_technique(c)))
        if c in reference['styles']:
            emit('        styles: [%s]' % ', '.join(reference['styles'][c]))
        styles = [(g, bystyle[g][c]) for g in STYLE_FAMILIES if c in bystyle[g]]
        if styles:
            v1_en = [s.strip() for s in e['en'].split(';')]
            v1_zh = [s.strip() for s in e['zh'].split('；')]
            emit('        by-style:')
            for g, b in styles:
                en = '; '.join(clean(x, v1_en, 'en') for x in b['en'])
                zh = '；'.join(clean(x, v1_zh, 'zh') for x in b['zh'])
                tech = ', technique: %s' % technique(techniques[g][c]) if c in techniques.get(g, {}) else ''
                limit = ', limit: %s' % q(TAIJI_LIMIT[c]) if g == 'taiji' and c in TAIJI_LIMIT else ''
                emit('          %s: { names: { en: %s, zh: %s }%s%s }' % (g, q(en), q(zh), tech, limit))
        assert c not in TAIJI_LIMIT or 'taiji' in dict(styles), c

def choreography():
    emit('  choreography:')
    emit('    # Table 10-4-1 of the 2024 rules: the head judge\'s own codes (11.3). No panel')
    emit('    # claims this table, so a code applied from it comes off the result, as the')
    emit('    # time deduction does (Articles 26 and 27).')
    emit('    kind: deduction')
    emit('    codes:')
    for c in sorted((c for c in ded if 80 <= code_key(c)[0] <= 86), key=code_key):
        e = ded[c]
        emit('      - { code: %s, value: %s, names: { en: %s, zh: %s } }' % (q(c), q(val(e['value'])), q(e['en']), q(e['zh'])))

def union_table(src, table_id, kind, grades, comment, short=None):
    codes = {}
    for style in ORDER:
        for c, e in src.get(style, {}).items():
            codes.setdefault(c, {})[GROUP[style]] = e
    emit('  %s:' % table_id)
    for line in comment:
        emit('    # ' + line)
    emit('    kind: %s' % kind)
    emit('    grades: [%s]' % ', '.join(grades))
    emit('    codes:')
    for c in sorted(codes, key=code_key):
        by = codes[c]
        general_group = next(GROUP[s] for s in ORDER if GROUP[s] in by)
        g = by[general_group]
        emit('      - code: %s' % q(c))
        emit('        value: %s' % q(val(g['value'])))
        emit('        grade: %s' % g['grade'])
        emit('        names: { en: %s, zh: %s }' % (q(g['en']), q(g['zh'])))
        if short:
            shorts = [short(c, e) for e in by.values()]
            assert all(x == shorts[0] for x in shorts), c   # the same in every family
            if shorts[0]:
                emit('        short: { en: %s, zh: %s }' % (q(shorts[0][0]), q(shorts[0][1])))
        overrides = []
        for group in ('changquan', 'nanquan', 'taiji'):
            if group == general_group or group not in by:
                continue
            e = by[group]
            parts = []
            if e['value'] != g['value']:
                parts.append('value: %s' % q(val(e['value'])))
            if e['grade'] != g['grade']:
                parts.append('grade: %s' % e['grade'])
            if e['en'] != g['en'] or e['zh'] != g['zh']:
                parts.append('names: { en: %s, zh: %s }' % (q(e['en']), q(e['zh'])))
            if parts:
                overrides.append('          %s: { %s }' % (group, ', '.join(parts)))
        if overrides:
            emit('        by-style:')
            lines.extend(overrides)

def tables():
    global lines
    lines = []
    emit('code-tables:')
    a_deductions()
    choreography()
    union_table(nandu, 'difficulty', 'difficulty', ['A', 'B', 'C'],
                ['Tables 10-3-4 to 10-3-6 of the 2024 rules, all three style families in one',
                 'table: a declared code is valid when it exists anywhere (2.10). Names',
                 'differ per family for some codes (323A is 360° in changquan, 180° in taiji).'])
    union_table(conn, 'connections', 'connection', ['A', 'B', 'C', 'D'],
                ['Tables 10-3-7 to 10-3-9 of the 2024 rules. A connection is written',
                 'technique+landing or technique+technique. Several carry a different value',
                 'and grade per style family (323A+3: B in changquan, C in nanquan, A in taiji).',
                 'short is what the connection adds to the technique before it (the landing,',
                 'or the step limit between two techniques): the checklist shows it (9.1).'],
                short=connection_short)
    return '\n'.join(lines)

TABLES = tables()

# Duilian and Jiti are one event style each: bare-hand, weapon and bare-hand
# against weapon Duilian differ in compulsory content (Article 32), not in
# scoring. group is for a group routine that is neither as the rules define
# them: it is shown every A code and has neither a duration nor a time
# deduction (specs/reference-charts-design.md, section 7).
STYLE_GROUPS = """style-groups:
  changquan: [changquan, daoshu, jianshu, gunshu, qiangshu]
  nanquan: [nanquan, nandao, nangun]
  taiji: [taijiquan, taijijian, taijishan]
  duilian: [duilian]   # Table 10-1-4; scored as an event without difficulty (Article 23)
  jiti: [jiti]         # Table 10-1-5; likewise
  group: [group]       # any other group routine: every A code, no duration"""

PANEL_A = """  - id: A
    label: Quality of movements
    input: timed-marks
    codes: a-deductions
    minimum-positions: 3      # D23: exactly three A judges
    default-size: 3
    sizes: [3]
    aggregation:
      - kind: timed-agreement   # D2: two of three within 3 s
        window: 3s
        minimum:
          - { sizes: [3], judges: 2 }
        base: "%s\""""

PANEL_B = """  - id: B
    label: Overall performance
    input: score
    range: { min: "0.00", max: "3.00", increment: "0.01" }
    minimum-positions: 1      # D23
    default-size: 5           # D13
    sizes: ["1+"]
    aggregation:
      - kind: trimmed-mean      # D1
        drop:
          - { sizes: ["1-4"], count: 0 }
          - { sizes: ["5+"], count: 1 }
        rounding: { places: 3, mode: down }   # D8, Article 24 §2: three places, the rest discarded"""

PANEL_C = """  - id: C
    label: Difficulty
    input: checklist
    minimum-positions: 3      # D23: exactly three C judges
    default-size: 3
    sizes: [3]
    aggregation:
      - kind: element-agreement   # D5: two of three
        minimum:
          - { sizes: [3], judges: 2 }
        untouched: confirmed      # D6
      - kind: capped-sum          # D3, D4; Article 22
        caps: { technique: "1.4", connection: "0.6" }
        positional: true
        connection-depends-on-techniques: true
        mismatch-voids-technique: true
        each-combination-once: true   # Article 22 §2.3: a value is counted only once
        rounding: { places: 2, mode: half-up }"""

def header(id_, name, note):
    return f"""# {name} (design.md §4.4). {note}
# Generated from one source for both IWUF definitions so that their tables
# cannot drift; a test checks they are identical. Values follow decisions
# D1–D9, D13 and D23 in requirements.md and the 2024 rules in ref/.
format: 1
id: {id_}
version: {VERSION}
name: {name}
authority: IWUF
edition: "2024"
pairing: false   # 23.13"""

PRESENTATION_WITH_C = """presentation:
  after-publish:
    judges-see: [own-input, panel-component]
  display:
    show: [final, adjustments, rank]
    panels:
      - { panel: A, detail: codes }
      - { panel: B, detail: component }
      - { panel: C, detail: elements }"""

PRESENTATION_AB = """presentation:
  after-publish:
    judges-see: [own-input, panel-component]
  display:
    show: [final, adjustments, rank]
    panels:
      - { panel: A, detail: codes }
      - { panel: B, detail: component }"""

EXAMPLES_IWUF = io.open(SP + 'examples_iwuf.yaml', encoding='utf-8').read().rstrip('\n')
EXAMPLES_AB = io.open(SP + 'examples_ab.yaml', encoding='utf-8').read().rstrip('\n')

iwuf = '\n\n'.join([
    header('iwuf-2024', 'IWUF 2024 with difficulty', 'Panels A (quality of movements, 5.0), B (overall performance, 3.00) and C (degree of difficulty, 2.00).'),
    STYLE_GROUPS,
    'panels:\n' + PANEL_A % '5.0' + '\n' + PANEL_B + '\n' + PANEL_C,
    'head-judge-panel: B   # D9',
    TABLES,
    'declared-content: { sections: 4, elements: [difficulty], connections: [connections] }   # D13',
    'result:\n  formula: "A + B + C - adjustments"\n  rounding: { places: 3, mode: down }   # D8, Articles 25 and 27: the sum, not rounded\n' + time_section,
    """tie-breaks:   # D7, Article 14 §5.1
  - { value: result, direction: higher }
  - { value: component, panel: C, direction: higher }
  - { value: grade-profile, direction: higher }
  - { value: component, panel: B, direction: higher }
  - { value: lowest-discarded, panel: B, direction: higher }""",
    PRESENTATION_WITH_C,
    EXAMPLES_IWUF,
]) + '\n'

ab = '\n\n'.join([
    header('iwuf-2024-ab', 'IWUF 2024 without difficulty', 'Panels A (quality of movements, 7.0) and B (overall performance, 3.00); no degree of difficulty.'),
    STYLE_GROUPS,
    'panels:\n' + PANEL_A % '7.0' + '\n' + PANEL_B,
    'head-judge-panel: B   # D9',
    TABLES,
    'result:\n  formula: "A + B - adjustments"\n  rounding: { places: 3, mode: down }   # D8, Articles 25 and 27: the sum, not rounded\n' + time_section,
    """tie-breaks:   # D7, Article 14 §5.2
  - { value: result, direction: higher }
  - { value: component, panel: B, direction: higher }
  - { value: lowest-discarded, panel: B, direction: higher }""",
    PRESENTATION_AB,
    EXAMPLES_AB,
]) + '\n'

io.open(OUT + 'iwuf-2024.yaml', 'w', encoding='utf-8', newline='\n').write(iwuf)
io.open(OUT + 'iwuf-2024-ab.yaml', 'w', encoding='utf-8', newline='\n').write(ab)
print('written; unmatched PDF sentences kept as tidied text: %d' % len(unmatched))
for lang, s in unmatched:
    print(' ', lang, '|', s[:120].encode('ascii', 'backslashreplace').decode())
