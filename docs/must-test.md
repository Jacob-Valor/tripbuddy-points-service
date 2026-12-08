# Must-test: money and security paths

Each path below must keep a test that fails if the rule breaks. Removing or weakening one of these
tests needs the tech lead's approval in the PR. A new write path adds its row here in the same PR.

Integration tests (`internal/ledger/pgrepo`, `internal/killswitch/pgrepo`, `internal/monitor/pgrepo`,
`cmd/api`, `cmd/monitor`, `cmd/reconcile`, `cmd/retention`, `cmd/import-wallets`) run on
testcontainers `postgres:19-alpine` and skip under `-short` or without Docker; `make test` runs them.

## Ledger and earn (integration, `internal/ledger/pgrepo`)

| Path / rule | Proven by |
|---|---|
| Signed HTTP event → service → Postgres → JWT wallet read | `TestHTTPEventToWallet` |
| `post.created` pays points; wallet shows balance, locked and spendable | `TestEventToWallet` |
| Same `event_id` twice → one entry, second reply `duplicate: true` | `TestDuplicateEventID` |
| Same `event_id` delivered concurrently → one entry | `TestConcurrentSameEventID` |
| Same `event_id` with a different body → 422, nothing written | `TestEventIDReusedWithDifferentPayload` |
| Same post under a new `event_id` → paid once (`rule_key`, `post_decisions`) | `TestSamePostNewEventID` |
| A post that did not qualify stays decided (no later payout) | `TestNonQualifyingPostStaysDecided` |
| Concurrent posts of one user on one day: 3 × 10 + 2 × 5 = 40, no deadlock | `TestConcurrentPostsSameDay` |
| Daily cap of 150 in counting categories (play excluded) | `TestDailyCap` |
| Daily limits use the Lao day (UTC+7) of `occurred_at`, incl. late delivery | `TestLaoDayBoundary` (pgrepo and earn) |
| Lock window and activity run from write time, not `occurred_at` | `TestLateDeliveryLocksFromWriteTime` |
| Per-day post count does not depend on `inbound_events` retention | `TestPostCountSurvivesInboundEventCleanup` |
| Payload retention nulls only payloads older than the cutoff, in batches, idempotent; event row, hash and result kept | `TestPruneInboundPayloadsOnlyOldInBatches`, `TestPruneInboundPayloadsLoopsUntilShortBatch` (`internal/ledger`, unit) |
| A duplicate delivery after its payload was pruned replays the stored result; a different body is still refused | `TestDuplicateAfterPruneReplaysStoredResult` |
| Migration 00011 down refuses while pruned (NULL) payloads exist | `TestRetentionMigrationDownRefusesPrunedPayloads` |
| `point_entries` is append-only (UPDATE/DELETE rejected by trigger) | `TestPointEntriesAppendOnly` |
| Runtime role `points_app` cannot rewrite the ledger or drop the trigger | `TestRuntimeRoleCannotRewriteLedger` |
| Amount sign matches entry type (B.1) | `TestEntrySignByType` |
| A wallet balance never goes below 0 (CHECK) | `TestBalanceNeverNegative` |
| A failure mid-transaction rolls back entry and wallet | `TestFailureMidTransactionRollsBack` |
| Lock timeout → 503 `SERVICE_BUSY`, retry succeeds after release | `TestHTTPBusyWalletReturns503` |
| Migrations roll down and up cleanly | `TestMigrationsDownAndUpAgain` |
| Lock window and activity share one DB write instant per transaction | `TestEntryCreatedAtDrivesLockAndActivity` |
| Re-encoded redelivery (key order, whitespace) is a duplicate; changed value → 422 | `TestHTTPRedeliveryReencoded` |
| Caller gone while the wallet is locked → logged 499, not 503, nothing written | `TestHTTPClientGoneIsNotBusy` |
| Every table and reporting view has the runtime grants `points_app` needs | `TestEveryTableHasRuntimeGrants` |
| Wallet vs ledger (`v_wallet_ledger_mismatch`): clean database passes, corrupted wallet cache is reported | `TestReconcileWallets` |
| `/reconcile` as `points_app`: clean → exit 0, corrupted wallet → exit 1; arguments, missing or unreachable `DATABASE_URL` → error; the `reconcile failed` line names Playbooks §4.4 (T38) | `TestReconcile`, `TestUsageErrors`, `TestFailureNamesPlaybook` (`cmd/reconcile`) |
| `/retention` as `points_app`: old payload nulled, new kept, expired nonces deleted, live kept, rerun no-op; arguments, retention ≤ 0, missing or unreachable `DATABASE_URL` → error | `TestRetention`, `TestUsageErrors` (`cmd/retention`) |
| Old wallet migration (Spec B.0, intent 0025): entry (earn, admin, `migration`, no lock, Lao day), wallet with activity, creator row and record in one transaction; checks (a)(b)(c) pass from the database; re-run no-op; other values refused; a stray creator row fails check (b); `v_earn_entries` skips migration entries | `TestWalletMigrationApply` |
| Old wallet migration: a failure late in a user's transaction leaves nothing of that user; concurrent runs pay once (rule 3); a migration `rule_key` without a record is refused, nothing written | `TestWalletMigrationFailureRollsBackUser`, `TestWalletMigrationConcurrentRuns`, `TestWalletMigrationRuleKeyTaken`, `TestMigratorApplyRollsBack`, `TestMigratorApplyExistingKeys` (`internal/ledger`, unit) |
| Old wallet migration arithmetic and file: shortfall, cash used up, int4 cap, no int64 overflow; strict CSV (header, integers, ≥ 0, unique non-empty `user_id`), one bad row refuses the file | `TestPlanMigration`, `TestCheckMigrationCatchesWrongValues`, `TestParseOldWallets`, `TestSumMigrations` (`internal/ledger`, unit) |
| `wallet_migrations` CHECKs and guard repeat B.0 and tie the record to its own entry and creator row; append-only; `points_app` may only append | `TestWalletMigrationRules`, `TestWalletMigrationGrants` (`db`) |
| `/import-wallets` as `points_app`: dry run writes nothing, `-apply` writes, re-run (stdin) no-op, changed file → exit 1 with nothing written; usage, bad row, missing or unreachable `DATABASE_URL` → error | `TestImportWallets`, `TestUsageErrors` (`cmd/import-wallets`) |
| `ledger.Reconcile`: summary of balance and last-activity mismatches, reader errors returned | `TestReconcile` (`internal/ledger`, unit) |
| `occurred_at` > 5 min ahead or > 7 days old → 422, nothing stored, corrected re-send with the same `event_id` books | `TestHTTPOccurredAtOutOfWindow` |
| Shutdown drains an in-flight request (blocked on a wallet lock) and refuses new connections | `TestShutdownDrainsInFlightRequest` (`cmd/api`) |

