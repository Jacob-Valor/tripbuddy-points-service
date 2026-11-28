---
name: write-intent
description: Turn an idea, ticket, alert or incident into intent/<id>-<slug>/intent.md. Use when someone describes a problem or feature for the Buddy Point service, or when a control band in ops/bands.yaml is breached.
---
# Write an intent

1. Ask until you know: the problem, who is affected, what better looks like, constraints, out of
   scope. Ask one question at a time; plain words, no story points.
2. Check the current product spec (files named in `docs/spec-source.md`) for an existing rule or
   decision on the topic and quote its section.
3. Pick the next id: the highest folder number in `intent/` + 1.
4. Write `intent/<id>-<slug>/intent.md` from `intent/_template/intent.md`. Keep the originator's own
   words for the problem. Status: draft.
5. Show it to the originator and fix what they correct.
6. Do not write `spec.md` or code. The product owner accepts the intent by merging its PR.

**Monitor alert, no one to ask** (`band-breach.yml`, non-interactive): skip step 1's questions and
step 5. Read the alert payload (rule, severity, fingerprint, summary, opened_at), the rule in
`ops/monitor.md` and `ops/bands.yaml`, and the code behind it, read-only; you have no database
access. Write the problem from the evidence, set `Origin: monitor`, quote the payload, and list
what a person must check (queries to run, accounts to look at) under "Open questions". The product
owner accepts or closes the draft PR.
