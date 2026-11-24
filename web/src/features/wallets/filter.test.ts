import { describe, expect, test } from "bun:test";
import type { Entry } from "./api";
import { filterEntries, pushRecent } from "./filter";

const e = (id: number, type: string): Entry => ({ id, type, amount: 10, user_id: "u_1" }) as Entry;
const entries = [e(1, "earn"), e(2, "spend"), e(3, "earn"), e(4, "admin"), e(5, "expiry")];

describe("filterEntries", () => {
  test("no selected type keeps every entry", () => {
    expect(filterEntries(entries, []).map((x) => x.id)).toEqual([1, 2, 3, 4, 5]);
  });

  test("keeps only the selected types, in order", () => {
    expect(filterEntries(entries, ["earn", "admin"]).map((x) => x.id)).toEqual([1, 3, 4]);
  });
});

describe("pushRecent", () => {
  test("ignores blank ids and trims", () => {
    expect(pushRecent(["u_a"], "   ")).toEqual(["u_a"]);
    expect(pushRecent(["u_a"], " u_b ")).toEqual(["u_b", "u_a"]);
  });
});
