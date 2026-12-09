import type { APIRequestContext } from "@playwright/test";
import { staffToken } from "./fixtures/login";

// Staff API calls for setting up a scene (through the preview proxy, as the app makes them).
export async function api<T>(
  req: APIRequestContext,
  sub: string,
  bp: string[],
  method: "GET" | "POST",
  path: string,
  data?: unknown,
) {
  const res = await req.fetch(`/api/v1/admin${path}`, {
    method,
    headers: { Authorization: `Bearer ${staffToken(sub, bp)}` },
    data,
  });
  const body = (await res.json()) as { data: T };
  if (!res.ok()) throw new Error(`${method} ${path}: ${res.status()} ${JSON.stringify(body)}`);
  return body.data;
}

// A sponsor account holding `points`, bought by one person and approved by another.
export async function fundedSponsor(req: APIRequestContext, sid: string, points: number): Promise<string> {
  const account = `sponsor:${sid}`;
  const r = await api<{ id: string }>(req, "e2e-setup-a", ["bp.adjust"], "POST", "/issues", {
    kind: "issue",
    account_id: account,
    amount: points,
    reason: "e2e sponsor purchase",
  });
  await api(req, "e2e-setup-b", ["bp.approve"], "POST", `/issues/${r.id}/approve`, {});
  return account;
}
