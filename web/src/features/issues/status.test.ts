import { expect, test } from "bun:test";
import { issueExpiresAt, issuesQuery } from "./status";

test("a request expires the given hours after it was made", () => {
  expect(issueExpiresAt({ created_at: "2026-12-08T03:00:00Z" }, 72)).toBe("2026-12-11T03:00:00.000Z");
});

test("status and account are the server's filters; blank account is none", () => {
  expect(issuesQuery("pending", " sponsor:s_cola ").params).toEqual({
    status: "pending",
    account_id: "sponsor:s_cola",
    limit: 200,
  });
  expect(issuesQuery(undefined, "  ").params).toEqual({ limit: 200 });
});
