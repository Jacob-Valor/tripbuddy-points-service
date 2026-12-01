# Plan: Points dashboard redesign (from spec.md 2026-11-24)
Status: built; merged to develop in #6 (2026-11-28). Departure: the badge primitive is `web/src/components/ui/pill.tsx`. Accepted by: <name>, <date>.

> **For agentic workers:** REQUIRED SUB-SKILL: superpowers:subagent-driven-development (recommended)
> or superpowers:executing-plans. Steps use `- [ ]` for tracking.

**Goal:** rebuild the 0012 dashboard's look and layout to `spec.md` without changing what it calls.
**Architecture:** tokens in `index.css` (Tailwind v4 `@theme`), shared primitives in
`src/components/ui`, the shell in `AppShell.tsx`, one task per screen group. Pure logic (nav
visibility, palette matching, blink scheduling, entry filtering) lives in small `.ts` files with
`bun test`; screens are checked in the browser and by the design-qa scripts.
**Tech stack:** React 19, TanStack Router/Query/Table, Tailwind v4, Radix, lucide-react, bun test,
Playwright; new deps `@fontsource-variable/noto-sans`, `@fontsource-variable/jetbrains-mono`,
`lottie-web`.
**Spec:** `intent/0013-dashboard-redesign/spec.md`.

## Global constraints
- `bun` only (`bun add --exact`, `bun run`); commit `bun.lock` with each dependency.
- Branch `feature/dashboard-redesign`; never push (the human pushes and opens the draft PR).
- Every new visible string: key in `en.json` and `lo.json` (spec 13).
- Token values exactly as spec 1; no raw hex / px font sizes in `.tsx`.
- Never run `tsc -b` (it writes `.js` next to every source); use `bun run typecheck`.
- After each task: `bun run typecheck && bun test && bun run lint` green before the commit.

## Review focus
1. Lao strings in narrow places (pills, nav, tiles): long Lao labels must wrap, not clip. Check each
   screen in Lao at 320 px.
2. A session missing a permission: nav items, palette entries, toggles and the New adjustment
   button stay hidden (pin in Task 2 and Task 5 tests).
3. The points API down or slow: every screen shows its skeleton, then the inline error with Retry;
   cached data stays visible marked stale (Task 4 owns the shared `QueryState` component).
4. Wallet ids with odd characters (`/`, `%`, spaces) typed into lookup or the palette: route param
   encoded, never a path escape (Task 3 test).
5. Reduce Motion and hidden tabs: no animation runs on sign-in (Task 7 test on the scheduler).

---

## Files that change
| File | Task |
|---|---|
| `web/src/styles/index.css` | 1 |
| `web/src/components/ui/{button,badge,input,dialog,skeleton}.tsx`, new `card.tsx`, `pill.tsx`, `sheet.tsx`, `segmented.tsx` | 1 |
| `web/src/components/AppShell.tsx`, new `components/shell/{nav.ts,nav.test.ts,Sidebar.tsx,TopBar.tsx,AccountMenu.tsx,EnvStrip.tsx}` | 2 |
| new `components/shell/{palette.ts,palette.test.ts,SearchPalette.tsx}` | 3 |
| `features/overview/components/*`, new `components/QueryState.tsx`, `routes/_staff/index.tsx` | 4 |
| `features/adjustments/**`, `routes/_staff/adjustments/*` | 5 |
| `features/wallets/**` (new `filter.ts` + test), `routes/_staff/wallets/*`, `features/kill-switches/**`, `routes/_staff/kill-switches.tsx` | 6 |
| `routes/login.tsx`, `features/auth/components/SignInForm.tsx`, new `features/auth/components/{LoginBackground.tsx,Buddies.tsx,blink.ts,blink.test.ts}`, `public/lottie/buddies/*.json` | 7 |
| `features/alerts/**`, `features/reports/**`, new `routes/_staff/profile.tsx`, `features/profile/**` | 8 |
| `src/locales/{en,lo}.json` | every task |
| `e2e/*.spec.ts` | 9 |

