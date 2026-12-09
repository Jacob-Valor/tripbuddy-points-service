import type { Account } from "./api";

// Reserve first, then the category budgets, then sponsors, then anything the server adds later
// (end accounts, intent 0036); by id inside each.
const rank = (a: Pick<Account, "id" | "kind">) =>
  a.id === "budget:reserve" ? 0 : a.kind === "budget" ? 1 : a.kind === "sponsor" ? 2 : 3;

export function sortAccounts<T extends Pick<Account, "id" | "kind">>(list: T[]): T[] {
  return [...list].sort((a, b) => rank(a) - rank(b) || a.id.localeCompare(b.id));
}

// The slices must add up to the balance; a difference is shown, never hidden or corrected.
export function sliceGap(a: { balance: number; slices: number[] }): number {
  return a.balance - a.slices.reduce((s, b) => s + b, 0);
}

// A sponsor id as the server's (and the statement route's) pattern; the account is "sponsor:<id>".
// Here, free of zod, because the statements route's search check loads with the first screen.
export const SPONSOR_ID = /^[A-Za-z0-9_-]{1,64}$/;

export const sponsorId = (accountId: string) => (accountId.startsWith("sponsor:") ? accountId.slice("sponsor:".length) : null);
