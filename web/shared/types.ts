// View and command shapes as the server sends them (internal/domain/views.go,
// internal/gateway/protocol.go). Kept by hand and checked by the end-to-end
// scenarios; the server is the authority.

export interface Instant { run?: string; mono: number; wall: string; uncertainty?: number }

// store.Actor is marshalled with Go's field names.
export interface Actor { Kind: string; ID: string }

export interface Timer {
  entry: string;
  start?: Instant; started_by?: Actor;
  stop?: Instant; stopped_by?: Actor;
}

export interface TimeAssessment {
  Minimum?: number | null; Maximum?: number | null;
  Under: number; Over: number;
  Deduction?: string | null; Periods: number; Per: number; Reason: string;
}

export interface Competitor { id: string; name: string; bib?: string; team?: string }

export interface RulesetRef { id: string; version: number }

export interface Event { id: string; name: string; ruleset: RulesetRef; style?: string }

export interface Score {
  id: string; entry: string; panel: string; position: string; value: string;
  seat?: string; judge_name?: string; on_behalf?: string; reopened?: boolean; superseded?: string;
}

export interface Mark {
  id: string; entry: string; panel: string; position: string; seat?: string; judge_name?: string;
  at: Instant; code?: string;
}

export interface Done { entry: string; panel: string; position: string; seat?: string; judge_name?: string }

export type Outcome = '' | 'confirmed' | 'failed' | 'mismatch';

export interface Checklist {
  id: string; entry: string; panel: string; position: string; seat?: string; judge_name?: string;
  outcomes: Outcome[]; reopened?: boolean; superseded?: string;
}

/** A checklist as its judge has marked it so far and may still change it (9.2); '' is an element not set yet. */
export interface ChecklistDraft {
  entry: string; panel: string; position: string; seat?: string; judge_name?: string; outcomes: Outcome[];
}

export interface Adjustment { id: string; entry: string; code?: string; value: string; reason: string; by: Actor; removed?: boolean }

export interface RoutineInputs {
  Scores: Score[] | null; Marks: Mark[] | null; Dones: Done[] | null; Checklists: Checklist[] | null;
  ChecklistDrafts?: ChecklistDraft[] | null; Adjustments: Adjustment[] | null;
}

/**
 * A timed-marks panel's marks on one time line (11.14); offsets are Go durations (nanoseconds).
 * A timed-marks judge is sent the line of their own position's marks alone, without the
 * deductions (8.10).
 */
export interface TimelineDeduction { code: string; value: string; marks?: string[] | null }

export interface MarkTimeline {
  panel: string; positions: number; timed: boolean; stop?: number;
  marks: { id: string; position: string; offset: number; code?: string }[] | null;
  /**
   * The deductions that stand, each with the marks that matched for it, by their ids among `marks`
   * and in time order: which marks they are is the server's to say (11.14).
   */
  deductions: TimelineDeduction[] | null;
  /**
   * Deductions of the panel the head judge made by code (11.3); they have no place on the line.
   * `mark` is the mark one was added from, while it is there with that code (11.14).
   */
  head_judge?: { id: string; code: string; value: string; mark?: string }[] | null;
}

export interface Problem { position: string; seat?: string; message: string }

export interface ResultRecord {
  id: string; entry: string; seq: number; value: string; components: Record<string, string>; explanation: string[];
  ruleset: RulesetRef; duration_ms?: number; status: string; published: string; by: Actor; reason?: string;
}

export interface Element {
  index: number; section: number; combination: number; code: string; class: string; value: string; grade?: string;
  names?: Record<string, string>; short?: Record<string, string>;
  /**
   * The indices of the techniques whose failure fails this element too (9.2, D3): for a connection,
   * the techniques it joins. Where a judge has failed one of them the element is failed with it.
   */
  fails_with?: number[] | null;
}

export interface Hint { min: string; max: string }

