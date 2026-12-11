import { backendCall } from "./backend-client";

// tripbuddy-backend's staff ban routes (contracts/http/backend-ban.proposal.md, intent 0059). They
// take the staff member's backend access token, never the points staff token; the backend allows
// only its super-admin role (USER_BAN_ADMIN_ROLES) and checks step-up. Imported only by the lazy
// user status route, so none of this is in the first screen.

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

// One past change, newest first, keyed by `id` (its audit row's UUID, unique). Rows written before
// the ban API, or by the older admin paths (PUT /users/{id}/ban, PATCH /status), can have no
// version, reason, source or actor, and a ban from those paths has kind null.
export type BanChange = {
  id: string;
  banned: boolean;
  kind: BanKind | null;
  until: string | null;
  reason: string | null;
  changed_by: string | null;
  changed_at: string;
  version: number | null;
  source: string | null;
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
