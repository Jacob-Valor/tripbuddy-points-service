# contracts/

What this service promises to others, and the copies of what others promise to it. A change here is
a contract change: same PR pair rules as `docs/events.md`, and the tests below fail on drift.

| Path | Owner | Kept honest by |
|---|---|---|
| `http/api.openapi.json` | this service (`cmd/api`: wallet, streak, events, feed, streak reminders, kill switches, reported alerts) | `TestRoutesMatchContract` (`internal/server/public`) |
| `http/admin.openapi.json` | this service (`cmd/admin`: staff API) | `TestRoutesMatchContract` (`internal/server/staff`) |
| `events/points.feed-item.v1.schema.json` | this service (pull feed item, `docs/events.md` §8) | `TestFeedItemMatchesSchema` (`internal/ledger`) |
| `events/user.banned.v1.schema.json`, `events/user.unbanned.v1.schema.json` | this service, as the consumer (T4, T37); tripbuddy-backend's `events` module (T6) adopts them as its producer contract | `TestUserEventSchemasMatchPayload`, `TestUserEventVectors` (`internal/ledger`) run every `user.*` vector through the real validation |
| `events/post.deleted.v1.schema.json` | this service, as the consumer (intent 0032); tripbuddy-backend adopts it as its producer contract | `TestUserEventSchemasMatchPayload`, `TestPostDeletedVectors` (`internal/ledger`) run every `post.deleted.*` vector through the real validation |
| `events/review.created.v1.schema.json`, `events/review.deleted.v1.schema.json` | this service, as the consumer (intent 0050); tripbuddy-backend adopts them as its producer contract (it sends hashes, never review text or files) | `TestReviewCreatedSchemaMatchesPayload`, `TestUserEventSchemasMatchPayload`, `TestReviewVectors` (`internal/ledger`) run every `review.*` vector through the real validation |
| `events/user.earning_changed.v1.schema.json` | this service, as the consumer (intent 0018); identity adopts it as its producer contract | `TestEarningEventSchemaMatchesPayload`, `TestUserEventVectors` (`internal/ledger`) |
| `events/user.age_changed.v1.schema.json`, `events/user.deletion_requested.v1.schema.json`, `events/user.deletion_cancelled.v1.schema.json` | this service, as the consumer (intents 0052, 0053); tripbuddy-backend adopts them as its producer contract | `TestUserEventSchemasMatchPayload`, `TestUserEventVectors` (`internal/ledger`) run every `user.*` vector through the real validation |
| `events/campaign.activity_completed.v1.schema.json` | this service, as the consumer (intent 0037); tripbuddy-backend adopts it as its producer contract | `TestCampaignActivityVectors` (`internal/ledger`) runs every `campaign.activity_completed.*` vector through the real validation |
| `events/creator.eligibility_changed.v1.schema.json` | this service, as the consumer (intent 0041); identity adopts it as its producer contract | `TestEligibilityVectors` (`internal/creator`) runs every `creator.eligibility_changed.*` vector through the real validation |
| `events/creator.views_qualified.v1.schema.json` | this service, as the consumer (intent 0042); tripbuddy-backend adopts it as its producer contract | `TestViewsVectors` (`internal/creatorcash`) runs every `creator.views_qualified.*` vector through the real validation |
| `events/vectors/` | this service: example payloads for consumers' tests (`feed.*`) and producer vectors for the user events, `post.deleted` and the review events (`user.*`, `post.deleted.*`, `review.*`, with `expect`) | consumers and the producer pin them |
| `http/backend-ban.proposal.md` | **proposal** for tripbuddy-backend (intent 0057): staff ban, timed ban and unban, their audit and the `user.banned` / `user.unbanned` they emit; the dashboard calls it from intent 0059 (`web/src/lib/api/backend-ban.ts`) | review by the tech lead and the backend lead |
| `http/backend-rewards.proposal.md` | **hand-off** to tripbuddy-backend (Step 1a "Rewards near you"): the reward area rule, the catalogue with its `reward.upserted` events and the app's `GET /api/v1/points/rewards` list, built on its `feature/rewards-near-you` (not merged); nothing here calls it | review by the tech lead and the backend lead |
| `upstream/core/` | **tripbuddy-backend** (`post.created`, with the optional `kind` post/reel proposed by intent 0050): a pinned copy, `core.ref` says from where | `TestUpstreamPostCreatedVectors` (`internal/ledger`) runs every vector through the real validation |
| `events/app.opened.v1.schema.json` | this service, as the consumer (intent 0051, daily streak); tripbuddy-backend adopts it as its producer contract | `TestAppOpenedSchemaMatchesPayload`, `TestAppOpenedVectors` (`internal/ledger`) run every `app.opened.*` vector through the real validation |

`docs/openapi.json` (org check B01) is generated: `make openapi` (`scripts/openapi.sh`); CI runs
`make openapi-diff`. Consumers (tripbuddy-backend, the dashboard in `web/`) pin a copy of this
folder at a commit (K01/K02); they never read it from `main` at build time.

Rules: add fields, never rename or remove them in a version; a breaking change is a new `v2` file
served side by side until every consumer moved. Upstream copies change only by re-pinning from the
producer (update `core.ref` in the same commit).