## User bans (intent 0017, T4 + T37)

| Path / rule | Proven by |
|---|---|
| Signed `user.banned` as `points_app` → next post `user_banned`, amount 0, no entry, decided not qualified; unban with an equal or lower version → `stale_version`, still banned; higher unban → later posts earn, the refused post never does; no entry (no feed item) from user events | `TestHTTPUserBanFreezesEarn` (integration), `TestUserBanFreezesEarn` (`internal/ledger`) |
| Same user `event_id` replays the stored result; reused with a different body → 422, nothing changed | `TestHTTPUserBanFreezesEarn`, `TestUserEventReplayAndReuse` (`internal/ledger`) |
| Unban of an unknown user stores `banned = false`; an older ban arriving later is stale | `TestHTTPUnbanUnknownUser`, `TestUnbanUnknownUserStoresNotBanned` (`internal/ledger`) |
| Concurrent versions of one user leave the highest; `version` ≥ 1 enforced by the column | `TestConcurrentUserEventsKeepHighestVersion`, `TestUserStatusVersionCheck` (integration) |
| Kill switch is checked before the ban; bad `user_id` / `version` → 422; a failed write rolls back | `TestPausedBeforeBanned`, `TestUserEventRejects`, `TestUserEventRepoFailureRollsBack` (`internal/ledger`) |
| Schemas and vectors in `contracts/events/` match the payload and the real validation | `TestUserEventSchemasMatchPayload`, `TestUserEventVectors` (`internal/ledger`) |

## Earn eligibility (intent 0018, owner rule 2026-11-27)