## Order of work

### Task 1: Tokens and primitives
- [ ] `bun add --exact @fontsource-variable/noto-sans @fontsource-variable/jetbrains-mono`.
- [ ] Rewrite `index.css`: import both fonts; `@theme` maps spec 1 values (`--color-bg/surface/raised/
  line/line-strong/ink/ink-2/muted/accent/accent-hover/red/red-bg/green/green-bg/orange/orange-bg`,
  `--text-2xs…3xl`, `--radius-nested/control/card/pill`, `--font-sans/mono`); dark values under the
  existing `[data-theme="dark"]` and `prefers-color-scheme` selectors (keep `theme.ts` contract).
- [ ] Primitives: `Button` variants `primary` (accent), `secondary` (outline), `ghost`, `danger`;
  sizes `sm` 32 / `md` 36 / `lg` 40; `active:scale-[.97]`, no colour transition. `Pill` tones
  `ok|warn|bad|neutral` with a 6 px dot. `Card` (radius card, padding 20 / 16 ≤820). `Sheet`
  (Radix Dialog, right side, 480 px). `Segmented` (radiogroup buttons, `aria-pressed`).
  Replace `Badge` usages with `Pill`, delete `badge.tsx`.
- [ ] Verify: `bun run typecheck && bun test`; open `/` in light and dark; commit
  `feat(web): warm-grey tokens and shared primitives`.

### Task 2: Shell (sidebar, top bar, account menu, env strip, drawer)
**Produces:** `visibleNav(session: Session | null): NavGroup[]` in `components/shell/nav.ts`
(`NavGroup = { key: "monitor"|"points"|"controls"; items: { to: string; key: I18nKey; perm: Permission; count?: "alerts"|"pending" }[] }`).
- [ ] Test `nav.test.ts`: reader with `["bp.read"]` gets no "Monthly report"; `["bp.read","bp.report"]`
  gets it; a group with no visible item is dropped; `null` session → `[]`.
- [ ] Implement `nav.ts`, then `Sidebar` (counts from `useOpenAlerts`/`usePendingAdjustments`),
  `TopBar` (breadcrumb from the matched route's group), `AccountMenu` (Radix DropdownMenu: Profile,
  `Segmented` theme via `applyThemePref`, language, Sign out), `EnvStrip` (from `config().environment`
  ≠ prod), breakpoints per spec 3; drawer with Esc, scrim, focus to first link.
- [ ] Verify at 1365 / 820 / 320 px; commit `feat(web): grouped sidebar, top bar and account menu`.

### Task 3: Search palette
**Produces:** `matchPalette(q: string, pages: PaletteItem[]): PaletteItem[]` where
`PaletteItem = { kind: "page"|"wallet"; label: string; to: string; params?: { userId: string } }`.
- [ ] Test `palette.test.ts`: `"adj"` → Adjustments first; `"u_e2e_179"` → a `wallet` item with
  `params.userId === "u_e2e_179"`; `"a b"` → no wallet item; `"../x%2F"` → wallet item whose
  `params.userId` is the raw string (router encodes it); empty query → all pages.
- [ ] Implement; `SearchPalette` (Radix Dialog, combobox/listbox roles, ↑↓ Enter Esc, ⌘K / Ctrl+K /
  "/" outside inputs). Commit `feat(web): search palette for pages and wallets`.

### Task 4: Overview and shared loading/error state
**Produces:** `<QueryState query={q} skeleton={node}>{(data, stale) => …}</QueryState>`.
- [ ] Implement per spec 7 (status card, tiles, latest five adjustments, all-clear buddy as a static
  PNG `public/mascot.png`, no lottie here). Runbook URL constant
  `https://github.com/paperplanehq/tripbuddy-points-service/blob/main/ops/monitor.md`.
- [ ] Verify with the dev backend: alert present, all clear (no alerts), backend stopped (error +
  Retry). Commit `feat(web): overview leads with what needs attention`.

