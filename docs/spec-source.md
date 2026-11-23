# Product spec source

The one place that names the current Buddy Point product documents. Everything else in this repo
(code comments excepted) cites them as "spec source" plus a section, e.g. "Spec §6" or
"Business §3", and links here. When a new draft lands, change this file only, then check that the
cited sections still say the same thing.

**Current: draft 12** (2026-11-23), in the `tripbuddy-point/` folder next to this repo (not in git
here; ask the product owner for access).

| Short name | File | What it holds |
|---|---|---|
| **Business** | `tripbuddy-point/BuddyPoint_RewardMechanism_draft_12.md` | business rules: earn (§3), spend (§4), cheating (§5), risks, launch plan, decisions (§11; legal checks §11.1) |
| **Spec** | `tripbuddy-point/BuddyPoint_Spec_draft_12.md` | product and engineering spec: journeys (§1; posts §1.2), money (§5), operations, alerts, kill switches, on-call (§6), settings (Appendix A), ledger (Appendix B), queries (Appendix D) |
| **Summary** | `tripbuddy-point/BuddyPoint_Summary_draft_12.md` | 2-page version for Finance, BD and vendors |
| **Tech stack** | `tripbuddy-point/BuddyPoint_TechStack_draft_12.md` | systems, components and versions, how the services talk, environments and delivery |

Each document's "What changed" section lists the changes from the previous draft. Older drafts
stay in the folder as history; intents and migrations written against an older draft keep citing
it.
