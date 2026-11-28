import { expect, test } from "bun:test";
import en from "./en.json";
import lo from "./lo.json";

// Lao first: every English string has a Lao one, and no Lao string is left behind (spec §13).
test("lo.json and en.json have the same keys", () => {
  expect(Object.keys(lo).sort()).toEqual(Object.keys(en).sort());
});

test("placeholders match in both languages", () => {
  const vars = (s: string) => [...s.matchAll(/\{(\w+)\}/g)].map((m) => m[1]).sort();
  for (const [k, v] of Object.entries(en)) expect([k, vars((lo as Record<string, string>)[k] ?? "")]).toEqual([k, vars(v)]);
});
