#!/usr/bin/env python3
"""The contract runner must fail a case it did not check. Standard library only."""
import importlib.util
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest import mock

ROOT = Path(__file__).resolve().parent.parent
spec = importlib.util.spec_from_file_location("conformance", ROOT / "scripts" / "conformance.py")
conformance = importlib.util.module_from_spec(spec)
spec.loader.exec_module(conformance)

# A stand-in client: the first argument says how it misbehaves, the second is the server.
CLIENT = """
import socket, sys, time
from http.client import HTTPConnection
from urllib.parse import urlsplit
mode, origin = sys.argv[1], sys.argv[2]
server = urlsplit(origin)
if mode in ("GET", "PUT", "DELETE", "HEAD", "BREW", "bytes-body"):
    connection = HTTPConnection(server.hostname, server.port, timeout=10)
    if mode == "bytes-body":
        connection.request("POST", "/x", body=b'"\\xff"')
    else:
        connection.request(mode, "/x")
    connection.getresponse().read()
elif mode == "garbage":
    with socket.create_connection((server.hostname, server.port)) as raw:
        raw.sendall(b"not a request line at all\\r\\n\\r\\n")
        raw.recv(1024)
elif mode in ("bad-length", "short-body", "chunked"):
    framing = {"bad-length": b"Content-Length: nope", "short-body": b"Content-Length: 10",
               "chunked": b"Transfer-Encoding: chunked"}[mode]
    with socket.create_connection((server.hostname, server.port)) as raw:
        raw.sendall(b"POST /x HTTP/1.1\\r\\nHost: a\\r\\n" + framing + b"\\r\\n\\r\\nab")
        raw.shutdown(socket.SHUT_WR)
        while raw.recv(1024):
            pass
elif mode == "bytes-out":
    sys.stdout.buffer.write(b"\\xff")
elif mode == "unended-line":
    sys.stdout.write("1")
elif mode == "true":
    sys.stdout.write("true")
elif mode.startswith("print="):
    sys.stdout.write(mode[len("print="):])
elif mode == "clock":
    print(int(time.time()))
elif mode == "clock-text":
    print('"%d"' % time.time())
elif mode in ("lanes", "early"):
    # Two loops at once, as a client with a background worker runs them; then it waits to be stopped.
    import signal, threading
    signal.signal(signal.SIGTERM, lambda *_: sys.exit(0))

    def get(path):
        connection = HTTPConnection(server.hostname, server.port, timeout=60)
        connection.request("GET", path)
        connection.getresponse().read()

    if mode == "early":
        get("/a/0")
        sys.exit(0)
    other = threading.Thread(target=get, args=("/b/0",), daemon=True)
    other.start()
    get("/a/0")
    other.join()
    print("ready", flush=True)
    get("/a/held")
"""


def run(behaviour, /, **more):
    return {"run": [behaviour, "${origin}"], **more}


