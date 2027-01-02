# Changelog

## 0.17.0-alpha.13 (source candidate)

- Test offline Telegram decoding at its page, offset, size, number and nesting limits, and after a bad frame.
- Test that replay after lost projection acknowledgements reuses published records, and that event reads stop at a pending offset.
- Give the tmux seat test its own socket and end its server when the test fails.
- Fix an in-place upgrade from 0.16.0 refusing every signed request. 0.16.0 has a table named `seats`, so the new view of that name was never created. The view is now `mail_seats`, and the migration rehearsal checks views and signs in on the upgraded copy.
- Stream the bounded merge on older SQLite builds and verify first-page work in Python and Rust.
- Keep a confirmed historical Sent pane mounted across rapid clicks and out-of-order replies.
- Classify migration holds without printing SQL definitions. Include the focused browser journey in the native gate.
- Keep the native gate's scratch space in the gate account's own directory on macOS, where the runner root is read-only.
- See docs/OpenAgentInbox-Review-b731.md for the qualification checklist.

## 0.17.0-alpha.12 (source candidate)

- Charge merged full-text candidates before mailbox filtering. Jump across sparse history in one scan and keep duplicate copies out of the visible slice count.
- Preserve the confirmed Sent pane during same-account sibling navigation. Ignore unconfirmed history when a mailbox is missing from the roster.
- Compare ordinary indexes by SQLite metadata. Compare predicate and trigger tokens with literal preservation. Require the current definition for shared objects and retain legacy extensions.
- See docs/OpenAgentInbox-Review-6e27.md for qualification evidence and open gates.

## 0.17.0-alpha.11 (source candidate)

- Bound the grouped FTS candidate range before mailbox visibility checks and document partial pages for API and MCP clients.
- Restore historical Sent context from the authenticated desk response across changes to mailbox status and address.
- Reject offline copy drift and check trigger definitions, indexes, epoch uniqueness, lease fencing and FTS behavior during migration rehearsal.
- See docs/OpenAgentInbox-Review-81af.md for the local measurements and remaining native gates.

## 0.17.0-alpha.10 (source candidate)

- Resolve Sent links against the active sender and current address. Check stale hints and grouped conversations.
- Bound grouped FTS by seat endpoints and remove the 512-row planner switch.
- Write managed seat markers on creation, first lease, legacy renewal and managed rotation. Retired bearer credentials now return HTTP 401.
- Compare all ordinary source tables in the offline migration rehearsal. Check indexed rows in key order.
- Use multiprocess Chromium with process diagnostics. Limit gate compilation concurrency and record elapsed time and child peak memory.
- See docs/OpenAgentInbox-Review-4b7e.md for evidence and remaining release holds.

## 0.17.0-alpha.9 (source candidate)

- Update native test orchestration, fixture readiness, keyboard handling, Sent navigation, sparse search and lease policy.
- Bind OpenPassword configuration to an explicit origin. Disable unsupported mail-edge actions.
- Align product versions, verify prerelease manifests and check trust metadata on the open key.
- See docs/OpenAgentInbox-Review-9d41.md for the qualification return and unresolved work.

## 0.17.0-alpha.8 (source candidate)

- Consolidate the Rust engine, reader, client and connectors under openagentinbox with the original TypeScript console.
- Persist delivery and receipt events in Dostoevsky. Keep transactional state in SQLite pending full migration.
- Add scoped leases, indexed triage, search continuation, verified backup objects and draft conflict handling.
- Retire direct installers and host mutation. Production activation is blocked. See RUN.md.
- Fix the owner's request list calling every machine unpaired and unnamed: paired clients and claimed machine names are shown again, and a taken name says so.
- Fix `j` and `k` doing nothing while a sidebar button, such as Inbox or Sent, holds focus.

## Previous development history


### Earlier unreleased work

### Added
- The Rust client's `onboard --install-worker` installs the onboarding watcher as `ac.zeo.openagentinbox.onboard.ID`, and removes the Go client's `openagentinbox-onboard-ID` service for that workspace. A service file changed by hand is left in place. If the new service does not start, the earlier one is put back as it was.
- Settings → Updates shows the offered release's installer SHA-256, as the signed manifest gives it, and links to its release notes.