### Task 5: Adjustments
- [ ] Test (extend `schema.test.ts` or new `status.test.ts`): `countByStatus(list)` returns
  `{ all, pending, approved, rejected }`; filter text matches user id or reason, case-insensitive.
- [ ] Tabs, filter, pills, `Sheet` for New adjustment (existing `NewAdjustmentDialog` form moved in),
  detail page layout per spec 8; New button hidden without `bp.adjust`.
  Commit `feat(web): adjustments with status tabs and a side sheet`.

### Task 6: Wallets and kill switches
- [ ] Test `filter.ts`: `filterEntries(entries, types)` keeps only the selected `type`s; empty
  selection keeps all.
- [ ] Wallet lookup (recent ids, max 5, localStorage `bp-recent-wallets`), wallet page per spec 9;
  kill-switch toggles + confirm dialog per spec 10. Commit
  `feat(web): wallet figures and kill-switch toggles`.

### Task 7: Sign-in page
**Produces:** `nextBlink(state: { loops: number; reduce: boolean; visible: boolean }): boolean` in
`blink.ts` (true on every second idle loop end, false if reduced motion or page hidden).
- [ ] Test `blink.test.ts`: loops 1→true, 2→false, 3→true; `reduce` → false; hidden → false.
- [ ] Copy the 12 buddy JSONs; `bun add --exact lottie-web`; `Buddies.tsx` imports `lottie-web/build/player/lottie_light`
  dynamically, two stacked layers per buddy, swap by `visibility` (draft logic), pause on
  `visibilitychange` and unmount. `LoginBackground.tsx`: dot grid + route SVG + CSS keyframes;
  `@media (prefers-reduced-motion)` off. Form renders before lottie resolves.
- [ ] Verify: `bun run build && bun run budget` ≤ 150 KB; record 12 s of frames in the browser, 0 blank
  buddy frames; light, dark, 320 px. Commit `feat(web): sign-in with the buddies and a route background`.

### Task 8: Alerts, Monthly report, Profile
- [ ] Restyle alerts and reports to `Card` + table + `Pill`. New `/profile` route: subject,
  permissions from `/admin/me` grouped by prefix, expiry countdown, theme/language.
  Commit `feat(web): profile page; alerts and report restyled`.

### Task 9: Lao, e2e and quality gates
- [ ] Fill any missing `lo.json` keys (a test asserts `Object.keys(lo)` equals `Object.keys(en)`).
- [ ] Update `e2e/*.spec.ts` selectors that changed (nav link names stay; toggles become switches);
  run `bun run e2e` against the compose stack.
- [ ] design-qa: `finish_lint.py web/src` 0 HIGH; `rendered_audit.py` 0 BLOCKER on every route,
  light and dark; 320 px overflow 0. Commit fixes as `fix(web): …`.

## Risks
- Riskiest: Task 7 bundle. `lottie-web` light is ~60 KB gzip; it must stay in a lazy chunk or the
  first-screen budget fails. Fallback: static PNG buddies (no motion), decided at Task 7 verify.
- e2e selectors (Task 9) break where controls change type (button → switch). Kept to Task 9 so each
  earlier commit still passes unit tests; e2e is red between Task 6 and Task 9.
- Not taken: shadcn re-generation (keeps the 0012 primitives, restyled); payments screens (out of
  scope, other service); alert acknowledgement (no endpoint).

## Proof
`bun run typecheck`, `bun test` (new: nav, palette, status counts, entry filter, blink, locale keys),
`bun run lint`, `bun run build && bun run budget`, `bun run e2e`, design-qa script outputs, and screenshots of
every route in light/dark at 1365 and 320 px.

## As built (2026-11-24)
Executed inline (superpowers:executing-plans), 14 commits `95fc908..523cbd7`, one fresh whole-branch
review (0 Critical; 4 Important + 2 promoted, all fixed with a test that failed first).