export interface Routine {
  entry: string; competitor: Competitor; event: Event; state: 'scoring' | 'published'; review?: boolean;
  floor?: string; declared?: string[]; timer?: Timer | null; time?: TimeAssessment | null;
  inputs?: RoutineInputs; result?: string; components?: Record<string, string>; missing?: string[];
  explanation?: string[]; problems?: Problem[]; mark_timelines?: MarkTimeline[]; no_declaration?: string; published?: ResultRecord;
  declaration?: Element[]; hint?: Hint; time_deductions?: TimeDeduction[]; timed_by?: { start?: Who; stop?: Who };
  /** The panel positions ("A2") whose judges ask the head judge to reopen their input (7.11): a judge is sent only their own. */
  reopen_asks?: string[];
  /** For a judge: every other position of the judge's panel has submitted, a checklist by marking every element, and this one has not (7.13). */
  last_to_submit?: boolean;
  /** For a judge whose input was reopened: the head judge reopened the whole panel, not the position alone (7.14). */
  reopened_panel?: boolean;
}

/** Who did something, as a screen names them: a seat by its kind (and a judge's number), or the organizer. */
export interface Who { kind: 'head' | 'timekeeper' | 'judge' | 'organizer'; number?: number }

/** An adjustment that is a time deduction (6.7): its amount, over or under, and the seconds. */
export interface TimeDeduction { id: string; value: string; which: 'over' | 'under'; seconds: string }

export interface Seat { id: string; ring: string; kind: 'head' | 'timekeeper' | 'judge'; number?: number; judge_name?: string; device?: string }

export interface ViewSeat extends Seat { position?: string; connected: boolean; submitted: boolean }

export interface Ring { id: string; key: string; name: string; order: string; status: string }

export interface Cursor { ring: string; entry?: string; pair?: string; skip?: string }

export interface Pair { id: string; ring: string; entry_a: string; entry_b: string; position_a: string; position_b: string; active: boolean }

export interface Range { min: string; max: string; increment: string }

export interface Panel { id: string; label: string; input: 'score' | 'timed-marks' | 'checklist'; range?: Range; codes?: string; head_judge?: boolean }

export interface Comparison {
  entry: string; competitor: string; result?: string; panel: string; component?: string; own?: string[]; published: string;
  /** The judge's score less the panel's result, with its sign, absent while the routine is under review; and the decimal places of that result. */
  diff?: string; places?: number;
  /** The routine's floor position in the pair it was half of (23.5). */
  floor?: string;
}

/**
 * A judge's own scores beside the published results of the events on the floor (7.12), each event's oldest
 * first. The server words the numbers and works out the difference; an absent one is not the judge's to see,
 * or was never given.
 */
export interface JudgedResult { entry: string; competitor: string; own?: string; result?: string; diff?: string; published: string }
export interface JudgedEvent { id: string; name: string; results: JudgedResult[] }
export interface JudgedView { events: JudgedEvent[] }

export interface Order { entry: string; event: string; competitor: string; state: string; current?: boolean; /** Only shown: it cannot be called (5.13). */ withdrawn?: boolean; pairable?: boolean }

export interface RingView {
  ring: Ring; cursor: Cursor; current: Routine[] | null; pair?: Pair;
  seat?: Seat; position?: string; input?: string; panel?: Panel; panels?: Panel[]; pairing?: boolean;
  adjustment_increment?: string; last_published?: Comparison; /** The other routine of the pair that one was half of, once both are published (23.5). */ last_partner?: Comparison; status?: string; theme?: string;
  /** How long a judge's device holds a score after Submit before sending it, in milliseconds; 0 for no hold (7.10). */
  score_undo_ms?: number;
  /** The ring's pending auto-advance, for the head judge: the server-time instant it is due (5.12). */
  advance?: { at: Instant };
  seats?: ViewSeat[]; next_event?: Event; has_next: boolean; running_order?: Order[]; order_events?: { id: string; name: string }[]; time_limits?: string[];
}

export interface MeView {
  device: string; label?: string; language?: string; seat?: Seat; ring_name?: string; standby?: string; replaced?: boolean;
}

/** position: a judge seat's panel position ("A1", or "standby") for the event the ring is running or starts with. */
export interface JoinSeat { id: string; kind: string; label: string; held: boolean; position?: string }
export interface JoinRing { id: string; name: string; seats: JoinSeat[] }
export interface JoinInfo { competition: string; theme?: string; join_code_required: boolean; rings: JoinRing[] }