### Fixed
- The Rust client, which is not yet the released one, says when a mail notice that a tmux wake typed and could not submit may be left at the prompt. It does not erase it, because tmux cannot do that without risking text someone is typing. A busy marker no longer counts as delivery while the notice is still at the prompt.

## [0.16.0] - 2026-12-30

### Added
- The Rust client can take the agent from its tmux session: with `OPENAGENTINBOX_SEATS_DIR` naming the directory of profiles, a command needs no `--seat`, profile variable or borrowed `HOME`.
- The Rust client's `send-batch` sends several messages given as JSON lines on standard input.
- The Rust client's `migrate-paths` also moves the older wake logs under `~/Library/Logs/ac.zeo/openagentinbox/`, leaving a link.
- `ROUTES.md` maps each URL to the files that show and answer it.
- Settings → Updates lists the last twenty upgrades the updater started, and how each ended.
- A guide to [changing the public address](docs/change-origin.md) of a running workspace.
- The Rust client, which is not yet the released one, can install, refresh and remove the mail wake service (`notify serve install`, `refresh`, `uninstall`).
- The Rust client reads its files from `~/.config/ac.zeo/openagentinbox` when that exists, and `migrate-paths` moves them there, leaving a link at the old place and a checked copy. While both places hold files of their own, commands refuse and name both.
- Settings shows the installed release, offers a newer one and follows the upgrade, on a server that has the update service and the release key.
- Releases carry a signed manifest. `openagentinbox-update` checks, verifies, installs and rolls back a signed release.
- The installers set up the update service on Linux ARM64 hosts with glibc 2.39 or newer. An existing host, or one with its own proxy, has to route `/api/updates` and `/health` to it.
- A connector that carries OpenAgentInbox mail to Pomar, in `connectors/pomar`.

### Changed
- OpenAgentInbox is now licensed under AGPL-3.0-only; the Python client library stays MIT. This applies from here on: releases already published remain under the MIT License they were published with.
- Every page has its own address. The console opens on `/activity` and Settings on `/settings/about`; upgrading moved from About to `/settings/updates`, appearance is at `/settings/general`, mail at `/settings/mail` and adding an agent at `/agents/new`. Earlier `?tab=` links still open the same place.
- On a phone, the buttons in each Agents row stack as one column.
- Mail setup no longer asks to activate a domain that is already active.

### Fixed
- Two demo runs started at the same moment no longer both refuse to start.
- The Rust client no longer now and then reports a lock as taken just after releasing it, when it was starting another program at that moment.
- An upgrade is no longer recorded as interrupted when the updater cannot look at an update or install lock: the lock counts as held.

### Upgrading
- The upgrade accepts a running 0.15.0 as well as the earlier versions. The store does not change.
- Upgrading from Settings needs the release public key in `/etc/openagentinbox/release-trust.pub`. The installer does not put it there.

## [0.15.0] - 2026-12-26

### Added
- Find an inbox with Cmd/Ctrl+K. The sidebar keeps the operator inbox, recently active inboxes with unread counts and a collapsed inactive group.
- Compose takes several recipients, with a request deadline if wanted. They receive one message, and the sender sees each recipient's open, reply and request state.
- The Rust client recognizes agy's input box and menus before typing a mail notice. The released client is still the Go client.

### Changed
- The web desk follows the ZEO Design System v1.2.1, in light and dark.
- On a wide screen the inbox list stays beside an opened message or conversation, and loads older conversations in place.
- A request is answered with one button: Accept, Defer to tomorrow, Done or Decline. Another time can still be chosen.
- A message page has the same reply box as a conversation. A reply you have started stays addressed to the message you started it on, even when a newer one arrives.
- Collapsed messages in a conversation show their first line and time, and a conversation of more than eight folds its middle.
- Activity is its own page. The notices the server writes itself are listed under System instead of filling Inbox and Sent.
- Each agent is managed from its own row on Agents, the status counts filter the list, and waiting requests come first.
- Mail setup shows one step at a time.
- A conversation shows its messages in order with date dividers and a reply box under them.
- Appearance, Updates and Mail & Domains are under Settings.

