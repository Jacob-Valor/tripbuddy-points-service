import { expect, test } from "bun:test";
import main from "../../../locales/en.json";
import en from "./en.json";
import lo from "./lo.json";

test("creator disputes lo.json and en.json have the same keys and placeholders", () => {
  expect(Object.keys(lo).sort()).toEqual(Object.keys(en).sort());
  const vars = (s: string) => [...s.matchAll(/\{(\w+)\}/g)].map((m) => m[1]).sort();
  for (const [k, v] of Object.entries(en)) expect([k, vars((lo as Record<string, string>)[k] ?? "")]).toEqual([k, vars(v)]);
});

test("no creator disputes key shadows a main key", () => {
  for (const k of Object.keys(en)) expect(k in main).toBe(false);
});
