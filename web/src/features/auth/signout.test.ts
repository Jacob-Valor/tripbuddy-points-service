import { describe, expect, test } from "bun:test";
import { QueryClient } from "@tanstack/react-query";
import { afterSessionChange } from "./signout";

const setup = () => {
  const queryClient = new QueryClient();
  queryClient.setQueryData(["wallet", "u_1"], { balance: 2000 });
  let invalidated = 0;
  const router = { invalidate: () => void invalidated++ };
  return { queryClient, router, invalidated: () => invalidated };
};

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
