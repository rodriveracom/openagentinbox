#!/usr/bin/env python3
"""Run contracts/v1 against client binaries. See contracts/v1/README.md. Standard library only."""
import argparse
import contextlib
import hashlib
import json
import math
import os
from pathlib import Path
import re
import socket
import stat
import subprocess
import sys
import tempfile
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.error import HTTPError, URLError
from urllib.request import ProxyHandler, Request, build_opener
from uuid import uuid4

ROOT = Path(__file__).resolve().parent.parent
CASES = ROOT / "contracts" / "v1" / "cases"
TIMEOUT = 30
VARIABLE = re.compile(r"\$\{([a-z0-9_]+)\}")


class Failed(Exception):
    pass


def substitute(value, names):
    """Replace ${name} everywhere in case data. An unknown name fails the case."""
    if isinstance(value, dict):
        return {substitute(k, names): substitute(v, names) for k, v in value.items()}
    if isinstance(value, list):
        return [substitute(v, names) for v in value]
    if not isinstance(value, str):
        return value

    def lookup(found):
        if found.group(1) not in names:
            raise Failed(f"case names unknown variable {found.group(1)}")
        return str(names[found.group(1)])

    return VARIABLE.sub(lookup, value)


# The matchers that test a value. "$save" only records it, so it needs one of these beside it.
TESTS = {"$any", "$match", "$min", "$same", "$clock", "$has"}
MATCHERS = TESTS | {"$save"}


def canonical(value, where):
    """A saved value and a later one are the same when their JSON is: types count, so true is not 1, and key order
    does not. NaN and Infinity are not JSON, so they are never the same as anything."""
    try:
        return json.dumps(value, sort_keys=True, allow_nan=False)
    except ValueError:
        raise Failed(f"{where}: {value!r} is not JSON") from None


def number(value):
    """A finite JSON number. true and false are not numbers, although Python counts them as ints. The JSON decoder
    also accepts NaN and Infinity, which are not JSON. An int is never converted to a float, and Python compares an int
    with a float exactly, so a bound on a large integer holds to the last digit."""
    return type(value) is int or (type(value) is float and math.isfinite(value))


def match(expected, actual, names, where):
    """Objects and lists compare exactly, with JSON types. An object with a "$" key is a matcher."""
    if isinstance(expected, dict) and any(k.startswith("$") for k in expected):
        unknown = set(expected) - MATCHERS
        if unknown:
            raise Failed(f"{where}: unknown matcher {sorted(unknown)}")
        if not set(expected) & TESTS:
            raise Failed(f"{where}: a matcher needs $any, $match, $min, $same, $clock or $has")
        if "$match" in expected:
            quoted = {k: re.escape(str(v)) for k, v in names.items()}
            if not isinstance(actual, str) or not re.fullmatch(substitute(expected["$match"], quoted), actual):
                raise Failed(f"{where}: {actual!r} does not match {expected['$match']!r}")
        if "$same" in expected:
            if expected["$same"] not in names:
                raise Failed(f"{where}: $same names unknown variable {expected['$same']}")
            if canonical(actual, where) != canonical(names[expected["$same"]], where):
                raise Failed(f"{where}: {actual!r} is not the saved {expected['$same']} {names[expected['$same']]!r}")
        if "$min" in expected:
            if not number(actual) or actual < expected["$min"]:
                raise Failed(f"{where}: {actual!r} is not a number of at least {expected['$min']!r}")
        if "$clock" in expected:
            offset = expected["$clock"]
            if type(actual) is not int or not names["_started"] + offset <= actual <= int(time.time()) + offset:
                raise Failed(f"{where}: {actual!r} is not a second of this case plus {offset}")
        if "$has" in expected:
            if not isinstance(actual, dict):
                raise Failed(f"{where}: expected an object, got {actual!r}")
            for key, value in expected["$has"].items():
                if key not in actual:
                    raise Failed(f"{where}: missing {key!r}")
                match(value, actual[key], names, f"{where}.{key}")
        if "$save" in expected:
            names[expected["$save"]] = actual
        return
    expected = substitute(expected, names) if isinstance(expected, str) else expected
    if type(expected) is not type(actual):
        raise Failed(f"{where}: expected {expected!r}, got {actual!r}")
    if isinstance(expected, dict):
        keys = {substitute(k, names): v for k, v in expected.items()}
        if set(keys) != set(actual):
            raise Failed(f"{where}: expected keys {sorted(keys)}, got {sorted(actual)}")
        for key, value in keys.items():
            match(value, actual[key], names, f"{where}.{key}")
    elif isinstance(expected, list):
        if len(expected) != len(actual):
            raise Failed(f"{where}: expected {len(expected)} items, got {actual!r}")
        for index, value in enumerate(expected):
            match(value, actual[index], names, f"{where}[{index}]")
    elif expected != actual:
        raise Failed(f"{where}: expected {expected!r}, got {actual!r}")


