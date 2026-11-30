# SPDX-License-Identifier: MIT OR Apache-2.0
# Copyright (c) 2026 shunnag
"""Lab harness for the official Ambient module on the MicroPython unix port.

Our own code, written for MicroPython (no CPython-only modules). The module
(ambient.py at the commit pinned in compat-tests/lab/clients.lock) runs
unmodified on its MicroPython path, which uses urequests from the
micropython-lib revision bundled with the pinned MicroPython. That path sends
HTTP/1.0 and puts start/end values into the request target without encoding,
so read_range exercises SPEC T12a (a raw space in the target), which the SPEC
makes optional: when the server rejects that request the row is marked
optional and reported as XFAIL; wrong rows after an accepted request FAIL. Output: "@@LAB {json}" lines (compat-tests/lab README).
"""

import json
import os
import socket
import sys
import time

import ambient

HOST = os.getenv("LAB_HOST") or "ambidata.io"
IP = os.getenv("LAB_IP") or ""
CLIENT = os.getenv("LAB_CLIENT") or "micropython"
VERSION = "%s + ambient @ %s" % (
    ".".join(str(x) for x in sys.implementation.version[:3]), (os.getenv("AMBIENT_PYTHON_COMMIT") or "?")[:7])
POINTS = {}
for _p in json.loads(os.getenv("LAB_POINTS") or "[]"):
    POINTS[_p["created"]] = _p


def env(name):
    return os.getenv(name) or ""


def emit(obj):
    obj["client"] = CLIENT
    obj["version"] = VERSION
    sys.stdout.write("@@LAB " + json.dumps(obj) + "\n")


class Result:
    def __init__(self, scenario, optional=False):
        self.scenario = scenario
        self.optional = optional
        self.result = "PASS"
        self.http = 0
        self.replied = False
        self.notes = []
        self.ms = -1

    def fail(self, why):
        if self.result == "PASS":
            self.result = "FAIL"
        self.notes.append(why)

    def error(self, why):
        self.result = "ERROR"
        self.notes.append(why)

    def skip(self, why):
        self.result = "SKIP"
        self.notes.append(why)

    def saw(self, status):
        self.replied = True
        if status != 200 and not self.http:
            self.http = status

    def emit(self):
        obj = {"scenario": self.scenario, "result": self.result,
               "http": self.http or (200 if self.replied else 0), "ms": self.ms,
               "detail": "; ".join(self.notes)}
        if self.optional:
            obj["optional"] = True
        emit(obj)


def ch(prefix, role):
    p = "%s_%s_" % (prefix, role)
    return {"ch": int(env(p + "CH")), "wk": env(p + "WK"), "rk": env(p + "RK")}


def get(path, addr=None):
    """GET over a plain socket to the server (not through the module)."""
    ai = socket.getaddrinfo(addr or IP, 80)[0]
    s = socket.socket(ai[0], socket.SOCK_STREAM)
    s.settimeout(10)
    try:
        s.connect(ai[-1])
        s.send(("GET %s HTTP/1.1\r\nHost: %s\r\nConnection: close\r\n\r\n" % (path, HOST)).encode())
        raw = b""
        while True:
            chunk = s.recv(4096)
            if not chunk:
                break
            raw += chunk
    finally:
        s.close()
    head, _, body = raw.partition(b"\r\n\r\n")
    parts = head.split(b" ", 2)
    status = int(parts[1]) if len(parts) > 1 else 0
    return status, body.decode()


def read_back(r, c, query):
    status, body = get("/api/v2/channels/%d/data?readKey=%s&%s" % (c["ch"], c["rk"], query))
    r.saw(status)
    if status != 200:
        r.fail("read-back HTTP %d %s" % (status, body[:40]))
        return None
    try:
        return json.loads(body)
    except ValueError:
        r.fail("read-back is not JSON: %r" % body[:80])
        return None


def module_status(r, resp, call):
    status = getattr(resp, "status_code", None)
    if status is None:
        r.error("%s returned %r, not a response" % (call, resp))
        return
    try:
        resp.close()
    except Exception:
        pass
    r.saw(status)
    if status != 200:
        r.fail("%s: status_code %d" % (call, status))


def expect_rows(r, rows, expected_created, label):
    if not isinstance(rows, list):
        r.fail("%s: module returned %r" % (label, rows))
        return
    got = [row.get("created") for row in rows]
    if got != expected_created:
        r.fail("%s: created %s, want %s" % (label, got, expected_created))
        return
    for row in rows:
        p = POINTS.get(row["created"], {})
        for f in ("d1", "d2"):
            if row.get(f) != p.get(f):
                r.fail("%s: %s of %s = %r, want %r" % (label, f, row["created"], row.get(f), p.get(f)))


def module_raised(r, am, call, e):
    status = getattr(getattr(am, "r", None), "status_code", 0)
    if status:
        r.saw(status)
        r.fail("%s raised %s (HTTP %d)" % (call, type(e).__name__, status))
    else:
        r.error("%s raised %s: %s" % (call, type(e).__name__, e))


