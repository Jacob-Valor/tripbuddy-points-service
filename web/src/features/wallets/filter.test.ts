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

  test("a type with no entries gives an empty list", () => {
    expect(filterEntries(entries, ["refund"])).toEqual([]);
  });
});

describe("pushRecent", () => {
  test("puts the newest id first", () => {
    expect(pushRecent(["u_a", "u_b"], "u_c")).toEqual(["u_c", "u_a", "u_b"]);
  });

  test("moves an id already in the list to the front instead of repeating it", () => {
    expect(pushRecent(["u_a", "u_b", "u_c"], "u_b")).toEqual(["u_b", "u_a", "u_c"]);
  });

  test("keeps at most five", () => {
    expect(pushRecent(["u_1", "u_2", "u_3", "u_4", "u_5"], "u_6")).toEqual(["u_6", "u_1", "u_2", "u_3", "u_4"]);
  });

  test("ignores blank ids and trims", () => {
    expect(pushRecent(["u_a"], "   ")).toEqual(["u_a"]);
    expect(pushRecent(["u_a"], " u_b ")).toEqual(["u_b", "u_a"]);
  });
});
