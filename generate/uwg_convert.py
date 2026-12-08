#!/usr/bin/env python3
"""Turn the UWG event order PDF and its .nandu file into a competition file.

    python uwg_convert.py [event-order.pdf] [--nandu FILE] [--out FILE] [--name NAME]

With no arguments it reads "data/20th UWG Event Order.pdf" beside this script,
the .nandu file of the same name, and writes the .yaml file of the same name.
Check the result with `tpz check <file.yaml>` (docs/competition-file.md).

The PDF (the event order page of the club's site, printed from a browser) is
laid out as one table per ring, side by side, under a session heading
("Morning", "After Lunch"). Each table has two columns: the event name in
bold, and the competitors of that event in running order. Tables run on over
the following pages without repeating headings or event names. Plain text
extraction loses which name belongs to which event, so this reads every piece
of text with its position and font:

  - bold text larger than the table text is a heading; the smallest heading
    size names a ring ("Ring 1 (Purple Mat)"), and the side of the page it
    stands on is that ring's table until the next session heading;
  - bold table text is an event name, which may wrap over several lines;
  - regular table text is a competitor of the event above it.

The event name gives the rest, as in tpz-convert-uwg (cmd/convert):
"Group A Adv CQ Nandu M" is age group, experience, style, Nandu or Comp, and
gender. "Nandu" selects IWUF 2024 with difficulty, "Comp" IWUF 2024 without,
anything else the USWU ten-point ruleset.

The .nandu file carries the declared difficulty, one line per competitor and
event:

    Open Adv CQ Nandu M - Grayson Bao: 353B+323B+6, 312A+323A+1, 312A+335A;

Combinations are separated by ",", sections by ";". A competitor in a nandu
event whose line has an empty list, or who has no line, is entered with no
declared difficulty, and a note says so.

Record keys follow the maintained converters (design 8.3): the normalised
name for a competitor, ring key plus event name for an event, and
event/competitor for an entry. Sessions are not part of a competition file;
a ring's events are written in the order they run through the day.

Needs pypdf (pip install pypdf), Python 3.8 or later.
"""

import argparse
import json
import math
import re
import sys
from collections import Counter
from pathlib import Path

DEFAULT_PDF = Path(__file__).resolve().parent / "data" / "20th UWG Event Order.pdf"

USWU = ("uswu-ten-point", 1)
IWUF = ("iwuf-2024", 1)
IWUF_AB = ("iwuf-2024-ab", 1)

# Sections a declaration has under iwuf-2024 (docs/ruleset-format.md).
IWUF_SECTIONS = 4

EXPERIENCE = {
    "firsttimer": "First Timer", "ft": "First Timer",
    "beg": "Beginner", "beginner": "Beginner",
    "int": "Intermediate", "intermediate": "Intermediate",
    "adv": "Advanced", "advanced": "Advanced",
}
EXPERIENCE_ORDER = ["First Timer", "Beginner", "Intermediate", "Advanced"]

GENDER = {"m": "Male", "male": "Male", "f": "Female", "female": "Female"}
GENDER_ORDER = ["Female", "Male"]

# Styles the shipped rulesets know, from the words hosts use (design 4.1).
STYLES = [
    (["changquan", "long fist", "longfist", "cq"], "changquan"),
    (["nanquan", "southern fist", "nq"], "nanquan"),
    (["taijiquan", "taiji", "tai chi", "tj"], "taijiquan"),
    (["daoshu", "broadsword", "ds"], "daoshu"),
    (["jianshu", "straightsword", "straight sword", "js"], "jianshu"),
    (["gunshu", "staff", "gs"], "gunshu"),
    (["qiangshu", "spear", "qs"], "qiangshu"),
    (["nandao", "southern broadsword", "nd"], "nandao"),
    (["nangun", "southern staff", "ng"], "nangun"),
    (["taijijian", "taiji sword", "tjj"], "taijijian"),
]

# Vertical distance between two lines, in font sizes. Wrapped lines of one
# cell are 1.5 apart in this layout and separate rows at least 2; anything
# closer than this is the same cell.
SAME_CELL = 1.75


# ---- keys and names (the rules of cmd/convert) ----

