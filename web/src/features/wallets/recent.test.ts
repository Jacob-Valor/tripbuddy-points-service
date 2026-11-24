import { describe, expect, test } from "bun:test";
import { clearRecentWallets, pushRecent, readRecent, rememberWallet } from "./recent";

const store = (initial?: string) => {
  const m = new Map<string, string>(initial === undefined ? [] : [["bp-recent-wallets", initial]]);
  return {
    getItem: (k: string) => m.get(k) ?? null,
    setItem: (k: string, v: string) => void m.set(k, v),
    removeItem: (k: string) => void m.delete(k),
    raw: () => m.get("bp-recent-wallets"),
    keys: () => [...m.keys()],
  };
};

describe("readRecent", () => {
  test("anything broken reads as no history", () => {
    expect(readRecent(store())).toEqual([]);
    expect(readRecent(store("not json"))).toEqual([]);
    expect(readRecent(store('{"a":1}'))).toEqual([]);
    expect(readRecent(store('["u_a", 7, null]'))).toEqual(["u_a"]);
  });
});

describe("pushRecent", () => {
  test("ignores blank ids and trims", () => {
    expect(pushRecent(["u_a"], "   ")).toEqual(["u_a"]);
    expect(pushRecent(["u_a"], " u_b ")).toEqual(["u_b", "u_a"]);
  });
});

describe("rememberWallet", () => {
  test("puts the wallet first and keeps five", () => {
    const s = store('["u_1","u_2","u_3","u_4","u_5"]');
    rememberWallet("u_3", s);
    expect(JSON.parse(s.raw() ?? "")).toEqual(["u_3", "u_1", "u_2", "u_4", "u_5"]);
    rememberWallet("u_9", s);
    expect(JSON.parse(s.raw() ?? "")).toEqual(["u_9", "u_3", "u_1", "u_2", "u_4"]);
  });

  test("a storage that refuses to write (private mode quota) is not an error", () => {
    const s = {
      getItem: () => "[]",
      removeItem: () => {},
      setItem: () => {
        throw new Error("QuotaExceededError");
      },
    };
    expect(() => rememberWallet("u_1", s)).not.toThrow();
  });
});

describe("clearRecentWallets", () => {
  test("forgets the wallets this person looked up, and only that", () => {
    const s = store('["u_1"]');
    s.setItem("theme", "dark");
    clearRecentWallets(s);
    expect(s.keys()).toEqual(["theme"]);
  });
});