def parse_json(text, where):
    try:
        return json.loads(text)
    except ValueError:
        raise Failed(f"{where}: not JSON: {text[:200]!r}") from None


def utf8(data, where):
    """Exact comparisons are on text, so bytes that are not UTF-8 fail rather than turn into replacement characters."""
    try:
        return data.decode("utf-8")
    except UnicodeDecodeError:
        raise Failed(f"{where}: not UTF-8: {data[:200]!r}") from None


# Step kind: the fields it may carry beside its own.
STEPS = {"run": {"env", "stdin", "exit", "answers", "requests", "stdout", "stdout_json", "stdout_lines", "stderr_has",
                 "lanes", "stop"},
         "write": {"json", "text", "mode"}, "file": {"absent", "mode", "json", "text"}, "dir": {"mode", "entries"},
         "keep": set(), "kept": set(), "do": set(), "api": {"token", "data", "status", "json"}}
ANSWER = {"status", "json", "text", "headers", "lane", "hold"}
PLATFORMS = ("darwin", "linux")
REQUEST = {"method", "target", "bearer", "paired", "headers", "json", "body"}


def fields(value, allowed, required, where):
    if not isinstance(value, dict):
        raise Failed(f"{where}: expected an object")
    if set(value) - allowed:
        raise Failed(f"{where}: unknown fields {sorted(set(value) - allowed)}")
    if required - set(value):
        raise Failed(f"{where}: missing fields {sorted(required - set(value))}")


def at_most_one(value, names, where):
    if len(set(value) & names) > 1:
        raise Failed(f"{where}: only one of {sorted(names)}")


def check_text(value, where):
    for part in value if isinstance(value, list) else [value]:
        if not isinstance(part, str):
            fields(part, {"fill", "count"}, {"fill", "count"}, where)
            if not isinstance(part["fill"], str) or type(part["count"]) is not int:
                raise Failed(f"{where}: fill is text and count a whole number")


def need(value, kind, where):
    if type(value) is not kind:
        raise Failed(f"{where}: expected {kind.__name__}")


def check_expected(value, where):
    """An expectation, with any matcher in it, must be well formed."""
    if isinstance(value, list):
        for item in value:
            check_expected(item, where)
        return
    if not isinstance(value, dict):
        return
    if not any(k.startswith("$") for k in value):
        for item in value.values():
            check_expected(item, where)
        return
    if set(value) - MATCHERS:
        raise Failed(f"{where}: unknown matcher {sorted(set(value) - MATCHERS)}")
    if not set(value) & TESTS:
        raise Failed(f"{where}: a matcher needs $any, $match, $min, $same, $clock or $has")
    if "$clock" in value:
        need(value["$clock"], int, where + " $clock")
        if set(value) - {"$clock", "$save"}:
            raise Failed(f"{where}: $clock stands alone or with $save")
    if "$any" in value and value["$any"] is not True:
        raise Failed(f"{where}: $any is true")
    if "$min" in value and not number(value["$min"]):
        raise Failed(f"{where}: $min is a finite number")
    if "$same" in value and not (isinstance(value["$same"], str) and value["$same"]):
        raise Failed(f"{where}: $same names a saved value")
    if "$save" in value:
        need(value["$save"], str, where + " $save")
    if "$match" in value:
        need(value["$match"], str, where + " $match")
        try:
            re.compile(VARIABLE.sub("x", value["$match"]))
        except re.error:
            raise Failed(f"{where}: $match is not a regular expression") from None
    if "$has" in value:
        need(value["$has"], dict, where + " $has")
        if not value["$has"]:
            raise Failed(f"{where}: $has needs fields")
        for item in value["$has"].values():
            check_expected(item, where)


def check_mode(step, where):
    if "mode" in step and not (isinstance(step["mode"], str) and re.fullmatch("0[0-7]{3}", step["mode"])):
        raise Failed(f"{where}: mode is four octal digits")


