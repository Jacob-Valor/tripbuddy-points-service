import { z } from "zod";

// The staff API and audit_log refuse a reason shorter than settings.min_reason_len once trimmed.
export const reasonSchema = (minLen: number) => z.string().trim().min(minLen);