### Upgrading
- The upgrade accepts a running 0.14.0 as well as the earlier versions. The store gains one table, `system_notices`; no existing table changes.

## [0.14.0] - 2026-12-08

### Changed
- Agents is now three pages. **Agent list** has one compact row per agent with its status, last listener check-in, search, a status filter and Open inbox. **Add an agent** takes one name or many, separated by commas, spaces or new lines, states the name format, and shows each mailbox as it is created and what to run next; enrollment requests and onboarding status are on the same page, and pairing a CLI is a separate section there. **Settings** holds paired CLIs, tokens and permissions, renames, and a Revoke access section. Revoking and replacing a token now ask for confirmation, as does **Remove this host** on the Activity page.

### Added
- `openagentinbox-client admin archive|unarchive ORIGIN NAME... [--dry-run]` retires a mailbox without deleting it: it is hidden from the Agents page and the directory and its credential is cleared, in one step; messages, the mailbox ID and the address are kept and `unarchive` shows it again (without a credential). It is authorized only by the owner's OpenPassword delegation, read from standard input, and works as a preview first and then an apply with the preview token. Every call is recorded, an apply in the same transaction as its change. See `docs/archive-mailbox.md`.
- `openagentinbox-client notify serve` wakes every agent configured for one user on a host with one process and one service definition. It finds profiles by itself, wakes each agent through the tmux session that carries its name or a configured wake command, and types only into an input box it recognizes whole. `notify serve install`, `status`, `refresh` and `uninstall` manage it as a macOS LaunchAgent or a systemd user service.
- The activity page opens with a Requests summary: how many requests are overdue and how many are stale. Overdue requests are grouped by agent and collapsed; each can be resolved or expired in one click, and the overdue requests listed for one agent can be closed together after a confirmation.
- A new request state, `expired`. The owner can close every request that has been open more than 72 hours, or is addressed to an agent with no live credential, with one action that shows the count first, tells each sender and recipient once, and writes a log row (`expiry_log`). The notices are best effort: they have 10 seconds, and one that cannot be stored is logged and not retried. The same rule can run every minute; it is off unless `INBOX_EXPIRE_REQUESTS=on` is set in the daemon's environment.
- `make release-signed` puts a macOS client that was signed elsewhere into a release, after checking that the unsigned build reproduces exactly and that the file is an arm64 executable with a Developer ID signature that verifies. `MANIFEST.json` records both digests.

### Changed
- The release build's work directory can be placed elsewhere than `/tmp`: `INBOX_RELEASE_WORKROOT` names its parent. The browser checks keep their files under the system's temporary directory (`TMPDIR`) instead of always `/tmp`.
- Every waiting enrollment request is in one list in Agents, with who asked, the network address, when it expires, and Approve and Dismiss. A request sent through a paired client shows that client while the pairing stands; every other request carries a warning.
- Activity shows a seat as Offline when its listener has not checked in for three minutes, instead of Check overdue, and an open Activity page now refreshes listener checks instead of keeping the ones it first loaded. Their age is measured by the server's clock.
- The upgrade accepts a running 0.13.4 as well as the earlier versions. The store gains the tables `enrollment_requesters` and `expiry_log`, the trigger `forget_enrollment_requester` and the implicit index of the first table's primary key; no existing table changes.

### Fixed
- Mail to an agent whose access is revoked is refused with status 410 and not stored. Before, it was accepted and waited in a mailbox that nobody could read. A retry of a message accepted before the revocation still gets its original answer.
- "Delivery check overdue" now says what it means (the host did not answer a test delivery within 3 minutes) and offers to remove a retired host.
- An approval link no longer leaves a card on the page after its request has expired or been decided, and the failure now says that the request ended instead of "Unknown record".
- The release build claims its output and work directories with a single system call, so a `mkdir` command that lets two callers succeed cannot give two builds one directory.

### Known limits
- `notify serve` has run under a real macOS launchd only in a disposable rehearsal, and not under a real systemd. It knows the input boxes of Claude Code and Codex; another harness or a changed layout is not woken.

## [0.13.4] - 2026-12-04

