# SPDX-License-Identifier: MIT OR Apache-2.0
# Copyright (c) 2026 shunnag
"""Lab harness for the official Ambient Python module (compat-tests/lab).

Our own code. It imports the unmodified module installed in the image at the
commit pinned in compat-tests/lab/clients.lock and calls its public methods
against the lab server; the module keeps its built-in base URL
(http://ambidata.io), which the lab network resolves to the server. Each
scenario reports what the module returned and checks what the server stored
through an independent read. Output: "@@LAB {json}" lines (lab README).
"""

import http.client
import json
import os
import socket
import sys
import time
import traceback
from datetime import datetime, timezone
from importlib import metadata

import ambient

ENV = os.environ
HOST = ENV.get("LAB_HOST", "ambidata.io")
IP = ENV.get("LAB_IP", "")
CLIENT = ENV.get("LAB_CLIENT", "python")
VERSION = "%s @ %s" % (metadata.version("ambient"), ENV.get("AMBIENT_PYTHON_COMMIT", "?")[:7])
POINTS = {p["created"]: p for p in json.loads(ENV.get("LAB_POINTS", "[]"))}


def emit(obj):
    obj.setdefault("client", CLIENT)
    obj.setdefault("version", VERSION)
    sys.stdout.write("@@LAB " + json.dumps(obj, ensure_ascii=False) + "\n")
    sys.stdout.flush()


class Result:
    def __init__(self, scenario):
        self.scenario = scenario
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
        emit({"scenario": self.scenario, "result": self.result,
              "http": self.http or (200 if self.replied else 0), "ms": self.ms,
              "detail": "; ".join(self.notes)})


def ch(prefix, role):
    p = "%s_%s_" % (prefix, role)
    return {"ch": int(ENV[p + "CH"]), "wk": ENV[p + "WK"], "rk": ENV[p + "RK"]}


def get(path, addr=None):
    """GET over a plain connection to the server address (not through the module)."""
    conn = http.client.HTTPConnection(addr or IP, 80, timeout=10)
    try:
        conn.request("GET", path, headers={"Host": HOST})
        resp = conn.getresponse()
        return resp.status, resp.read().decode("utf-8", "replace")
    finally:
        conn.close()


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
    """resp is what the module returned (a requests.Response)."""
    status = getattr(resp, "status_code", None)
    if status is None:
        r.error("%s returned %r, not a response" % (call, resp))
        return
    r.saw(status)
    if status != 200:
        r.fail("%s: status_code %d" % (call, status))


def expect_rows(r, rows, expected_created, label):
    """rows as the module returns them; expected_created in the module's order."""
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


def epoch_ms(iso):
    return int(datetime.strptime(iso, "%Y-%m-%dT%H:%M:%S.%fZ").replace(tzinfo=timezone.utc).timestamp() * 1000)


def iso_utc(ms):
    return datetime.fromtimestamp(ms / 1000, timezone.utc).strftime("%Y-%m-%dT%H:%M:%S.") + "%03dZ" % (ms % 1000)


# ------------------------------------------------------------- scenarios

def preflight(r):
    addr = socket.gethostbyname(HOST)
    if addr != IP:
        r.error("%s resolves to %s, want %s" % (HOST, addr, IP))
    for target in (HOST, IP):
        status, body = get("/healthz", addr=target)
        r.saw(status)
        if status != 200:
            r.error("GET http://%s/healthz: %d" % (target, status))
    if r.result == "PASS":
        r.notes.append("%s = %s, /healthz answers by name and by address" % (HOST, IP))


def send(r):
    c = ch("PY", "W")
    am = ambient.Ambient(c["ch"], c["wk"], c["rk"])
    module_status(r, am.send({"d1": 1.5, "d2": 2}), "send()")
    rows = read_back(r, c, "n=20")
    if rows is not None and not any(x.get("d1") == 1.5 and x.get("d2") == 2 for x in rows):
        r.fail("read-back lacks d1=1.5, d2=2: %s" % json.dumps(rows)[:160])


def bulk_send(r):
    # The module has no bulk_send(); send() with a list posts several points
    # in one /dataarray request (its documented bulk form).
    c = ch("PY", "W")
    am = ambient.Ambient(c["ch"], c["wk"], c["rk"])
    ms = epoch_ms("2026-11-30T02:01:00.000Z")
    resp = am.send([{"created": "2026-11-30 11:00:00", "d1": 21}, {"created": ms, "d1": 22}])
    module_status(r, resp, "send([...])")
    rows = read_back(r, c, "n=20")
    if rows is None:
        return
    want = {"2026-11-30T02:00:00.000Z": 21, iso_utc(ms): 22}  # 11:00 JST, epoch ms
    for created, d1 in want.items():
        if not any(x.get("created") == created and x.get("d1") == d1 for x in rows):
            r.fail("read-back lacks d1=%s at %s" % (d1, created))


