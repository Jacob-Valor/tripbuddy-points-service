import type { NavPath } from "./nav";

export type PageItem = { kind: "page"; label: string; to: NavPath };
type WalletItem = { kind: "wallet"; label: string; to: "/wallets/$userId"; params: { userId: string } };
export type PaletteItem = PageItem | WalletItem;

// Spec §5: there is no search endpoint, so the palette finds pages by label and offers a wallet
// jump when the query looks like a user id. The id goes in raw; the router encodes the param.
// Pages come pre-filtered by permission; the wallet jump needs the same right as Wallets.
const looksLikeUserId = (q: string) => /^u_\w+$/.test(q) || (q.length >= 6 && !/\s/.test(q));

export function matchPalette(query: string, pages: PageItem[], can: { wallets: boolean }): PaletteItem[] {
  const q = query.trim();
  if (!q) return pages;
  const needle = q.toLowerCase();
  const starts = pages.filter((p) => p.label.toLowerCase().startsWith(needle));
  const contains = pages.filter((p) => !starts.includes(p) && p.label.toLowerCase().includes(needle));
  const found: PaletteItem[] = [...starts, ...contains];
  if (can.wallets && looksLikeUserId(q)) found.push({ kind: "wallet", label: q, to: "/wallets/$userId", params: { userId: q } });
  return found;
}
