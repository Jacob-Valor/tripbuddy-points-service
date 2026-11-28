---
description: Write spec.md from an accepted intent.md
argument-hint: <intent folder, e.g. intent/0001-points-ledger>
---
Read $ARGUMENTS/intent.md and produce a requirements and design spec for this repo, following
intent/_template/spec.md. Apply the skills available to you (ledger-money-rules for anything that
moves points) and the product spec sections the intent cites (current draft: docs/spec-source.md).
Write it as $ARGUMENTS/spec.md. Describe clearly any areas of concern, especially where you cannot
satisfy contradicting rules, and name the policy owner for each. Do not write code.
