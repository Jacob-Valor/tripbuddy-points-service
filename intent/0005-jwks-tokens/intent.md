# Intent: Verify backend tokens with JWKS (EdDSA)
Author: zhang (Paper Plane). Origin: idea. Record: none. Status: accepted.

## Problem
Every service that checks user tokens holds the backend's HS256 secret, so any of them can mint
tokens. Staff permissions for the points dashboard also need a token this service can trust.

## Proposed outcome
The backend signs with Ed25519 and publishes public keys (JWKS); this service only verifies.

## Affected users and systems
tripbuddy-backend (signs, publishes JWKS), this service (wallet route now; staff API next).

## Constraints
TechStack draft 13 T4; transition: HS256 keeps working until `JWKS_URL` is set.

## Out of scope
The backend side (keys, JWKS endpoint, `bp` claim); staff routes (intent 0007).

## Open questions
T4 decision date (owner: backend lead).