# ------------------------------------------------------------- scenarios

def preflight(r):
    if socket.getaddrinfo(HOST, 80)[0][-1] != socket.getaddrinfo(IP, 80)[0][-1]:
        r.error("%s does not resolve to %s" % (HOST, IP))
    for target in (HOST, IP):
        status, _ = get("/healthz", addr=target)
        r.saw(status)
        if status != 200:
            r.error("GET http://%s/healthz: %d" % (target, status))
    if r.result == "PASS":
        r.notes.append("%s = %s, /healthz answers by name and by address" % (HOST, IP))


def send(r):
    c = ch("MPY", "W")
    am = ambient.Ambient(c["ch"], c["wk"], c["rk"])
    module_status(r, am.send({"d1": 6.5, "d2": 7}), "send()")
    rows = read_back(r, c, "n=20")
    if rows is not None and not [x for x in rows if x.get("d1") == 6.5 and x.get("d2") == 7]:
        r.fail("read-back lacks d1=6.5, d2=7: %s" % json.dumps(rows)[:160])


def bulk_send(r):
    c = ch("MPY", "W")
    am = ambient.Ambient(c["ch"], c["wk"], c["rk"])
    resp = am.send([{"created": "2026-11-30 14:00:00", "d1": 61}, {"created": 1796014860000, "d1": 62}])
    module_status(r, resp, "send([...])")
    rows = read_back(r, c, "n=20")
    if rows is None:
        return
    for created, d1 in (("2026-11-30T05:00:00.000Z", 61), ("2026-11-30T05:01:00.000Z", 62)):
        if not [x for x in rows if x.get("created") == created and x.get("d1") == d1]:
            r.fail("read-back lacks d1=%s at %s" % (d1, created))


def read_mode(r, expect_key, label, **query):
    c = ch("MPY", "R")
    am = ambient.Ambient(c["ch"], c["wk"], c["rk"])
    if env("LAB_SEEDED") != "1":
        r.notes.append("fixture points were not seeded (store not ready)")
    expected = [x for x in env(expect_key).split(",") if x]
    expected.reverse()  # the module reverses (SPEC 1.7)
    try:
        rows = am.read(**query)
    except Exception as e:
        module_raised(r, am, "read(%s)" % label, e)
        return
    r.saw(am.r.status_code)
    expect_rows(r, rows, expected, "read(%s)" % label)


def read_n(r):
    read_mode(r, "LAB_Q_N_EXPECT", "n", n=int(env("LAB_Q_N")))


def read_date(r):
    read_mode(r, "LAB_Q_DATE_EXPECT", "date", date=env("LAB_Q_DATE"))


def read_range(r):
    read_mode(r, "LAB_Q_RANGE_EXPECT", "start, end", start=env("LAB_Q_START"), end=env("LAB_Q_END"))
    # T12a is optional only in whether the raw-space target is accepted: a
    # rejected request (an HTTP error) is XFAIL; wrong rows after an accepted
    # request are a real failure.
    r.optional = r.http not in (0, 200)


def getprop(r):
    c = ch("MPY", "R")
    am = ambient.Ambient(c["ch"], c["wk"], c["rk"])
    try:
        prop = am.getprop()
    except Exception as e:
        module_raised(r, am, "getprop()", e)
        return
    r.saw(am.r.status_code)
    if not isinstance(prop, dict) or prop.get("ch") != str(c["ch"]):
        r.fail("getprop() returned %r" % (prop,))


def annotate(r, call, created, member, value):
    c = ch("MPY", "A")
    am = ambient.Ambient(c["ch"], c["wk"], c["rk"])
    module_status(r, getattr(am, call)(created, value), "%s()" % call)
    rows = read_back(r, c, "date=" + env("LAB_Q_DATE"))
    if rows is None:
        return
    hit = [x for x in rows if x.get("created") == created]
    if not hit:
        r.fail("read-back has no point at %s" % created)
    elif hit[0].get(member) != value:
        r.fail("%s of %s = %r, want %r" % (member, created, hit[0].get(member), value))


def putcmnt(r):
    annotate(r, "putcmnt", env("LAB_ANNOTATE_CMNT_AT"), "cmnt", "lab comment")


def sethide(r):
    annotate(r, "sethide", env("LAB_ANNOTATE_HIDE_AT"), "hide", True)


SCENARIOS = (("preflight", preflight), ("send", send), ("bulk_send", bulk_send), ("read_n", read_n),
             ("read_date", read_date), ("read_range", read_range), ("getprop", getprop), ("putcmnt", putcmnt),
             ("sethide", sethide))


def main():
    emit({"plan": [s[0] for s in SCENARIOS]})
    for name, fn in SCENARIOS:
        r = Result(name)
        t0 = time.ticks_ms()
        try:
            fn(r)
        except Exception as e:
            r.error("%s: %s" % (type(e).__name__, e))
            sys.print_exception(e)
        r.ms = time.ticks_diff(time.ticks_ms(), t0)
        r.emit()


main()
