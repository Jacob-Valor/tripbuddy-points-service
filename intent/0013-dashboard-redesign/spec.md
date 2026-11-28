# Spec: Points dashboard redesign (from intent.md 2026-11-24)
Status: draft. Skills applied: ui-design-system, design-qa, frontend-design, appllama-app-design-skill
(reference research not run: Appllama MCP not connected).

The look is fixed by `draft.html` in this folder (open it from `/tmp/bp-redesign` with its assets, or
read the CSS). Where this spec and the draft disagree, this spec wins.

## Requirements
1. **Tokens.** Colours, type, spacing, radii and motion come only from CSS variables in
   `src/styles/index.css`, copied from the draft's `:root` / `[data-theme="dark"]` blocks:
   - accent `#FFD23F` [primary action, active nav, focus ring only]; accent hover `#F5C623`;
   - one warm-grey family; light `--bg #f7f6f3 --surface #fff --raised #fbfaf8 --line #e7e4de
     --line-strong #d6d2ca --ink #1c1a17 --ink-2 #4a4640 --muted #6b665e`; dark as the draft;
   - status colours red/green/orange used only for status;
   - type [11 12 13 14 16 18 24 32] px, body 14, line-heights [1.25 1.35 1.55];
   - spacing 4 px grid [4 8 12 16 20 24 32 40 48 64]; radii [6 nested, 8 control, 12 card, 999 pill];
   - fonts Noto Sans + Noto Sans Lao (Latin and Lao), JetBrains Mono for ids and keys.
   No raw hex or px font size in components (Tailwind theme maps them).
2. **No colour transitions.** Only transform press feedback (scale .97 on buttons, ≤150 ms) and
   the drawer slide animate.
3. **Shell.** Sidebar groups: Monitor (Overview, Alerts), Points (Adjustments, Wallets, Monthly
   report), Controls (Kill switches). Items the session can't use are hidden (as today). Count
   badges: open alerts (red) on Alerts, pending adjustments (orange) on Adjustments.
   ≥1100 px: full sidebar; 601–1099: icon rail with tooltips; ≤600: drawer from a menu button
   (Esc and scrim close it, focus moves to the first link). Non-prod environments show a striped
   strip "DEV ENVIRONMENT · test data · changes here never reach users" (short form ≤600 px).
4. **Top bar.** Breadcrumb (group › page), search button (⌘K / Ctrl+K / "/"), alert bell with
   count linking to Alerts, account menu: Profile, theme (Auto/Light/Dark), language (ລາວ/English),
   Sign out.
5. **Search palette.** Lists pages the session can open and, when the query looks like a user id
   [`^u_\w+$` or ≥ 6 chars without spaces], "Open wallet <query>". Arrow keys, Enter, Esc. No
   backend search.
6. **Sign-in.** Centred card (400 px; full width −32 px ≤600) on `--bg` with a 24 px dot grid
   fading out from the centre, two dashed routes with stop dots and two map pins (SVG, line
   colour), the six buddies above the title. Motion: dashes drift, one dot travels each route,
   pins bob 3 px, buddies idle and blink with both animations preloaded and swapped by
   visibility, blink only at an idle loop end. All motion pauses when the page is hidden and is
   off under Reduce Motion. Footer: "Staff only · access is granted by your team lead".
   Behaviour of the form (redirect, errors, safeRedirect) unchanged.
7. **Overview.** Status card first: "N alerts need attention" with each open alert (severity
   pill P1/P2/P3, summary, rule in mono, opened time, acked_by if set, Runbook link to
   `ops/monitor.md` on GitHub) or "All clear" with one buddy; then three tiles (open alerts,
   waiting for a second person, kill switches off) linking to their pages; then the latest five
   adjustments. Loading: skeletons shaped like the final cards. Error: inline "Can't reach the
   points service" with Retry (refetch) and the last data marked stale.
8. **Adjustments.** Status tabs All/Waiting/Approved/Rejected with counts from the loaded list;
   text filter on user id or reason; status pills; New adjustment opens a right side sheet
   (existing form and rules: > 1000 points needs a second person). Detail page: requester vs
   approver view as today, approve/reject with reason dialog, amount in points and LAK (1 point
   = 10 LAK).
9. **Wallets.** Lookup page (user id input + recent lookups from localStorage, max 5). Wallet
   page: three figures balance / spendable / locked, last activity, entries table (type pill,
   amount ±, reason, rule or source, time), type filter chips, "Load older" via `next_before`,
   empty state. Copy-id buttons on ids.
10. **Kill switches.** Table with a toggle per switch (permission `bp.kill_switch`), confirm dialog
    with reason (≥ 5 chars, as today) showing Live → Off; "Switch off another key" opens the
    same dialog with a key field.
11. **Alerts, Monthly report.** Restyled to the shared table and pill components; behaviour as today.
12. **Profile.** Name/subject, permissions from `/admin/me` grouped by prefix, session expiry
    countdown, theme and language preferences. No recent-actions section.
13. **Lao.** Every visible string is an i18n key with an `lo.json` entry; Lao text never clips
    (line-height 1.55, no fixed-height text boxes).
14. **Quality gates.** design-qa `finish_lint.py` 0 HIGH; `rendered_audit.py` 0 BLOCKER on every
    route in light and dark; no horizontal overflow at 320 px; `bun run budget` ≤ 150 KB; all
    interactive elements reachable by keyboard with a visible focus ring.

## Design
No endpoint, table, job or setting changes. Lottie buddies: 12 JSON files (6 × idle, blink) from
`tripbuddy-app/assets/lottie/buddies` copied to `web/public/lottie/buddies/`; `lottie-web`
(svg renderer, light build) loaded with a dynamic import on the sign-in route only, so it stays
out of the first-screen budget for signed-in pages.

## Money and security check
Unchanged: amounts are shown, never computed for writes; approve/reject and kill-switch calls and
their permission checks are the 0012 ones. The palette's wallet jump only navigates to
`/wallets/$userId` (route param, encoded by the router). Runbook link is a fixed URL with
`rel="noopener"`.

## Areas of concern
- Sign-in is the first screen for signed-out staff; the lottie chunk must not block the form
  (form renders first, buddies fade in when ready; a failed load leaves the space empty).
- Alert acknowledgement is visible in the draft but has no endpoint: shown read-only (`acked_by`).

## Open questions carried from intent.md
None.
