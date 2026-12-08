import { z } from "zod";
import { issueKindValues } from "../../lib/api/generated/admin";
import { reasonSchema } from "../../lib/reason";
import { SPONSOR_ID } from "../accounts/accounts";
import type { Settings } from "../auth/me";
import type { IssueKind, NewIssueBody } from "./api";

export const RESERVE = "budget:reserve";
// The account select's choice for "a sponsor's first purchase": its id is typed instead.
export const NEW_SPONSOR = "+new";

export type NewIssueInput = { kind: IssueKind; account: string; sponsor: string; from: string; amount: string; reason: string };

const isBudget = (id: string) => id.startsWith("budget:");
const isCategory = (id: string) => isBudget(id) && id !== RESERVE;
const isSponsor = (id: string) => id.startsWith("sponsor:");

// The server's request shapes (intent 0030 req. 2): issue → a budget (reserve too) or a sponsor
// account, from nowhere; top-up → reserve into a category budget; reclass → a category budget into
// another budget; refund → out of an existing sponsor account. The server still decides.
export function newIssueSchema(s: Pick<Settings, "issue_max_amount" | "min_reason_len">) {
  return z
    .object({
      kind: z.enum(issueKindValues as [IssueKind, ...IssueKind[]]),
      account: z.string(),
      sponsor: z.string().trim(),
      from: z.string(),
      amount: z
        .string()
        .trim()
        .regex(/^\d+$/)
        .transform(Number)
        .refine((n) => Number.isSafeInteger(n) && n >= 1 && n <= s.issue_max_amount),
      reason: reasonSchema(s.min_reason_len),
    })
    .transform((v, ctx): NewIssueBody => {
      const fail = (path: string) => {
        ctx.addIssue({ code: "custom", path: [path], message: path });
        return z.NEVER;
      };
      if (v.kind === "issue" && v.account === NEW_SPONSOR) {
        if (!SPONSOR_ID.test(v.sponsor)) return fail("sponsor");
        return { kind: v.kind, account_id: `sponsor:${v.sponsor}`, amount: v.amount, reason: v.reason };
      }
      const to = v.account;
      switch (v.kind) {
        case "issue":
          if (!isBudget(to) && !isSponsor(to)) return fail("account");
          return { kind: v.kind, account_id: to, amount: v.amount, reason: v.reason };
        case "refund":
          if (!isSponsor(to)) return fail("account");
          return { kind: v.kind, account_id: to, amount: v.amount, reason: v.reason };
        case "reserve_topup":
          if (!isCategory(to)) return fail("account");
          return { kind: v.kind, account_id: to, from_account: RESERVE, amount: v.amount, reason: v.reason };
        case "reclass":
          if (!isCategory(v.from)) return fail("from");
          if (!isBudget(to) || to === v.from) return fail("account");
          return { kind: v.kind, account_id: to, from_account: v.from, amount: v.amount, reason: v.reason };
      }
    });
}

// The accounts a kind may target, from /accounts: the select offers only these.
export function targetsFor(kind: IssueKind, accounts: { id: string }[], from = ""): string[] {
  const ids = accounts.map((a) => a.id);
  switch (kind) {
    case "issue":
      return ids.filter((id) => isBudget(id) || isSponsor(id));
    case "refund":
      return ids.filter(isSponsor);
    case "reserve_topup":
      return ids.filter(isCategory);
    case "reclass":
      return ids.filter((id) => isBudget(id) && id !== from);
  }
}

export const sourcesFor = (accounts: { id: string }[]) => accounts.map((a) => a.id).filter(isCategory);

// The LAK a sponsor row moves (amount × settings.sponsor_point_lak): "pays" for a purchase,
// "refund" for a refund; nothing for budgets. Display only: the server computes lak_paid.
export function lakLine(
  kind: IssueKind,
  accountId: string,
  amount: number,
  s: Pick<Settings, "sponsor_point_lak">,
): { label: "pays" | "refund"; lak: number } | null {
  if (!Number.isSafeInteger(amount) || amount <= 0 || !isSponsor(accountId)) return null;
  if (kind === "issue") return { label: "pays", lak: amount * s.sponsor_point_lak };
  if (kind === "refund") return { label: "refund", lak: amount * s.sponsor_point_lak };
  return null;
}