def read_mode(r, expect_key, **query):
    c = ch("PY", "R")
    am = ambient.Ambient(c["ch"], c["wk"], c["rk"])
    if ENV.get("LAB_SEEDED") != "1":
        r.notes.append("fixture points were not seeded (store not ready)")
    expected = list(reversed([x for x in ENV.get(expect_key, "").split(",") if x]))  # the module reverses (SPEC 1.7)
    try:
        rows = am.read(**query)
    except Exception as e:  # the module raises when the body is not JSON
        status = getattr(getattr(am, "r", None), "status_code", 0)
        if status:
            r.saw(status)
            r.fail("read(%s) raised %s (HTTP %d)" % (query, type(e).__name__, status))
        else:
            r.error("read(%s) raised %s: %s" % (query, type(e).__name__, e))
        return
    r.saw(am.r.status_code)
    expect_rows(r, rows, expected, "read(%s)" % ", ".join("%s=%r" % kv for kv in sorted(query.items())))


def read_n(r):
    read_mode(r, "LAB_Q_N_EXPECT", n=int(ENV["LAB_Q_N"]))


def read_date(r):
    read_mode(r, "LAB_Q_DATE_EXPECT", date=ENV["LAB_Q_DATE"])


def read_range(r):
    read_mode(r, "LAB_Q_RANGE_EXPECT", start=ENV["LAB_Q_START"], end=ENV["LAB_Q_END"])


def getprop(r):
    c = ch("PY", "R")
    am = ambient.Ambient(c["ch"], c["wk"], c["rk"])
    try:
        prop = am.getprop()
    except Exception as e:
        status = getattr(getattr(am, "r", None), "status_code", 0)
        if status:
            r.saw(status)
            r.fail("getprop() raised %s (HTTP %d)" % (type(e).__name__, status))
        else:
            r.error("getprop() raised %s: %s" % (type(e).__name__, e))
        return
    r.saw(am.r.status_code)
    if not isinstance(prop, dict):
        r.fail("getprop() returned %r" % prop)
        return
    if prop.get("ch") != str(c["ch"]):
        r.fail("ch = %r, want %r" % (prop.get("ch"), str(c["ch"])))
    if not isinstance(prop.get("d1", {}).get("name"), str):
        r.fail("prop['d1']['name'] missing (SPEC 1.8)")
    if "writeKey" in prop:
        r.fail("public shape carries writeKey (SPEC 1.8)")


def annotate(r, call, created, member, value):
    c = ch("PY", "A")
    am = ambient.Ambient(c["ch"], c["wk"], c["rk"])
    module_status(r, getattr(am, call)(created, value), "%s()" % call)
    rows = read_back(r, c, "date=" + ENV["LAB_Q_DATE"])
    if rows is None:
        return
    hit = [x for x in rows if x.get("created") == created]
    if not hit:
        r.fail("read-back has no point at %s" % created)
    elif hit[0].get(member) != value:
        r.fail("%s of %s = %r, want %r" % (member, created, hit[0].get(member), value))


def putcmnt(r):
    annotate(r, "putcmnt", ENV["LAB_ANNOTATE_CMNT_AT"], "cmnt", "lab comment")


def sethide(r):
    annotate(r, "sethide", ENV["LAB_ANNOTATE_HIDE_AT"], "hide", True)


def delete_data(r):
    if not hasattr(ambient.Ambient, "delete_data"):
        r.skip("the module has no delete_data() at this commit")
        return
    r.error("delete_data() exists in this version; the harness does not cover it yet")


SCENARIOS = [("preflight", preflight), ("send", send), ("bulk_send", bulk_send), ("read_n", read_n),
             ("read_date", read_date), ("read_range", read_range), ("getprop", getprop),
             ("putcmnt", putcmnt), ("sethide", sethide), ("delete_data", delete_data)]


def main():
    emit({"plan": [name for name, _ in SCENARIOS]})
    for name, fn in SCENARIOS:
        r = Result(name)
        t0 = time.monotonic()
        try:
            fn(r)
        except Exception as e:
            r.error("%s: %s" % (type(e).__name__, e))
            traceback.print_exc(file=sys.stderr)
        r.ms = int((time.monotonic() - t0) * 1000)
        r.emit()


if __name__ == "__main__":
    main()
