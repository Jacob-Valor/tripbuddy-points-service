import { describe, expect, test } from "bun:test";
import { readRecent, rememberWallet } from "./recent";

const store = (initial?: string) => {
  const m = new Map<string, string>(initial === undefined ? [] : [["bp-recent-wallets", initial]]);
  return {
    getItem: (k: string) => m.get(k) ?? null,
    setItem: (k: string, v: string) => void m.set(k, v),
    raw: () => m.get("bp-recent-wallets"),
  };
};

describe("readRecent", () => {
  test("reads the stored list", () => {
    expect(readRecent(store('["u_a","u_b"]'))).toEqual(["u_a", "u_b"]);
  });

  test("anything broken reads as no history", () => {
    expect(readRecent(store())).toEqual([]);
    expect(readRecent(store("not json"))).toEqual([]);
    expect(readRecent(store('{"a":1}'))).toEqual([]);
    expect(readRecent(store('["u_a", 7, null]'))).toEqual(["u_a"]);
  });
});

describe("rememberWallet", () => {
  test("puts the wallet first, keeps five, and tells listeners", () => {
    const s = store('["u_1","u_2","u_3","u_4","u_5"]');
    let told = 0;
    rememberWallet(s, "u_3", () => told++);
    expect(JSON.parse(s.raw() ?? "")).toEqual(["u_3", "u_1", "u_2", "u_4", "u_5"]);
    rememberWallet(s, "u_9", () => told++);
    expect(JSON.parse(s.raw() ?? "")).toEqual(["u_9", "u_3", "u_1", "u_2", "u_4"]);
    expect(told).toBe(2);
  });

  test("a storage that refuses to write (private mode quota) is not an error", () => {
    const s = {
      getItem: () => "[]",
      setItem: () => {
        throw new Error("QuotaExceededError");
      },
    };
    expect(() => rememberWallet(s, "u_1", () => {})).not.toThrow();
  });
});