def normalize(text):
    """Lower case, letters and digits kept, everything else one hyphen."""
    out, gap = [], False
    for ch in text.strip().lower():
        if "a" <= ch <= "z" or "0" <= ch <= "9" or ord(ch) > 127:
            out.append(ch)
            gap = False
        elif out and not gap:
            out.append("-")
            gap = True
    return "".join(out).rstrip("-")


def key(*parts):
    return "/".join(n for n in (normalize(p) for p in parts) if n)


def style_of(name):
    """The ruleset style an event name's words point to; "" when none fits."""
    lower = name.lower()
    best, best_len = "", 0
    for words, style in STYLES:
        for word in words:
            # Longer words first, so "southern broadsword" beats "broadsword".
            if len(word) > best_len and re.search(r"(^|[^a-z])" + re.escape(word) + r"($|[^a-z])", lower):
                best, best_len = style, len(word)
    return best


def parse_event(name):
    """Read "Group A Adv CQ Nandu M" into ruleset, style and labels."""
    tokens = name.split()
    exp, exp_at = "", -1
    for i, token in enumerate(tokens):
        if token.lower() in EXPERIENCE:
            exp, exp_at = EXPERIENCE[token.lower()], i
            break
    end = len(tokens)
    gender = ""
    if tokens and tokens[-1].lower() in GENDER:
        gender = GENDER[tokens[-1].lower()]
        end -= 1
    ruleset, style_words = USWU, []
    for token in tokens[exp_at + 1:end]:
        if token.lower() == "nandu":
            ruleset = IWUF
        elif token.lower() == "comp":
            ruleset = IWUF_AB
        else:
            style_words.append(token)
    labels = {}
    if gender:
        labels["gender"] = gender
    if exp_at > 0:
        labels["age-group"] = " ".join(tokens[:exp_at])
    if exp:
        labels["experience"] = exp
    return {"ruleset": ruleset, "style": style_of(" ".join(style_words)), "labels": labels}


# ---- the PDF ----

def read_fragments(pdf_path):
    """Every piece of text in the PDF, per page, with position and font."""
    try:
        from pypdf import PdfReader
    except ImportError as err:
        sys.exit("uwg_convert.py needs pypdf (pip install pypdf) on Python 3.8 or later: %s" % err)
    pages = []
    for page in PdfReader(str(pdf_path)).pages:
        fragments = []

        def visit(text, cm, tm, font, size, fragments=fragments):
            if not text.strip():
                return
            # The text origin and the font's height, in page coordinates.
            x = cm[0] * tm[4] + cm[2] * tm[5] + cm[4]
            y = cm[1] * tm[4] + cm[3] * tm[5] + cm[5]
            scale = math.hypot(tm[2] * cm[0] + tm[3] * cm[2], tm[2] * cm[1] + tm[3] * cm[3])
            name = str((font or {}).get("/BaseFont", ""))
            fragments.append({"x": x, "y": y, "size": round(size * scale, 2), "bold": "bold" in name.lower(), "text": text})

        page.extract_text(visitor_text=visit)
        pages.append({"middle": (float(page.mediabox.left) + float(page.mediabox.right)) / 2, "fragments": fragments})
    return pages


def lines_of(fragments):
    """Join fragments on one baseline into lines, top of the page first."""
    lines = []
    for f in sorted(fragments, key=lambda f: (-f["y"], f["x"])):
        if lines and abs(lines[-1]["y"] - f["y"]) < 0.25 * f["size"]:
            lines[-1]["text"] += f["text"]
        else:
            lines.append(dict(f))
    for line in lines:
        line["text"] = " ".join(line["text"].split())
    return lines


