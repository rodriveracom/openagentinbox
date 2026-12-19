# Proposed cases

Cases for behaviour that is designed but not built. `scripts/conformance.py` does not run this directory. A case moves
to `../cases/` in the change that implements it, and must pass there against every implementation. Refusals are
checked by status and closed `code` in `api` steps; client runs check only the exit status, as in `../cases/`.

| case | design |
|---|---|
| `client.mail.group-send` | [group send](../../../docs/design/group-send.md): the request, exceptions, intent and key |
| `client.mail.group-dry-run` | the dry run sends only the recipients and writes nothing |
| `client.mail.group-refused` | refusals by the server, and by the client before any request (urgent, a count that is not a number) |
| `client.mail.group-send-daemon` | against a real store: every refusal code with nothing written for anyone, replay across implementations, a changed request refused, an all replay after a new mailbox joined, per-recipient answers, the all grant ended by a replaced credential while a committed all send still replays, and granted again |
| `client.mail.clear` | [clearing a backlog](../../../docs/design/bulk-clear.md): the request, the key, default intents, senders, urgent only when named |
| `client.mail.clear-refused` | a count mismatch from the server; a missing or non-numeric count and a bound that is not a whole number, refused before any request |
| `client.mail.clear-daemon` | against a real store: refusal codes with nothing written; a bound the store has not reached refused; mail arriving between the dry run and the clear stays unread; cleared is not opened; unread drops and pending stays in mail-counts; requests keep state and deadline; urgent untouched; replay across implementations; a changed request under the key refused; a later read still opens |
| `messages/oai-message-v1.schema` | [structured messages](../../../docs/design/structured-messages.md): the six kinds and their fields; cases for `invalid_message` follow with the daemon change |
