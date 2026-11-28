import { z } from "zod";
import { reasonSchema } from "../../lib/reason";
import type { Settings } from "../auth/me";

// The form's rules are the server's (`settings` from /me): the reason's length and the cap on one
// adjustment in either direction. The server still decides everything, including the 24 h and
// daily sums that make a request need a second person.
export function newAdjustmentSchema(s: Pick<Settings, "max_amount" | "min_reason_len">) {
  return z.object({
    user_id: z.string().trim().min(1),
    amount: z
      .string()
      .trim()
      .regex(/^-?\d+$/)
      .transform(Number)
      .refine((n) => n !== 0 && Number.isSafeInteger(n) && Math.abs(n) <= s.max_amount),
    reason: reasonSchema(s.min_reason_len),
  });
}

// What the form's fields hold before validation (the amount is typed text).
export type NewAdjustmentInput = { user_id: string; amount: string; reason: string };

// Spec §6: one admin is enough up to settings.approval_threshold points.
export function needsSecondPerson(amount: number, s: Pick<Settings, "approval_threshold">): boolean {
  return Math.abs(amount) > s.approval_threshold;
}
