import { z } from "zod";
import { reasonSchema } from "../../lib/reason";

// Spec §6: one admin is enough up to 1,000 points; the server decides with the 24 h and daily sums too.
export const APPROVAL_THRESHOLD = 1000;

export const newAdjustmentSchema = z.object({
  user_id: z.string().trim().min(1),
  amount: z
    .string()
    .trim()
    .regex(/^-?\d+$/)
    .transform(Number)
    .refine((n) => n !== 0 && Number.isSafeInteger(n)),
  reason: reasonSchema,
});

export type NewAdjustmentInput = z.input<typeof newAdjustmentSchema>;

export function needsSecondPerson(amount: number): boolean {
  return Math.abs(amount) > APPROVAL_THRESHOLD;
}
