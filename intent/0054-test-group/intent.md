# Intent: No-points test group (holdout)
Author: backend (Paper Plane). Origin: ticket (roadmap Step 1a "Test group (holdout)"). Record: none. Status: draft.

## Problem
RewardMechanism §8.1 and Spec §1.4 / Appendix A "Test group": to know whether Buddy Points change
behaviour, a share of new users must earn nothing for [90] days and be compared with the rest at
the day-90 decision. Points has no such group: everybody who meets a rule earns.

## Proposed outcome
Staff start a test run. During it, each new user is assigned once, deterministically (hash of the
user id against the run's split), and stored so the answer never changes. Test users' earns answer
`test_group` for 90 days from assignment. The split is [50%] until both groups hold [1,570], then
[5%]; or [20%] for the whole run when monthly users are below [5,000]. Staff read the group sizes
(`bp.report`) and end the run (which releases everyone).

## Affected users and systems
New users during the run; product and data (analysis); staff dashboard / `cmd/admin`; this service.

## Constraints
Money rules: refusals decided inside the earn transaction after the wallet lock and never paid
later. The control must not default to "on" (a missing kill-switch row means on). Changes leave an
actor and a reason. Phase: 1a launch.

## Out of scope
Telling the app or backend that a user is in the test group (the app hides points for them).
Analysis queries. Monthly-user counting (staff choose the split).

## Open questions
- Which users count as new, and when are they assigned? Assumed: no balance and no past activity,
  at their first earn attempt during the run. Owner: Product + Data.