| Path / rule | Proven by |
|---|---|
| A user with no `earn_eligibility` row earns | `TestEligibleByDefault` (`internal/ledger`), `TestHTTPNotEligibleRefusesEarn` (integration) |
| Signed `user.earning_changed` `can_earn=false` as `points_app` → next post `not_eligible`, amount 0, no entry, decided not qualified; equal or lower version → `stale_version`, still refused; higher `can_earn=true` → later posts earn, the refused post never does | `TestHTTPNotEligibleRefusesEarn` (integration), `TestNotEligibleRefusesEarn` (`internal/ledger`) |
| Same `event_id` replays the stored result; reused with a different body → 422, nothing changed | `TestHTTPNotEligibleRefusesEarn`, `TestEarningEventReplayAndReuse` (`internal/ledger`) |
| Banned wins over `not_eligible`; a kill switch wins over both | `TestHTTPBannedBeforeNotEligible` (integration), `TestBannedBeforeNotEligible` (`internal/ledger`) |
| Concurrent versions of one user leave the highest; `version` ≥ 1 and the `reason` vocabulary enforced by the columns; Go reasons match the CHECK | `TestConcurrentEarningEventsKeepHighestVersion`, `TestEarnEligibilityChecks` (integration), `TestEarnReasonsMatchTheCheck` (`db`) |
| Bad `user_id` / `can_earn` / `reason` / `version` → 422; a failed write or read rolls back | `TestEarningEventRejects`, `TestEarningEventRepoFailureRollsBack` (`internal/ledger`) |
| Schema and vectors match the payload and the real validation; the OpenAPI outcome enum lists every outcome | `TestEarningEventSchemaMatchesPayload`, `TestUserEventVectors`, `TestEventOutcomeEnumMatchesConstants` (`internal/ledger`) |

## Post deleted take-back (intent 0032, Spec §3.1)

| Path / rule | Proven by |
|---|---|
| Signed `post.created` then `post.deleted` → `taken_back` −10, a `take_back` entry reversing the earn entry, wallet 0 with nothing locked; redelivery replays; a second `post.deleted` → `already_processed`, nothing moves (rule 3) | `TestHTTPPostDeletedTakesBack` (integration), `TestPostDeletedRule`, `TestPostDeletedTakesNothingTwice` (`internal/ledger`) |
| A take-back the balance no longer holds clamps at 0 and writes off the rest once, also when clamped to nothing; funder accounts (shadow on) still equal the wallet (rule 2) | `TestHTTPPostDeletedClampsAndWritesOffOnce` (integration), `TestPostDeletedRule`, `TestPostDeletedTakesNothingTwice`, `TestPostDeletedShadowAndLocked` (`internal/ledger`) |
| Deleted after the points unlocked → `unlocked`, points stay; no earn entry → `not_earned`; a ban does not stop a take-back | `TestPostDeletedRule` (`internal/ledger`) |
| After a clamped take-back neither the taken-back nor the written-off part counts as locked (earn 10, staff −7, take-back −3 + write-off 7, staff +20 → 20 spendable; also clamped to nothing); wallet view and report closing locked agree | `TestHTTPPostDeletedUnlocksWrittenOffPart` (integration), `TestLockedPointsAgreeWithTheWalletView` (`internal/report/pgrepo`), `TestPostDeletedUnlocksWrittenOffPart` (`internal/ledger`) |
| Shadow on: a post take-back debits the reversed entry's own (funder, day) account first | `TestPostDeletedShadowTakesItsOwnDay`, `TestTakeFirstPrefersTheFunder` (`internal/ledger`) |
| `post.deleted` before its `post.created` decides the post; the late `post.created` earns nothing | `TestHTTPPostDeletedBeforeCreated` (integration), `TestPostDeletedBeforeCreated` (`internal/ledger`) |
| Bad `post_id` / `user_id` → 422; a failed write rolls back and the retry takes back once; schema and vectors match the payload and the real validation | `TestPostDeletedRejects`, `TestPostDeletedFailureRollsBack`, `TestUserEventSchemasMatchPayload`, `TestPostDeletedVectors` (`internal/ledger`) |

## Kill switches (intent 0002)

| Path / rule | Proven by |
|---|---|
| Switch `earn.rule.post` / `earn.category.create` off → signed event gets `paused`, amount 0, no entry, post decided; on again → later posts earn, the paused post never does | `TestHTTPKillSwitchPausesEarning` (integration, `internal/ledger/pgrepo`), `TestEarnPausedBySwitch` (`internal/ledger`) |
| Signed admin API: list, off/on, audit row per change; bad key or short reason → 422 `VALIDATION_ERROR`; events secret → 401 `INVALID_SIGNATURE` | `TestHTTPKillSwitchAdmin` (integration, `internal/ledger/pgrepo`) |
| `kill_switch_changes` is append-only (owner: trigger rejects UPDATE, DELETE, TRUNCATE; `points_app`: no privilege) | `TestAuditAppendOnly` (integration, `internal/killswitch/pgrepo`) |
| Postgres adapter: save + audit row together, list, `Off`; a rejected key writes neither; lock timeout → busy | `TestSaveListOff`, `TestBusySave` (integration, `internal/killswitch/pgrepo`) |
| Key grammar (`earn.rule.<rule>`, `earn.category.<…>`, `redeem.*`, `payout.all`, `game.*`), built from `earn`'s names and equal to the migration CHECK; the ledger's pause keys come from the same earn constants | `TestKeyGrammar` (`internal/killswitch`), `TestKillSwitchKeyGrammarMatchesTheCheck` (`db`), `TestEarnPausedBySwitch` (`internal/ledger`) |
| Set switch: upsert + audit together, reason ≥ 5 runes, rollback on repo error; list | `TestSet`, `TestList` (`internal/killswitch`) |
| Admin handlers: list, put, wrong secret / stale / unsigned → 401, bad body → 422 | `TestListKillSwitches`, `TestPutKillSwitch`, `TestKillSwitchRejects` (`internal/server/public`) |

