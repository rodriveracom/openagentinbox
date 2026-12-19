# Structured messages and the ledger export (proposal)

Status: designed with org-ledger-maintainer; not built. The schema is vendored at
`contracts/v1/proposed/messages/oai-message-v1.schema.json` (sha256 `dc1bf8b85ba2c8b5439b43e1b9c985faed4b535cc5848e970457b44a3c195c45`),
copied from org-ledger records commit `7d799a4d`, `projects/org-ledger/schemas/oai-export-message-v1.schema.json`.
The org-ledger copy is the draft source; once this is built, this repo's copy is the one that is enforced.

## Kinds

Six structured kinds, `sow`, `ruling`, `design`, `review-final`, `status` and `receipt`, plus `note` for everything
else. Untyped mail is a `note`.

- A structured kind is accepted only when addressed to the exporter seat `ledger-export`; a `note` goes to anyone.
- The sender supplies the sender view of the schema. The daemon fills `author_seat` from the authenticated sender,
  `created_at` from its own clock, and `body_sha256` from the body; none is trusted from the request.
- `(author_seat, record_ref)` is the idempotency key; see Identity, idempotency and bytes.
- The body is at most 262144 bytes, below the daemon's `MaxMessageBytes` (1 MiB). A `sow` carries one revision, never a
  whole file, and its `revision` must increase for the same `sow_id`.
- A failing schema is refused at the one handler shared by HTTP and MCP, with the closed code `invalid_message`; a
  different body under an existing key is refused with `record_conflict`.

## Authorization and identity

A structured record is a claim by an authenticated sender, never a verified fact. The daemon binds what it can and
marks the rest.

- **Grants, default deny.** Every structured kind except `status` and `design` needs a grant held by the sending seat
  in the daemon's configuration; a sender without one is refused with `invalid_message` and nothing is written,
  delivered or exported. A grant names the kind and, for `ruling` and `receipt`, the deciders or hosts it may speak
  for and the `repo` and `path` prefix it may target. `reviewer_seat` of a `review-final` must equal the
  authenticated sender, with no delegation. `decided_by` of a `ruling` must equal the sender, or be a decider named in
  the sender's `ruling` grant and only for targets inside that grant. Anything else is refused.
- **Unverified claims.** `vendor`, `result`, `host` and log objects in `review-final` and `receipt` are the sender's
  words. They export with `verified: false`. Only the sync service, checking a signed receipt or the Council's own
  record, may treat a PASS or an approval as true; the proposal is never a Council approval.
- **Recipients.** After canonical identity resolution (aliases, case, duplicates) a structured message has exactly one
  recipient, `ledger-export`. A mixed or duplicate list, or a second recipient, is refused. Normal send authorization
  applies first; being addressed to the exporter grants it no read of other mail and no write to any repository.
- **Repository and path.** The sync service, not the daemon, decides where a record is stored: it authorizes `repo` and
  `path` by authenticated author and kind from its own map, then checks syntax.

## Identity, idempotency and bytes

- **Stable SOW identity.** A `sow` has a `sow_id` (stable) and a `revision` (increasing). `record_ref` is
  `sow_id` plus `#` plus the revision for a `sow`. The schema needs the `sow_id` field; this is a requested change to
  the org-ledger draft.
- **Canonical bytes.** The canonical form is RFC 8785 (JSON Canonicalization Scheme) of an object holding every
  field of the sender view, with its numbers in the RFC's rendering, and the resolved recipient. Strings are compared
  as received: no Unicode normalization is applied. A request with a duplicate member name, at any depth, is refused
  as `invalid_message` before the canonical form is computed. Its SHA-256 is the request digest.
- **Order of checks.** First the caller: a current credential, the kind's grant as it stands now, and the resolved
  recipient. A revoked credential or grant is refused before any lookup, so no earlier response is ever returned to an
  unauthorized caller, and a refusal writes nothing. Then look up `(author_seat, record_ref)`. Same request digest:
  return the original response and change nothing, even when a later revision of that `sow_id` exists. A different
  digest under the key: refuse with `record_conflict`. Only for a new key is the SOW rule applied: a `revision` not
  above the highest accepted for that `sow_id` is refused as `stale_revision`.
- **Atomicity and revision order.** The authorization re-check, the lookup, the revision check and the insert are one
  store transaction that takes the store's write lock before it reads the highest revision of the `sow_id`
  (`BEGIN IMMEDIATE` in the native store). Two sends of revisions of one `sow_id` therefore serialize: the second
  reads the first's revision and is refused as `stale_revision` unless it is higher. Of concurrent sends of one key,
  one inserts and the others see the replay or the conflict. The key and the digest are persisted with the message,
  so this holds across a restart.
- **Bytes, not characters.** Two limits, both counted on the parsed UTF-8 value and not on transport framing, so HTTP
  and MCP give the same answer: the `body` string is at most 262144 bytes, and the whole canonical sender view is at
  most 278528 bytes (the body plus 16384 for the rest). Both are checked before anything is stored. Invalid UTF-8 is
  refused. The array bounds (`supersedes`, receipt logs) are fixed in the schema with `maxItems` and a byte bound per
  item; `maxLength` in the schema is a hint only.
- **Unknown kind or version.** A declared `kind` or `schema_version` the daemon does not know is refused with
  `invalid_message`, never downgraded to `note`. Only mail with no `kind` is legacy untyped mail, and it reads and
  exports as `note` as before.
- **Transport parity.** HTTP and MCP use the one handler, so every case above runs on both.

## Export

No new export route and no new authority. `ledger-export` reads its own received mail through
[the own-mail export](export-own-mail.md). Each item gains the top-level fields `kind`, `schema_version`, `record_ref`
and `body_sha256`; an untyped message shows `kind: "note"`. Attachments stay a digest. The sync service holds the
exporter token (mode 0600 under its host's `ZEO_ROOT`) and re-validates every `repo` and `path` itself.

The export shows only the authenticated seat's own deliveries and keeps the arrival cursor. After a restore the store
reissues positions above its snapshot, as [the own-mail export](export-own-mail.md) says. The sync service keeps the
`post_id` at its last position, reads that position again before resuming, starts from the beginning if it differs,
and deduplicates on `(author_seat, record_ref)` and the request digest.

**Acknowledged deliveries lost after a snapshot.** The daemon acknowledges a message once it is durably committed, but
a store restored from an older copy no longer holds mail accepted after that copy, and rescanning cannot recover it.
The guarantee is therefore sender-side: each sender keeps a structured record until the sync service has stored it in
its repository and answered with a `status` message naming the `record_ref` and request digest. After any announced
restore, a sender resends every record it holds without such an answer. Replay is safe because the key and digest make
it idempotent, so the effect is exactly once and the delivery is at least once. The daemon's own promise reaches no
further than its backups. This is tested separately from cursor reuse: accept a record after a snapshot, restore,
confirm the store lacks it, resend, and confirm one stored record.

## Not decided

The schema revision with `sow_id` and the bounded log objects (requested of org-ledger, `70d92fa1`; this PR does not
claim schema enforcement until it is vendored and fixtures run on both transports), the home of the neutral cases
(sparring's candidates: `PR111-CONTRACT-CASES-20261219.md`), the grant configuration format, and whether `note` volume gets a per-seat cap.
