import { describe, expect, test } from "bun:test";
import type { CreatorDispute } from "./api";
import { byNearerDue, lastClosedMonth, nextDue, parseEntryId, parseLak, receivedAt } from "./disputes";

const base: CreatorDispute = {
  id: "d1",
  user_id: "c1",
  period_month: "2026-10",
  channel: "whatsapp",
  received_at: "2026-11-18T02:00:00Z",
  summary: "views missing",
  opened_by: "a",
  opened_at: "2026-11-18T03:00:00Z",
  status: "open",
  late: false,
  first_answer_due: "2026-11-19T11:00:00Z",
  resolve_due: "2026-11-24T17:00:00Z",
  overdue: false,
};

describe("lastClosedMonth", () => {
  test("is the Lao month before now, across a year", () => {
    expect(lastClosedMonth(new Date("2026-12-09T05:00:00Z"))).toBe("2026-11");
    expect(lastClosedMonth(new Date("2027-01-03T05:00:00Z"))).toBe("2026-12");
    // 31 Dec 18:00 UTC is already 1 January in Vientiane.
    expect(lastClosedMonth(new Date("2026-12-31T18:00:00Z"))).toBe("2026-12");
  });
});

describe("nextDue and the list order", () => {
  test("first answer until answered, then the resolve date; closed has none", () => {
    expect(nextDue(base)).toBe(base.first_answer_due);
    expect(nextDue({ ...base, first_answer_at: "2026-11-18T05:00:00Z" })).toBe(base.resolve_due);
    expect(nextDue({ ...base, status: "corrected" })).toBeNull();
  });

  test("open by nearer due first, closed after by newest received", () => {
    const later = { ...base, id: "d2", first_answer_due: "2026-11-20T11:00:00Z" };
    const closedOld = { ...base, id: "d3", status: "no_change" as const, received_at: "2026-11-02T00:00:00Z" };
    const closedNew = { ...base, id: "d4", status: "corrected" as const, received_at: "2026-11-10T00:00:00Z" };
    expect([closedOld, later, closedNew, base].sort(byNearerDue).map((d) => d.id)).toEqual(["d1", "d2", "d4", "d3"]);
  });
});

describe("parseLak", () => {
  test("signed whole LAK with separators", () => {
    expect(parseLak("-12,000")).toBe(-12000);
    expect(parseLak("+5 000")).toBe(5000);
    expect(parseLak("1.5")).toBeNull();
    expect(parseLak("")).toBeNull();
    expect(parseLak("99999999999999999999")).toBeNull();
  });
});

test("parseEntryId reads the row reconcile reported, blank as none", () => {
  expect(parseEntryId(" #42 ")).toBe(42);
  expect(parseEntryId("42")).toBe(42);
  expect(parseEntryId("")).toBeUndefined();
  expect(parseEntryId("0")).toBeNull();
  expect(parseEntryId("-3")).toBeNull();
  expect(parseEntryId("4.2")).toBeNull();
});

test("receivedAt turns the local time into an instant, refuses nonsense", () => {
  expect(receivedAt("2026-11-18T09:00")).toMatch(/^2026-11-1[78]T\d\d:00:00\.000Z$/);
  expect(receivedAt("not a time")).toBeNull();
});