## Monitor (intent 0002)

| Path / rule | Proven by |
|---|---|
| Each rule's breach and non-breach (`points_spike`, `wallet_ledger_mismatch`, `points_day_high`, `cap_streak`, `events_stalled`) | `TestEvaluateRules` (`internal/monitor`) |
| Admin rules: `unapproved_admin_change` at the threshold vs threshold + 1, both directions, one alert per entry; `admin_adjust_day_high` at 3,000 vs 3,001, by \|amount\|, per admin and Lao day (17:00 UTC boundary); public summaries and dispatch withhold the entry and admin ids | `TestEvaluateAdminRules`, `TestAdminSince` (`internal/monitor`) |
| Spike and Lao-day windows; P2 window 08:00–18:00 Mon–Fri Lao | `TestWindows`, `TestInP2Window` (`internal/monitor`) |
| Lifecycle: open → repeat (no message) → resolve; one open alert per fingerprint; an external alert absent from the breaches stays open, resolves only once last seen before the stale cutoff | `TestSync` (`internal/monitor`) |
| Deliveries: P1 at once, P2 held outside the window, no ack → one SMS after `ACK_TIMEOUT`, resolved message | `TestDeliveries` (`internal/monitor`) |
| Alert texts: playbook line (`Playbook: §4.1 points_spike`, none for a retired rule), runbook link, Acknowledge button, "Acknowledged by …" | `TestTexts` (`internal/monitor`) |
| Monitor loop on fakes: open → repeat → resolve; P1 unacked → one escalation, a failed one retried; P2 held outside the window; stall left open overnight; tick and run errors; log sink | `TestOpenRepeatResolve`, `TestEscalationOnce`, `TestEscalationFailureIsRetried`, `TestAcknowledgedAlertIsNotEscalated`, `TestP2HeldOutsideWindow`, `TestStallLeftOpenOvernight`, `TestTickErrors`, `TestRun`, `TestLogSink` (`internal/monitor`) |
| Telegram/SMS delivery (`internal/monitor/notify`): chat routing, Acknowledge button and playbook line, resolved reply, one SMS per phone, all failed → error, partial → done, numbers never logged; ack via callback (unknown button/alert, already acked, wrong chat), offset persisted, poll errors, poll loop retries; acked_by name | `TestOpenedAndResolvedMessages`, `TestEscalatePerPhone`, `TestEscalatePartialAndTotalFailure`, `TestAckViaCallback`, `TestPollErrors`, `TestPollLoopRetriesUntilCancelled`, `TestWho` |
| Telegram client: Bot API methods, errors never carry the token, TLS verified | `TestMethods`, `TestErrorsNeverCarryTheToken`, `TestDefaultClientVerifiesTLS` (`internal/clients/telegram`) |
| Telbiz client: Lao phone normalisation, OAuth + `newtransaction` SMS, expired token retried once, errors | `TestNormalisePhone`, `TestSendSMS`, `TestExpiredTokenRetriedOnce`, `TestErrors` (`internal/clients/telbiz`) |
| Monitor queries as `points_app` on Postgres: rule metrics (Lao day, spike hour, cap streak, mismatched wallets, last event), alert rows (one open per fingerprint, ack, escalate, resolve), Telegram offset in `monitor_state`, advisory lock held by one session | `TestMetrics`, `TestAlertRows`, `TestState`, `TestLock` (`internal/monitor/pgrepo`, integration) |
| `v_admin_entries` as `points_app`: a two-person adjustment is not flagged; a forged or mismatched `approval_id` and an above-threshold request applied alone are; per-admin Lao-day sums | `TestAdminEntryMetrics` (`internal/monitor/pgrepo`, integration) |
| `db/queries/monitor.sql` reads only `v_*` views and writes only `monitor_*` tables | `TestQueriesUseViewsOnly`, `TestRelationPattern` (`internal/monitor/pgrepo`) |
| Monitor env: defaults (from `monitor.Default`), required settings per sink, Lao phone check; `ADJUST_APPROVAL_THRESHOLD` same value and check as the staff API; reconcile env; retention env (default 2160h, > 0) | `TestLoadMonitor`, `TestMonitorApprovalThresholdMatchesAdmin`, `TestLoadReconcile`, `TestLoadRetention` (`internal/platform/config`) |
| `cmd/monitor`: log sink without credentials, end to end with fake Telegram/Telbiz incl. second instance waiting on the advisory lock, fails fast on a bad database | `TestLogSinkRunsWithoutCredentials`, `TestTelegramLifecycleAndSingleInstance`, `TestRunFailsFast` |
| Band-breach dispatch: only when an alert opens (not on repeat or resolve); a failed dispatch is a warning and the page still goes out; per-user subject withheld (hashed fingerprint, public summary); the event type is the one `band-breach.yml` listens for | `TestDispatchOnOpenOnly`, `TestBreachEventWithholdsSubject` (`internal/monitor`); `TestBreachEventTypeMatchesWorkflow` (`internal/monitor/notify`); `TestBreachDispatchOnOpenOnly`, `TestBreachDispatchFailureStillPages` (`cmd/monitor`, fake GitHub) |
| GitHub dispatch client: request shape and auth, error statuses, `owner/name` repository check | `TestDispatch`, `TestDispatchErrors`, `TestValidRepository` (`internal/clients/github`) |
| `ops/bands.yaml` and the monitor agree: every `live_in: cmd/monitor` rule exists in `monitor.Default` with the same `playbook:` as `monitor.Rules`, every rule is listed, thresholds and the 5 min / 15 min timing match `monitor.Default` | `TestBandsMatchRules`, `TestRulesListsEveryRule`, `TestBandsHeaderMatchesTiming` (`internal/monitor`) |
| No alert without a playbook (T38): every rule in `monitor.Rules` has a Playbooks `§n.n` reference or an `ops/monitor.md` runbook section, and the "Playbook per alert" table in `ops/monitor.md` lists it | `TestEveryRuleHasPlaybook` (`internal/monitor`) |
| Reported alerts (intent 0024, `POST /internal/v1/alerts`): allowlist (`UNKNOWN_ALERT_RULE` for any other rule, built-in ones too), state/subject/summary checks; firing opens once, repeats only touch, resolved closes, resolved with nothing open is `not_open`; a re-sent P1 is never resolved by a tick and escalates once, a stale one resolves with "Not re-sent since …"; 401 with the events secret, 503 when busy | `TestReportValidation`, `TestIngestFireTouchResolve`, `TestExternalAlertLifecycle`, `TestExternalAlertResolvedByReport`, `TestExternalRulesAreRules`, `TestTexts` (`internal/monitor`); `TestPostAlertLifecycle`, `TestPostAlertRejects` (`internal/server/public`) |
| Reported alert rows as `points_app` on Postgres: fire opens or touches (last_seen_at never moves back), stale resolve only before the cutoff, reported resolve moves last_seen_at, never closes a built-in alert; signed call → tick → resolved message end to end | `TestExternalAlertRows`, `TestReportedAlertEndToEnd` (`internal/monitor/pgrepo`, integration) |

