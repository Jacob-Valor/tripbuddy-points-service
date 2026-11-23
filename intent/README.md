# intent/

One folder per change: `intent/<4-digit id>-<slug>/`. Each stage adds one file and commits it; the
next stage starts by reading it. The chain of commits is the audit trail.

| File | Stage | Written by | Approved by | Starts |
|---|---|---|---|---|
| `intent.md` | Plan | Originator with Claude (`/intent`) | Product owner: merge of the intent PR | Design |
| `spec.md` | Design | Claude from the accepted intent (`/spec`) | Product owner; tech lead for money or security | Plan mode |
| `plan.md` | Build | Engineer + Claude in plan mode (`/plan`) | Engineer; tech lead for money changes | Implementation |

Templates: `intent/_template/`. Next id: the highest folder number + 1.

Source of truth: this repo for the artifacts. A Jira ticket, if one exists, is linked in the
`Record:` line of `intent.md`, and the ticket holds a link to the commit.

A breached control band (`ops/bands.yaml`) or an incident also starts here, as a new `intent.md`
with `Origin: monitor` or `Origin: incident`.
