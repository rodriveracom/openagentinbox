# Pomar mail bridge

Delivers OpenAgentInbox messages to one Pomar seat as turns and replies with the outcome. Ported from `pomar mail-bridge` at Pomar `2376f89e`.

    openagentinbox-pomar-bridge --mailbox NAME --seat SEAT --venue DIR --allow-sender NAME \
      --subject-prefix TEXT --since SEQ --out DIR [--policy FILE] [--once]

`--mailbox` is a local `openagentinbox-client` profile. `--oai` and `--pomar` name other client and Pomar binaries. Without `--policy` every permission request is refused. The policy answers only what the agent asks about. In a live test, agy 1.6.0 read a file inside /work without asking, so the policy neither saw nor counted that read; it did ask before reading a file outside /work. Do not rely on the policy to keep anything in /work from the agent. Inbox pages are read back to `--since` on every poll, so keep it recent.

Claims are kept in `~/.local/state/openagentinbox/pomar-bridge/` (`XDG_STATE_HOME` is ignored, but `HOME` is trusted: run a seat's bridge with the same `HOME` every time, or it starts a second ledger), one mode-0700 directory per canonical venue and seat. A seat held by an unresolved claim takes no input until `--reconcile ID`, with `--without-diff` if its diff cannot be recovered.

## Moving from the built-in bridge

This bridge does not read the ledger of `pomar mail-bridge`, so finish the old one first:

1. Stop the built-in bridge.
2. With the old `pomar` binary and the old bridge's usual flags, including the same `--state`, add `--reconcile ID` and run it once for each held claim.
3. Run it again with the same flags, without `--reconcile`, with `--once` and with `--since` set to `18446744073709551615`, until it exits 0. That takes no new message and sends the status replies still owed. A cleanly parked turn can leave one owed without holding the seat.

Then give `--since` the last mailbox sequence the old bridge handled, so no message runs twice. This bridge refuses to start while the built-in one already holds the seat, and writes nothing inside the venue. That check is one-way and made once: a built-in bridge started afterwards is not stopped, and neither is a bridge run by another user. The bridge needs the seat to itself, against any client and not only another bridge: nothing is held between turns, so another client's turn could land in this task's diff.

## Not yet covered

Codex app-server seats need a direct `pomar` turn start in place of `acp-bridge`.

## Check

    make verify-pomar-bridge
