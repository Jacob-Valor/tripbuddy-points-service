import { expect, test } from "bun:test";
import en from "../locales/en.json";
import lo from "../locales/lo.json";
import { onceRetrying, pickDict } from "./i18n";

test("English shows Lao until its file has loaded, then English", async () => {
  let calls = 0;
  const load = onceRetrying(async () => {
    calls++;
    return en;
  });
  expect(pickDict("en", undefined)).toBe(lo);
  const loaded = await load();
  expect(pickDict("en", loaded)).toBe(en);
  expect(pickDict("lo", loaded)).toBe(lo);
  await load();
  expect(calls).toBe(1);
});

test("a failed English load is retried on the next switch", async () => {
  let calls = 0;
  const load = onceRetrying(async () => {
    if (++calls === 1) throw new Error("chunk gone");
    return en;
  });
  await expect(load()).rejects.toThrow("chunk gone");
  expect(await load()).toBe(en);
  expect(calls).toBe(2);
});
