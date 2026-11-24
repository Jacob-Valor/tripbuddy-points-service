import { describe, expect, test } from "bun:test";
import { QueryClient } from "@tanstack/react-query";
import { afterSessionChange } from "./signout";

const setup = () => {
  const queryClient = new QueryClient();
  queryClient.setQueryData(["wallet", "u_1"], { balance: 2000 });
  let invalidated = 0;
  const router = { invalidate: () => void invalidated++ };
  const kept = new Map([
    ["bp-recent-wallets", '["u_1"]'],
    ["theme", "dark"],
  ]);
  const storage = { removeItem: (k: string) => void kept.delete(k) };
  return { queryClient, router, storage, kept, invalidated: () => invalidated };
};

describe("afterSessionChange storage", () => {
  test("signing out forgets the wallets this person looked up, and only that", () => {
    const s = setup();
    afterSessionChange(true, false, s);
    expect([...s.kept.keys()]).toEqual(["theme"]);
  });

  test("a renewal keeps them", () => {
    const s = setup();
    afterSessionChange(true, true, s);
    expect(s.kept.has("bp-recent-wallets")).toBe(true);
  });
});

describe("afterSessionChange", () => {
  test("signing out drops every cached answer and re-checks the route guards", () => {
    const s = setup();
    afterSessionChange(true, false, s);
    expect(s.queryClient.getQueryData(["wallet", "u_1"])).toBeUndefined();
    expect(s.invalidated()).toBe(1);
  });

  test("a renewed session keeps the cache and the page", () => {
    const s = setup();
    afterSessionChange(true, true, s);
    expect(s.queryClient.getQueryData(["wallet", "u_1"])).toEqual({ balance: 2000 });
    expect(s.invalidated()).toBe(0);
  });

  test("signing in leaves both alone (the login page navigates itself)", () => {
    const s = setup();
    afterSessionChange(false, true, s);
    expect(s.queryClient.getQueryData(["wallet", "u_1"])).toEqual({ balance: 2000 });
    expect(s.invalidated()).toBe(0);
  });
});
