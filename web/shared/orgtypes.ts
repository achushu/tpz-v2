// Organizer-side view shapes (internal/domain/manage.go, views.go,
// internal/health, internal/timing, internal/gateway/organizer.go).
import type { Cursor, Event, Ring, RulesetRef, Seat, ViewSeat } from './types';

/** A competitor record as the boards show it (2.9). */
export interface CompetitorRecord {
  id: string; key: string; name: string; bib: string; team: string; gender: string; age_group: string; experience: string; contact: string;
  public_bib_only: boolean; status: string;
}

export interface Competition { name: string; theme: string; status: string; settings: Record<string, unknown> }

export interface Layout {
  ring: string; ruleset: RulesetRef; assignments: Record<string, { panel?: string; position?: number }>;
  edited: boolean; valid: boolean; problems?: string[]; sizes: Record<string, number>;
}

export interface Break { id: string; ring: string; label: string; from: string; for: number; removed?: boolean }

export interface ManageRing extends Ring { seats: Seat[] | null; layouts: Layout[] | null; breaks: Break[] | null; cursor: Cursor }

export interface Entry { id: string; key: string; event: string; competitor: string; order: string; status: string; declared?: string[] }

/** An entry with its routine's state; `behind` when its ring has passed it without a published result (13.11). Its competitor is the identifier in `competitor`, found in the view's `competitors`. */
export interface ManageEntry extends Entry { state: string; has_inputs: boolean; result?: string; current: boolean; behind?: boolean }

export interface ManageEvent extends Event {
  key: string; ring: string; order: string; labels: Record<string, string>; pairing_allowed: boolean; status: string;
  ring_name: string; entries: ManageEntry[] | null; layout?: Layout;
}

export interface ManageRuleset extends RulesetRef { name: string; shipped: boolean; pairing: boolean; difficulty: boolean }

export interface Device { id: string; label: string; ring?: string; standby?: boolean; language?: string }

export interface ManageView {
  competition: Competition | null; labels: Record<string, string[]>; rings: ManageRing[] | null;
  competitors: CompetitorRecord[] | null; events: ManageEvent[] | null; rulesets: ManageRuleset[] | null; devices: Device[] | null;
}

export interface Figures {
  unacked: number; queued: number; applied?: Record<string, number>; reconnects: number; reloads: number; since_load: number; errors: number;
  wall_offset: number; wall_jump?: number; app_version: string; visible: boolean; wake_lock: boolean; battery?: number; charging?: boolean;
  browser?: string; os?: string; screen?: string;
}

export interface HealthStatus {
  device: string; label?: string; connected: boolean; last_seen: string; connected_since?: string; rating: string; signals?: string[];
  rtt: number; rtt_median: number; jitter: number; missed: number; unconfirmed: number; figures?: Figures; ready_at?: string;
}

export interface Alert {
  id: number; device?: string; seat?: string; ring?: string; kind: string; message: string; remedy?: string; raised: string; cleared?: string; dismissed?: boolean;
}

export interface OpsOrder { entry: string; event: string; competitor: string; state: string; current?: boolean }

export interface OpsRing {
  ring: Ring; event?: Event; current?: OpsOrder[]; pair?: boolean; published: number; total: number; seats: ViewSeat[] | null;
  /** The entries the ring has passed without a published result (13.11). */
  behind?: OpsOrder[];
  standby?: Device[]; layouts?: Layout[]; pending_moves?: { device: string; seat: string; ring: string }[];
  /** What the ring's display was set to show (14.5). */
  display_mode: string; display_message?: string;
}

export interface RelayStatus {
  id: string; name: string; created: string; revoked?: string; last_fetch?: string; revision: number; behind: number; stopped?: boolean;
}

export interface OpsView {
  competition?: Competition; rings: OpsRing[] | null; devices: Device[] | null; health: HealthStatus[] | null; alerts: Alert[] | null; paused: boolean;
  relays?: RelayStatus[] | null;
}

export interface Thresholds {
  heartbeat_interval: number; missed_failing: number; unacked_failing: number; latency_degraded: number; jitter_degraded: number;
  latency_rising: number; reconnects_degraded: number; reloads_degraded: number; queued_degraded: number; low_battery: number;
  clock_jump: number; errors_degraded: number; window: number;
}

export interface ReadinessItem { ring?: string; subject: string; verdict: string; detail?: string }
export interface Readiness { at: string; items: ReadinessItem[] | null; worst: string }

export interface ImportItem {
  kind: string; key: string; name: string; action: string; changes?: { field: string; from: string; to: string }[]; reason?: string;
  resembles?: { key: string; name: string };
}
export interface ImportPreview { items: ImportItem[] | null; problems?: string[]; counts: Record<string, number>; new_labels?: Record<string, { value: string; records: number }[]>; first?: boolean }

export interface AuditEntry { seq: number; wall: string; actor: { Kind: string; ID: string }; device?: string; kind: string; target?: string; payload: unknown }

export interface Measurement {
  entry: string; competitor: string; event: string; event_name: string; ring: string; ring_name: string; experience?: string; style?: string;
  ruleset: string; paired: boolean; changeover: boolean; cycle: number; no_cycle?: boolean; duration?: number; remainder?: number;
  published: string; seq: number; excluded?: string;
}
export interface TimingStats {
  group: string; key: string; count: number; mean: number; median: number; min: number; max: number; spread: number; timed: number;
  mean_duration: number; mean_remainder: number;
}
/** An entry's or event's start, absent where the ring's times count from nothing; `length` is an event's, in nanoseconds. */
export interface Estimate { entry?: string; competitor?: string; event: string; event_name: string; start?: string; basis: string; samples: number; paired?: boolean; changeover?: boolean; length?: number }
/** `from` is the instant the ring's times count from; without one there are lengths alone (26.13). */
export interface RingEstimate { ring: string; ring_name: string; from?: string; length: number; floor_finish?: string; entries: Estimate[] | null; events: Estimate[] | null; finish?: string; breaks?: Break[] }
/** Of an entry whose competitor is due in another ring too close to it (26.12): where, and when. */
export interface Clash { entry: string; ring_name: string; event_name: string; start: string; on_floor?: boolean }
export interface TimingPage { at: string; measurements: Measurement[] | null; excluded: number; statistics: TimingStats[] | null; estimates: RingEstimate[] | null; clashes: Clash[] | null; default_cycle: number; outlier: number }

/** `guides.json` (guides.mjs): the guides of docs/ in their groups. */
export interface GuideGroup { id: string; guides: Guide[] }
/** `sections` are the headings of the second level; an id is a place in the guide, in the HTML as `guide-<id>`. */
export interface Guide { id: string; title: string; html: string; sections: { id: string; title: string }[]; terms: GuideTerm[] }
/** What the search looks through: a heading, or words in bold, with the title of the section it stands in. */
export interface GuideTerm { id: string; text: string; heading: boolean; section: string }
