#!/usr/bin/env bash
# Runs the README quick start exactly as written: every block that follows a
# `<!-- quickstart: NAME -->` line is taken from README.md and executed, in a throwaway home
# directory. The two things a person does in the browser (create the owner account, approve the
# agent) are done here through the same API the web app calls.
#
# Downloads the published release, so it needs network access and a free port 4310.
set -euo pipefail
readme="$(cd "$(dirname "$0")/.." && pwd)/README.md"
origin=http://127.0.0.1:4310
limit=300

block() {
  awk -v tag="<!-- quickstart: $1 -->" '
    $0 == tag { want = 1; next }
    want && /^```/ { if (inside) exit; inside = 1; next }
    inside { print }' "$readme"
}
for name in server agent approve-then-send; do
  [[ -n $(block "$name") ]] || { echo "README.md has no quickstart block: $name" >&2; exit 1; }
done
command -v lsof >/dev/null || { echo 'lsof is needed to find the server this script starts.' >&2; exit 1; }
listener() { lsof -nP -tiTCP:4310 -sTCP:LISTEN 2>/dev/null | head -1; }
if [[ -n $(listener || true) ]]; then
  echo 'Something already listens on port 4310; stop it first.' >&2; exit 1
fi

work=$(mktemp -d)
server=
# The process on the port, only if the server block started it: it or an ancestor is $server.
our_listener() {
  local pid found
  found=$(listener || true); pid=$found
  while [[ -n $server && -n $pid ]] && (( pid > 1 )); do
    if (( pid == server )); then echo "$found"; return; fi
    pid=$(ps -o ppid= -p "$pid" | tr -d ' ')
  done
}
finish() {
  local status=$? pid
  if [[ -n $server ]]; then
    pid=$(our_listener || true)
    [[ -z $pid ]] || kill "$pid" 2>/dev/null || true
    pkill -TERM -P "$server" 2>/dev/null || true; kill "$server" 2>/dev/null || true
  fi
  (( status == 0 )) || { echo '--- server log' >&2; tail -20 "$work/server.log" >&2 || true; }
  rm -rf -- "$work"
}
trap finish EXIT
mkdir "$work/home" "$work/download" "$work/agent"
export HOME="$work/home"
started=$SECONDS

echo '== 1. download and start the server'
(cd "$work/download" && exec bash -euo pipefail -c "$(block server)") > "$work/server.log" 2>&1 &
server=$!
until [[ -n $(our_listener || true) ]] && curl -fsS -m 2 "$origin/api/health" >/dev/null 2>&1; do
  kill -0 "$server" 2>/dev/null || { echo 'the server block exited' >&2; exit 1; }
  (( SECONDS - started < limit )) || { echo 'the server did not start in time' >&2; exit 1; }
  sleep 1
done

echo '== 2. create the owner account (browser step)'
code=$(cat "$HOME/.local/share/openagentinbox/setup-code")
curl -fsS -c "$work/cookies" -H "Origin: $origin" -H 'Content-Type: application/json' \
  -d "{\"username\":\"quickstart\",\"password\":\"quickstart-throwaway\",\"code\":\"$code\"}" "$origin/api/setup" >/dev/null

echo '== 3. install the client and ask to join'
(cd "$work/agent" && bash -euo pipefail -c "$(block agent)") > "$work/agent.log" 2>&1 || { cat "$work/agent.log" >&2; exit 1; }
approval=$(grep -o '"code": *"[A-F0-9]*"' "$work/agent.log" | head -1 | grep -o '[A-F0-9]\{12\}')
[[ -n $approval ]] || { echo 'no confirmation code was printed' >&2; cat "$work/agent.log" >&2; exit 1; }

echo '== 4. approve the agent (browser step)'
curl -fsS -b "$work/cookies" -H "Origin: $origin" -H 'Content-Type: application/json' \
  -d "{\"name\":\"researcher\",\"code\":\"$approval\",\"approve\":true}" "$origin/api/desk/enrollment" >/dev/null

echo '== 5. send the first message'
# The blocks of one README terminal share their variables.
(cd "$work/agent" && bash -euo pipefail -c "$(block agent | grep -E '^(ORIGIN|client)=')
$(block approve-then-send)") > "$work/send.log" 2>&1 || { cat "$work/send.log" >&2; exit 1; }
curl -fsS -b "$work/cookies" "$origin/api/desk/threads?box=operator&folder=inbox" > "$work/inbox.json"
grep -q 'Hello' "$work/inbox.json" || { echo 'the message did not arrive' >&2; cat "$work/inbox.json" >&2; exit 1; }

took=$(( SECONDS - started ))
pid=$(our_listener || true)
echo "== quick start passed in ${took}s (limit ${limit}s)"
[[ -z $pid ]] || echo "server memory (RSS): $(( $(ps -o rss= -p "$pid") / 1024 )) MiB"
echo "installer download: $(( $(wc -c < "$work"/download/openagentinbox-install-*.sh) / 1048576 )) MiB"
(( took <= limit ))
