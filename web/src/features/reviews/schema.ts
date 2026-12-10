import { z } from "zod";
import { reasonSchema } from "../../lib/reason";

// Approving takes an optional reason (the server records its own default when none is sent); one
// that is typed must meet the server's length, like every other reason. The result is the
// optional `reason` of the approve body.
export function approveReasonSchema(minLen: number) {
  return z.object({
    reason: z
      .string()
      .trim()
      .transform((s) => s || undefined)
      .pipe(reasonSchema(minLen).optional()),
  });
}

export type ApproveReasonInput = { reason: string };
