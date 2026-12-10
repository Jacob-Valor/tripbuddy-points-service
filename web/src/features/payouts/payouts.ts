import type { Tone } from "../../components/ui/pill";
import { ApiError } from "../../lib/api/errors";
import type { components } from "../../lib/api/generated/admin";
import type { Permission } from "../auth/session";

export type Batch = components["schemas"]["PayoutBatch"];
export type Line = components["schemas"]["PayoutLine"];
export type Export = components["schemas"]["PayoutExport"];
export type Candidates = components["schemas"]["PayoutCandidates"];
export type LeftOut = components["schemas"]["PayoutLeftOut"];
export type Hold = components["schemas"]["PayoutHold"];
export type HeldList = components["schemas"]["PayoutHeldList"];
export type BatchKind = components["schemas"]["PayoutBatchKind"];
export type BatchStatus = components["schemas"]["PayoutBatchStatus"];
export type LineStatus = components["schemas"]["PayoutLineStatus"];
export type LeftOutReason = components["schemas"]["PayoutLeftOutReason"];
export type HoldKind = components["schemas"]["PayoutHoldKind"];
export type HoldOutcome = components["schemas"]["PayoutHoldOutcome"];

// The contract's vocabularies: a value it adds fails to compile here.
export const BATCH_TONES: Record<BatchStatus, Tone> = {
  pending: "warn",
  approved: "ok",
  closed: "neutral",
  rejected: "bad",
  withdrawn: "neutral",
  expired: "neutral",
};
export const LINE_TONES: Record<LineStatus, Tone> = { open: "warn", paid: "ok", failed: "bad", cancelled: "neutral" };
export const REASON_ORDER: Record<LeftOutReason, number> = {
  not_payout_ready: 0,
  held: 1,
  open_line: 2,
  nothing_owed: 3,
  deleted_below_minimum: 4,
  below_minimum: 5,
  no_bank_account: 6,
};
export const HOLD_KINDS: Record<HoldKind, true> = { ban_cheating: true, ban_timed: true, ban_unknown: true, fraud_review: true };

// Who is looking: the token's subject and permissions. Buttons follow the server's guards (spec
// req. 18); the server still checks every call.
export type Viewer = { subject: string; can: (p: Permission) => boolean };

export type BatchAction = "approve" | "reject" | "withdraw" | "export";

// A pending batch: a second person with bp.approve approves or rejects; its requester never sees
// Approve (SAME_APPROVER) and withdraws instead, through the same guarded route. An approved or
// closed batch can be downloaded.
export function batchActions(b: Pick<Batch, "status" | "requested_by">, v: Viewer): BatchAction[] {
  if (!v.can("bp.payout")) return [];
  if (b.status === "pending") {
    if (!v.can("bp.approve")) return [];
    return b.requested_by === v.subject ? ["withdraw"] : ["approve", "reject"];
  }
  return b.status === "approved" || b.status === "closed" ? ["export"] : [];
}

export type LineAction = "paid" | "failed" | "confirm";

// Per line (spec req. 11): Paid needs a matched file and a creator who is not held; Failed only an
// open line; "Confirm transfer already made" (bp.approve, fresh sign-in) a line in a file that
// failed, was cancelled by a hold or a bank change, or belongs to a held creator.
export function lineActions(l: Pick<Line, "status" | "cancel_cause" | "export_id">, held: boolean, v: Viewer): LineAction[] {
  if (!v.can("bp.payout")) return [];
  const out: LineAction[] = [];
  if (l.status === "open" && l.export_id && !held) out.push("paid");
  if (l.status === "open") out.push("failed");
  const confirmable =
    l.status === "failed" ||
    (l.status === "cancelled" && (l.cancel_cause === "hold" || l.cancel_cause === "bank_changed")) ||
    (l.status === "open" && held);
  if (confirmable && l.export_id && v.can("bp.approve")) out.push("confirm");
  return out;
}

// The open holds list misses a creator who is still banned after staff released the ban hold
// (proposal 26); the server refuses that creator's plain record with CREATOR_HELD. From then on the
// line is held, so the approver gets "Confirm transfer already made" instead of Paid again.
export function heldAfter(held: boolean, refusal: unknown): boolean {
  return held || (refusal instanceof ApiError && refusal.code === "CREATOR_HELD");
}

// The record screen's progress: how many lines are paid, failed, cancelled and still open.
export function progress(lines: Pick<Line, "status">[]): Record<LineStatus, number> {
  const out: Record<LineStatus, number> = { open: 0, paid: 0, failed: 0, cancelled: 0 };
  for (const l of lines) out[l.status] += 1;
  return out;
}

// The build screen's left-out creators, grouped by reason in the order the rules check them,
// largest amount first within a reason.
export function leftOutByReason(left: LeftOut[]): [LeftOutReason, LeftOut[]][] {
  const groups = new Map<LeftOutReason, LeftOut[]>();
  for (const l of [...left].sort((a, b) => b.owed_lak - a.owed_lak)) groups.set(l.reason, [...(groups.get(l.reason) ?? []), l]);
  return [...groups].sort(([a], [b]) => REASON_ORDER[a] - REASON_ORDER[b]);
}

export type LineFlag = "paid_anyway" | "deletion" | "late" | "released_hold";

// What the approver should notice on a line (spec Design, screen 2).
export function lineFlags(l: Pick<Line, "paid_anyway" | "deletion" | "late" | "released_hold_id">): LineFlag[] {
  const out: LineFlag[] = [];
  if (l.paid_anyway) out.push("paid_anyway");
  if (l.deletion) out.push("deletion");
  if (l.late) out.push("late");
  if (l.released_hold_id) out.push("released_hold");
  return out;
}

// The export screen's lines left out of the file since the first download: cancelled by a hold or a
// bank change, and those already recorded paid (written as "already paid").
export function exportNotes(lines: Pick<Line, "status" | "cancel_cause" | "export_id">[]) {
  return {
    removed: lines.filter(
      (l) => l.status === "cancelled" && l.export_id && (l.cancel_cause === "hold" || l.cancel_cause === "bank_changed"),
    ).length,
    paid: lines.filter((l) => l.status === "paid").length,
  };
}

// The file name the server sends (Content-Disposition), else the spec's own pattern.
export function exportFileName(disposition: string | null, b: Pick<Batch, "id" | "period_month">): string {
  const m = disposition?.match(/filename="([^"]+)"/);
  return m?.[1] ?? `payout-${b.period_month}-${b.id.slice(0, 8)}.csv`;
}

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

// The release body: cancelled names the approved fraud_deduction request, released never does.
// null when the request id is missing or not an id.
export function releaseBody(
  outcome: HoldOutcome,
  reason: string,
  requestId: string,
): { outcome: HoldOutcome; reason: string; request_id?: string } | null {
  if (outcome === "released") return { outcome, reason };
  const id = requestId.trim();
  return UUID.test(id) ? { outcome, reason, request_id: id } : null;
}