def read_event_order(pdf_path, notes):
    """The PDF as (title, rings); a ring has a name and its events in order,
    an event a name and its competitors in running order."""
    pages = read_fragments(pdf_path)
    sizes = Counter(f["size"] for p in pages for f in p["fragments"])
    if not sizes:
        sys.exit("%s: no text found (a scanned PDF cannot be read)" % pdf_path)
    body = sizes.most_common(1)[0][0]
    if not any(f["bold"] and f["size"] == body for p in pages for f in p["fragments"]):
        sys.exit("%s: no bold text in the tables, so events cannot be told from competitors" % pdf_path)
    heading_sizes = sorted({f["size"] for p in pages for f in p["fragments"] if f["bold"] and f["size"] > body * 1.15})
    if not heading_sizes:
        sys.exit("%s: no ring headings found" % pdf_path)
    ring_size = heading_sizes[0]

    title = ""
    rings = {}          # ring name -> list of events
    ring_at = {}        # side of the page -> ring name, within a session
    current = {}        # side of the page -> the event its rows belong to

    for number, page in enumerate(pages, 1):
        # Text is joined into lines within its own kind and side of the page,
        # since the two tables (and the two ring headings) share baselines.
        # A session heading or title spans the page, so it has no side.
        groups = {}
        for f in page["fragments"]:
            side = 1 if f["x"] > page["middle"] else 0
            if f["size"] == body:
                kind = "event" if f["bold"] else "competitor"
            elif f["bold"] and f["size"] in heading_sizes:
                kind = "heading"
                if f["size"] != ring_size:
                    side = None
            else:
                continue
            groups.setdefault((kind, side), []).append(f)
        rank = {"heading": 0, "event": 1, "competitor": 2}
        items = [(line["y"], rank[kind], kind, side, line)
                 for (kind, side), fragments in groups.items() for line in lines_of(fragments)]
        competitor_rows = {(side, round(y, 1)) for y, _, what, side, _ in items if what == "competitor"}
        last_y = {}     # (side, what) -> baseline of the line before, on this page

        for y, _, what, side, line in sorted(items, key=lambda item: (-item[0], item[1])):
            text = line["text"]
            where = "page %d" % number
            if what == "heading":
                if line["size"] == ring_size:
                    ring_at[side] = text
                    rings.setdefault(text, [])
                    current.pop(side, None)
                elif not title and len(heading_sizes) > 2 and line["size"] == heading_sizes[-1]:
                    title = text
                else:
                    # A session heading: new tables start below it.
                    ring_at.clear()
                    current.clear()
                continue
            if side not in ring_at:
                notes.append("%s: %r is under no ring heading; left out" % (where, text))
                continue
            before = last_y.get((side, what))
            last_y[(side, what)] = y
            same_cell = before is not None and before - y < SAME_CELL * line["size"]
            if what == "event":
                # A new event starts level with its first competitor; a
                # wrapped line of the name above has no row beside it.
                if same_cell and (side, round(y, 1)) not in competitor_rows and side in current:
                    current[side]["name"] += " " + text
                else:
                    current[side] = {"name": text, "competitors": [], "where": where}
                    rings[ring_at[side]].append(current[side])
            elif side not in current:
                notes.append("%s: competitor %r comes before any event; left out" % (where, text))
            elif same_cell and current[side]["competitors"]:
                current[side]["competitors"][-1] += " " + text    # a wrapped name
            else:
                current[side]["competitors"].append(text)
    return title, rings


# ---- the nandu file ----

ANNOTATION = re.compile(r"\([A-Za-z]\)")
# A connection written with its grade ("+1A"); the tables carry the grade.
GRADED_CONNECTION = re.compile(r"^([0-9])[A-Da-d]$")


def nandu_sections(text):
    """The host's list in the ruleset's notation (2.10): one text per
    section, combinations separated by spaces. [] when nothing is declared."""
    sections = []
    for part in text.split(";"):
        combos = []
        for combo in part.split(","):
            combo = ANNOTATION.sub("", combo).strip()
            if combo:
                combos.append("+".join(GRADED_CONNECTION.sub(r"\1", t.strip()) for t in combo.split("+")))
        sections.append(" ".join(combos))
    if not any(sections):
        return []
    # The ";" that ends a line leaves an empty last section; a line that names
    # fewer sections than the ruleset has declares nothing in the rest.
    while len(sections) > IWUF_SECTIONS and not sections[-1]:
        sections.pop()
    sections += [""] * (IWUF_SECTIONS - len(sections))
    return sections


