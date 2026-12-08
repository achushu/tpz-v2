"""Parse the per-style A-judge deduction tables (10-1-1, 10-1-2, 10-1-3) out of
the extracted 2024 rules text into {style: {code: {"zh": [...], "en": [...]}}}."""
import io, json, re, sys

base = 'C:/Users/allen/AppData/Local/Temp/claude/9db7d0924065ef24/1671b7f7-eef2-43f9-a8de-4597cae61cee/scratchpad/'
lines = io.open(base + 'rules.txt', encoding='utf-8').read().split('\n')

def find(pattern, start=0):
    for i in range(start, len(lines)):
        if pattern in lines[i]:
            return i
    raise SystemExit('not found: ' + pattern)

# [start, end) line ranges (0-based) for each style table.
cq0 = find('Table 10-1-1 Changquan')
nq0 = find('Table 10-1-2 Nanquan')
tj0 = find('Table 10-1-3 Taijiquan')
cq_end = find('Deduction Standards', cq0)
nq_end = find('Deduction Standards', nq0)
tj_end = find('Deduction Standards', tj0)
ranges = {'changquan': (cq0, cq_end), 'nanquan': (nq0, nq_end), 'taiji': (tj0, tj_end)}

cjk = re.compile(r'[\u4e00-\u9fff]')
code_tail = re.compile(r'^(.*?)\s+(\d{2})\s*$')
code_only = re.compile(r'^\s*(\d{2})\s*$')
skip = ('类别', 'Category', '动作名称', 'Technique Name', '扣分内容', 'Deduction Content', '编码', 'Code',
        '（续前表', '=== PAGE', '/ 128')

def parse(start, end):
    out = {}
    zh, en = [], []
    cur = None  # 'zh' or 'en' bullet being continued
    for raw in lines[start + 1:end]:
        line = raw.strip().replace('\u2010', '-').replace('‐', '-')
        if not line:
            continue
        if any(s in line for s in skip) and not line.startswith('-'):
            continue
        code = None
        m = code_only.match(line)
        if m:
            code = m.group(1)
            line = ''
        else:
            m = code_tail.match(line)
            if m and (line.startswith('-') or cur == 'en') and not cjk.search(m.group(1)[-3:]):
                line, code = m.group(1).strip(), m.group(2)
        if line:
            if line.startswith('-'):
                text = line[1:].strip()
                if cjk.search(text):
                    zh.append(text); cur = 'zh'
                else:
                    en.append(text); cur = 'en'
            elif cur == 'en' and not cjk.search(line):
                en[-1] = (en[-1] + ' ' + line).strip()
            elif cur == 'zh' and cjk.search(line) and not re.search(r'[A-Za-z]{3}', line):
                zh[-1] = zh[-1] + line
            else:
                cur = None  # a technique name line
        if code is not None:
            if zh or en:
                out[code] = {'zh': zh, 'en': en}
            zh, en = [], []
            cur = None
    return out

result = {}
for style, (a, b) in ranges.items():
    result[style] = parse(a, b)
io.open(base + 'deductions_by_style.json', 'w', encoding='utf-8').write(json.dumps(result, ensure_ascii=False, indent=1))

for style, table in result.items():
    print('=====', style, len(table), 'codes')
    for code in sorted(table):
        e = table[code]
        print(code, '|', '; '.join(e['en'])[:150], '|', '；'.join(e['zh'])[:40], '| %d/%d' % (len(e['en']), len(e['zh'])))
