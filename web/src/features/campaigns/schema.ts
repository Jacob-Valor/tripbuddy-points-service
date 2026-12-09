import { z } from "zod";
import type { Settings } from "../auth/me";
import type { NewCampaignBody } from "./api";

// The campaigns.activity CHECK.
export const ACTIVITY = /^[a-z][a-z0-9_]{0,63}$/;

// A datetime-local value ("2026-12-08T09:00") read as Vientiane time (UTC+7, no DST), sent as a UTC
// instant with its offset ("2026-12-08T02:00:00.000Z"). null when it is not a time.
export function vientianeToUTC(local: string): string | null {
  const m = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2})$/.exec(local.trim());
  if (!m) return null;
  const [y, mo, d, h, mi] = [1, 2, 3, 4, 5].map((i) => Number(m[i])) as [number, number, number, number, number];
  const ms = Date.UTC(y, mo - 1, d, h - 7, mi);
  const back = new Date(ms + 7 * 3_600_000);
  if (back.getUTCMonth() !== mo - 1 || back.getUTCDate() !== d) return null;
  return new Date(ms).toISOString();
}

export type NewCampaignInput = {
  sponsor_account: string;
  activity: string;
  quota: string;
  points: string;
  starts: string;
  ends: string;
};

export function newCampaignSchema(s: Pick<Settings, "campaign_max_quota_per_user_day">) {
  return z
    .object({
      sponsor_account: z.string().startsWith("sponsor:"),
      activity: z.string().trim().regex(ACTIVITY),
      quota: z
        .string()
        .trim()
        .regex(/^\d+$/)
        .transform(Number)
        .refine((n) => n >= 1 && n <= s.campaign_max_quota_per_user_day),
      points: z.string().trim().regex(/^\d+$/).transform(Number),
      starts: z.string(),
      ends: z.string(),
    })
    .transform((v, ctx): NewCampaignBody => {
      const starts = vientianeToUTC(v.starts);
      const ends = vientianeToUTC(v.ends);
      if (!starts) ctx.addIssue({ code: "custom", path: ["starts"], message: "starts" });
      if (!ends || (starts && ends <= starts)) ctx.addIssue({ code: "custom", path: ["ends"], message: "ends" });
      // At most the quota: the server refuses more (intent 0037).
      if (v.points < 1 || v.points > v.quota) ctx.addIssue({ code: "custom", path: ["points"], message: "points" });
      if (!starts || !ends || ends <= starts || v.points < 1 || v.points > v.quota) return z.NEVER;
      return {
        sponsor_account: v.sponsor_account,
        activity: v.activity,
        quota_per_user_day: v.quota,
        points_per_action: v.points,
        starts_at: starts,
        ends_at: ends,
      };
    });
}