def check_strings(value, where):
    need(value, dict, where)
    for item in value.values():
        need(item, str, where)


def validate(spec):
    """Refuse a case before running it if any part of it would be ignored."""
    fields(spec, {"about", "server", "platform", "steps"}, {"about", "steps"}, "case")
    if spec.get("server", "script") not in ("script", "daemon"):
        raise Failed("case: unknown server")
    if spec.get("platform", PLATFORMS[0]) not in PLATFORMS:
        raise Failed(f"case: platform is one of {list(PLATFORMS)}")
    steps = spec["steps"]
    if not isinstance(steps, list) or not any(isinstance(s, dict) and "run" in s for s in steps):
        raise Failed("case: needs steps, at least one of which runs the client")
    kept = set()
    for number, step in enumerate(steps, 1):
        where = f"step {number}"
        kinds = [k for k in STEPS if isinstance(step, dict) and k in step]
        if len(kinds) != 1:
            raise Failed(f"{where}: needs exactly one kind, found {kinds}")
        kind = kinds[0]
        fields(step, STEPS[kind] | {kind}, {kind}, where)
        if kind == "run":
            if not isinstance(step["run"], list) or not all(isinstance(a, str) for a in step["run"]):
                raise Failed(f"{where}: run is a list of arguments")
            if type(step.get("exit", 0)) is not int:
                raise Failed(f"{where}: exit is a whole number")
            if "stderr_has" in step and not (isinstance(step["stderr_has"], str) and step["stderr_has"]):
                raise Failed(f"{where}: stderr_has needs a value")
            check_text(step.get("stdin", ""), where)
            check_strings(step.get("env", {}), where + " env")
            if spec.get("server") == "daemon" and set(step) & {"answers", "requests"}:
                raise Failed(f"{where}: a daemon case cannot script or inspect requests")
            for key in ("answers", "requests"):
                need(step.get(key, []), list, f"{where} {key}")
            lanes = step.get("lanes")
            if lanes is not None and not (isinstance(lanes, list) and len(lanes) >= 2 and len(set(map(repr, lanes))) ==
                                          len(lanes) and all(isinstance(p, str) and p.startswith("/") for p in lanes)):
                raise Failed(f"{where}: lanes are two or more distinct paths, each starting with /")
            if "stop" in step and (step["stop"] is not True or not step.get("answers")):
                raise Failed(f"{where}: stop is true and needs scripted answers")
            for answer in step.get("answers", []):
                fields(answer, ANSWER, set(), where + " answer")
                if ("lane" in answer) != (lanes is not None) or lanes is not None and answer["lane"] not in lanes:
                    raise Failed(f"{where}: with lanes every answer names one of them, and without lanes none does")
                if "hold" in answer:
                    if answer["hold"] is not True or set(answer) - {"hold", "lane"}:
                        raise Failed(f"{where}: hold is true and stands alone or with its lane")
                    if not step.get("stop"):
                        raise Failed(f"{where}: an answer is held only in a step the runner stops")
                at_most_one(answer, {"json", "text"}, where + " answer")
                need(answer.get("status", 200), int, where + " answer status")
                need(answer.get("text", ""), str, where + " answer text")
                check_strings(answer.get("headers", {}), where + " answer headers")
            for request in step.get("requests", []):
                fields(request, REQUEST, {"method", "target"}, where + " request")
                at_most_one(request, {"json", "body"}, where + " request")
                need(request.get("headers", {}), dict, where + " request headers")
                if lanes is not None:
                    # The lane of an expected request comes from its target, so the target is a path, not a matcher.
                    need(request["target"], str, where + " request target")
                for value in request.values():
                    check_expected(value, where + " request")
            for key in ("stdout", "stdout_json", "stdout_lines"):
                if key in step:
                    check_expected(step[key], f"{where} {key}")
        if kind in ("write", "file", "dir"):
            need(step[kind], str, where)
            check_mode(step, where)
        if kind == "file":
            for key in ("json", "text"):
                if key in step:
                    check_expected(step[key], f"{where} {key}")
        if kind == "dir" and "entries" in step:
            check_expected(step["entries"], where + " entries")
        if kind == "api":
            need(step["api"], str, where)
            need(step.get("status", 200), int, where + " status")
            if "json" in step:
                check_expected(step["json"], where + " json")
        if kind == "write":
            if len(set(step) & {"json", "text"}) != 1:
                raise Failed(f"{where}: write needs json or text")
            if "text" in step:
                check_text(step["text"], where)
        elif kind == "file" and "absent" in step and (step["absent"] is not True or len(step) != 2):
            raise Failed(f"{where}: absent is true and stands alone")
        elif kind in ("keep", "kept"):
            if not isinstance(step[kind], list) or not step[kind]:
                raise Failed(f"{where}: {kind} needs a list of files")
            if kind == "keep":
                kept.update(step[kind])
            elif set(step[kind]) - kept:
                raise Failed(f"{where}: {sorted(set(step[kind]) - kept)} were never kept")
        elif kind == "do" and step["do"] != "switch":
            raise Failed(f"{where}: unknown action {step['do']!r}")
        elif kind == "api" and spec.get("server") != "daemon":
            raise Failed(f"{where}: api steps need a daemon case")


