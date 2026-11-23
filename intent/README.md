# intent/

One folder per change: `intent/<4-digit id>-<slug>/`. Each stage adds one file and commits it; the
next stage starts by reading it. The chain of commits is the audit trail.

| File | Stage | Written by | Approved by | Starts |
|---|---|---|---|---|
| `intent.md` | Plan | Originator with Claude (`/intent`), or `band-breach.yml` for a monitor alert | Product owner: merges the PR that adds or changes it | Design |
| `spec.md` | Design | Claude from the accepted intent: `spec-on-intent.yml` opens a draft PR (or `/spec` by hand) | Product owner; tech lead for money or security | Plan mode |
| `plan.md` | Build | Engineer + Claude in plan mode (`/plan`) | Engineer; tech lead for money changes | Implementation |

**Acceptance** is the product owner merging the PR that adds or changes `intent.md` into
`develop`; a status line written by the author is not acceptance. That merge starts
`.github/workflows/spec-on-intent.yml`, which runs `/spec` for every changed intent folder without a
`spec.md` and opens a draft PR `docs(intent): spec for <folder>`. The spec PR is reviewed and
merged like any other.

Every code PR names its folder with `Intent: intent/NNNN-slug` in the body (or
`Plan: n/a — <reason>`); CI `plan-sync` checks that its `plan.md` moves with the code, and the AI
review reads that folder's `spec.md` and `plan.md`.

Templates: `intent/_template/`. Next id: the highest folder number + 1.

Source of truth: this repo for the artifacts. A Jira ticket, if one exists, is linked in the
`Record:` line of `intent.md`, and the ticket holds a link to the commit.

An incident starts here too, as a new `intent.md` with `Origin: incident`. A monitor alert does it
automatically: when `cmd/monitor` opens an alert it sends a `band-breach` repository dispatch, and
`.github/workflows/band-breach.yml` diagnoses it read-only with the `write-intent` skill and opens a
draft PR adding `intent/NNNN-<slug>/intent.md` with `Origin: monitor` and the evidence
(`ops/bands.yaml`, `ops/monitor.md`). The product owner accepts or closes it like any intent.