def read_nandu(path, notes):
    """(event key, competitor key) -> sections, from "Event - Name: list"."""
    declared, seen = {}, {}
    for number, raw in enumerate(path.read_text(encoding="utf-8-sig").splitlines(), 1):
        line = raw.strip()
        if not line or line.startswith("#"):
            continue
        where = "%s:%d" % (path.name, number)
        head, colon, rest = line.partition(":")
        event, dash, name = head.rpartition(" - ")
        if not colon or not dash or not event.strip() or not name.strip():
            notes.append("%s: not in the form \"Event - Competitor: list\"; ignored" % where)
            continue
        pair = (normalize(event), normalize(name))
        if pair in seen:
            notes.append("%s: %s in %s is already on line %d; the first line is used" % (where, name.strip(), event.strip(), seen[pair]))
            continue
        seen[pair] = number
        declared[pair] = {"sections": nandu_sections(rest), "where": where, "event": event.strip(), "name": name.strip(), "used": False}
    return declared


# ---- the competition file ----

def build(title, rings, declared, notes):
    doc = {"rings": [], "competitors": [], "events": [], "entries": []}
    people = {}     # competitor key -> name and the labels of their events
    ring_keys = set()
    for ring_name, events in rings.items():
        # "Ring 1 (Purple Mat)" is ring-1: the mat's colour is not its identity.
        ring_key = normalize(ring_name.split("(")[0]) or normalize(ring_name)
        if ring_key in ring_keys:
            notes.append("ring %r has the same key as another ring (%s); its events join that ring" % (ring_name, ring_key))
        else:
            ring_keys.add(ring_key)
            doc["rings"].append({"key": ring_key, "name": ring_name})
        event_keys = {}
        for event in events:
            name = event["name"]
            info = parse_event(name)
            if "experience" not in info["labels"] or "gender" not in info["labels"]:
                notes.append("%s: event %r does not read as age group, experience, style, gender" % (event["where"], name))
            event_key = key(ring_key, name)
            if event_key in event_keys:
                notes.append("%s: event %r appears twice in %s; its competitors are added to the first" % (event["where"], name, ring_name))
            entries = event_keys.setdefault(event_key, [])
            first_time = not entries
            for competitor in event["competitors"]:
                competitor_key = key(competitor)
                entry = {"key": event_key + "/" + competitor_key, "event": event_key, "competitor": competitor_key}
                if any(e["key"] == entry["key"] for e in entries):
                    notes.append("%s: %s is already entered in %s; kept once" % (event["where"], competitor, name))
                    continue
                if info["ruleset"] == IWUF:
                    line = declared.get((normalize(name), competitor_key))
                    if line:
                        line["used"] = True
                    if line and line["sections"]:
                        entry["declared"] = line["sections"]
                    else:
                        notes.append("%s: %s in %s has %s; entered with no declared difficulty" % (
                            event["where"], competitor, name, "an empty nandu list" if line else "no nandu line"))
                entries.append(entry)
                person = people.setdefault(competitor_key, {"name": competitor, "labels": []})
                person["labels"].append(info["labels"])
            if not entries:
                notes.append("%s: event %r has no competitors; left out" % (event["where"], name))
                del event_keys[event_key]
            elif first_time:
                doc["events"].append({"key": event_key, "name": name, "ring": ring_key, "ruleset": info["ruleset"],
                                      "style": info["style"], "labels": info["labels"], "entries": entries})
    for line in declared.values():
        if not line["used"]:
            notes.append("%s: no nandu event %r with competitor %r in the PDF; ignored" % (line["where"], line["event"], line["name"]))

    # A competitor carries a label when all their events agree on it. "Open"
    # events take every age, so they do not say which age group someone is in.
    for competitor_key, person in people.items():
        record = {"key": competitor_key, "name": person["name"]}
        for category in ("gender", "age-group", "experience"):
            values = sorted({labels[category] for labels in person["labels"] if category in labels})
            if category == "age-group" and len(values) > 1:
                values = [v for v in values if v.lower() != "open"]
            if len(values) == 1:
                record[category] = values[0]
            elif values:
                notes.append("%s is entered as %s; no %s set on the competitor" % (person["name"], " and ".join(values), category))
        doc["competitors"].append(record)

    doc["labels"] = {}
    for category, order in (("gender", GENDER_ORDER), ("age-group", []), ("experience", EXPERIENCE_ORDER)):
        values = []
        for record in doc["events"] + doc["competitors"]:
            value = record.get("labels", record).get(category)
            if value and value not in values:
                values.append(value)
        values.sort(key=lambda v: order.index(v) if v in order else len(order))
        if values:
            doc["labels"][category] = values
    doc["name"] = re.sub(r"\s*[:\-–—]\s*event order\s*$", "", title, flags=re.IGNORECASE)
    return doc