def build_text(spec, names):
    """A text is a string, or a list of strings and {"fill": CHARACTER, "count": N} parts."""
    parts = spec if isinstance(spec, list) else [spec]
    return "".join(substitute(p, names) if isinstance(p, str) else p["fill"] * p["count"] for p in parts)


class Stub:
    """A server that answers from the case's script and records every request."""

    def __init__(self):
        self.answers, self.seen, self.broken = [], [], []
        self.accepted, self.active, self.changed = set(), 0, threading.Condition()
        self.lanes, self.held, self.release, self.last = None, 0, threading.Event(), time.monotonic()
        stub = self

        class Handler(BaseHTTPRequestHandler):
            def log_message(self, *args):
                pass

            def __getattr__(self, name):
                if name.startswith("do_"):
                    return self.answer
                raise AttributeError(name)

            def send_error(self, code, message=None, explain=None):
                stub.seen.append(("malformed", self.requestline, {}, b""))
                super().send_error(code, message, explain)

            def answer(self):
                entry = [self.command, self.path, self.headers, b""]
                stub.seen.append(entry)
                lengths = self.headers.get_all("Content-Length") or ["0"]
                if self.headers.get("Transfer-Encoding") or len(lengths) != 1 or not re.fullmatch("[0-9]{1,9}", lengths[0]):
                    stub.broken.append(f"{self.requestline}: unusable body framing")
                    self.close_connection = True
                    return
                entry[3] = self.rfile.read(int(lengths[0]))
                if len(entry[3]) != int(lengths[0]):
                    stub.broken.append(f"{self.requestline}: body shorter than its length")
                    self.close_connection = True
                    return
                reply = stub.take(self.path)
                if reply.get("hold"):
                    # Never answered: the client waits on it until the runner stops the client.
                    with stub.changed:
                        stub.held += 1
                        stub.changed.notify_all()
                    stub.release.wait(TIMEOUT)
                    with stub.changed:
                        stub.held -= 1
                    self.close_connection = True
                    return
                if "json" in reply:
                    body = json.dumps(reply["json"]).encode()
                else:
                    body = reply.get("text", "").encode()
                with contextlib.suppress(BrokenPipeError, ConnectionResetError):
                    self.send_response(reply.get("status", 200))
                    self.send_header("Content-Type", "application/json")
                    self.send_header("Content-Length", str(len(body)))
                    for key, value in reply.get("headers", {}).items():
                        self.send_header(key, value)
                    self.end_headers()
                    self.wfile.write(body)

        class Server(ThreadingHTTPServer):
            def handle_error(self, request, address):
                stub.broken.append(f"the scripted server failed: {sys.exc_info()[1]!r}")

            def process_request(self, request, address):
                with stub.changed:
                    stub.accepted.add(address[1])
                    stub.active += 1
                    stub.last = time.monotonic()
                    stub.changed.notify_all()
                super().process_request(request, address)

            def process_request_thread(self, request, address):
                try:
                    super().process_request_thread(request, address)
                finally:
                    with stub.changed:
                        stub.active -= 1
                        stub.changed.notify_all()

        self.server = Server(("127.0.0.1", 0), Handler)
        self.origin = f"http://127.0.0.1:{self.server.server_address[1]}"
        threading.Thread(target=self.server.serve_forever, daemon=True).start()

    def lane(self, target):
        """With lanes, a request belongs to the longest lane its target starts with."""
        found = [p for p in self.lanes if target.startswith(p)]
        return max(found, key=len) if found else None

    def take(self, target):
        """The next scripted answer; with lanes, the next one of this request's lane."""
        with self.changed:
            lane = self.lane(target) if self.lanes else None
            for index, reply in enumerate(self.answers):
                if not self.lanes or lane is not None and reply["lane"] == lane:
                    return self.answers.pop(index)
        return {"status": 599, "text": "unscripted request"}

    def drained(self):
        """Every scripted answer is taken and answered or held, and no connection came in the last second."""
        with self.changed:
            return not self.answers and self.active == self.held and time.monotonic() - self.last >= 1

    def settle(self):
        """Wait until every connection made so far has been served. Connections are accepted in order."""
        with socket.create_connection(self.server.server_address) as sentinel:
            port = sentinel.getsockname()[1]
        with self.changed:
            if not self.changed.wait_for(lambda: port in self.accepted and not self.active, TIMEOUT):
                raise Failed("a request to the scripted server never finished")

    def close(self):
        self.server.shutdown()
        self.server.server_close()


