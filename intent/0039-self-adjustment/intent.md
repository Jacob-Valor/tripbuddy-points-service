# Intent: A staff member's own wallet always needs a second person
Author: points service (Paper Plane). Origin: ticket — draft 16 Feature Inventory, 0a item
"Self-adjustment needs a 2nd person" (to build). Record: none. Status: draft.

## Problem
An adjustment up to `ADJUST_APPROVAL_THRESHOLD` (1,000 points, alone, per user 24 h, per requester
Lao day) applies at once on one person's word (Spec §6). A staff member who also uses the app can
credit their own wallet that way, up to 1,000 points a day, with nobody else looking. Only the audit
row and the monitor's daily admin total (P2 above 3,000) would show it later.

Points cannot tell today which app wallet is a staff member's own: the staff pass `sub` is a
staff-realm identity account (tripbuddy-auth#1 `internal/auth/admin_staff.go`, `insert into
identity.accounts (realm, ...) values ('staff', ...)`), not the person's app account.

## Proposed outcome
1. Identity names the staff member's own app account in the staff pass, claim `app_sub` (absent
   when they have none).
2. A request for that wallet always waits for a second person, whatever its size.
3. Nobody approves an adjustment of their own wallet: 403 `SELF_ADJUSTMENT`, also when they hold a
   second staff account. The requester still never approves their own request (`SAME_APPROVER`).

## Affected users and systems
Staff using the points dashboard; this service (`cmd/admin`, admin contract); tripbuddy-auth
(identity) adds the claim. App users, finance reports, the backend and the events contract are not
affected.

## Constraints
Money rules unchanged (append-only ledger, one transaction, second approver). No migration. The
stored `needs_approval` flag and the `adjustment_second_person` CHECK carry the requester part; the
wallet-owner part (`SELF_ADJUSTMENT`) is checked in the application, and the request and approval
audit rows record the actor's `app_sub` (`after.actor_app_user`) so the audit can prove it later.

## Out of scope
The identity change itself (separate tripbuddy-auth PR). Linking a staff member's other app
accounts (same phone or install ID, Spec §4.1 linked accounts). The wallet owner may still reject or
withdraw a pending correction of their own wallet: that moves nothing, and the requester can file
it again.

## Open questions
- Identity: source of `app_sub` (consumer account with the same verified email or phone, or a link
  set by a super admin with a second person, ID16 style). Until identity sends it the rule is
  inactive and behaviour is unchanged.
