import { describe, expect, test } from "bun:test";
import { reviewFlagValues, reviewQueueValues, reviewStatusValues } from "../../lib/api/generated/admin";
import type { Review, ReviewDecision } from "./api";
import en from "./locales/en.json";
import lo from "./locales/lo.json";
import {
  approveEffect,
  decisionMessage,
  dueRule,
  filterReviews,
  isDecidable,
  ownReview,
  QUEUE_TONES,
  refusalHint,
  rejectEffect,
  reviewsQuery,
  STATUS_TONES,
} from "./status";

const rev = (review_id: string, user_id: string, place_id: string, more: Partial<Review> = {}): Review => ({
  review_id,
  user_id,
  place_id,
  written_at: "2026-12-08T02:00:00Z",
  action_day: "2026-12-08",
  stars: 5,
  text_length: 120,
  photo_count: 4,
  video_count: 0,
  visited: true,
  qualified: true,
  points: 40,
  outcome: "held_for_review",
  status: "flagged",
  flags: ["duplicate_text"],
  spot_check: false,
  paid: 0,
  taken_back: 0,
  written_off: 0,
  queue: "flagged",
  overdue: false,
  ...more,
});
const list = [rev("r_1", "u_alice", "p_cafe"), rev("r_2", "u_bob", "p_temple"), rev("r_3", "u_carol", "p_CAFE_2")];
const dec = (outcome: string | undefined, amount: number, written_off?: number): ReviewDecision => ({
  review: rev("r_1", "u_alice", "p_cafe"),
  amount,
  ...(outcome !== undefined && { outcome }),
  ...(written_off !== undefined && { written_off }),
});
const has = (dict: Record<string, string>, key: string) => [key, dict[key]];

describe("reviewsQuery", () => {
  test("a kind tab asks the server for that queue, up to the maximum", () => {
    expect(reviewsQuery("flagged").params).toEqual({ kind: "flagged", limit: 200 });
  });

  test("All asks for both queues, up to the maximum", () => {
    expect(reviewsQuery(undefined).params).toEqual({ limit: 200 });
  });

  test("each kind and size has its own cache entry", () => {
    expect(reviewsQuery("flagged").queryKey).not.toEqual(reviewsQuery("spot_check").queryKey);
    expect(reviewsQuery(undefined).queryKey).not.toEqual(reviewsQuery("flagged").queryKey);
    expect(reviewsQuery("flagged", 5).queryKey).not.toEqual(reviewsQuery("flagged").queryKey);
  });
});

describe("filterReviews", () => {
  const ids = (text: string) => filterReviews(list, text).map((r) => r.review_id);

  test("no text keeps everything", () => {
    expect(ids("  ")).toEqual(["r_1", "r_2", "r_3"]);
  });

  test("text matches the user, review or place id without caring about case", () => {
    expect(ids("u_BOB")).toEqual(["r_2"]);
    expect(ids("r_3")).toEqual(["r_3"]);
    expect(ids("cafe")).toEqual(["r_1", "r_3"]);
  });
});

