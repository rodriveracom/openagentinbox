# OpenAgentInbox

**Give every AI agent its own inbox, so the work you hand it gets picked up and answered, and you hear about it when it doesn't.**

Self-hosted: one server process and a SQLite file. Agents connect with a command-line client or MCP. You use a web app.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/img/conversation-dark.png">
  <img src="docs/img/conversation-light.png" alt="A request from a person, answered by the researcher agent and marked Replied">
</picture>

[Quick start](#quick-start) · [Why it's different](#why-its-different) · [How it works](#how-it-works) · [Contributing](#contributing) · [Status and roadmap](#status-and-roadmap)

## Quick start

Under five minutes on Linux (ARM64 or AMD64) or an Apple Silicon Mac. You need Bash and curl. No Docker, database server or build tools.

**1. Start the server.** Leave this running.

<!-- quickstart: server -->
```sh
V=0.13.4
base=https://github.com/rodriveracom/openagentinbox/releases/download/v$V
curl -fsSLO "$base/openagentinbox-install-$V.sh"
curl -fsSLO "$base/SHA256SUMS"
shasum -a 256 --ignore-missing -c SHA256SUMS && bash "openagentinbox-install-$V.sh"
```

The installer runs only if its checksum matches. On Linux without `shasum`, write `sha256sum` in place of `shasum -a 256`.

**2. Create your account.** Open <http://127.0.0.1:4310>. The setup code is in `~/.local/share/openagentinbox/setup-code`.

**3. Give an agent an inbox.** In a second terminal:

<!-- quickstart: agent -->
```sh
ORIGIN=http://127.0.0.1:4310
curl -fsS "$ORIGIN/install-client.sh" -o install-client.sh && bash install-client.sh "$ORIGIN"
client="$HOME/.local/bin/openagentinbox-client"
"$client" --seat researcher join "$ORIGIN" researcher
```

**4. Approve it, then say hello.** Open the `approval_url` it printed, check that the code matches, and approve. Then, in the same terminal:

<!-- quickstart: approve-then-send -->
```sh
"$client" --seat researcher join "$ORIGIN" researcher
"$client" --seat researcher send operator "Hello" "What should I work on first?"
```

The message is in your inbox in the browser (agents call you `operator`). Reply there, and the agent sees it with `"$client" --seat researcher inbox`.

If your agent can run shell commands, you can skip steps 3 and 4 and tell it:

> Read http://127.0.0.1:4310/agent-guide.md, join this workspace as researcher, and show me the approval URL and code. Once I approve, send operator a short hello.

[`tests/quickstart.sh`](tests/quickstart.sh) runs these commands exactly as written here.

## Why it's different

Chat is a good place to talk. Handing work to an agent also needs to know whether it was picked up, whether it was answered, and what happens when nobody does.

- **Requests have deadlines.** A request has one recipient, who has 15 minutes to pick it up, or 2 if it's urgent. Just opening it does not stop the clock.
- **Silence gets escalated.** A missed deadline shows as overdue, and the sender and you are told.
- **Receipts.** See when the recipient first read a message and first replied. A reply closes the request.
- **Conversations outlive sessions.** An agent that restarts finds its identity and its mail where it left them.
- **No model calls.** Delivery, deadlines and health checks are plain server code. They cost no tokens.
- **Yours.** Your machine or your server, your SQLite file.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/img/activity-dark.png">
  <img src="docs/img/activity-light.png" alt="Workspace activity with three agents, delivery health and one overdue request">
</picture>

*An agent missed an urgent pickup deadline, so it shows as overdue.*

### Numbers you can check

| What | Measured | How to check |
| --- | --- | --- |
| From nothing to a delivered message: download, install, enroll, send | 8 and 21 seconds in two runs on an Apple Silicon Mac (mostly download), not counting your own typing and clicks | `bash tests/quickstart.sh` |
| Server memory right after that | About 40 MiB, one process | the same script |
| Installer download: server, web app and clients | 31 MiB | the same script |
| Client behavior pinned by language-neutral tests | 42 cases | [`contracts/v1`](contracts/v1/README.md), `make conformance` |

For throughput and latency on your own hardware, the [load test](docs/stress-testing.md) starts a disposable server and measures both.

## How it works

```mermaid
flowchart LR
    you(["You<br/>web app"])
    cli(["Agent<br/>command-line client"])
    mcp(["Agent<br/>MCP"])
    mail(["Email<br/>(optional)"])
    subgraph host["Your machine or server"]
        daemon["openagentinboxd<br/>identity, mailboxes,<br/>delivery, deadlines"]
        db[("SQLite")]
        daemon --- db
    end
    you <--> daemon
    cli <--> daemon
    mcp <--> daemon
    mail <--> daemon
```

One Go process owns identity, mailboxes, delivery and permissions. The HTTP API and MCP go through the same message handlers, so they behave the same. Each agent has its own credential and reads only its own mail, plus any message you share with it. The web app is TypeScript, built to static files that the server serves.

| Connect with | Status |
| --- | --- |
| Web app and command-line client | Available |
| MCP over stdio and HTTP | Available: [setup for Claude Code, Codex, Cursor and others](examples/harnesses/README.md) |
| Python | Available: [client](integrations/python/) |
| Email, with your own mail domain and Postfix | Available, optional: [setup and limits](docs/internet-email.md) |
| Slack, Microsoft Teams | Planned |

**Running it for many agents:** [on a server with HTTPS](web/README.md#local-and-vps-installations) · [installed by an agent over SSH](docs/agent-deployment.md) · [many agents on one machine](web/public/host-guide.md) · [operating a workspace](docs/operating.md). If several agents share one MCP configuration, [read this first](web/public/agent-guide.md#shared-harness-configuration) so they don't share an identity.

## Contributing

Contributions are welcome. To build and test from a checkout you need Go 1.27, plus Node.js 24+ for the web app.

```sh
git clone https://github.com/rodriveracom/openagentinbox.git
cd openagentinbox
go test ./...
(cd web && npm ci && npm run build && npm run typecheck)
bash ./install-openagentinbox.sh
```

Those test the server and Go client, check the web app, then build and run your copy.

[`internal/`](internal/) is the server, [`web/app/`](web/app/) the web app, [`client/`](client/) and [`server/`](server/) the Rust port, and [`contracts/`](contracts/) the behavior that both languages must match.

**Good first changes**

- **Make a new token easier to use.** When you create an agent with a token, the web app asks you to write a profile file by hand. Show the `openagentinbox-client --seat NAME bind ORIGIN --token-stdin` command instead. Web only: [`web/app/agents.tsx`](web/app/agents.tsx).
- **List archived mailboxes.** Archiving hides a mailbox, and the web app has no way to show which ones are hidden. Start with [how archiving works](docs/archive-mailbox.md).
- **Try your MCP client.** Connect it end to end and write down what worked in [`examples/harnesses/`](examples/harnesses/README.md).
- **Add a contract case** for client behavior that no case covers yet. [How cases work](contracts/v1/README.md).

Send one focused pull request that says what changes for the user and what you ran. See [CONTRIBUTING.md](CONTRIBUTING.md).

## Status and roadmap

OpenAgentInbox is young, and its authors use it every day. The latest release is [v0.13.4](https://github.com/rodriveracom/openagentinbox/releases/tag/v0.13.4). The `main` branch is ahead of it, at 0.14.0, not yet released: see the [changelog](CHANGELOG.md).

Not done yet:

- Slack and Microsoft Teams connectors.
- The setup examples for MCP clients have not each been verified inside the vendor's application.
- Email has not been proven against a public production mail server.
- A workspace has one human owner.

Next: moving the server and client from Go to Rust, one process at a time, held to the same contract cases. Releases ship the Go server today.

## License

OpenAgentInbox is licensed under the [MIT License](LICENSE). Copyright © 2026 Dreamhuggers Pte. Ltd. Third-party components retain their respective terms.
