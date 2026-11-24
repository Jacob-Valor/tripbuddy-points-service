import { describe, expect, test } from "bun:test";
import { matchPalette, type PaletteItem } from "./palette";

const pages: PaletteItem[] = [
  { kind: "page", label: "Overview", to: "/" },
  { kind: "page", label: "Alerts", to: "/alerts" },
  { kind: "page", label: "Adjustments", to: "/adjustments" },
  { kind: "page", label: "Wallets", to: "/wallets" },
];
const wallet = (q: string) => matchPalette(q, pages).find((i) => i.kind === "wallet");

describe("matchPalette", () => {
  test("an empty query lists every page", () => {
    expect(matchPalette("  ", pages)).toEqual(pages);
  });

  test("pages whose label starts with the query come before ones that only contain it", () => {
    const labels = matchPalette("a", pages).map((i) => i.label);
    expect(labels.slice(0, 2)).toEqual(["Alerts", "Adjustments"]);
    expect(labels).toContain("Wallets");
  });

  test("matching ignores case", () => {
    expect(matchPalette("ADJ", pages)[0]?.to).toBe("/adjustments");
  });

  test("a user id offers to open that wallet, after the pages", () => {
    const items = matchPalette("u_e2e_179", pages);
    expect(items.at(-1)).toEqual({ kind: "wallet", label: "u_e2e_179", to: "/wallets/$userId", params: { userId: "u_e2e_179" } });
  });

  test("short words and anything with a space are not treated as user ids", () => {
    expect(wallet("wal")).toBeUndefined();
    expect(wallet("a b c d e f")).toBeUndefined();
    expect(wallet("u_1")).toBeDefined();
  });

  test("odd characters are passed raw for the router to encode", () => {
    expect(wallet("../x%2F")?.params?.userId).toBe("../x%2F");
  });
});
