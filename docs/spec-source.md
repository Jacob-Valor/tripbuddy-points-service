# Product spec source

The one place that names the current Buddy Point product documents. Everything else in this repo
(code comments excepted) cites them as "spec source" plus a section, e.g. "Spec §6" or
"Business §3", and links here. When a new draft lands, change this file only, then check that the
cited sections still say the same thing.

**Current: draft 16** (2026-11-26), in `tripbuddy-point/draft_16/` next to this repo (its own git
repo, no remote yet; ask the product owner for access). Start with `tripbuddy-point/AGENTS.md`,
then `draft_16/FACTS.md` (key values with sources) and `draft_16/Decisions.md` (all decisions, one
list). Top-level section numbers are the same as in draft 12, so existing "§n" citations still hold.
Draft 16 changes no points rule; it adds identity, staff-security and operations decisions (T28–T39,
ID7–ID18) and moves the launch dates (T39). Points-side work it adds: read `amr` / `auth_time` and
answer 403 `STEP_UP_REQUIRED` (T36), the `user.banned` consumer before 1a (T4), the `iss` check.

| Short name | File | What it holds |
|---|---|---|
| **Business** | `tripbuddy-point/draft_16/BuddyPoint_RewardMechanism_draft_16.md` | business rules: earn (§3), spend (§4), cheating (§5), risks, launch plan, decisions (§11; legal checks §11.1) |
| **Spec** | `tripbuddy-point/draft_16/BuddyPoint_Spec_draft_16.md` | product and engineering spec: journeys (§1; posts §1.2), money (§5), operations, alerts, kill switches, on-call (§6), settings (Appendix A), ledger (Appendix B), queries (Appendix D) |
| **Summary** | `tripbuddy-point/draft_16/BuddyPoint_Summary_draft_16.md` | 2-page version for Finance, BD and vendors |
| **Tech stack** | `tripbuddy-point/draft_16/BuddyPoint_TechStack_draft_16.md` | systems, components and versions, how the services talk, security, middleware (§3.8), roles and flows (§3.9), earn rule order (§3.10), threat model (§5.5), backups (§7), observability (§9), environments and delivery, decisions T1–T39 (§17) |
| **Identity** | `tripbuddy-point/architecture/TripBuddy_IdentityService_draft_3.md` | identity design (EdDSA, JWKS, staff tokens, staff MFA, tables, SLOs; token service now, full identity staged after, T40), ID0–ID24 |
| **Playbooks** | `tripbuddy-point/draft_16/BuddyPoint_Playbooks_draft_16.md` | on-call: what to do per alert, P1–P4 escalation |

Each document's "What changed" section lists the changes from the previous draft. Older drafts
live in `tripbuddy-point/draft_NN/` as history; intents and migrations written against an older
draft keep citing it.
