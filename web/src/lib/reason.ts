import { z } from "zod";

// Same rule as the staff API and audit_log: at least 5 characters once trimmed.
export const reasonSchema = z.string().trim().min(5);
