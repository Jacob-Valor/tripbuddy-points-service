import type { Tone } from "../../components/ui/pill";
import { ApiError, errorText } from "../../lib/api/errors";
import type { components } from "../../lib/api/generated/admin";
import { ownWallet } from "../adjustments/components/DecisionButtons";
import { can, type Session } from "../auth/session";
import type { GuaranteeKey, GuaranteeTranslate } from "./i18n";

export type Line = components["schemas"]["GuaranteeLine"];
export type Month = components["schemas"]["GuaranteeMonth"];
export type Summary = components["schemas"]["GuaranteeSummary"];
export type GuaranteeCreator = components["schemas"]["GuaranteeCreator"];
export type Outcome = components["schemas"]["GuaranteeOutcome"];

// The contract's vocabulary: an outcome it adds fails to compile here.
export const OUTCOME_TONES: Record<Outcome, Tone> = {
  guarantee_off: "neutral",
  not_eligible: "neutral",
  too_few_posts: "neutral",
  earned_enough: "ok",
  pending: "warn",
  approved: "ok",
  excluded: "bad",
};

export type LineAction = "approve" | "exclude";

// Req. 12: only a pending line is decided, by someone with bp.approve who is not its creator (by
// sub or app_sub, SELF_ADJUSTMENT). Approve needs creator.guarantee on (GUARANTEE_OFF); Exclude
// does not. The server checks all of it again.
export function lineActions(l: Pick<Line, "outcome" | "user_id">, switchOn: boolean, s: Session | null): LineAction[] {
  if (l.outcome !== "pending" || !can(s, "bp.approve") || ownWallet(l, s)) return [];
  return switchOn ? ["approve", "exclude"] : ["exclude"];
}

// A line's action cell: its buttons, the own-line note, or nothing. An open dialog keeps the cell
// (without buttons once the line is decided): a refusal re-reads the month before it shows (api.ts),
// and GUARANTEE_LINE_DECIDED would otherwise take the dialog and its alert with it.
export function lineCell(
  l: Pick<Line, "outcome" | "user_id">,
  switchOn: boolean,
  s: Session | null,
  dialogOpen: boolean,
): LineAction[] | "own" | "none" {
  const actions = lineActions(l, switchOn, s);
  if (actions.length > 0 || dialogOpen) return actions;
  return l.outcome === "pending" && ownWallet(l, s) ? "own" : "none";
}

// Refusals that mean something on this screen beyond the server's words. STEP_UP_REQUIRED is
// errorText's own (the points client has already asked for the code).
const HINTS: Partial<Record<string, GuaranteeKey>> = {
  GUARANTEE_LINE_DECIDED: "gua.hint.decided",
  SELF_ADJUSTMENT: "gua.hint.self",
  GUARANTEE_OFF: "gua.hint.off",
  GUARANTEE_LIMIT: "gua.hint.limit",
};

// The server's "CODE: message", followed by what it means here.
export function refusalText(e: unknown, t: GuaranteeTranslate): string {
  const hint = e instanceof ApiError ? HINTS[e.code] : undefined;
  return hint ? `${errorText(e, t)} — ${t(hint)}` : errorText(e, t);
}

// "2027-01 – 2027-06": a creator's guarantee months; null when the window gives none.
export function monthSpan(months: readonly string[]): string | null {
  const first = months[0];
  const last = months[months.length - 1];
  if (!first || !last) return null;
  return first === last ? first : `${first} – ${last}`;
}
