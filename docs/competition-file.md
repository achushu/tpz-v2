# Competition file format (version 1)

The competition file is the one format Ten Point Zero imports setup data from. A host's
roster in any other shape — a registration CSV, a ring sheet — is turned into a competition file first, by
the built-in CSV import or by a converter, and the file then follows one path: validate,
preview, confirm. The file carries **setup data only**: rings, competitors, events, entries and declared
content. Seats, inputs, results and history never appear in it; a whole competition travels as a
competition log file (`tpz export`), which is a different thing.

A converter needs nothing but this page, the schema and the check command:

    tpz schema competition > competition.schema.json
    tpz check roster.yaml

`tpz check` validates a file with no competition open and reports every problem as
`file:line:col: path: message`, naming the record and field:

    roster.yaml:31:36: entries[4].declared.sections: entry "adv-cq-m/reg-1042": section 1, "999Z": code is not in the ruleset's difficulty tables

The program checks a file in two passes: the shape against the published JSON Schema, then the rules
below. Complete examples: a valid file in `internal/compfile/testdata/valid/`, and one file per
validation error in `internal/compfile/testdata/invalid/`, each with the problem it shows in a comment.

## Example

```yaml
format: tpz-competition
version: 1
source: "Lakeside Open 2026 registration export, converted 2026-10-01"   # optional, for people
competition: { name: "Lakeside Wushu Open 2026" }               # optional
labels:                                                         # categories this competition uses
  gender: [Female, Male]
  experience: [Beginner, Intermediate, Advanced]
rings:
  - { key: ring-1, name: "Ring 1" }
competitors:
  - { key: "reg-1042", name: "Wei Zhang", bib: "117", team: Northgate, gender: Male, experience: Advanced }
events:
  - key: adv-nandu-cq-m
    name: "Advanced Changquan Male"
    ring: ring-1
    ruleset: { id: iwuf-2024, version: 2 }
    style: changquan
    labels: { gender: Male, experience: Advanced }
entries:
  - key: "adv-nandu-cq-m/reg-1042"
    event: adv-nandu-cq-m
    competitor: "reg-1042"
    declared:                                                   # in the ruleset's notation
      sections: ["312A+324B 323B+1", "323A+3", "143B", ""]
```

## Record keys

Every record carries a `key`: any text, unique for its record type within the competition. Records
refer to one another by key only — an event names its ring, an entry its event and competitor — never by
anything the server generates. Use the host's own identifier (a registration number) when there is one:
that is what makes a corrected re-export from the host update records instead of duplicating them.
Without one, derive a key by a documented rule; the built-in CSV import uses the bib if present,
otherwise the normalised name plus team. Keys written as numbers are read as text, so
`1042` and `"1042"` are the same key.

An entry is also known by its competitor and event. One with a new key, for a competitor who is already in the
event, updates the entry that is there and gives it the new key.

A reference may name a record that is already in the competition rather than in the file: a file that
only adds entries to existing events is valid when imported into that competition, and reports
unresolved references when checked on its own.

## Sections

| Section | Fields | Rules |
|---|---|---|
| `format`, `version` | required | `tpz-competition`; the version this page describes is 1. The program refuses a file of any other version. |
| `source` | text | Optional. Where the data came from. |
| `competition` | `name`, `theme` | Optional. Used when the file sets up a new competition. |
| `labels` | `gender`, `age-group`, `experience`: lists of text | The label values the competition uses. A category listed here must list every value the file uses for it; a category left out is collected from the records. Values the competition already defines are always accepted. |
| `rings` | `key`, `name` | No two rings have the same name, whatever its letter case; a retired ring of the competition keeps its own. |
| `competitors` | `key`, `name`; optional `bib`, `team`, `gender`, `age-group`, `experience`, `contact`, `public-bib-only` | Category fields hold label values. `public-bib-only` shows the competitor by bib only in the public feed. |
| `events` | `key`, `name`, `ring`, `ruleset` `{id, version}`; optional `style`, `labels`, `pairing` | The ruleset version must be loaded (shipped or added to the competition); each event references exactly one. `style` must be one the ruleset's style groups know, when the ruleset has style groups (IWUF: changquan, daoshu, jianshu, gunshu, qiangshu, nanquan, nandao, nangun, taijiquan, taijijian, taijishan, and `duilian`, `jiti` and `group` for Duilian, Jiti and any other group routine, which use `iwuf-2024-ab`). `pairing` is the per-event switch: left out, pairing is on where the ruleset allows it; `true` is refused where it does not. Events are in **the order they run within each ring**, carried by position like the entries' order. |
| `entries` | `key`, `event`, `competitor`; optional `declared` `{sections}` | At most one entry per competitor per event. Entries are in **running order within each event**: order is carried by position, never by numbers. `declared` gives one text per section in the ruleset's notation, checked for form and for each code existing in the ruleset's tables, whatever the event's style; whether a code suits the event is the athlete's registration responsibility. A ruleset without declared content refuses the field. |

Unknown fields are refused, so a misspelt field name is reported rather than ignored.

Order is followed when a file is imported into a competition that already has its records: an
event that is out of place among the file's events of its ring, or an entry among the file's entries
of its event, is moved to where the file has it, and the preview shows the move as an *order* change.
Events and entries that are not in the file keep their places; an import never removes or retires a
record. The event a ring is on is not moved: the preview shows it as a conflict.

## Declared content notation

The IWUF notation, as in the rules: a section is combinations separated by spaces; a combination is codes
joined by `+` in performance order. `312A+324B` is two techniques connected; `323B+1` a technique landing
in horse stance; `445A+9` a connection standing alone. See [ruleset-format.md](ruleset-format.md),
"declared-content", for the grammar.

## Writing a converter

A converter is a separate program: host file in, competition file out. It can be in any language and needs
neither the server's source nor a running server. Validate its output with `tpz check`; a converter that
is wrong produces validation errors in the organizer's preview, never corrupt competition data. The
converters TPZ maintains are worked examples.
