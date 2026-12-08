import { describe, expect, test } from "bun:test";
import { newCampaignSchema, vientianeToUTC } from "./schema";

const schema = newCampaignSchema({ campaign_max_quota_per_user_day: 10_000 });
const ok = {
  sponsor_account: "sponsor:s_cola",
  activity: "post",
  quota: "20",
  points: "10",
  starts: "2026-12-08T00:00",
  ends: "2027-01-08T00:00",
};

describe("campaign times", () => {
  test("a Vientiane time is sent as the UTC instant", () => {
    expect(vientianeToUTC("2026-12-08T00:00")).toBe("2026-12-07T17:00:00.000Z");
    expect(vientianeToUTC("2026-12-08T09:30")).toBe("2026-12-08T02:30:00.000Z");
  });
  test("not a time is refused", () => {
    for (const v of ["", "2026-02-30T00:00", "2026-12-08"]) expect(vientianeToUTC(v)).toBeNull();
  });
});

describe("new campaign form", () => {
  test("valid input becomes the API body", () => {
    expect(schema.parse(ok)).toEqual({
      sponsor_account: "sponsor:s_cola",
      activity: "post",
      quota_per_user_day: 20,
      points_per_action: 10,
      starts_at: "2026-12-07T17:00:00.000Z",
      ends_at: "2027-01-07T17:00:00.000Z",
    });
  });
  test("points per action from 1 to the quota", () => {
    expect(schema.safeParse({ ...ok, points: "20" }).success).toBe(true);
    for (const points of ["0", "21", ""]) expect(schema.safeParse({ ...ok, points }).success).toBe(false);
  });
  test("ends after starts", () => {
    expect(schema.safeParse({ ...ok, ends: ok.starts }).success).toBe(false);
    expect(schema.safeParse({ ...ok, ends: "2026-12-07T23:59" }).success).toBe(false);
  });
  test("quota from 1 to the server's cap", () => {
    expect(schema.safeParse({ ...ok, quota: "10000" }).success).toBe(true);
    for (const quota of ["0", "10001", "1.5", ""]) expect(schema.safeParse({ ...ok, quota }).success).toBe(false);
  });
  test("activity and sponsor follow the server's checks", () => {
    for (const activity of ["Post", "1post", "", "post-x"]) expect(schema.safeParse({ ...ok, activity }).success).toBe(false);
    expect(schema.safeParse({ ...ok, sponsor_account: "budget:content" }).success).toBe(false);
  });
});
