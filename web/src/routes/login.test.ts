import { expect, test } from "bun:test";
import { safeRedirect } from "./login";

test("sign-in only returns to a path on this site", () => {
  expect(safeRedirect("/wallets/u1?x=1")).toBe("/wallets/u1?x=1");
  for (const bad of ["//evil.example", "/\\evil.example", "https://evil.example", "wallets", 42, undefined]) {
    expect(safeRedirect(bad)).toBeUndefined();
  }
});
