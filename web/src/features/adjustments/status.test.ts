import { describe, expect, test } from "bun:test";
import { adjustmentStatusValues } from "../../lib/api/generated/admin";
import en from "../../locales/en.json";
import lo from "../../locales/lo.json";
import type { Adjustment } from "./api";
import { adjustmentsQuery, expiresAt, filterAdjustments, STATUS_TONES } from "./status";

const adj = (id: string, user_id: string, reason: string): Adjustment => ({
  id,
  status: "approved",
  target: "wallet",
  user_id,
  reason,
  amount: 100,
  needs_approval: false,
  requested_at: "2026-11-24T02:00:00Z",
  requested_by: "staff-a",
});
const list = [
  adj("1", "u_alice", "Lost voucher"),
  adj("2", "u_bob", "smoke prize"),
  adj("3", "u_carol", "Event PRIZE"),
  adj("4", "u_dave", "duplicate"),
];

describe("adjustmentsQuery", () => {
  // The server defaults to the 50 newest; a tab that filtered those in the browser lost older
  // pending requests. Status is the server's filter, and the list asks for the contract maximum.
  test("a status tab asks the server for that status, up to the maximum", () => {
    expect(adjustmentsQuery("pending").params).toEqual({ status: "pending", limit: 200 });
  });

  test("All asks for every status, up to the maximum", () => {
    expect(adjustmentsQuery(undefined).params).toEqual({ limit: 200 });
  });

  test("a view that shows a few rows asks for that many, in its own cache entry", () => {
    expect(adjustmentsQuery("approved", "u_1", 3).params).toEqual({ status: "approved", user_id: "u_1", limit: 3 });
    expect(adjustmentsQuery("approved", "u_1", 3).queryKey).not.toEqual(adjustmentsQuery("approved", "u_1").queryKey);
  });

  test("each status has its own cache entry", () => {
    expect(adjustmentsQuery("pending").queryKey).not.toEqual(adjustmentsQuery("approved").queryKey);
  });

  test("a member's requests are filtered by the server, with or without a status", () => {
    expect(adjustmentsQuery("pending", "u_1").params).toEqual({ status: "pending", user_id: "u_1", limit: 200 });
    expect(adjustmentsQuery(undefined, "u_1").params).toEqual({ user_id: "u_1", limit: 200 });
  });

  test("one member's list never shares a cache entry with everyone's", () => {
    expect(adjustmentsQuery("pending", "u_1").queryKey).not.toEqual(adjustmentsQuery("pending").queryKey);
    expect(adjustmentsQuery("pending", "u_1").queryKey).not.toEqual(adjustmentsQuery("pending", "u_2").queryKey);
  });

  test("a blank member id means everyone", () => {
    expect(adjustmentsQuery("pending", "  ")).toEqual(adjustmentsQuery("pending"));
  });
});

describe("filterAdjustments", () => {
  const ids = (text: string) => filterAdjustments(list, text).map((a) => a.id);

  test("no text keeps everything", () => {
    expect(ids("")).toEqual(["1", "2", "3", "4"]);
  });

  test("text matches the reason without caring about case", () => {
    expect(ids("prize")).toEqual(["2", "3"]);
  });

  test("text matches the user id, trimmed", () => {
    expect(ids("  u_dave ")).toEqual(["4"]);
  });
});

describe("statuses", () => {
  // The tabs and badges come from the contract's enum: a status without a label would show its key.
  test("every contract status has a tone and a label in both languages", () => {
    for (const s of adjustmentStatusValues) {
      expect([s, STATUS_TONES[s]]).toEqual([s, expect.any(String)]);
      expect([s, (en as Record<string, string>)[`adj.status.${s}`]]).toEqual([s, expect.any(String)]);
      expect([s, (lo as Record<string, string>)[`adj.status.${s}`]]).toEqual([s, expect.any(String)]);
    }
  });

  test("expired and withdrawn requests are shown as closed, not as refused", () => {
    expect(STATUS_TONES.expired).toBe("neutral");
    expect(STATUS_TONES.withdrawn).toBe("neutral");
  });
});

describe("expiresAt", () => {
  test("a request expires the server's hours after it was requested, as a UTC instant", () => {
    expect(expiresAt({ requested_at: "2026-11-24T02:00:00Z" }, 72)).toBe("2026-11-27T02:00:00.000Z");
    expect(expiresAt({ requested_at: "2026-11-24T09:00:00+07:00" }, 72)).toBe("2026-11-27T02:00:00.000Z");
  });
});
