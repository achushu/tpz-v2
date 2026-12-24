# Ruleset definition format (format 1)

A ruleset is a YAML file. The program checks it in three passes — the shape against the published JSON
Schema (`tpz schema` prints it), then the rules below, then its worked examples, which must produce their
expected results — and reports every problem with its line, column and path, e.g.
`rules.yaml:17:19: panels[0].default-size: default-size 3 is not one of the defined sizes (4+)`.
Check a file with:

    tpz validate rules.yaml

The shipped definitions in `internal/catalog/definitions/` (`tpz rulesets` lists them) are complete
examples in the USWU and IWUF shapes. This page lists each section and the rules that are not obvious
from the schema. Design background: design.md §4; requirements 3.1, 3.3, 3.4, 3.9, 10.5.

## Writing values

- **Decimals** are best written as strings — `"0.05"`, `"10.00"` — so that trailing zeros survive. Plain
  numbers are accepted.
- **Durations** are Go style: `3s`, `1m20s`, `500ms`.
- **Sizes** (panel sizes) are lists of integers and ranges: `[3]`, `["1-4", "5+"]`, `["4+"]`. `a-b` is
  inclusive, `a+` is open-ended.
- **Codes** may be written as numbers or strings; they are kept as text, so `10` and `"70A"` are both codes.
- **Names** are text per language, keyed by language tag: `{ en: "Fall", zh: "跌倒" }`.
- **Ids**: the ruleset `id` and code-table ids are lower-case with hyphens (`iwuf-2024`); panel and style
  group ids are identifiers without hyphens (`A`, `score`, `changquan`), because the result formula uses
  `-` for subtraction.

## Sections

```yaml
format: 1                 # always 1 for this version of the format
id: iwuf-2024             # with version, identifies the ruleset an event references
version: 1                # integer; a revised definition is a new version
name: IWUF 2024 with difficulty
authority: IWUF           # optional
edition: "2024"           # optional
pairing: false            # may routines be performed in pairs (Requirement 23)
```

### style-groups (optional)

Named sets of styles, used only to pick per-style wording in code tables and to key time deductions and
limits. A style may be in one group only.

```yaml
style-groups:
  changquan: [changquan, daoshu, jianshu, gunshu, qiangshu]
  taiji: [taijiquan, taijijian]
```

### panels

One entry per judging panel, in the order a proposed layout fills them.

```yaml
panels:
  - id: B
    label: Overall performance
    input: score                       # score | timed-marks | checklist
    range: { min: "0.00", max: "3.00", increment: "0.01" }   # score panels only
    minimum-positions: 1               # fewest judge positions a layout may give the panel
    default-size: 5                    # positions the proposed layout gives it
    sizes: ["1+"]                      # sizes a layout may give it; rules must exist for each
    aggregation:
      - kind: trimmed-mean
        drop:
          - { sizes: ["1-4"], count: 0 }
          - { sizes: ["5+"], count: 1 }
        rounding: { places: 3, mode: half-up }
```

Rules:

- `input` and every `aggregation` `kind` must be one of the building blocks the engine implements. A
  definition naming anything else is rejected at load (3.9).
- By input kind: a `score` panel needs `range`; a `timed-marks` panel needs `codes` (the deduction table
  its marks are coded from); a `checklist` panel needs top-level `declared-content`. `range` and `codes`
  are not allowed on other kinds.
- A `timed-marks` panel may also list `head-judge-codes: [table, …]`: further deduction tables, of the
  head judge's own, whose codes count as deductions of this panel when the head judge applies one
  (11.3; see *result* below). A deduction table may count on one panel only.
- `max` must be reachable from `min` in steps of `increment`.
- Every size in `sizes` must be at least `minimum-positions`, and `default-size` must be in `sizes`.
- The aggregation steps form a chain. Each step takes what the previous one produces, and the chain must
  end in a component value: `score → trimmed-mean`; `timed-marks → timed-agreement`;
  `checklist → element-agreement → capped-sum`.
- Each aggregation has its own parameters and accepts no others:

  | Kind | Parameters |
  |---|---|
  | `trimmed-mean` | `drop` (count of highest and of lowest dropped, per count of scores), `rounding` |
  | `timed-agreement` | `window`, `minimum` (agreeing judges per panel size), `base` |
  | `element-agreement` | `minimum` (confirming judges per panel size), `untouched` (`confirmed` or `failed`: how an element without a mark counts, which an example's checklist can hold and a judge's cannot, since a judge submits with every element marked) |
  | `capped-sum` | `caps` (per class: `technique`, `connection`), `positional`, `connection-depends-on-techniques`, `mismatch-voids-technique`, `rounding`, and optionally `each-combination-once` |

