// Colour theme: "system" follows the OS (prefers-color-scheme); "light" and "dark" are pinned with
// data-theme on <html> (styles/index.css). public/theme.js applies the saved choice before the first
// paint, so the page never flashes the other theme (the CSP allows no inline script).
export type ThemePref = "system" | "light" | "dark";
type Root = { dataset: DOMStringMap };
type Store = Pick<Storage, "getItem" | "setItem" | "removeItem">;

const KEY = "theme";

export function readThemePref(store: Store): ThemePref {
  const v = store.getItem(KEY);
  return v === "light" || v === "dark" ? v : "system";
}

export function applyThemePref(pref: ThemePref, root: Root, store: Store): void {
  if (pref === "system") {
    delete root.dataset.theme;
    store.removeItem(KEY);
    return;
  }
  root.dataset.theme = pref;
  store.setItem(KEY, pref);
}