class Daemon:
    """A real server with a fresh store and a signed-in owner, for cases a script cannot judge."""

    def __init__(self, binary, root):
        ui = root / "ui"
        ui.mkdir()
        (ui / "index.html").write_text("<title>fixture</title>")
        with socket.socket() as sock:
            sock.bind(("127.0.0.1", 0))
            port = sock.getsockname()[1]
        self.origin = f"http://127.0.0.1:{port}"
        data = root / "store"
        instance = str(uuid4())
        env = {"HOME": str(root), "PATH": os.defpath, "INBOX_DATA": str(data), "INBOX_UI": str(ui),
               "INBOX_PORT": str(port), "INBOX_ORIGIN": self.origin, "INBOX_DEPLOY_INSTANCE": instance}
        self.cookie = ""
        self.process = subprocess.Popen([binary, "serve"], env=env, stdout=subprocess.DEVNULL,
                                        stderr=subprocess.DEVNULL)
        try:
            for _ in range(200):
                if self.process.poll() is not None:
                    raise Failed(f"the daemon exited with {self.process.returncode}")
                with contextlib.suppress(URLError):
                    health, _ = self.call("health")
                    if health.get("instance") != instance:
                        raise Failed("another server answers on the daemon's port")
                    break
                time.sleep(.05)
            else:
                raise Failed("the daemon never became ready")
            _, headers = self.call("setup", {"username": "owner", "password": "temporary-password",
                                             "code": (data / "setup-code").read_text().strip()})
            self.cookie = headers["Set-Cookie"].split(";")[0]
        except BaseException:
            self.close()
            raise

    def call(self, path, data=None, token=None, expected=200):
        headers = {"Content-Type": "application/json", "Origin": self.origin}
        if token:
            headers["Authorization"] = "Bearer " + token
        elif self.cookie:
            headers["Cookie"] = self.cookie
        request = Request(f"{self.origin}/api/{path}", None if data is None else json.dumps(data).encode(), headers)
        try:
            response = build_opener(ProxyHandler({})).open(request, timeout=10)
        except HTTPError as exc:
            response = exc
        with response:
            if response.status != expected:
                raise Failed(f"{path}: server answered {response.status}, expected {expected}")
            return json.load(response), response.headers

    def close(self):
        self.process.terminate()
        try:
            self.process.wait(timeout=10)
        except subprocess.TimeoutExpired:
            self.process.kill()
            self.process.wait()


def snapshot(path):
    if not path.exists():
        return None
    return stat.S_IMODE(path.stat().st_mode), path.read_bytes()