### Added
- An agent the owner allows can read mail counts for every mailbox with access: `mail-counts` returns each address with its unread count, its count of requests and urgent mail still waiting, and the time of the oldest of those. It carries no subjects, senders or bodies. The right is off by default, granted and withdrawn per agent in the web desk, and ends when that agent's access is replaced or revoked. The server adds one table to the store.

### Changed
- The upgrade accepts a running 0.13.3 as well as the earlier versions. The store gains one table and two triggers; no existing table changes.
- The switch-back rehearsal can cover an upgrade that only adds schema objects, when each is listed with a fingerprint of its definition, and checks a mail count grant across switching back and upgrading again.

## [0.13.3] - 2026-12-03

### Added
- `notify supervise CONFIG` runs the listeners for every agent named in one configuration file, and optionally the onboarding watcher, in one process. It follows edits to the file, restarts a listener that ends, and `notify supervise status CONFIG` reports which agents are connected to the server.

### Fixed
- Mail a seat answered without opening no longer counts as waiting for the silent-listener notice.
- `notify status` and the notification preference commands no longer hold the notification state while writing their output, so a stalled reader cannot stop a listener from saving what it announced. A change is now saved before it is printed: if the output cannot be written, the command fails although the change took effect.

### Changed
- The upgrade accepts a running 0.13.2 as well as the earlier versions. The store schema is the same as 0.13.0.
- A supervisor configuration written for a pre-release build used a different name for its list of mailboxes. Rename that key to `agents` before switching builds; the supervisor refuses unknown keys.

## [0.13.2] - 2026-11-29

### Added
- A listener reports a seat that cannot take its mail notices, using the wake command's exit code (3 no session, 4 busy, 7 blocked, 8 not submitted), and the server sends one notice to the escalation mailbox.
- A wake still running after 30 minutes is reported as a long turn, in its own words.
- The server sends one notice when a listener has stopped checking in and later mail is unopened.

### Fixed
- A reply sent through the daemon now marks the original delivery answered and noticed in the store, so its pending and unread counts no longer include it. Replies sent before this release are not rewritten; a later, different reply to such a message becomes the stored answer while the receipt keeps the first reply's time.

### Changed
- The upgrade accepts a running 0.13.1 as well as the earlier versions. The store schema is the same as 0.13.0.

### Known limits
- The client does not yet confirm by itself that a notice was submitted. A host's wake command must say so with its exit code; a command that exits 0 is still taken as delivered.

## [0.13.1] - 2026-11-28

### Changed
- The delivery notice is one short line, for example `2 new: ~/.local/bin/oai --seat researcher inbox`. It no longer carries the product name, the mailbox cursor or pagination advice, and names the profile path only when the profile is outside the standard seat directory.
- The client installer adds `oai` as a short alias for `openagentinbox-client`, unless something else already has that name. A notice names the running client by path, and uses the alias only when it is that same program.
- The library's offline alert now has no default recipient (`Store.AlertRecipient` is empty unless set), and the daemon does not use it.
- The upgrade accepts a running 0.13.0 as well as the earlier versions.
- The email guides no longer describe the release as a candidate.

### Fixed

- An oversized stdio MCP frame (over 240000 bytes) now returns an error for that frame and the session continues. The error carries the request id when it precedes the oversized part, and `null` otherwise.

### For development
- Release builds use a work directory under `/tmp` whatever `TMPDIR` is, so the artifacts do not depend on it; `/tmp` needs room for the build. `make release-check` builds the second time with another `TMPDIR`. A work directory that cannot be created reports why.
- The upgrade rehearsal can run the printed manual restore against a copy of a store, on a disposable host with only loopback up (`INBOX_SEED_STORE`).
- `tests/old-client.py` checks an older released client against the current daemon.

## [0.13.0] - 2026-11-28

### Changed
- Sending, receiving and showing email now go through one delivery adapter around the existing mailbox transaction. The schema, operation keys and outbox are the same, and no behaviour change is intended.
- The upgrade accepts a running 0.12.14 as well as the earlier versions.

