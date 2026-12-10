import { describe, expect, test } from "bun:test";
import { ApiError } from "../../lib/api/errors";
import type { Permission } from "../auth/session";
import {
  type Batch,
  batchActions,
  exportFileName,
  exportNotes,
  heldAfter,
  type LeftOut,
  type Line,
  leftOutByReason,
  lineActions,
  lineFlags,
  progress,
  releaseBody,
  type Viewer,
} from "./payouts";

const viewer = (subject: string, ...perms: Permission[]): Viewer => ({ subject, can: (p) => perms.includes(p) });
const clerk = viewer("staff-a", "bp.read", "bp.payout");
const owner = viewer("staff-a", "bp.payout", "bp.approve");
const approver = viewer("staff-b", "bp.payout", "bp.approve");
const pointsApprover = viewer("staff-c", "bp.read", "bp.approve");

const pending: Pick<Batch, "status" | "requested_by"> = { status: "pending", requested_by: "staff-a" };

describe("batchActions", () => {
  test("the requester never sees Approve on their own batch, only Withdraw", () => {
    expect(batchActions(pending, owner)).toEqual(["withdraw"]);
  });

  test("a second person with bp.payout and bp.approve approves or rejects", () => {
    expect(batchActions(pending, approver)).toEqual(["approve", "reject"]);
  });

  test("a clerk without bp.approve and an approver without bp.payout decide nothing", () => {
    expect(batchActions(pending, clerk)).toEqual([]);
    expect(batchActions(pending, pointsApprover)).toEqual([]);
  });

  test("an approved or closed batch is downloaded with bp.payout; a final one has no action", () => {
    expect(batchActions({ ...pending, status: "approved" }, clerk)).toEqual(["export"]);
    expect(batchActions({ ...pending, status: "closed" }, approver)).toEqual(["export"]);
    expect(batchActions({ ...pending, status: "approved" }, pointsApprover)).toEqual([]);
    expect(batchActions({ ...pending, status: "rejected" }, approver)).toEqual([]);
  });
});

const line = (over: Partial<Line>): Pick<Line, "status" | "cancel_cause" | "export_id"> => ({
  status: "open",
  cancel_cause: null,
  export_id: "e-1",
  ...over,
});

describe("lineActions", () => {
  test("an exported open line: Paid and Failed; before the file only Failed", () => {
    expect(lineActions(line({}), false, clerk)).toEqual(["paid", "failed"]);
    expect(lineActions(line({ export_id: null }), false, clerk)).toEqual(["failed"]);
  });

  test("a held creator's exported open line: no plain Paid; the approver confirms", () => {
    expect(lineActions(line({}), true, clerk)).toEqual(["failed"]);
    expect(lineActions(line({}), true, approver)).toEqual(["failed", "confirm"]);
  });

  test("failed, or cancelled by a hold or a bank change after the file: confirm only, with bp.approve", () => {
    expect(lineActions(line({ status: "failed" }), false, approver)).toEqual(["confirm"]);
    expect(lineActions(line({ status: "cancelled", cancel_cause: "hold" }), false, approver)).toEqual(["confirm"]);
    expect(lineActions(line({ status: "cancelled", cancel_cause: "bank_changed" }), false, approver)).toEqual(["confirm"]);
    expect(lineActions(line({ status: "failed" }), false, clerk)).toEqual([]);
  });

  test("superseded, batch not approved, never exported or already paid: nothing", () => {
    expect(lineActions(line({ status: "cancelled", cancel_cause: "superseded" }), false, approver)).toEqual([]);
    expect(lineActions(line({ status: "cancelled", cancel_cause: "batch_not_approved" }), false, approver)).toEqual([]);
    expect(lineActions(line({ status: "failed", export_id: null }), false, approver)).toEqual([]);
    expect(lineActions(line({ status: "paid" }), false, approver)).toEqual([]);
  });

  test("no bp.payout: nothing", () => {
    expect(lineActions(line({}), false, pointsApprover)).toEqual([]);
  });

  test("a plain record refused CREATOR_HELD (still banned, hold released): no Paid again; the approver confirms", () => {
    const refused = new ApiError(409, "CREATOR_HELD", "creator is held or banned");
    expect(lineActions(line({}), heldAfter(false, refused), approver)).toEqual(["failed", "confirm"]);
    expect(lineActions(line({}), heldAfter(false, refused), clerk)).toEqual(["failed"]);
    expect(lineActions(line({}), heldAfter(false, new ApiError(409, "LINE_NOT_OPEN", "not open")), approver)).toEqual([
      "paid",
      "failed",
    ]);
    expect(heldAfter(true, new Error("network"))).toBe(true);
  });
});

test("progress counts each line status", () => {
  const lines = [{ status: "paid" }, { status: "paid" }, { status: "failed" }, { status: "open" }] as Pick<Line, "status">[];
  expect(progress(lines)).toEqual({ open: 1, paid: 2, failed: 1, cancelled: 0 });
});

test("left-out creators group in the build's rule order, largest first", () => {
  const left: LeftOut[] = [
    { user_id: "a", reason: "below_minimum", owed_lak: 50_000 },
    { user_id: "b", reason: "not_payout_ready", owed_lak: 10_000 },
    { user_id: "c", reason: "below_minimum", owed_lak: 90_000 },
    { user_id: "d", reason: "held", owed_lak: 0 },
  ];
  expect(leftOutByReason(left).map(([r, rows]) => [r, rows.map((x) => x.user_id)])).toEqual([
    ["not_payout_ready", ["b"]],
    ["held", ["d"]],
    ["below_minimum", ["c", "a"]],
  ]);
});

test("line flags name what the approver should notice", () => {
  expect(lineFlags({ paid_anyway: true, deletion: false, late: true, released_hold_id: "h-1" })).toEqual([
    "paid_anyway",
    "late",
    "released_hold",
  ]);
  expect(lineFlags({ paid_anyway: false, deletion: false, late: false, released_hold_id: null })).toEqual([]);
});

test("export notes count lines removed after the file and lines already paid", () => {
  const lines = [
    { status: "cancelled", cancel_cause: "hold", export_id: "e" },
    { status: "cancelled", cancel_cause: "bank_changed", export_id: "e" },
    { status: "cancelled", cancel_cause: "hold", export_id: null },
    { status: "cancelled", cancel_cause: "superseded", export_id: "e" },
    { status: "paid", cancel_cause: null, export_id: "e" },
  ] as Pick<Line, "status" | "cancel_cause" | "export_id">[];
  expect(exportNotes(lines)).toEqual({ removed: 2, paid: 1 });
});

test("the file name is the server's, else payout-<month>-<short id>.csv", () => {
  const b = { id: "8f14e45f-ceea-467a-9575-3b1a6c1b2f0a", period_month: "2026-11" };
  expect(exportFileName('attachment; filename="payout-2026-11-8f14e45f.csv"', b)).toBe("payout-2026-11-8f14e45f.csv");
  expect(exportFileName(null, b)).toBe("payout-2026-11-8f14e45f.csv");
});

test("a release names an approved deduction only when it cancels the hold", () => {
  const id = "c0179266-f408-49ab-b1b3-a911024a16b6";
  expect(releaseBody("released", "views checked", id)).toEqual({ outcome: "released", reason: "views checked" });
  expect(releaseBody("cancelled", "fraud confirmed", ` ${id} `)).toEqual({
    outcome: "cancelled",
    reason: "fraud confirmed",
    request_id: id,
  });
  expect(releaseBody("cancelled", "fraud confirmed", "")).toBeNull();
  expect(releaseBody("cancelled", "fraud confirmed", "r-1")).toBeNull();
});