class Case:
    def __init__(self, spec, writer, reader, daemon_binary, root):
        self.spec, self.client, self.reader = spec, writer, reader
        self.home = root / "home"
        self.home.mkdir(mode=0o700)
        self.kept = {}
        if spec.get("server") == "daemon":
            if not daemon_binary:
                raise Failed("this case needs --daemon")
            self.stub, self.daemon = None, Daemon(daemon_binary, root)
            origin = self.daemon.origin
        else:
            self.stub, self.daemon = Stub(), None
            origin = self.stub.origin
        self.names = {"origin": origin, "alias_origin": origin.replace("//127.0.0.1:", "//localhost:"),
                      "dot_origin": origin.replace("//127.0.0.1:", "//localhost.:"), "_started": int(time.time()),
                      "home": str(self.home), "hostname": socket.gethostname(),
                      "origin_id": hashlib.sha256(origin.encode()).hexdigest(),
                      "version": (ROOT / "VERSION").read_text(encoding="utf-8").strip()}

    def require_dot_origin(self):
        """A refusal of this origin proves nothing unless it would otherwise reach the server."""
        try:
            found = socket.getaddrinfo("localhost.", None, socket.AF_INET)
        except OSError:
            found = []
        if "127.0.0.1" not in [entry[4][0] for entry in found]:
            raise Failed("localhost. does not resolve to 127.0.0.1 on this host")

    def close(self):
        (self.daemon or self.stub).close()

    def path(self, name):
        found = (self.home / substitute(name, self.names)).resolve()
        if self.home.resolve() not in found.parents and found != self.home.resolve():
            raise Failed(f"path leaves the case home: {name}")
        return found

    def step(self, step):
        getattr(self, "step_" + next(k for k in STEPS if k in step))(step)

    def step_do(self, step):
        self.client = self.reader

    def step_write(self, step):
        path = self.path(step["write"])
        path.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
        if "json" in step:
            path.write_bytes((json.dumps(substitute(step["json"], self.names)) + "\n").encode())
        else:
            path.write_bytes(build_text(step["text"], self.names).encode())
        path.chmod(int(step.get("mode", "0600"), 8))

    def step_file(self, step):
        path = self.path(step["file"])
        if step.get("absent"):
            if path.exists() or path.is_symlink():
                raise Failed(f"{step['file']} exists")
            return
        if not path.is_file():
            raise Failed(f"{step['file']} is missing")
        if "mode" in step and stat.S_IMODE(path.stat().st_mode) != int(step["mode"], 8):
            raise Failed(f"{step['file']} has mode {stat.S_IMODE(path.stat().st_mode):04o}, expected {step['mode']}")
        if "json" in step:
            match(step["json"], parse_json(utf8(path.read_bytes(), step["file"]), step["file"]), self.names, step["file"])
        if "text" in step:
            match(step["text"], utf8(path.read_bytes(), step["file"]), self.names, step["file"])

    def step_dir(self, step):
        path = self.path(step["dir"])
        if not path.is_dir():
            raise Failed(f"{step['dir']} is not a directory")
        if "mode" in step and stat.S_IMODE(path.stat().st_mode) != int(step["mode"], 8):
            raise Failed(f"{step['dir']} has mode {stat.S_IMODE(path.stat().st_mode):04o}, expected {step['mode']}")
        if "entries" in step:
            match(step["entries"], sorted(p.name for p in path.iterdir()), self.names, step["dir"])

    def step_keep(self, step):
        for name in step["keep"]:
            self.kept[name] = snapshot(self.path(name))

    def step_kept(self, step):
        for name in step["kept"]:
            if snapshot(self.path(name)) != self.kept[name]:
                raise Failed(f"{name} changed")

    def step_api(self, step):
        if not self.daemon:
            raise Failed("api steps need a daemon case")
        token = substitute(step["token"], self.names) if "token" in step else None
        data = substitute(step["data"], self.names) if "data" in step else None
        result, _ = self.daemon.call(substitute(step["api"], self.names), data, token, step.get("status", 200))
        if "json" in step:
            match(step["json"], result, self.names, step["api"])

    def step_run(self, step):
        if self.stub:
            self.stub.answers = substitute(step.get("answers", []), self.names)
            self.stub.seen, self.stub.broken, self.stub.accepted = [], [], set()
            self.stub.lanes = substitute(step["lanes"], self.names) if "lanes" in step else None
            self.stub.release, self.stub.last = threading.Event(), time.monotonic()
        elif "answers" in step or "requests" in step:
            raise Failed("a daemon case cannot script or inspect requests")
        args = substitute(step["run"], self.names)
        env = {"HOME": str(self.home), "PATH": os.defpath}
        env.update(substitute(step.get("env", {}), self.names))
        stdin = build_text(step.get("stdin", ""), self.names).encode()
        if step.get("stop"):
            done = self.run_stopped(args, env, stdin)
        else:
            try:
                done = subprocess.run([self.client, *args], env=env, cwd=self.home, timeout=TIMEOUT,
                                      capture_output=True, input=stdin)
            except subprocess.TimeoutExpired:
                raise Failed(f"{args[:2]} did not exit within {TIMEOUT}s") from None
        label = " ".join(args[:3])
        stdout = utf8(done.stdout, f"{label} stdout")
        stderr = done.stderr.decode("utf-8", "replace")
        if done.returncode != step.get("exit", 0):
            raise Failed(f"{label}: exit {done.returncode}, expected {step.get('exit', 0)}; stderr {stderr[-400:]!r}")
        # A refusal prints nothing a caller could mistake for a result.
        if "stdout" in step or done.returncode != 0:
            match(step.get("stdout", ""), stdout, self.names, f"{label} stdout")
        if "stdout_json" in step:
            match(step["stdout_json"], parse_json(stdout, f"{label} stdout"), self.names, f"{label} stdout")
        if "stdout_lines" in step:
            if stdout and not stdout.endswith("\n"):
                raise Failed(f"{label} stdout: the last line is not ended")
            lines = [parse_json(line, f"{label} stdout") for line in stdout.split("\n")[:-1]]
            match(step["stdout_lines"], lines, self.names, f"{label} stdout")
        if self.stub:
            self.stub.settle()
            self.check_requests(step.get("requests", []), label)
        # Standard error is text for people. A case may require a value inside it, never a sentence.
        if "stderr_has" in step:
            wanted = substitute(step["stderr_has"], self.names)
            if wanted not in stderr:
                raise Failed(f"{label}: stderr lacks {wanted!r}")

    def run_stopped(self, args, env, stdin):
        """A client that keeps running: stop it once every scripted answer is taken and it has gone quiet."""
        with tempfile.TemporaryFile() as given, tempfile.TemporaryFile() as out, tempfile.TemporaryFile() as err:
            given.write(stdin)
            given.seek(0)
            process = subprocess.Popen([self.client, *args], env=env, cwd=self.home, stdin=given, stdout=out,
                                       stderr=err)
            try:
                deadline = time.monotonic() + TIMEOUT
                while not self.stub.drained():
                    if process.poll() is not None:
                        err.seek(0)
                        raise Failed(f"{args[:2]} exited with {process.returncode} before it was stopped; "
                                     f"stderr {err.read()[-400:]!r}")
                    if time.monotonic() > deadline:
                        raise Failed(f"{args[:2]} did not take every scripted answer within {TIMEOUT}s")
                    time.sleep(.05)
                process.terminate()
                try:
                    process.wait(TIMEOUT)
                except subprocess.TimeoutExpired:
                    raise Failed(f"{args[:2]} did not exit within {TIMEOUT}s of being stopped") from None
            finally:
                self.stub.release.set()
                if process.poll() is None:
                    process.kill()
                    process.wait()
            out.seek(0)
            err.seek(0)
            return subprocess.CompletedProcess(args, process.returncode, out.read(), err.read())

    def check_requests(self, expected, label):
        seen = self.stub.seen
        if self.stub.broken:
            raise Failed(f"{label}: {self.stub.broken[0]}")
        if len(seen) != len(expected):
            raise Failed(f"{label}: sent {len(seen)} requests {[s[:2] for s in seen]}, expected {len(expected)}")
        if self.stub.answers:
            raise Failed(f"{label}: {len(self.stub.answers)} scripted answers were never asked for")
        if self.stub.lanes:
            # Lanes run concurrently, so only the order within each lane is compared.
            def ordered(items, target):
                lanes = {}
                for item in items:
                    lane = self.stub.lane(target(item))
                    if lane is None:
                        raise Failed(f"{label}: {target(item)!r} is in no lane")
                    lanes.setdefault(lane, []).append(item)
                return lanes

            want = ordered(expected, lambda r: substitute(r["target"], self.names))
            got = ordered(seen, lambda s: s[1])
            for lane in self.stub.lanes:
                if len(want.get(lane, [])) != len(got.get(lane, [])):
                    raise Failed(f"{label}: lane {lane} sent {[s[:2] for s in got.get(lane, [])]}, "
                                 f"expected {len(want.get(lane, []))}")
            expected = [r for lane in self.stub.lanes for r in want.get(lane, [])]
            seen = [s for lane in self.stub.lanes for s in got.get(lane, [])]
        for index, (want, (method, target, headers, body)) in enumerate(zip(expected, seen)):
            where = f"{label} request {index}"
            match(want["method"], method, self.names, where + " method")
            match(want["target"], target, self.names, where + " target")
            # Credentials are always compared: a case that names none requires none.
            for key, header in (("bearer", "Authorization"), ("paired", "X-Inbox-Paired-Client")):
                values = headers.get_all(header) or []
                if key not in want:
                    if values:
                        raise Failed(f"{where}: unexpected {header}")
                    continue
                if len(values) != 1:
                    raise Failed(f"{where}: expected one {header}, got {len(values)}")
                value = values[0]
                if key == "bearer":
                    if not value.startswith("Bearer "):
                        raise Failed(f"{where}: Authorization is not a bearer credential")
                    value = value[len("Bearer "):]
                match(want[key], value, self.names, f"{where} {header}")
            for header, value in want.get("headers", {}).items():
                match(value, headers.get(header), self.names, f"{where} {header}")
            if "json" in want:
                match(want["json"], parse_json(utf8(body, where), where), self.names, where + " body")
            elif "body" in want:
                match(want["body"], utf8(body, where), self.names, where + " body")
            elif body:
                raise Failed(f"{where}: unexpected body {body[:200]!r}")