- **Every size needs a rule, exactly one (10.5).** For `timed-marks` and `checklist` panels the rule
  sets in `minimum` must together cover `sizes` without overlapping. For `score` panels the panel size is
  the number of scores received, so `drop` must cover every count from 1 up to the largest layout size —
  plus one on the head judge panel, for the head judge's own score — or all counts when `sizes` is
  open-ended. A drop count must leave at least one score; a minimum must be reachable on the panel.

### head-judge-panel

The id of the `score` panel the head judge may add their own score to (11.11). Required.

### code-tables (optional)

```yaml
code-tables:
  a-deductions:
    kind: deduction                      # deduction | difficulty | connection
    codes:
      - code: 10
        value: "0.1"
        names: { en: "Face of fist uneven", zh: "拳面不平" }
        technique: { en: "Fist", zh: "拳" }   # optional: the technique the code belongs to
        short: { en: "Fist" }                # optional: a short name, shown in place of a longer one
        by-style:                        # optional overrides per style group
          nanquan: { names: { en: "Fist not clenched", zh: "拳不紧" }, technique: { en: "Fist; Tiger's Claw" } }
          taiji: { names: { en: "Face of fist uneven", zh: "拳面不平" }, limit: "0.3" }   # optional: see below
  difficulty:
    kind: difficulty
    grades: [A, B, C]                    # lowest first; needed when codes carry grades
    codes:
      - { code: 312A, value: "0.2", grade: A, names: { en: "Jumping front slap kick" } }
      - code: 143A
        value: "0.2"
        grade: A
        names: { en: "Low balance with leg stretched forward" }
        short: { en: "Low balance, leg forward" }    # optional: the name on the checklist
  connections:
    kind: connection
    grades: [A, B, C, D]
    codes:
      - code: 323A+3                     # technique + landing, in the IWUF notation
        value: "0.15"
        grade: B
        names: { en: "Tornado kick 360° + single raised-knee stance" }
        short: { en: "Single raised-knee stance" }   # optional: what the connection adds
        by-style:
          nanquan: { value: "0.2", grade: C }
          taiji: { value: "0.1", grade: A, names: { en: "Tornado kick 180° + single raised-knee stance" } }
```

Codes are unique within a table and values are not negative. A code's `grade` must be one of the
table's `grades`. Difficulty codes are techniques and connection codes are connections; `class` may
repeat that but not contradict it. `by-style` keys must be style groups; a field left out of an
override falls back to the general entry, so wording, value and grade can each vary per family.

A deduction code may carry a `limit`, on the code or in a `by-style` entry (the style group's own
comes first): the most the code takes off its panel in one routine, however often it stands. The
deductions of a limited code are taken in order, the judges' agreed ones as they occurred and then
those the head judge applied by the code, and each takes what is left under the limit: its value,
part of it, or nothing. The head judge sees every one of them and the explanation says what was not
taken; a display lists only what counted. A limit is greater than zero and a step of the result's
adjustment `increment`; it belongs to deduction tables only, and a code without one is not limited.
The shipped IWUF definitions limit five codes to 0.3 for the taiji family (2024 rules, Table 10-1-3).