Departures from this plan:
- Adjustments tabs filter on the server (`status`, `limit=200`); only Pending shows a count, from the
  same query as the sidebar badge. Spec §8 asked for counts from one loaded list, but the server
  returns the 50 newest by default, so counts and the Waiting tab would silently miss older requests.
- Sheet lives in `ui/dialog.tsx`; `ReasonDialog` gained an `extra` slot (new kill-switch key).
- `Points` gained `signed`; `.num/.mono` sit in `@layer components`; the root keeps 16 px (a 14 px
  root shrank all rem spacing).
- Account-menu theme/language are menu radio items (keyboard); the profile page keeps `Segmented`.
- Permission words on Profile come from an explicit map (`t()` throws on unknown keys).
- Added: pre-existing fixes for the shared `["alerts"]` query key and for sign-out leaving staff on
  the page with cached data and recent wallet ids (`afterSessionChange`).

Proof (last run, after the review fixes): unit 59/59, e2e 7/7 against the compose stack, `bun run budget`
138.1 KB / 150, design-qa `finish_lint` 0 BLOCKER/0 HIGH, `rendered_audit` 40 snapshots (all routes incl.
sign-in and the Pending tab, light/dark, 1365/320 px) 0 BLOCKER, 0 px horizontal overflow at 320 px.
The 38 HIGH are sr-only legends/labels the tool counts as clipped.

Not done / known:
- Withdrawing your own request above 1,000 points returns 500: `adjust.Reject` lets the requester
  decide but migration 00007's CHECK `adjustment_second_person` forbids it (backend, needs its own
  intent).
- Deferred minors: fixed heights on tabs/segmented/nav links vs long Lao labels; Profile countdown
  reads the cached `/admin/me` expiry; palette hotkey over an open dialog; drawer focus trap;
  skeletons not announced; named breakpoints instead of `max-[600px]` literals.

## Follow-up: sidebar v2 and wallet v2 (approved drafts, 2026-11-24)
Drafts: `/tmp/bp-redesign/sidebar.html`, `/tmp/bp-redesign/wallet.html` (reviewed by the product
owner). Same API; one new query parameter use (`user_id` on `GET /adjustments`, already in the
contract).

1. Shared: `RUNBOOK_URL` in `lib/links.ts`; `agoParts(ms)` "20 s ago / 3 min ago" (tested);
   recent wallets read and written through `features/wallets/recent.ts` with a change event so the
   sidebar updates when a wallet opens (tested).
2. Sidebar: environment chip; Kill switches "N off" (red); Recent wallets (last 3); Runbooks link;
   status line ("N alerts open · checked X ago" / "All clear"); footer with subject, permission count
   and a collapse toggle remembered in localStorage (≥1100 px); `G` then `O/A/W/K/R` jumps
   (`nextGoto`, tested; ignored while typing, with modifiers or over a dialog).
3. Adjustments: `?user=` filters by member (`adjustmentsQuery(status, userId)`, tested).
4. Wallet: header (id, copy, last activity, "Open in adjustments", New adjustment); balance hero
   with spendable/locked bar; "Last 30 days" from loaded entries (`summarize`, tested; says when
   it only covers the entries loaded); activity grouped by Vientiane day (`groupByDay`, tested)
   with All/Earned/Spent/Adjustments/Expired; rail: waiting requests and recent staff adjustments
   for this member (`user_id`), "How points work"; empty and loading states.
5. Proof: unit tests above, e2e for the sidebar recent wallets, the wallet page and the member
   filter, design-qa sweep, budget.

As built: the sidebar, environment strip and top bar are pinned together (`--env-h`), so the
sidebar footer is never cut off below the strip. The wallet page replaced `WalletSummary` and
`EntriesTable` (`BalanceCard`, `Activity`, `MemberRail`). The keyboard theme e2e now waits for
focus after each arrow key: Radix moves focus a tick later, and fast presses were dropped under
full-suite load.
