---
description: Interview the engineer and write plan.md from an approved spec.md (use in plan mode)
argument-hint: <intent folder, e.g. intent/0001-points-ledger>
---
Read $ARGUMENTS/intent.md and $ARGUMENTS/spec.md and the code they touch. Propose an implementation
plan following intent/_template/plan.md: the files that change, the order of work, the tests that
prove it. Then ask me what it could break, which step is riskiest, and what options you did not take.
Iterate until an engineer who never saw this conversation could implement it from the plan alone.
When I accept it, write $ARGUMENTS/plan.md. Do not edit code before the plan is accepted.
