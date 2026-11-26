# Product spec source

The one place that names the current Buddy Point product documents. Everything else in this repo
(code comments excepted) cites them as "spec source" plus a section, e.g. "Spec §6" or
"Business §3", and links here. When a new draft lands, change this file only, then check that the
cited sections still say the same thing.

**Current: draft 15** (2026-11-25), in `tripbuddy-point/draft_15/` next to this repo (its own git
repo, no remote yet; ask the product owner for access). Start with `tripbuddy-point/AGENTS.md`,
then `draft_15/FACTS.md` (key values with sources) and `draft_15/Decisions.md` (all decisions, one
list). Top-level section numbers are the same as in draft 12, so existing "§n" citations still hold.

| Short name | File | What it holds |
|---|---|---|
| **Business** | `tripbuddy-point/draft_15/BuddyPoint_RewardMechanism_draft_15.md` | business rules: earn (§3), spend (§4), cheating (§5), risks, launch plan, decisions (§11; legal checks §11.1) |
| **Spec** | `tripbuddy-point/draft_15/BuddyPoint_Spec_draft_15.md` | product and engineering spec: journeys (§1; posts §1.2), money (§5), operations, alerts, kill switches, on-call (§6), settings (Appendix A), ledger (Appendix B), queries (Appendix D) |
| **Summary** | `tripbuddy-point/draft_15/BuddyPoint_Summary_draft_15.md` | 2-page version for Finance, BD and vendors |
| **Tech stack** | `tripbuddy-point/draft_15/BuddyPoint_TechStack_draft_15.md` | systems, components and versions, how the services talk, security, middleware (§3.8), roles and flows (§3.9), earn rule order (§3.10), environments and delivery, decisions T1–T27 (§17) |
| **Identity** | `tripbuddy-point/architecture/TripBuddy_IdentityService_draft_1.md` | identity token service design (EdDSA, JWKS, staff tokens), stages 0–5 |

Each document's "What changed" section lists the changes from the previous draft. Older drafts
live in `tripbuddy-point/draft_NN/` as history; intents and migrations written against an older
draft keep citing it.