## Unit

| Path / rule | Proven by |
|---|---|
| Earn rule: phone, place tag, media, caption, brackets, cap | `TestDecidePost` (`internal/earn`) |
| Event validation in the service (ids, type, data fields) | `TestHandleEventRejects`, `TestHandleEventInvalidBody` (`internal/ledger`) |
| Service write path on a fake repo: books the post, day brackets, duplicates, `rule_key` already booked → already applied, rollback on repo error; wallet view | `TestHandleEventBooksPost`, `TestHandleEventDayBrackets`, `TestHandleEventDuplicates`, `TestHandleEventEntryAlreadyBooked`, `TestHandleEventRollsBackOnRepoError`, `TestWallet` (`internal/ledger`) |
| Signed internal calls: fixed openssl vectors (shared recipe with payments and identity); method, path, query, body, nonce and timestamp bound; 300 s window; nonce single-use per caller, a refused call burns none, store error is not a 401 | `TestSignatureVectors`, `TestSignatureBindsRequest`, `TestSignatureRejects`, `TestNonceSingleUsePerCaller` (`internal/auth`) |
| Nonces on Postgres as `points_app`: single-use per caller, expired deleted, no UPDATE | `TestNoncesAsRuntimeRole` (`internal/auth/pgnonces`) |
| Every `/internal/*` route answers an unsigned call with 401 `INVALID_SIGNATURE` (one guard; a route outside it fails, a route in it without a verifier never runs); unreadable body → 422; replay refused; nonce store busy → 503 | `TestInternalRoutesRequireSignature`, `TestSignedCallReplayRefused`, `TestNonceStoreBusyIs503` (`internal/server/public`), `TestRequireSigned` (`internal/auth`) |
| JWT: HS256 only (no JWKS), `type = access`, `sub`, expiry; no `iss`, leeway or `kid` rule (fallback unchanged) | `TestHS256Verify` (`internal/auth`), `TestRejectsHS256WhenJWKSConfigured` (`cmd/api`) |
| JWKS: EdDSA only (other key types, curves or sizes in the set skipped), kid lookup, rotation (a removed key dropped on the next good fetch), unknown-kid refetch at most once a minute, unreachable identity or a non-JSON body refuses, the download runs outside the lock (a slow refresh never blocks a held key; an unknown kid waits for the download in flight, which survives its starter hanging up; a waiter whose caller left returns at once), HS256 refused once `JWKS_URL` is set | `TestVerifyEdDSAToken`, `TestEdDSARejects`, `TestOtherKeyTypesSkipped`, `TestRotationTwoKeys`, `TestUnknownKidRefetchIsRateLimited`, `TestFetchErrorsRefuse`, `TestSlowRefreshDoesNotBlockKnownKeys`, `TestColdStartWaitsForFetchInFlight`, `TestCancelledStarterDoesNotFailWaiters`, `TestCancelledWaiterReturnsBeforeFetch` (`internal/auth`), `TestRejectsHS256WhenJWKSConfigured` (`cmd/api`) |
| Token checks (ID7): wrong or missing `iss` refused; 30 s leeway (20 s expired passes, 40 s fails; `iat` in the future past it fails); `kid` not `YYYY-MM-<n>` refused with no fetch; `sid`, `amr`, `auth_time` read, unknown claims ignored; `JWT_ISSUER` required with `JWKS_URL` | `TestEdDSARejects`, `TestExpiryLeeway`, `TestMalformedKidRefusedWithoutFetch`, `TestSessionClaimsParsedUnknownIgnored` (`internal/auth`), `TestJWKSNeedsIssuerAndStaleWindow`, `TestLoadAdminRejects` (`internal/platform/config`) |
| JWKS stale-if-error (ID6): while fetches fail, last good keys kept 23 h, refused at 25 h (`JWKS_STALE_IF_ERROR`, 24 h); one good fetch restores them | `TestStaleIfErrorKeepsLastGoodKeys` (`internal/auth`) |
| Staff MFA (T36, ID13): no `sid` → 401; `MFA_REQUIRED` only with `STAFF_REQUIRE_TOTP` on and no `totp` in `amr`; `STEP_UP_REQUIRED` on approve, reject and switch-on with an old or missing `auth_time` (service not called); switch-off always passes; fresh `auth_time` passes; end to end with real EdDSA tokens | `TestAdminRejectsWrongAudience`, `TestMFARequiredOnlyWithFlag`, `TestStepUpRequired` (`internal/server/staff`), `TestStaffApproveFlowEndToEnd` (`cmd/admin`); dashboard text: `errors.test.ts`, `queryError.test.ts` (`web/`) |
| Event endpoint: bad/missing signature, missing nonce, signature made for another route, tampered body or timestamp, ±301 s, 64 KiB limit, `X-Event-Id` mismatch, bad JSON | `TestPostEventRejects`, `TestPostEventAtSizeLimitIsRead` |
| Unknown event type → 422 `UNKNOWN_EVENT_TYPE` | `TestPostEventUnknownType` |
| Wallet JWT: none/garbage/wrong secret/expired/no exp/refresh/no type/no sub/`none` alg | `TestWalletAuth` |
| Envelope on success, errors and 404 | `TestPostEventSuccessEnvelope`, `TestWalletOK`, `TestNotFoundIsEnveloped` |
| Health check: 200 up, 503 when DB down | `TestHealthz` |
| Secrets ≥ 32 chars, distinct, no `change-me`; defaults; migrate URL fallback | `TestLoadRejects`, `TestLoadDefaults`, `TestLoadOverrides`, `TestLoadMigrate` |
| Package boundaries: forbidden import edges table; domain packages (`earn`, `ledger`, `killswitch`, `monitor`) reach no HTTP, SQL, adapter or test helper; only `cmd/*` wires adapters and pgx stays in adapters; `testpg` never in binaries | `TestForbiddenEdges`, `TestDomainStaysPure`, `TestOnlyCmdWiresAdapters`, `TestNoTestHelpersInBinaries` (`internal`) |
| Ledger errors → HTTP status/code (422, 503 `SERVICE_BUSY`, 500) on the event write and the app wallet read; client gone is not 503 | `TestLedgerErrorMapping`, `TestClientGoneIsNot503` (`internal/server/public`) |
| Envelope: success, error, request id, unknown errors hidden as 500 | `TestWriteSuccess`, `TestWriteError`, `TestWriteErrorHidesUnknownErrors`, `TestRequestID` (`internal/platform/httpx`) |
| `cmd/api`: fails without a database or with a bad URL or a taken port, serves `/healthz`, stops on cancel and on SIGTERM | `TestNewServerFailsWithoutDatabase`, `TestRunRejectsBadDatabaseURL`, `TestRunFailsWhenPortTaken`, `TestNewServerServesHealthz`, `TestRunStopsGracefully`, `TestSIGTERMStopsRun`, `TestMainServesUntilSIGTERM` |
| `serve.Run`, `cmd/admin`, `cmd/dashboard`: serve until the context ends (SIGTERM), then stop cleanly; a taken port fails at start | `TestRunStopsOnCancel`, `TestRunFailsOnTakenPort` (`internal/platform/serve`), `TestRunServesUntilCancel` (`cmd/admin`, `cmd/dashboard`) |
| `occurred_at` window bounds: exact bounds accepted, 1 ns past rejected, nothing written | `TestHandleEventOccurredAtWindow` (`internal/ledger`) |
| `cmd/migrate`: subcommands and usage errors | `TestCommands`, `TestUsageErrors` |
| Pull feed: cursor, limit bounds, 15 s horizon above the API statement and transaction timeouts and taken before the read, a page stops at the first fresh row (a later id with an older created_at is not served past it), created_at after the wallet lock, HMAC, id order on Postgres | `TestFeedReturnsEntriesAfterCursor`, `TestFeedLimitBounds`, `TestFeedHidesFreshRows`, `TestFeedStopsAtFirstFreshRow`, `TestFeedHorizonIsTakenBeforeTheRead`, `TestCreatedAtIsTakenAfterTheWalletLock` (`internal/ledger`), `TestAPIProfileBoundsTransaction` (`internal/platform/pgutil`), `TestFeedRejects` (`internal/server/public`), `TestFeedReadsCommittedEntriesInIDOrder`, `TestFeedHorizonExceedsStatementTimeout` (`internal/ledger/pgrepo`) |
| Adjustments: reason required, up to the threshold applies at once, above it (alone, per user 24 h, per requester Lao day) waits, second person (also a DB CHECK), `approval_id` on approved entries, retried approval writes nothing, debit never below 0, audit in the same transaction, an invalid or unencodable audit entry fails with no row | `TestRequestNeedsReason`, `TestSmallAdjustmentAppliesAtOnce`, `TestLargeAdjustmentWaitsForApprover`, `TestUserSumOver24hNeedsApprover`, `TestRequesterDailySumNeedsApprover`, `TestRequesterDayIsLaoDay`, `TestApproveBySameStaffRejected`, `TestApproveIsIdempotent`, `TestApproveWritesAuditInSameTx` (`internal/adjust`), `TestNegativeAdjustmentCannotGoBelowZero` (`internal/ledger`), `TestAuditFailureRollsBackOnPostgres`, `TestConcurrentApprovalsPostOneEntry`, `TestConcurrentSmallRequestsRespectUserSum`, `TestApprovedEntryCarriesApprovalID`, `TestDatabaseGuards` (`internal/adjust/pgrepo`), `TestAuditRefusesWithoutWriting` (`internal/audit/pgrepo`) |
| Adjustment expiry and withdrawal (intent 0022): a request pending 72 h (boundary included) expires at requested_at + 72 h by `system`, any decision then → 409 `ADJUSTMENT_EXPIRED` with the expiry committed, list and get expire stale requests once with one audit row each in one transaction, the requester's reject is a withdrawal (never 403), the requester's approve stays `SAME_APPROVER`, decided requests can't be withdrawn, expired/withdrawn/rejected leave the threshold sums, no ledger entry for either; DB CHECKs (00017) | `TestDecisionAfterRequestTTLExpiresIt`, `TestDecisionJustBeforeRequestTTL`, `TestReadsExpireStaleRequests`, `TestRequesterRejectIsWithdrawal`, `TestDecidedRequestCannotBeWithdrawn`, `TestClosedRequestsDoNotCount` (`internal/adjust`), `TestStatusChecksOnPostgres`, `TestReadExpiresStaleOnPostgres`, `TestDecisionsOnClosedRequestsOnPostgres`, `TestTotalsCountOnlyOpenAndApprovedOnPostgres` (`internal/adjust/pgrepo`), `TestAdjustmentStatusesMatchTheCheck` (`db`), `TestStaffWithdrawAndExpiryEndToEnd` (`cmd/admin`) |
| Staff API: dashboard audience only, permission per route, reasons required, switch body without `off` → 422, actor from the token, error mapping on writes and reads (busy → 503, other → 500), empty lists are `[]`; end to end on Postgres as `points_admin` with real EdDSA tokens | `TestAdminRejectsWrongAudience`, `TestPermissionPerRoute`, `TestWriteWithoutReason422`, `TestKillSwitchBodyRejects`, `TestCreateAdjustmentUsesTokenSubject`, `TestAdjustErrorsMapToStatus`, `TestReadErrorsMapToStatus`, `TestEmptyListsAreArrays` (`internal/server/staff`), `TestStaffApproveFlowEndToEnd` (`cmd/admin`) |
| Staff API limit per staff user (intent 0021): writes [10]/min with burst [5] (the 11th write inside a minute → 429 `RATE_LIMIT_EXCEEDED` + `Retry-After`), reads [120]/min on their own budget, another user untouched, tokens refill on the injected clock, unauthenticated calls 401 not 429, idle keys evicted; every staff operation documents its 429; configured burst reaches the router | `TestStaffWriteLimit`, `TestStaffReadLimit`, `TestUnauthenticatedIsNotLimited`, `TestStaffRoutesDocumentRateLimit` (`internal/server/staff`), `TestBurstThenRefill`, `TestRefusalCostsNothing`, `TestKeysAreIndependent`, `TestIdleKeysAreEvicted` (`internal/platform/ratelimit`), `TestTooManyRequests` (`internal/platform/httpx`), `TestLoadAdminDefaults`, `TestLoadAdminRejects` (`internal/platform/config`), `TestStaffApproveFlowEndToEnd` (`cmd/admin`) |
| Monthly report: D.9 movement adds up (difference reported, job exits 1), Lao month bounds, locked/write-off/funder lines, growth alert, stored once and never changed, unfinished month refused, download needs `bp.report` and returns the stored bytes + sha256 | `TestMonthlyReportTotals`, `TestMonthlyReportEmptyMonth`, `TestMovementDifferenceIsReported`, `TestGrowthAlert`, `TestReportRunIsNotOverwritten`, `TestMonthlyRefusesUnfinishedMonth`, `TestMonthlyBuildsOnceWithTrend` (`internal/report`), `TestLaoMonthBounds` (`internal/earn`), `TestReportFactsOnPostgres`, `TestLockedPointsAgreeWithTheWalletView`, `TestReportRoleCannotChangeTheLedger` (`internal/report/pgrepo`), `TestRunFailsOnMovementDifference` (`cmd/report`), `TestReportDownloadNeedsPermission`, `TestReportCSVDownload` (`internal/server/staff`) |
| Ledger picture views (intent 0027, 00020): given per Lao month, category and funder; end totals (redeemed, refunded, expired, taken back, admin debits, written off); sponsor statement (given, taken back by the reversed entry's funder); picture adds up (given + refunded − ends = wallets); 16:59 vs 23:30 UTC on the last day for the Lao month; read as `points_report` and `points_admin`, never `points_app`; a month equals the report's movement | `TestLedgerPictureViews`, `TestLedgerPictureMatchesTheReport` (`internal/report/pgrepo`), `TestEveryTableHasRuntimeGrants` (`internal/ledger/pgrepo`) |
| Phone and device ids: stored when sent, NULL and still paid when absent, > 128 bytes refused | `TestEntryStoresPhoneAndDevice`, `TestEventWithoutDeviceStillPays`, `TestDeviceIDTooLongRejected` (`internal/ledger`), `TestEntryStoresPhoneAndDeviceOnPostgres` (`internal/ledger/pgrepo`) |
| Phase 1a money tables (00014), before any code writes them: a voucher is issued only against its own spend entry, keeps its copied price and split, closes once (user cancel within 24 h, redeem only with its own redeemed scan and a bill at or above the minimum, one redeemed scan per voucher), is never deleted; wheel prizes cost no points; scans and creator cash are append-only; creator cash sign by kind, post-day amount = quantity × rate, one row per post per day, payouts need a second approver, adjustments a reason; role grants per program | `TestVoucherRules`, `TestCreatorCashRules`, `TestSpendTableGrants` (`db`) |

Not yet built, so no test yet: the spend and creator-cash code (its tables are tested above).
Each lands with its test when its intent is built.