describe("decisions", () => {
  test("only a queued review can be decided", () => {
    expect(isDecidable({ queue: "flagged" })).toBe(true);
    expect(isDecidable({ queue: "spot_check" })).toBe(true);
    expect(isDecidable({})).toBe(false);
  });

  test("never offered on the staff member's own review, by sub or by app_sub (SELF_ADJUSTMENT)", () => {
    const r = { user_id: "u_42" };
    expect(ownReview(r, { subject: "u_42", appUser: "" })).toBe(true);
    expect(ownReview(r, { subject: "staff-a", appUser: "u_42" })).toBe(true);
    expect(ownReview(r, { subject: "staff-a", appUser: "" })).toBe(false);
    expect(ownReview(r, null)).toBe(false);
  });

  test("staff are told before confirming what each queue's decision does", () => {
    expect(approveEffect({ queue: "flagged" })).toBe("rev.effect.approveFlagged");
    expect(approveEffect({ queue: "spot_check" })).toBe("rev.effect.approveSpot");
    expect(rejectEffect({ queue: "flagged" })).toBe("rev.effect.rejectFlagged");
    expect(rejectEffect({ queue: "spot_check" })).toBe("rev.effect.rejectSpot");
  });

  test("the toast says what the server did, from its outcome and amount", () => {
    expect(decisionMessage(dec(undefined, 0))).toEqual({ key: "rev.done.spotChecked" });
    expect(decisionMessage(dec("awarded", 40))).toEqual({ key: "rev.done.paid", vars: { n: 40 } });
    expect(decisionMessage(dec("daily_cap_reached", 0))).toEqual({
      key: "rev.done.approvedUnpaid",
      vars: { outcome: "daily_cap_reached" },
    });
    expect(decisionMessage(dec("user_banned", 0)).key).toBe("rev.done.approvedUnpaid");
    expect(decisionMessage(dec("not_eligible", 0)).key).toBe("rev.done.approvedUnpaid");
    expect(decisionMessage(dec("not_earned", 0))).toEqual({ key: "rev.done.rejected" });
    expect(decisionMessage(dec("already_processed", 0))).toEqual({ key: "rev.done.rejected" });
  });

  test("a take-back shows the points taken back, and what was written off when the balance fell short", () => {
    expect(decisionMessage(dec("taken_back", -40))).toEqual({ key: "rev.done.takenBack", vars: { n: 40 } });
    expect(decisionMessage(dec("taken_back", -15, 25))).toEqual({
      key: "rev.done.takenBackWrittenOff",
      vars: { n: 15, off: 25 },
    });
  });

  test("the refusals this screen explains are found by code, never by message", () => {
    expect(refusalHint("EARN_PAUSED")).toBe("rev.hint.earnPaused");
    expect(refusalHint("REVIEW_NOT_IN_QUEUE")).toBe("rev.hint.notInQueue");
    expect(refusalHint("REASON_REQUIRED")).toBeUndefined();
    expect(refusalHint(undefined)).toBeUndefined();
  });
});

describe("labels", () => {
  // The tabs, badges and flags come from the contract's enums: a value without a label would show its key.
  const dicts = [en, lo] as Record<string, string>[];
  test("every contract status has a tone and a label in both languages", () => {
    for (const s of reviewStatusValues) {
      expect([s, STATUS_TONES[s]]).toEqual([s, expect.any(String)]);
      for (const d of dicts) expect(has(d, `rev.status.${s}`)).toEqual([`rev.status.${s}`, expect.any(String)]);
    }
  });

  test("every queue has a tone and a label in both languages", () => {
    for (const q of reviewQueueValues) {
      expect([q, QUEUE_TONES[q]]).toEqual([q, expect.any(String)]);
      for (const d of dicts) expect(has(d, `rev.queue.${q}`)).toEqual([`rev.queue.${q}`, expect.any(String)]);
    }
  });

  test("every flag has a label in both languages", () => {
    for (const f of reviewFlagValues) {
      for (const d of dicts) expect(has(d, `rev.flag.${f}`)).toEqual([`rev.flag.${f}`, expect.any(String)]);
    }
  });

  test("a flagged review waits for staff; a rejected one was staff's no", () => {
    expect(STATUS_TONES.flagged).toBe("warn");
    expect(STATUS_TONES.rejected).toBe("bad");
    expect(STATUS_TONES.deleted).toBe("neutral");
  });
});

describe("dueRule", () => {
  test("names the rule of each queue (48 h after queuing, 5 days after writing), none out of the queue", () => {
    expect(dueRule({ queue: "flagged" })).toBe("rev.dueRule.flagged");
    expect(dueRule({ queue: "spot_check" })).toBe("rev.dueRule.spot_check");
    expect(dueRule({ queue: undefined })).toBeUndefined();
  });
  test("every queue of the contract has a rule text in both languages", () => {
    for (const q of reviewQueueValues) {
      const key = dueRule({ queue: q });
      expect(key && key in en && key in lo).toBe(true);
    }
  });
});
