import { describe, expect, test } from "bun:test";
import type { UserStatus } from "./api";
import { blocks, daysUntil } from "./status";

const age: NonNullable<UserStatus["age"]> = {
  known: true,
  turns_13_on: "2010-01-01",
  turns_18_on: "2015-01-01",
  is_13_plus: true,
  is_18_plus: true,
  version: 1,
  recorded_at: "2026-12-01T00:00:00Z",
};

const base: UserStatus = {
  user_id: "u1",
  as_of: "2026-12-09T03:00:00Z",
  lao_date: "2026-12-09",
  ban: null,
  earn_eligibility: null,
  deletion: null,
  age,
  test_group: null,
  wallet: null,
};

describe("blocks", () => {
  test("no rows that stop anything: nothing listed", () => {
    expect(blocks(base)).toEqual([]);
  });

  test("an unbanned row, an eligible row and a cancelled deletion stop nothing", () => {
    const s: UserStatus = {
      ...base,
      ban: { banned: false, version: 2, recorded_at: base.as_of },
      earn_eligibility: { can_earn: true, reason: "none", version: 1, recorded_at: base.as_of },
      deletion: { pending: false, requested_at: null, forfeit_due_at: null, grace_days: 30, version: 3, recorded_at: base.as_of },
    };
    expect(blocks(s)).toEqual([]);
  });

  test("every block, in the server's refusal order", () => {
    const s: UserStatus = {
      ...base,
      ban: { banned: true, version: 2, recorded_at: base.as_of },
      earn_eligibility: { can_earn: false, reason: "vendor_member", version: 1, recorded_at: base.as_of },
      deletion: {
        pending: true,
        requested_at: base.as_of,
        forfeit_due_at: "2027-01-08T03:00:00Z",
        grace_days: 30,
        version: 3,
        recorded_at: base.as_of,
      },
      age: { ...age, is_13_plus: false, is_18_plus: false },
      test_group: {
        run_id: 4,
        in_test: true,
        assigned_at: base.as_of,
        withheld_until: "2027-03-09T03:00:00Z",
        run_running: true,
        withheld_now: true,
      },
    };
    expect(blocks(s)).toEqual(["banned", "notEligible", "deletionPending", "under13", "testGroup"]);
  });

  test("an age that is unknown, or never received, may stop the user (the API's setting)", () => {
    expect(blocks({ ...base, age: null })).toEqual(["ageUnknown"]);
    expect(
      blocks({
        ...base,
        age: { ...age, known: false, is_13_plus: null, is_18_plus: null, turns_13_on: null, turns_18_on: null },
      }),
    ).toEqual(["ageUnknown"]);
  });

  test("a control member and an ended run withhold nothing", () => {
    const tg = {
      run_id: 4,
      in_test: false,
      assigned_at: base.as_of,
      withheld_until: null,
      run_running: true,
      withheld_now: false,
    };
    expect(blocks({ ...base, test_group: tg })).toEqual([]);
  });
});

describe("daysUntil", () => {
  test("rounds up and stops at 0", () => {
    expect(daysUntil("2026-12-10T03:00:00Z", "2026-12-09T03:00:00Z")).toBe(1);
    expect(daysUntil("2026-12-10T04:00:00Z", "2026-12-09T03:00:00Z")).toBe(2);
    expect(daysUntil("2026-12-08T03:00:00Z", "2026-12-09T03:00:00Z")).toBe(0);
  });
});