class Runner(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        self.client = self.root / "client"
        self.client.write_text(f"#!{sys.executable}\n{CLIENT}", encoding="utf-8")
        self.client.chmod(0o700)

    def case(self, text):
        path = self.root / "case.json"
        path.write_text(text if isinstance(text, str) else json.dumps(text), encoding="utf-8")
        conformance.run_case(path, str(self.client), str(self.client), None)

    def refused(self, reason, *steps, spec=None):
        with self.assertRaisesRegex(conformance.Failed, reason):
            self.case(spec if spec is not None else {"about": "x", "steps": list(steps)})

    def test_a_correct_case_passes(self):
        self.case({"about": "x", "steps": [run("quiet", stdout=""), run("GET", answers=[{"text": "{}"}],
                  requests=[{"method": "GET", "target": "/x"}])]})

    def test_case_directory_requires_cases(self):
        empty = self.root / "empty"
        empty.mkdir()
        for directory in (empty, self.root / "missing"):
            with self.subTest(directory=directory.name):
                result = subprocess.run(
                    [sys.executable, str(ROOT / "scripts" / "conformance.py"),
                     "--client", f"test={self.client}", "--case-directory", str(directory)],
                    capture_output=True, text=True, timeout=10,
                )
                self.assertEqual(result.returncode, 2, result.stdout + result.stderr)
                self.assertIn("error: no cases", result.stderr)

    def test_a_case_that_checks_nothing(self):
        self.refused("needs steps")
        self.refused("needs steps", {"keep": ["a"]})
        self.refused("missing fields", spec={"steps": [run("quiet")]})

    def test_anything_that_would_be_ignored(self):
        self.refused("unknown fields", run("quiet", stdot="x"))
        self.refused("unknown fields", run("quiet", mode="0600"))
        self.refused("exactly one kind", {**run("quiet"), "file": "a"})
        self.refused("unknown fields", run("quiet"), {"file": "a", "absnet": True})
        self.refused("stands alone", run("quiet"), {"file": "a", "absent": False})
        self.refused("stands alone", run("quiet"), {"file": "a", "absent": True, "mode": "0600"})
        self.refused("unknown fields", run("quiet", answers=[{"body": "x"}]))
        self.refused("only one of", run("quiet", answers=[{"json": 1, "text": "1"}]))
        self.refused("unknown fields", run("quiet", requests=[{"method": "GET", "target": "/x", "bearers": "t"}]))
        self.refused("only one of", run("quiet", requests=[{"method": "GET", "target": "/x", "json": 1, "body": "1"}]))
        self.refused("unknown fields", run("quiet", stdin=[{"fill": "a", "count": 1, "times": 2}]))
        self.refused("never kept", run("quiet"), {"kept": ["a"]})
        self.refused("needs a list", run("quiet"), {"keep": []})
        self.refused("needs a value", run("quiet", stderr_has=""))
        self.refused("api steps", run("quiet"), {"api": "health"})
        self.refused("unknown action", run("quiet"), {"do": "swap"})
        self.refused("matcher needs", run("quiet", stdout={"$save": "x"}))
        self.refused("unknown matcher", run("quiet", stdout={"$mach": "x"}))
        self.refused("appears twice", spec='{"about": "x", "steps": [{"run": [], "exit": 1, "exit": 0}]}')

    def test_every_request_counts(self):
        for method in ("GET", "PUT", "DELETE", "HEAD", "BREW"):
            with self.subTest(method):
                self.refused("sent 1 requests", run(method))
        self.refused("sent 1 requests", run("garbage"))

    def test_broken_framing_counts_and_fails(self):
        for mode in ("bad-length", "short-body", "chunked"):
            with self.subTest(mode):
                self.refused("body", run(mode))
                self.refused("body", run(mode, answers=[{"text": "{}"}],
                             requests=[{"method": "POST", "target": "/x", "body": "ab"}]))

    def test_the_whole_case_is_checked_before_it_runs(self):
        # The first step would fail if it ran; the fault reported is the later one.
        first = run("quiet", exit=9)
        lanes = {"lanes": ["/a/", "/b/"], "answers": [{"lane": "/a/", "text": "{}"}]}
        for reason, later in (("expected list", run("quiet", answers={})), ("expected list", run("quiet", requests="")),
                              ("held only", run("quiet", answers=[{"hold": True}])),
                              ("hold is true", run("quiet", stop=True, answers=[{"hold": 1}])),
                              ("hold is true", run("quiet", stop=True, answers=[{"hold": True, "status": 200}])),
                              ("stop is true", run("quiet", stop=True)),
                              ("stop is true", run("quiet", stop=1, answers=[{"text": "{}"}])),
                              ("lanes are", run("quiet", **dict(lanes, lanes=["/a/"]))),
                              ("lanes are", run("quiet", **dict(lanes, lanes=["/a/", "/a/"]))),
                              ("lanes are", run("quiet", **dict(lanes, lanes=["/a/", "b"]))),
                              ("every answer names", run("quiet", **dict(lanes, answers=[{"text": "{}"}]))),
                              ("every answer names", run("quiet", **dict(lanes, answers=[{"lane": "/c/"}]))),
                              ("every answer names", run("quiet", answers=[{"lane": "/a/"}])),
                              ("expected str", run("quiet", **lanes, requests=[{"method": "GET",
                                                                                "target": {"$any": True}}])),
                              ("matcher needs", run("quiet", stdout={"$save": "x"})),
                              ("unknown matcher", run("quiet", stdout_json=[{"$has": {"a": {"$no": 1}}}])),
                              ("regular expression", run("quiet", stdout={"$match": "("})),
                              ("has needs", run("quiet", stdout_json={"$has": {}})),
                              ("min is a finite number", run("quiet", stdout_json={"$min": "1"})),
                              ("min is a finite number", run("quiet", stdout_json={"$min": True})),
                              ("min is a finite number", run("quiet", stdout_json={"$min": float("nan")})),
                              ("min is a finite number", run("quiet", stdout_json={"$min": float("inf")})),
                              ("names a saved value", run("quiet", stdout_json={"$same": ""})),
                              ("names a saved value", run("quiet", stdout_json={"$same": 1})),
                              ("octal", {"file": "a", "mode": "600"})):
            with self.subTest(reason):
                self.refused(reason, first, later)
        for extra in ({"answers": []}, {"requests": []}):
            self.refused("daemon case", spec={"about": "x", "server": "daemon", "steps": [first, run("quiet", **extra)]})

    def test_text_is_exact(self):
        self.refused("not UTF-8", run("bytes-out", stdout="�"))
        self.refused("not UTF-8", run("bytes-body", answers=[{"text": "{}"}],
                     requests=[{"method": "POST", "target": "/x", "body": '"�"'}]))
        self.refused("not ended", run("unended-line", stdout_lines=[1]))

    def test_min_is_a_number_at_least(self):
        # unended-line prints 1, which parses as the number 1.
        self.case({"about": "x", "steps": [run("unended-line", stdout_json={"$min": 1}),
                                           run("unended-line", stdout_json={"$min": 0.5})]})
        self.refused("at least", run("unended-line", stdout_json={"$min": 2}))
        self.refused("at least", run("unended-line", stdout={"$min": 0}))
        self.refused("at least", run("true", stdout_json={"$min": 0}))

    def test_min_refuses_what_is_not_a_finite_number(self):
        # The JSON decoder accepts these, and none of them compares as less than 0.
        for text in ("NaN", "Infinity"):
            with self.subTest(text):
                self.refused("at least", run("print=" + text, stdout_json={"$min": 0}))

    def test_min_keeps_large_integers_exact(self):
        # Converted to floats, each refused pair below would compare equal and pass.
        big = 10 ** 30 + 1
        bound = float(10 ** 30)
        self.case({"about": "x", "steps": [run(f"print={big}", stdout_json={"$min": big}),
                                           run(f"print={int(bound) + 1}", stdout_json={"$min": bound}),
                                           run(f"print={10 ** 400}", stdout_json={"$min": 10 ** 399})]})
        self.refused("at least", run(f"print={big}", stdout_json={"$min": big + 1}))
        self.refused("at least", run(f"print={int(bound) - 1}", stdout_json={"$min": bound}))

    def test_same_is_exactly_a_saved_value(self):
        def pair(first, later, expected):
            return [run("print=" + first, stdout_json={"$any": True, "$save": "v"}),
                    run("print=" + later, stdout_json=expected)]

        self.case({"about": "x", "steps": pair("5", "5", {"$same": "v"})})
        self.case({"about": "x", "steps": pair('{"a": 1, "b": [true]}', '{"b": [true], "a": 1}', {"$same": "v"})})
        self.case({"about": "x", "steps": pair("5", "5", {"$same": "v", "$min": 5})})
        for later in ("6", "true", "1.0", '"1"'):
            with self.subTest(later):
                self.refused("not the saved", *pair("1", later, {"$same": "v"}))
        self.refused("not JSON", *pair("NaN", "NaN", {"$same": "v"}))
        self.refused("unknown variable", run("print=1", stdout_json={"$same": "never_saved"}))

    def test_a_time_is_a_second_of_the_case_plus_its_offset(self):
        self.case({"about": "x", "steps": [run("clock", stdout_json={"$clock": 0})]})
        for offset in (60, -60):
            self.refused("not a second", run("clock", stdout_json={"$clock": offset}))
        self.refused("not a second", run("clock-text", stdout_json={"$clock": 0}))
        first = run("quiet", exit=9)
        self.refused("expected int", first, run("quiet", stdout_json={"$clock": "0"}))
        self.refused("stands alone", first, run("quiet", stdout_json={"$clock": 0, "$any": True}))

    def test_a_dot_origin_that_reaches_nothing_fails(self):
        with mock.patch.object(conformance.socket, "getaddrinfo", side_effect=OSError):
            self.refused("does not resolve", run("quiet", env={"AT": "${dot_origin}"}))

    def test_lanes_keep_order_within_each_and_stop_ends_a_waiting_client(self):
        held = [{"lane": "/a/", "text": "{}"}, {"lane": "/a/", "hold": True}, {"lane": "/b/", "text": "{}"}]
        a0, held_get, b0 = ({"method": "GET", "target": t} for t in ("/a/0", "/a/held", "/b/0"))
        stopped = {"lanes": ["/a/", "/b/"], "stop": True, "answers": held, "stdout": "ready\n"}
        # Order across lanes is free: the other lane's request may come first or last.
        for order in ([a0, held_get, b0], [b0, a0, held_get], [a0, b0, held_get]):
            self.case({"about": "x", "steps": [run("lanes", **stopped, requests=order)]})
        self.refused("got '/a/0'", run("lanes", **stopped, requests=[held_get, a0, b0]))
        elsewhere = dict(stopped, lanes=["/a/", "/c/"], answers=held[:2])
        self.refused("in no lane", run("lanes", **elsewhere, requests=[a0, held_get, b0]))

    def test_a_client_stopped_by_the_runner_must_still_be_running(self):
        self.refused("before it was stopped", run("early", stop=True, answers=[{"text": "{}"}]))

    def test_a_case_runs_only_on_its_platform(self):
        self.refused("platform is one of", spec={"about": "x", "platform": "plan9", "steps": [run("quiet")]})
        if sys.platform in conformance.PLATFORMS:
            self.case({"about": "x", "platform": sys.platform, "steps": [run("quiet")]})
        other = next(p for p in conformance.PLATFORMS if p != sys.platform)
        self.refused("this case is for", spec={"about": "x", "platform": other, "steps": [run("quiet")]})


if __name__ == "__main__":
    unittest.main()