/** A declared element on the display: outcome is "confirmed" or "failed" once decided, absent while open (14.11). */
export interface DisplayElement { section: number; combination: number; code: string; class: string; outcome?: string }
/** What the panels have decided so far on a routine on the floor, where the organizer has the display show it (14.11). */
export interface DisplayProgress { deductions?: DisplayDeduction[] | null; elements?: DisplayElement[] | null }
export interface DisplayEntry { entry: string; competitor: Competitor; floor?: string; timer?: Timer | null; live?: DisplayProgress | null }
export interface DisplayDeduction { panel?: string; code?: string; value: string; reason?: string }
export interface DisplayResult {
  pos: number; result: string; entry: string; published: string;
  competitor: Competitor; event: string; value: string; components: Record<string, string>; status: string;
  /** The ruleset the result was published under, which says how it is shown. */
  ruleset: RulesetRef;
  /** The deductions that counted on a panel's score and the head judge's adjustments of the result, on a ring's display (14.3). */
  deductions?: DisplayDeduction[] | null; adjustments?: DisplayDeduction[] | null;
  /** The judges' scores where the organizer has them listed, in an order that names no judge unless set otherwise, and the rank where it is shown (14.3, 14.10). */
  scores?: DisplayScore[] | null; rank?: number; tied?: boolean;
}
/** One judge's score on a result; dropped when the panel's rule left it out of its mean. */
export interface DisplayScore { panel: string; value: string; dropped?: boolean }
export interface Standing { rank: number; tied?: boolean; competitor: Competitor; value: string; status?: string }
export interface VenueRing {
  ring: Ring; event?: Event; current: DisplayEntry[] | null; last_result?: DisplayResult; published: number; total: number; mode: string; message?: string;
}
export interface VenueView { competition: string; theme?: string; rings: VenueRing[] | null; recent: DisplayResult[] | null; language?: string; result_time: number }
export interface DisplayView {
  competition?: string; theme?: string; ring: Ring; event?: Event; current: DisplayEntry[] | null; queue: DisplayResult[] | null; result_time: number;
  mode: string; message?: string; last_result?: DisplayResult; standings?: Standing[]; language?: string;
}

// Ruleset definition, as /api/ruleset serves it (internal/ruleset).
export interface CodeEntry {
  code: string; value: string; class?: string; grade?: string; names?: Record<string, string>;
  /** The technique or techniques a deduction code belongs to, where the rules name them. */
  technique?: Record<string, string> | null;
  'by-style'?: Record<string, { names?: Record<string, string>; technique?: Record<string, string> | null; short?: Record<string, string> | null; value?: string | null; grade?: string }> | null;
  /** The event styles the code applies to, where it applies to some styles of its families only (3.10). */
  styles?: string[] | null;
  /**
   * The short name shown in place of a longer one, in the languages the table wrote (3.11): a
   * deduction code's hint, a technique's name, what a connection adds to the technique before it (9.1).
   */
  short?: Record<string, string> | null;
}
/** A heading of a code table and the codes under it, for the reference charts (3.10). */
export interface CodeSection { names: Record<string, string>; codes: string[] }
export interface CodeTable {
  kind: string; grades?: string[] | null; codes: CodeEntry[];
  sections?: CodeSection[] | null;
  /** The style groups that are shown every code of the table (3.10). */
  'all-codes'?: string[] | null;
}
export interface DefPanel {
  id: string; label: string; input: string; range?: Range | null; codes?: string;
  /** Deduction tables whose codes count on this panel when the head judge applies one (11.3). */
  'head-judge-codes'?: string[] | null;
  /** The panel's aggregation steps; `window` (nanoseconds) is a timed-agreement step's. */
  aggregation?: { kind: string; window?: number }[] | null;
}
export interface Definition {
  id: string; version: number; name: string; pairing: boolean;
  'style-groups'?: Record<string, string[]>;
  panels: DefPanel[];
  'head-judge-panel'?: string;
  'code-tables'?: Record<string, CodeTable>;
  result: { adjustments: { increment: string; predefined?: string[] } };
  presentation: { display: { show: string[]; panels: { panel: string; detail: string }[] } };
}

export interface Confirmation {
  entry: string; competitor: string; result: string; components: Record<string, string>; problems: Problem[] | null;
  partner?: Confirmation;
}
