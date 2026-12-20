# IWUF 2024 table generator

The two shipped IWUF definitions (`internal/catalog/definitions/iwuf-2024.yaml` and
`iwuf-2024-ab.yaml`) are generated here from one source, so that their tables cannot drift (design.md
§4.4). A test (`TestIWUFTablesDoNotDrift`) checks the shipped files stay identical in their tables.

Inputs:

- v1's transcribed tables (`ten-point-zero/app/judge/iwuf2024_*.json`): deduction codes with values and
  English/Chinese names, and the difficulty and connection tables per style family. They were used at
  competitions and were checked against `ref/IWUF-2024-NANDU-TABLES.pdf` and the 2024 rules.
- `deductions_by_style.json`: the per-style wording of the technique-error codes, parsed by
  `parse_deductions.py` from the text of `ref/IWUF-2024-WUSHU-TAOLU-COMPETITION-RULES-AND-JUDGING-METHODS-2024.pdf`
  (Tables 10-1-1 to 10-1-3). The general wording of each code comes from v1, which covers every family.
- `techniques_by_style.json`: the Technique Name column of the same three tables, per style family
  and code, as `[Chinese, English]` pairs in the tables' order. Transcribed by hand on 3 December 2026
  from the same PDF, whose text layout does not tie a name to its code reliably enough to parse; the
  English is the gloss in parentheses, without the pinyin.
- `time_section.yaml`, `examples_iwuf.yaml`, `examples_ab.yaml`: the adjustments, time limits and worked
  examples, written by hand.
- `deductions_by_style.json` also holds the wording of the codes 90–97 for the `duilian` and `jiti`
  families, transcribed on 19 December 2026 from Tables 10-1-4 and 10-1-5 of the same PDF (pages 56
  and 57 of the rules). Their general wording is made by the generator, the two joined.
- `reference.json`: what the reference charts read (specs/reference-charts-design.md): the event styles
  of the weapon codes 60–69 and 73–75, the headings of the A table, and the families that are shown
  every code. Written by hand from the Technique Name and Category columns of the tables. None of it
  changes a result. It also names the one heading of the head judge's table, *Choreography*.
- `short_names.json`: the short names of the codes (requirement 3.11), decided by the organizer on
  20 December 2026: by code for the deduction and difficulty tables, with a style family's own where
  it has one, and by ending for the connections, whose `short` the generator takes from their names.
  They are English only, so every other language reads the longer name. The generator stops if the
  file names a code or an ending the tables have not. None of it changes a result.

The generator writes version 2 of both definitions (task 86, the rules audit of 19 December 2026).
Version 1 is no longer shipped, and nothing here writes it. What the audit corrected in v1's data is
corrected in `gen_iwuf.py` after the tables are loaded (the grade of the nanquan 323B+324C, the
heading of code 84, the taiji limits), never in the generated YAML.

Run `gen_iwuf.py` with Python 3.11+ (it uses `pypdf` only through `parse_deductions.py`); paths at the
top of each script point at the inputs. Afterwards run `tpz validate` on both files and `go test ./...`.
