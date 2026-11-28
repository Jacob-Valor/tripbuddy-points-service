# Intent: Static server for the points dashboard
Author: zhang (Paper Plane). Origin: idea. Record: none. Status: accepted.

## Problem
The staff dashboard (AdminDashboard draft 1) needs a host. nginx would add a second web server to
operate; the points images are Go on distroless.

## Proposed outcome
`cmd/dashboard` serves the built app from the binary (embedded), with strict security headers.

## Affected users and systems
Staff, the cluster (one more small Deployment), this repo's image build.

## Constraints
D1 (staff-only host), D2 (network); no secrets in the browser; same origin as the staff API.

## Out of scope
The app itself (web tasks), ingress and DNS (deploy task).

## Open questions
D2 zero-trust vs IP allow-list (owner: CTO).
