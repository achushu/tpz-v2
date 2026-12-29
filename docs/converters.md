# Writing a converter

Ten Point Zero imports setup data from one format only, the competition file
([competition-file.md](competition-file.md)). A host's roster in any other shape is turned into a
competition file first, by a **converter**: a separate program, host file in, competition file out
(design §8.5). It needs neither the server's source nor a running server, only the published format and
the check command, so it can be written in any language.

Two maintained converters ship beside the server as worked examples, in `cmd/`:

| Program | Input | Notes |
|---|---|---|
| `tpz-convert-pwc` | PWC registration CSV, one file per ring in running order | Columns found by header: First Name, Last Name, Gender, Experience, Event, School. Consecutive rows with the same experience, event and gender form an event. Placeholder rows (`XX…`) and rows without an event are skipped. "Nandu" in the event name selects IWUF with difficulty, "Comp" IWUF without, else USWU ten-point. |
| `tpz-convert-uwg` | UWG ring text with nandu lines, one file per ring | First line names the ring; unindented lines name events (`Group A Adv CQ Nandu M`: age group, experience, style, Nandu/Comp, gender); indented lines are competitors in running order; a `* …` line below a competitor is the nandu sequence, sections split by `;`, combinations by `,`. |

Both share `cmd/convert`, which is the part worth copying: the record-key rule, the builder, the style
words, and the nandu notation. Their command line is shared too (`convert.Run`): `-name` and `-out`, one
input file per ring, notes on standard error, and an exit status of 0, 1 for a file that could not be
converted, or 2 for a command line that names no file.

## The steps

1. **Read the host's file** as it is. Do not fix it by hand; a converter that is re-run on a corrected
   export is worth more than a one-off edit.
2. **Choose record keys** (design §8.3). Use the host's identifier when there is one (a registration
   number). Without one, derive a key by a documented rule: the maintained converters use the normalised
   name plus team for competitors, the ring key plus event name for events, and `event/competitor` for
   entries. The rule matters because a corrected re-export must update records, not duplicate them.
3. **Name the ruleset** by identifier and version (`uswu-ten-point` 2, `iwuf-2024` 2, `iwuf-2024-ab`
   2; `tpz rulesets` lists what the program ships). Give the style where the ruleset uses it
   (`changquan`, `nanquan`, `taijiquan`, `daoshu`, `jianshu`, `gunshu`, `qiangshu`, `nandao`, `nangun`,
   `taijijian`): time limits and deduction wording depend on it.
4. **Write declared content in the ruleset's notation** (2.10): one text per section, combinations
   separated by spaces, codes joined by `+` in performance order, e.g. `312A+324B 323B+1`. Grades and
   values come from the tables, so annotations such as `(B)` or `+1A` are dropped.
5. **Write labels as the host uses them** (gender, age group, experience). The file's `labels` section
   lists the values; the import defines them for the competition.
6. **Check the file**:

        tpz check roster.yaml

   Every problem names the record and field. A code the host declared that is not in the tables, a
   ruleset that is not loaded, a duplicate key: these come out here, before the preview, and are the
   host's to correct. The converter's tests in `cmd/convert/convert_test.go` run this check on v1's
   sample inputs; two entries in one sample declare codes that are not in the tables, and the test expects
   exactly those problems.

7. **Import** on the organizer's **Competition** page, which previews what will be created, changed,
   skipped and in conflict and changes nothing until confirmed (2.4).

## Minimal example (any language)

A converter is a loop that emits YAML. In Python:

```python
import csv, yaml
rows = list(csv.DictReader(open("ring1.csv", newline="")))
doc = {"format": "tpz-competition", "version": 1, "source": "ring1.csv",
       "rings": [{"key": "ring-1", "name": "Ring 1"}], "competitors": [], "events": [], "entries": []}
seen = set()
for r in rows:
    ckey = (r["First Name"] + " " + r["Last Name"]).strip().lower().replace(" ", "-")
    ekey = "ring-1/" + r["Event"].strip().lower().replace(" ", "-")
    if ckey not in seen:
        seen.add(ckey)
        doc["competitors"].append({"key": ckey, "name": r["First Name"] + " " + r["Last Name"]})
    if ekey not in {e["key"] for e in doc["events"]}:
        doc["events"].append({"key": ekey, "name": r["Event"], "ring": "ring-1",
                              "ruleset": {"id": "uswu-ten-point", "version": 2}})
    doc["entries"].append({"key": ekey + "/" + ckey, "event": ekey, "competitor": ckey})
print(yaml.safe_dump(doc, sort_keys=False, allow_unicode=True))
```

Then `tpz check` tells you what the host's data still needs.