def load(path):
    def once(pairs):
        if len({k for k, _ in pairs}) != len(pairs):
            raise Failed(f"{path.name}: a name appears twice in one object")
        return dict(pairs)

    return json.loads(path.read_text(encoding="utf-8"), object_pairs_hook=once)


def run_case(path, writer, reader, daemon):
    spec = load(path)
    validate(spec)
    if spec.get("platform", sys.platform) != sys.platform:
        raise Failed(f"this case is for {spec['platform']}, not {sys.platform}")
    with tempfile.TemporaryDirectory(prefix="oai-conform-") as temp:
        case = Case(spec, writer, reader, daemon, Path(temp))
        try:
            if "${dot_origin}" in json.dumps(spec):
                case.require_dot_origin()
            for number, step in enumerate(spec["steps"], 1):
                try:
                    case.step(step)
                except Failed as exc:
                    raise Failed(f"step {number}: {exc}") from None
        finally:
            case.close()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--client", action="append", required=True, metavar="NAME=PATH")
    parser.add_argument("--daemon", metavar="PATH", help="server binary for cases that need a real one")
    parser.add_argument("--case", action="append", metavar="NAME", help="run only these cases")
    parser.add_argument("--case-directory", type=Path, default=CASES, help="run a separate suite")
    options = parser.parse_args()
    clients = {}
    for item in options.client:
        name, found, path = item.partition("=")
        if not found or not name or name in clients or not Path(path).is_file():
            parser.error(f"--client needs a new NAME and an existing binary: {item}")
        clients[name] = str(Path(path).resolve())
    daemon = str(Path(options.daemon).resolve()) if options.daemon else None
    cases = sorted(options.case_directory.glob("*.json"))
    if options.case:
        cases = [c for c in cases if c.stem in options.case]
        if len(cases) != len(set(options.case)):
            parser.error("unknown case name")
    if not cases:
        parser.error("no cases")
    failures = total = elsewhere = 0
    for path in cases:
        try:
            spec = load(path)
            switches = any(s.get("do") == "switch" for s in spec["steps"])
            platform = spec.get("platform")
        except Exception:  # the run below reports what is wrong with the case
            switches, platform = False, None
        # Only a well-formed platform other than this one is set aside; anything else runs and is judged.
        if platform in PLATFORMS and platform != sys.platform:
            elsewhere += 1
            print("n/a ", path.stem, f"(a {platform} case)", flush=True)
            continue
        for writer in clients:
            # Without a switch step the reader never runs, so each writer runs the case once.
            for reader in clients if switches else [writer]:
                total += 1
                label = f"{path.stem} [{writer} -> {reader}]"
                try:
                    run_case(path, clients[writer], clients[reader], daemon)
                    print("ok  ", label, flush=True)
                except Exception as exc:  # a broken case or fixture is a failure, never a skip
                    failures += 1
                    print("FAIL", label, f"{type(exc).__name__}: {exc}", flush=True)
    print(f"{total - failures}/{total} passed, {len(cases)} cases"
          + (f", {elsewhere} for another platform not run" if elsewhere else ""))
    return 1 if failures else 0


if __name__ == "__main__":
    sys.exit(main())
