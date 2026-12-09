# Spec: Staff ban actions on User status (from intent.md 2026-12-09)
Status: draft. Skills applied: write-intent (repo, as files).

## Requirements
1. `web/src/lib/api/backend-ban.ts` calls, with the staff member's backend access token
   (`Session.backendAccess`, `Authorization: Bearer`) and base `BACKEND_URL` (`/config.json`),
   through `backend-client.ts`'s `backendCall` (errors become `ApiError` with the envelope's code):
   `GET /api/v1/admin/users/{user_id}/ban`; `POST .../ban` `{kind, until, reason}`;
   `POST .../unban` `{reason}`; both POSTs with header `Idempotency-Key` (UUID v4).
2. The ban panel on `/users/$userId` shows only when the staff token's `bp` has `bp.ban`; without
   it no backend ban call is made. It shows even when points holds no record of the user.
3. Panel: banned or not, kind, end (Vientiane time), last change (time, actor), version, and the
   changes the backend lists (kind or "Unbanned", end, reason, actor, time).
4. Ban form: kind `timed` (default) or `cheating`; for timed an end in Lao time (datetime-local,
   UTC+7) that is in the future and at most [365 days] ahead, sent as UTC; for cheating `until: null`;
   reason at least [5] characters once trimmed, sent trimmed. A cheating ban needs a second,
   explicit confirm that names what really happens today: `user.banned` stops earning and spending
   (new vouchers); points, open vouchers (still redeemable) and creator earnings stay; unbanning
   restores earning and spending. Losing the points, cancelling open vouchers and holding creator
   earnings on a cheating ban (Spec §3.2) are not built (intent "Out of scope"); the text says so.
5. Unban form: reason, same rule. Unban shows when the backend says banned, Ban otherwise.
6. One `Idempotency-Key` per submit: reused when the same body is sent again from the same dialog
   (after an outage or a refusal), new when the body changes or the dialog is opened again.
7. Every proposal code has its own Lao and English text: `AUTHENTICATION_ERROR`, `FORBIDDEN`,
   `STEP_UP_REQUIRED`, `CANNOT_BAN_STAFF`, `USER_NOT_FOUND`, `ALREADY_BANNED`, `NOT_BANNED`,
   `VALIDATION_ERROR` (plus the server's detail), `RATE_LIMIT_EXCEEDED`; an unknown 4xx shows
   `CODE: message`; a 5xx or no answer shows "try again, safe to repeat".
   `STEP_UP_REQUIRED` and `AUTHENTICATION_ERROR` also offer "Sign in again" (sign out; the
   `_staff` guard brings the person back to this page after sign-in), the dashboard's only way to
   get a fresh `auth_time`.
8. After a success: refetch the backend ban and the points status; the toast says points updates
   shortly (when the event arrives). No local state is faked.
9. `bp.ban` in the staff permission list: `auth.PermBan`, `Permission` enum in
   `contracts/http/admin.openapi.json` (and `docs/openapi.json`, `generated/admin.ts`), its label
   on Profile, `ops/dashboard.md`. No staff route accepts it.
10. New code loads with the lazy `/users/$userId` chunk; first screen stays ≤ 150 KB.

## Design
No migration, no new route here. Go: one constant and a test. Web: `lib/api/backend-ban.ts`
(client), `features/users/ban.ts` (rules: `checkBan`, `checkUnban`, `laoLocalToUtc`, `attemptFor`,
`banError`), `features/users/banApi.ts` (queries `["backend-ban", id]`, mutations that invalidate it
and `["user-status", id]`), `features/users/components/BanPanel.tsx`, texts in the users locales.

## Money and security check
No points money moves and no points table changes. `bp.ban` only shows buttons; the backend decides
with `users.ban` and step-up (`TestBanPermissionOpensNoStaffRoute` proves points grants nothing
for it). The backend access token already lives in the session (sessionStorage) because identity
checks it on every staff pass call (ID26 sign-in, intent 0040); it is now also sent to the backend's
admin routes, the same host. The reason goes to the
backend audit log only.

## Areas of concern
- **Contract details not in the proposal text** — assumed, to confirm (backend lead): the GET's
  change list is `history`; an unban change has `kind: null`; the GET body carries `changed_by` /
  `changed_at` (null before any change); the GET needs `users.ban` (so it is only called with
  `bp.ban`).
- **`AUTHENTICATION_ERROR` when the backend access token expired**: the session renews the backend
  token only when identity refuses it at the next pass renewal (at most ~14 minutes after its
  120 minutes end), so a ban in that window can be refused. Staff retry after the renewal or sign in
  again — assumed acceptable (tech lead).
- **Lao texts** written by the engineer — assumed, to confirm (Lao-speaking product owner).
- **Cheating-ban confirm wording** names only what is built (earning and spending stop, unban
  restores them) and says forfeiture and voucher cancel are not built yet. When the points side
  builds them (later intent), the text changes with it; who confirms the forfeit is still open
  (Product + Finance).

## Open questions carried from intent.md
See Areas of concern; permission names (tech lead + backend lead).
