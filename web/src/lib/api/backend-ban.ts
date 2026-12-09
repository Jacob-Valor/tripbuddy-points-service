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

// One past change, newest first. `action` tells a ban from an unban: a ban made by the backend's
// older paths (PUT /users/{id}/ban, PATCH /status, review suspension before this) has kind null.
export type BanChange = {
  action: "ban" | "unban";
  kind: BanKind | null;
  until: string | null;
  reason: string;
  changed_by: string;
  changed_at: string;
  version: number;
  source: string;
};

// GET answers the current ban plus its last [20] changes under `history` (tripbuddy-backend
// feature/user-ban).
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
