import { backendCall } from "./backend-client";

// tripbuddy-backend's staff ban routes (contracts/http/backend-ban.proposal.md, intent 0048). They
// take the staff member's backend access token, never the points staff token; the backend checks
// its own users.ban permission and step-up. Imported only by the lazy user status route, so none of
// this is in the first screen.

export type BanKind = "cheating" | "timed";

// The backend's current ban of one user (the 200 body of ban, unban and GET).
export type BanState = {
  user_id: string;
  banned: boolean;
  kind: BanKind | null;
  until: string | null;
  version: number;
  changed_by: string | null;
  changed_at: string | null;
};

// One past change. The proposal lists kind, until, reason, changed_by, changed_at; an unban is
// assumed to be a change with kind null (assumed, to confirm: backend lead).
export type BanChange = {
  kind: BanKind | null;
  until: string | null;
  reason: string;
  changed_by: string;
  changed_at: string;
};

// GET answers the current ban plus its last [20] changes, assumed under `history` (to confirm).
export type BanRecord = BanState & { history: BanChange[] };

export type BanBody = { kind: "cheating"; until: null; reason: string } | { kind: "timed"; until: string; reason: string };

const path = (userId: string, action: "ban" | "unban") => `/api/v1/admin/users/${encodeURIComponent(userId)}/${action}`;

export const backendBan = {
  get: (bearer: string, userId: string) => backendCall<BanRecord>("GET", path(userId, "ban"), { bearer }),
  ban: (bearer: string, userId: string, body: BanBody, idempotencyKey: string) =>
    backendCall<BanState>("POST", path(userId, "ban"), { body, bearer, headers: { "Idempotency-Key": idempotencyKey } }),
  unban: (bearer: string, userId: string, reason: string, idempotencyKey: string) =>
    backendCall<BanState>("POST", path(userId, "unban"), {
      body: { reason },
      bearer,
      headers: { "Idempotency-Key": idempotencyKey },
    }),
};