Three more fields are for the reference charts the judges read (the A judge's chart of the codes for
the event, the head judge's reference). All three are optional, none changes a result, and none
restricts what is accepted: every code of the table is taken from every judge whatever the event's
style.

```yaml
code-tables:
  a-deductions:
    kind: deduction
    all-codes: [group]                   # style groups that are shown every code of the table
    sections:                            # the headings the chart groups the codes under, in order
      - { names: { en: "Balances", zh: "平衡" }, codes: [10, 12, 13] }
      - { names: { en: "Weapon methods", zh: "器械方法" }, codes: [60, 64] }
    codes:
      - code: 64
        value: "0.1"
        names: { en: "No obvious horizontal circle formed" }
        by-style:
          changquan: { names: { en: "No obvious horizontal circle formed" } }
        styles: [gunshu]                 # the event styles the code applies to
```

A chart lists the codes that apply to the event's style. A code with `by-style` entries applies to
the style groups they name, and a code without them to every group. `styles` narrows a code to some
event styles of those groups, as a staff technique to `gunshu` within the changquan family: each must
be a style of a style group, and of a group the code's `by-style` names where it names any. A group
in the table's `all-codes` is shown every code, whatever `by-style` and `styles` say, in its own
wording where a code has one for it and the general wording otherwise. An event with no style is
shown every code too.

`sections` name the headings, in the order they are shown. Every code they list must be in the table
and under one heading only; a code under none is shown under a last heading with no name, and a
table without `sections` is one list.

A deduction code's `names` are what is deducted for; `technique` names the technique or techniques
the code belongs to, where the rules give them. When a judge or the head judge enters a code, the
hint shown is the technique for the event's style group, else the general technique, else the
name (8.2). `technique` changes no result.

`short` is a short name, shown in place of a longer one (3.11). It is optional, it may be given for a
style group in `by-style` where a family's differs, and it changes no result. It is read language by
language: a language `short` leaves out shows the longer name in that language, so a definition may
shorten its English alone.

- On a deduction code it is the hint and the code's name on a reference chart, in place of
  `technique` or of the name ("Standing Leg-Hold Balance" for a technique the rules name in a
  sentence). The reason written for a deduction the head judge makes by that code keeps the name
  as `names` has it (11.3).
- On a difficulty code it is the technique's name on the checklist (9.1).
- On a connection code it names what the connection adds to the technique before it: the landing
  or stance it ends in, or the step limit between two techniques ("(within 4 steps)"). The checklist
  shows the techniques in their own boxes, so it names a connection that ends in a landing by `short`
  alone, and one between two techniques is titled "(Connection)" in place of its code, with `short`
  beneath (9.1). Without `short` the first shows the full name and the second nothing more.

### declared-content (checklist rulesets)

```yaml
declared-content: { sections: 4, elements: [difficulty], connections: [connections] }
```

`elements` names difficulty tables, `connections` names connection tables. A code may appear in only one
of the named tables, so that a declared code is found in exactly one place (2.10), and the tables'
`grades` lists must agree in order. Present only when a panel is a checklist.

An entry declares one text per section, in the IWUF notation. A section is combinations separated by
spaces; a combination is tokens joined by `+` in performance order. The first token is a technique. Each
later token forms, with the token before it, a connection code `before+token` looked up in the connection
tables; the token itself is a technique if it is in the difficulty tables, otherwise it is a landing or
stance that is part of the connection and ends the combination:

    323B+1          technique 323B, then connection "323B+1" (landing in horse stance)
    312A+324B       technique 312A, connection "312A+324B", technique 324B
    312A+323B+1     312A, connection "312A+323B", 323B, connection "323B+1"
    445A+9          a connection standing alone (throw, dive roll, catch): its first
                    movement is not a difficulty technique, and "445A+9" is in the tables

Values, grades and names come from the tables for the event's style group, falling back to the general
entry. Judges confirm or fail each element. The engine also understands *mismatch* for a connection,
performed but not as registered (D3); the judges' application no longer offers it. A connection is
attached to the technique before it.

With `connection-depends-on-techniques: true` on the panel's `capped-sum` step, a connection stands
only if the techniques immediately before and after it in its combination do (D3). This holds twice.
In each judge's own checklist, a connection beside a technique that judge failed is failed, whatever
the judge set on it, when the checklist is submitted (9.2); so a connection the judge left untouched
is not that judge's confirmation. And after agreement, a connection the panel confirmed is voided
when the panel did not confirm a technique beside it. Nothing else follows from a failure: a failed
connection fails no technique, and a failed technique fails no other technique. An example's
checklists are computed as they are written, so write a connection beside a failed technique as
`failed`.

With `each-combination-once: true` on the same step, a combination declared more than once counts at
its first attempt only (IWUF 2024, Article 22 §2.3). A combination is one group of a section as the
sheet writes it: a technique with its connections (`323B+1`, `312A+323B+1`) or a technique alone
(`244A`). Two are the same when their codes are the same in the same order, in any section. Every
element of the later one is *repeated*: it earns nothing, whether the first attempt stood or failed,
adds nothing toward a cap, voids nothing and is left out of the grade profile. Combinations that
differ are never repeats, even when they share a technique or one is part of the other: `323B+1` and
`323B+4` both count in full, and so do `312A+323B+1` and a later `323B+1`. The flag may be left out,
which is `false`: every declared element is then valued.

### result

```yaml
result:
  formula: "A + B + C - adjustments"
  rounding: { places: 2, mode: half-up }
  adjustments:
    increment: "0.05"                    # adjustments are validated for increment only (11.4)
    predefined: [choreography, a-deductions]   # deduction tables a head judge's code is looked up in first
    time:                                # per started period over or under the limit
      - { style-groups: [changquan, nanquan], per: 2s, value: "0.1" }
      - { style-groups: [taiji], per: 5s, value: "0.1" }
  time-limits:
    - { style-groups: [changquan, nanquan], minimum: 1m20s }
    - { style-groups: [taiji], minimum: 3m, maximum: 4m }
```

The formula is panel ids and the word `adjustments` joined by `+` and `-`. Every panel appears exactly
once and `adjustments` at most once. Rounding modes: `half-up`, `half-even`, `half-down`, `down`, `up`.
A time deduction or time limit with no `style-groups` applies to every style; no style group may be
covered twice.

The head judge may apply any code of any deduction table by typing it (11.3). It is looked up in the
`predefined` tables first, in the order listed, then in the other deduction tables by id. A code found
in a table a `timed-marks` panel claims — the table it names as its `codes`, or one it lists under
`head-judge-codes` — counts as a deduction of that panel's component, without agreement, and is not
part of `adjustments`; a code found in a table no panel claims is an adjustment. The shipped IWUF
definitions, from version 2, list no table under `head-judge-codes`: an A-panel code the head judge
applies comes off the A score, and a choreography code is an adjustment of the result, as the time
deduction is (2024 rules, Articles 26 and 27). With the formula above the result is the same either
way; the component, and anything that reads it, is not. An example's `adjustments` follow the same
rule.

### tie-breaks

Compared in order; each says which direction wins (15.1).

```yaml
tie-breaks:
  - { value: result, direction: higher }
  - { value: component, panel: C, direction: higher }
  - { value: grade-profile, direction: higher }
  - { value: lowest-discarded, panel: B, direction: higher }
  - { value: spread, panel: score, direction: lower }
```

`component`, `lowest-discarded` and `spread` name a panel; `result` and `grade-profile` do not.
`lowest-discarded` and `spread` need a score panel, `lowest-discarded` one aggregated by `trimmed-mean`;
`grade-profile` needs a checklist panel whose declared-content tables carry grades.

### presentation

```yaml
presentation:
  hints:                                 # optional; shown beside score entry (7.7)
    - { category: experience, labels: [Beginner, Novice], range: { min: "6.0", max: "7.0" } }
  after-publish:                         # optional; what scoring judges are shown (7.8)
    judges-see: [own-input, panel-component]
  display:                               # what the public display shows (14.3)
    show: [final, adjustments, rank]
    panels:
      - { panel: A, detail: codes }      # component | inputs | codes | elements
```

A hint is keyed by a label category and the labels it applies to; a label has one hint per category. A
hint's range lies within the score panel's range (`panel` picks one score panel; otherwise all). Display
`inputs` applies to score panels, `codes` to timed-marks panels, `elements` to checklist panels. The
judges' scores of every score panel are listed on the result screen, none of them named and the
dropped ones struck out, whatever `detail` the panel has: whether they are listed, and whether in a
random order, is the organizer's setting on the Display page. `rank` in `show` puts the competitor's
rank at the foot of the result screen, unless the organizer turns the rank off there (14.3, 14.10).
A panel whose component equals the result itself, or rounds to it, is not repeated beneath it.

### examples (optional)

Worked cases with expected results (3.4). Every example is computed when the definition loads, and a
definition whose examples do not produce their expected results is refused with the explanation of what
it did produce.

```yaml
examples:
  - name: Four scores plus the head judge's own make five
    style: changquan                     # optional: picks the style group for per-style values
    panel-sizes: { A: 3 }                # optional: layout size of timed-marks and checklist panels
    declared: ["323B+1", "", "", ""]     # one text per section, for checklist rulesets
    inputs:
      score: { "1": "8.5", "2": "8.7", "3": "8.6", "4": "9.0", head: "8.2" }
    adjustments:
      - { code: 1, value: "0.1", reason: "Stepped out" }
    expect:
      result: "8.50"
      components: { score: "8.600" }
```

Positions are `"1"`, `"2"`, … and `head` (head judge panel only). Timed marks are lists of
`{ at: 12.0s, code: 10 }` per position, a mark without `code` being uncoded; checklists are lists of
`confirmed` / `failed` / `mismatch` / `untouched` per declared element, in sheet order (`mismatch` on
connections only). Expected values compare numerically, so `"4.6"` and `"4.60"` are the same.
