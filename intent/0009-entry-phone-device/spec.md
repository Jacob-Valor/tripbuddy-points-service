# Spec: Phone and device ids (from intent.md 2026-11-24)
Status: accepted. Skills applied: none.

## Requirements
1. `post.created` `data.phone_id` and `data.device_id` are optional strings of 1–128 bytes; longer → 422.
2. When present they are stored on the earn entry; when absent the columns are NULL and the post earns as before.

## Design
Migration 00010 (nullable columns with length CHECKs, partial index on `device_id`); `earn.PostCreated`
fields; `ledger.NewEntry.PhoneID/DeviceID`; `InsertEntry` writes them; `docs/events.md`.

## Money and security check
No rule change; amounts unchanged. Ids are pseudonymous; no phone number is stored.

## Areas of concern
None.

## Open questions carried from intent.md
Meaning of `phone_id`.