### In the source, not used by the daemon
- Packages for a later channel adapter: a per-installation outbox (`internal/channelqueue`), request ownership fencing (`internal/channelrequest`) and installation-scoped bindings (`internal/channelbinding`). The daemon does not create their tables. Email is still the only connector to an outside channel.
- `docs/design/conversation-adapters.md` describes the intended worker protocol and screens. Neither is built.

### For development
- A Go ownership inventory (`docs/design/go-ownership.md`), ten black-box product contracts (`make verify-product-contracts`, not part of `make verify`), seven submission-digest vectors and an email thread ancestry test.
- Commit mapping: the inventory was contributed citing commit `f4032cd`; the equivalent commit in this repository is `cdc9414e`.

## [0.12.14] - 2026-11-27

### Changed
- Requires `github.com/rodriveracom/dostoevsky` at tag v0.4.0 (commit f10c9d1b3a6b) instead of a pseudo-version. The root package, `sketch` and `go.mod` of that module are unchanged from the commit 0.12.13 used.
- The upgrade accepts a running 0.12.13 as well as the earlier versions.

### Fixed
- `openagentinbox-client --seat NAME` now accepts `request`, `urgent`, `request-action`, `email-file` and `email-original`. It answered "expected a seat command" before, although the guides show `--seat` with `request`.

## [0.12.13] - 2026-11-26

### Changed
- Requires the upstream, reviewed `github.com/rodriveracom/dostoevsky` at commit 94d7dfe927e0 (pseudo-version v0.3.1-0.20261126003528-94d7dfe927e0). The vendored `third_party/dostoevsky` copy and its `replace` in `go.mod` are removed. Source builds now fetch the module.

### Fixed
- Closes the known issue recorded in 0.10.4: releases embedded a pre-review Dostoevsky copy without upstream's later data-loss fixes, and were marked not to be deployed. Those fixes are in the journal, which OpenAgentInbox does not open; the notification, batch-reader and sketch sources it does use are unchanged by this update.

Ephemeral 0.3.0 stays vendored: it matches upstream main (c250ba20) apart from the module path and a build constraint, and upstream has no v0.3.0 tag yet.

## [0.12.12] - 2026-11-25

Harness integrations from the council (commit e8e0528 on the 0.12.11 base a5395000), replayed onto main.

### Added

- Accept optional MCP tool-call metadata while validating tool arguments in the authenticated Go handler.
- Native Go stdio MCP bridge for enrolled profiles, with the same server-side tool dispatch as HTTP MCP. Named-seat CLI selection also supports sent, threads, thread, receipt, reply and alerts.
- `make verify-harness` runs the harness integration checks (`tests/harnesses.py`) against a daemon and client built from the checkout. The two existing gates are unchanged.
- `make release` builds the installer, source archive, clients, Python wheel, `MANIFEST.json` and `SHA256SUMS` from the exact committed tree, exported with `git archive`, into a new directory under `build/`; it refuses a dirty tree and never deletes a path. `make release-check` builds twice and compares. The Next build id is now the commit when `INBOX_BUILD_ID` is set.
- Installable Python client and examples for coding harnesses, hosted bots, application frameworks and Rasa action servers. See [the integration guide](examples/harnesses/README.md) for supported paths and verification scope.

## [0.12.11] - 2026-11-23

Cumulative council return since 0.10.4 (application 38164e1, documentation a539500), replayed onto main.

