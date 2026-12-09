# Age check: switching unknown ages to refuse

Intent 0052 (Spec §3.3): a user under 13 on the action's Lao day earns nothing (`under_age`; under
18 for a sponsor game). tripbuddy-backend sends each user's 13th and 18th birthdays as
`user.age_changed` (`docs/events.md` §6); points stores them in `user_ages`, never the birth date.

`EARN_AGE_UNKNOWN` (cmd/api) decides what a user with **no** row, or a row with null dates, gets:

| Value | Effect |
|---|---|
| `allow` (default today) | the user earns; only a known under-age birthday refuses |
| `refuse` (the Spec §3.3 rule) | every earn (post, campaign, review, streak open) and the voucher spend answers `age_unknown`: decided, never paid later; a streak day is stored `refused` and breaks the run |

The default stays `allow`, in config and in `k8s/{uat,prod}/manifests.yaml`, until the backend
has sent `user.age_changed` for every user. Turning on `refuse` before that would stop every
user without a row from earning and break their streaks, with no way to pay them back later.

## Switch-over to `refuse`

1. **Producer live.** tripbuddy-backend sends `user.age_changed` on sign-up and whenever a birth
   date is set or changed, with `null` dates when none is on file. Check in UAT that new sign-ups
   get a `user_ages` row.
2. **Backfill.** The backend sends the event once for every existing user (version 1, or above the
   last one sent). Rows with `null` dates are expected: they still answer `age_unknown` after the
   switch, which is the Spec rule ("asked once before their first earn"), so the app must ask
   those users before the switch.
3. **Check coverage.** As `points_admin` (read-only here), count users who hold points or were
   active in the last 90 days and have no row:

   ```sql
   SELECT count(*) FROM wallets w
   LEFT JOIN user_ages a ON a.user_id = w.user_id
   WHERE a.user_id IS NULL
     AND (w.balance > 0 OR w.last_activity_at > now() - interval '90 days');
   ```

   Proceed only at 0. Also count rows with `turns_13_on IS NULL`: each is a user who will earn
   nothing until the app asks for the birth date. Product signs off on that number.
4. **UAT first.** Set `EARN_AGE_UNKNOWN` to `refuse` in `k8s/uat/manifests.yaml`, roll out, and
   check that a user with a known adult age still earns (`scripts/send-event.sh`) and one without
   a row answers `age_unknown`.
5. **Production.** The same one-line change in `k8s/prod/manifests.yaml`, in a PR the tech lead
   approves, released with the next tag. Then change the `envDefault` in
   `internal/platform/config/api.go` to `refuse` (and `TestAgeUnknownSetting`) so a new
   deployment never starts on `allow` by accident.

## Rolling back

Set `EARN_AGE_UNKNOWN` back to `allow` and roll out. It applies to events received after the pods
restart; earns refused with `age_unknown` before that stay refused (decided, never paid later).
