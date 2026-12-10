import type { Tone } from "../../components/ui/pill";
import { laoDay } from "../../lib/dates";
import type { CreatorDispute, DisputeChannel, DisputeStatus } from "./api";

// The vocabularies of the contract: a value it adds fails to compile here.
export const CHANNELS: Record<DisputeChannel, true> = { whatsapp: true, messenger: true, in_app: true, email: true, other: true };
export const STATUS_TONES: Record<DisputeStatus, Tone> = { open: "warn", no_change: "neutral", corrected: "ok" };

// The last closed Lao month before now, "2026-10": the month a new dispute is about by default.
export function lastClosedMonth(now: Date): string {
  const day = laoDay(now);
  const y = Number(day.slice(0, 4));
  const m = Number(day.slice(5, 7));
  return m === 1 ? `${y - 1}-12` : `${y}-${String(m - 1).padStart(2, "0")}`;
}

// The due time that comes first and still matters: the first answer until one was sent, then the
// resolve date while the dispute is open; a closed dispute has none.
export function nextDue(
  d: Pick<CreatorDispute, "status" | "first_answer_at" | "first_answer_due" | "resolve_due">,
): string | null {
  if (d.status !== "open") return null;
  return d.first_answer_at ? d.resolve_due : d.first_answer_due;
}

// The list order (req. 15): open disputes by their nearer due time, overdue first by construction;
// closed ones after, newest received first.
export function byNearerDue(a: CreatorDispute, b: CreatorDispute): number {
  const da = nextDue(a);
  const db = nextDue(b);
  if (da && db) return da.localeCompare(db);
  if (da) return -1;
  if (db) return 1;
  return b.received_at.localeCompare(a.received_at);
}

// The creator cash row a correction names (corrects_entry_id), as reconcile logs it or the
// adjustment page shows it ("#42"): blank is none, anything but a whole number above 0 is null.
export function parseEntryId(raw: string): number | undefined | null {
  const s = raw.trim().replace(/^#/, "");
  if (s === "") return undefined;
  return /^[1-9]\d*$/.test(s) && Number.isSafeInteger(Number(s)) ? Number(s) : null;
}

// A whole LAK amount typed by staff, signed: "-12,000" and "+5000" read as -12000 and 5000.
export function parseLak(raw: string): number | null {
  const s = raw.replace(/[\s,]/g, "");
  if (!/^[+-]?\d+$/.test(s)) return null;
  const n = Number(s);
  return Number.isSafeInteger(n) ? n : null;
}

// What the Record dispute form sends: received_at as an instant with an offset from the local
// datetime-local value; claimed_lak only when filled.
export function receivedAt(local: string): string | null {
  const d = new Date(local);
  return Number.isNaN(d.getTime()) ? null : d.toISOString();
}