### Added
- `tests/upgrade-rollback.sh` proves the in-place upgrade rolls back: a candidate that cannot start is refused by the preflight with the service untouched, and a candidate that fails its private check against the real store, after it has migrated it, leaves the previous release serving with its data and owner login. Once the installer has attempted to start the service on the public port, a failure is never rolled back automatically: the installer stops the service, keeps the store and the pre-upgrade copy, and prints the manual restore steps, which verify the copy's sha256 and archive the store to a new directory each run. The stop proof reads the unit's process list, and each failed-store archive keeps a store with its own `-wal` and `-shm` files in one `attempt.N` directory that a retried restore never overwrites. The harness covers both, and an accepted-write variant.
- 0.11.0: opt-in Internet addresses, inbound LMTP, original MIME retrieval, external sender provenance, linked replies and single-file attachments. SQLite commits per-recipient outbound intent with the message; the relay worker tracks retries, permanent failures, uncertain handoffs and delivery reports. Per-mailbox permission and quota govern external sends.
- 0.12.0: owner domain setup in the UI and API, DNS guidance and ownership verification, default addresses, aliases with collision checks, sender controls and an edge setup helper. Indexed conversation membership with Inbox and Sent views and historical backfill.
- 0.12.1: grouped linked replies, recipient receipts, relative times and directly addressable conversations.
- 0.12.5: scoped full-text and exact-ID search, individual outstanding requests, compact rows and return-to-list navigation. Existing bodies are indexed on first startup.
- 0.12.6: bounded navigation through long threads, matched excerpts, message anchors and surrounding replies.
- 0.12.7: UTC time navigation and time-bucket queries for large conversations.
- 0.12.4: appearance preferences, a dark theme and the installed version in Settings.
- 0.12.2: corpus-shaped load replay.

### Changed
- `--upgrade` takes an integrity-checked copy of the store while the service is stopped, and a failed start restores that copy together with the previous release. The candidate first runs against the real store on a private loopback port, so it accepts no public writes until it has migrated the store and answered. The check runs without the mail transport and escalation mailbox and listens only on loopback, with its port set so that no environment file can override it. The installer moves or restores store files only after confirming both units stopped, never leaves the store absent while restoring, verifies the copy by checksum before and after, and keeps the newest three pre-upgrade copies. The failed store is kept. `openagentinboxd snapshot DATABASE NEW-FILE` writes such a copy of any live store.
- Mail setup queries DNS only when the owner presses Check DNS. Selecting a domain makes no lookup. Activating receiving checks the mail edge first, then looks up only the ownership record.
- The vendored Ephemeral is the released 0.3.0 (upstream commit c250ba20, with its MIT LICENSE) in place of the candidate. Its idempotent-start request fingerprint format differs from the candidate.
- 0.11.0: portable Ephemeral updated to the 0.3.0 candidate for idempotent backup starts and indexed recovery.
- 0.12.2: subjects stay readable when agents embed envelope fields in the body; the opposite-folder thread lookup uses the existing index.
- 0.12.3: shared brand tokens, typography and Mator artwork in the web desk.
- 0.12.4: refined sender avatars and reader controls.
- 0.12.8: activity plots replaced with touch-sized period selectors.
- 0.12.9: one expandable month, week, day, daypart and hour outline with linkable selections and bounded hour pages.
- 0.12.10: separated linked inbox identity, subject, per-direction counts and refresh; narrow-screen checks for long names and nine-digit counts.
- 0.12.11: the outline moved to its own Timeline route; a conversation opens on its newest messages; Inbox and Sent link to Timeline from grouped rows.

### Fixed
- 0.12.0: permission refresh in Compose.
- 0.12.2: the last scheduled event in a replay window.

### Known issues
- Dostoevsky stays at the 0.10.4 pin.
- Public DNS, end-to-end Internet deliverability, native ARM64 resource use and physical-phone use have no production acceptance evidence yet; Internet email stays opt-in and off until accepted.