def q(text):
    """A YAML double-quoted scalar (JSON's string form is one)."""
    return json.dumps(text, ensure_ascii=False)


def flow(pairs):
    return "{ " + ", ".join("%s: %s" % (k, v) for k, v in pairs) + " }"


def render(doc, source):
    out = [
        "# Written by generate/uwg_convert.py. Correct the PDF or the .nandu file",
        "# and run it again instead of editing this file.",
        "format: tpz-competition",
        "version: 1",
        "source: " + q(source),
    ]
    if doc["name"]:
        out.append("competition: " + flow([("name", q(doc["name"]))]))
    if doc["labels"]:
        out.append("labels:")
        for category, values in doc["labels"].items():
            out.append("  %s: [%s]" % (category, ", ".join(q(v) for v in values)))
    out.append("rings:")
    for ring in doc["rings"]:
        out.append("  - " + flow([("key", q(ring["key"])), ("name", q(ring["name"]))]))
    out.append("competitors:")
    for c in doc["competitors"]:
        out.append("  - " + flow([(k, q(v)) for k, v in c.items()]))
    out.append("events:")
    for e in doc["events"]:
        pairs = [("key", q(e["key"])), ("name", q(e["name"])), ("ring", q(e["ring"])),
                 ("ruleset", flow([("id", q(e["ruleset"][0])), ("version", e["ruleset"][1])]))]
        if e["style"]:
            pairs.append(("style", q(e["style"])))
        if e["labels"]:
            pairs.append(("labels", flow([(k, q(v)) for k, v in e["labels"].items()])))
        out.append("  - " + flow(pairs))
    out.append("entries:   # in running order within each event")
    for e in doc["events"]:
        out.append("  # %s: %s" % (e["ring"], e["name"]))
        for entry in e["entries"]:
            pairs = [(k, q(entry[k])) for k in ("key", "event", "competitor")]
            if "declared" in entry:
                pairs.append(("declared", flow([("sections", "[%s]" % ", ".join(q(s) for s in entry["declared"]))])))
            out.append("  - " + flow(pairs))
    return "\n".join(out) + "\n"


def main():
    parser = argparse.ArgumentParser(description="Turn the UWG event order PDF and its .nandu file into a competition file.")
    parser.add_argument("pdf", nargs="?", type=Path, default=DEFAULT_PDF, help="event order PDF (default: %(default)s)")
    parser.add_argument("--nandu", type=Path, help="declared difficulty file (default: the PDF's name with .nandu)")
    parser.add_argument("--out", type=Path, help="competition file to write (default: the PDF's name with .yaml)")
    parser.add_argument("--name", help="competition name (default: the PDF's title)")
    args = parser.parse_args()
    if not args.pdf.is_file():
        sys.exit("%s: no such file" % args.pdf)
    nandu = args.nandu or args.pdf.with_suffix(".nandu")
    out = args.out or args.pdf.with_suffix(".yaml")

    notes = []
    title, rings = read_event_order(args.pdf, notes)
    declared = {}
    if nandu.is_file():
        declared = read_nandu(nandu, notes)
    elif args.nandu:
        sys.exit("%s: no such file" % nandu)
    else:
        notes.append("%s not found: nandu events have no declared difficulty" % nandu.name)
    doc = build(title, rings, declared, notes)
    if args.name:
        doc["name"] = args.name
    source = "%s%s, converted by uwg_convert.py" % (args.pdf.name, " and " + nandu.name if declared else "")
    out.write_text(render(doc, source), encoding="utf-8", newline="\n")

    for note in notes:
        print("note:", note, file=sys.stderr)
    print("%s: %d rings, %d events, %d competitors, %d entries" % (
        out, len(doc["rings"]), len(doc["events"]), len(doc["competitors"]), sum(len(e["entries"]) for e in doc["events"])), file=sys.stderr)


if __name__ == "__main__":
    main()
