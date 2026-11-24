import { expect, test } from "bun:test";
import { applyThemePref, readThemePref } from "./theme";

function memoryStore() {
  const m = new Map<string, string>();
  return {
    getItem: (k: string) => m.get(k) ?? null,
    setItem: (k: string, v: string) => void m.set(k, v),
    removeItem: (k: string) => void m.delete(k),
  };
}

test("light and dark are pinned on <html> and remembered; anything else follows the system", () => {
  const store = memoryStore();
  const root = { dataset: {} as DOMStringMap };
  expect(readThemePref(store)).toBe("system");

  applyThemePref("dark", root, store);
  expect(root.dataset.theme).toBe("dark");
  expect(readThemePref(store)).toBe("dark");

  applyThemePref("light", root, store);
  expect(root.dataset.theme).toBe("light");
  expect(readThemePref(store)).toBe("light");

  applyThemePref("system", root, store);
  expect(root.dataset.theme).toBeUndefined();
  expect(readThemePref(store)).toBe("system");

  store.setItem("theme", "purple");
  expect(readThemePref(store)).toBe("system");
});