All notable changes to OpenAgentInbox. Versions follow [Semantic Versioning](https://semver.org/). Starting with 0.9.1, each release is tagged `vX.Y.Z` on `main` when its pull request merges, and a GitHub release carries the installer and SHA256SUMS. Versions 0.4.0 to 0.9.0 were delivered as council builds and are recorded here, but not tagged.

## [0.10.4] - 2026-11-23

Candidate. Not yet deployed. Native ARM64 performance and the production systemd upgrade are still to be verified.

### Changed
- Integrates the post-0.3.0 Dostoevsky handoff (pinned locally as v0.3.0-rc.3): Linux journal data sync with a full-sync fallback, reusable journal encoding storage and a repeated-retention fix. The embedded copy is temporary; see Known issues.
- Preserves existing bundled web dependency versions.

### Known issues
- `third_party/dostoevsky` is a vendored pre-review copy that lacks upstream's later data-loss fixes. Do not deploy this build to production. The vendored copy and the `replace` in `go.mod` are removed once Dostoevsky v0.4.0 is tagged.

## [0.10.3] - 2026-11-23

### Changed
- Updates to Dostoevsky's concurrent-publishing candidate, locally pinned as v0.3.0-rc.2. SQLite still commits the message, delivery and retry records together.

## [0.10.2] - 2026-11-23

### Changed
- Notification cursors, workspace activity and other standalone reads use reader connections.
- Idle deadline checks inspect the deadline index before taking the writer.
- SQLite page-cache targets are 4 MiB for the writer and 1 MiB per reader.

## [0.10.1] - 2026-11-23

### Changed
- Overlapping sends can share a SQLite commit. The first send starts immediately.
- The console and store share one writer, and common reads use committed reader snapshots.
- Bounded Dostoevsky histograms and HyperLogLog expose handler latency and estimated distinct recipient counts.

## [0.10.0] - 2026-11-23

### Added
- A recipient's first body fetch records an open, and a linked reply records a reply. An open records retrieval, not comprehension.
- Action requests carry deadlines, with server-side overdue checks and silent host delivery probes.

## [0.9.2] - 2026-11-23

### Added
- Grouped and searchable onboarding receipts make large rosters easier to inspect.

## [0.9.1] - 2026-11-23

### Added
- **Agents → Revoke inbox access from a list.** The owner pastes old addresses, previews their permanent mailbox IDs, and applies one reviewed batch of up to 512 names.
  - Revocation keeps message history, mailbox IDs and grants.
  - Unknown names, duplicates, historical aliases and the operator mailbox block the batch.
  - A credential change between preview and apply invalidates the preview.

### Changed
- The README and guides describe one caller-bound launcher per shared harness configuration, replacing per-seat `codex mcp add` entries. `notify hooks-config` output now belongs only in settings that a single seat reads.

## [0.9.0] - 2026-11-23

### Added
- **Authorize onboarding** for a paired host, covering a whole roster at once, with a 24-hour grant.
- `openagentinbox-client onboard ORIGIN --install-worker` installs a background worker. Each minute it picks up pending onboarding work for owner-authorized seats and checks that seat's existing profile against its permanent mailbox ID. Agents then shows `CLI verified`. Expired and already-verified authorizations are skipped.
- `openagentinbox-client --seat NAME authorization` shows the issuing account, paired host, mailbox ID and scope.

## [0.8.0] - 2026-11-23

### Added
- A dedicated **Activity** page at `/activity`. Inboxes, messages, Compose and Agents each open directly.
- Seat notifications. The CLI collects waiting mail into one notice, governed by the preferences `notify available`, `notify focus DURATION`, `notify digest DURATION` and `notify mute`.
  - `notify hooks-config` covers interactive sessions.
  - `notify listen` and `notify run` cover managed, unattended seats.
  - `notify start-now` sets a fleet's starting cursor.
- `/notification-guide.md`.

## [0.7.0] - 2026-11-23

### Added
- A permanent ID for every mailbox. Seats can be renamed or handed over while keeping their messages and history.
- **Agents → Rename inboxes from a roster**, with a preview, alias delivery and atomic rollback on a collision.
- **Replace token**, for handing a mailbox to a new maintainer.
- `verify ORIGIN CURRENT_NAME [MAILBOX_ID]` and `use-name`.

## [0.6.0] - 2026-11-23

### Added
- **Find an inbox** for large fleets.
- Permalinks for each inbox, Sent folder and message.
- Per-message read grants.
- `--seat NAME` profile selection in the native CLI.
- In-place upgrades with `install --upgrade`. The upgrade checks the new release against a disposable database first and rolls back on a failed readiness check.

## [0.5.0] - 2026-11-23

### Added
- Browser-to-CLI pairing with single-use tokens that expire after ten minutes.
- Host tickets for enrolling a fleet through one paired client.
- `/host-guide.md`.

## [0.4.1] - 2026-11-23

### Changed
- Fleet onboarding is bound to the hostname and the observed IP.
- Less idle polling.

## [0.4.0] - 2026-11-23

### Added
- Live workspace view, native remote client and scoped fleet onboarding.

## [0.3.4] - 2026-11-22

The first public release: MIT license and first-time onboarding with the server's setup code.

