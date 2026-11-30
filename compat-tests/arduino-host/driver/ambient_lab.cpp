// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
//
// Lab driver for the official Ambient Arduino library compiled for a Linux
// host against the shim in ../include (DESIGN 19.1 layer 3). Our own code.
//
// The library source is fetched at test time and never stored in this
// repository; this driver only calls its public methods. Which methods a
// library version offers is detected at compile time (C++17 expression
// SFINAE), so one driver builds against every tag: a method a version lacks
// is reported as SKIP. Every scenario reports what the library returned and
// checks what the server stored through an independent read over a plain
// socket. Result lines go to standard output as "@@LAB {json}"
// (compat-tests/lab/README.md); the library's own Serial output goes to
// standard error.
#include <arpa/inet.h>
#include <netdb.h>
#include <netinet/in.h>
#include <poll.h>
#include <sys/socket.h>
#include <unistd.h>

#include <cerrno>
#include <chrono>
#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <optional>
#include <string>
#include <thread>
#include <type_traits>
#include <utility>
#include <vector>

#include "Ambient.h"
#include "Arduino.h"
#include "WiFiClient.h"

namespace {

// ---------------------------------------------------------------- output

std::string jsonEscape(const std::string &s) {
  std::string out;
  for (unsigned char c : s) {
    switch (c) {
      case '"': out += "\\\""; break;
      case '\\': out += "\\\\"; break;
      case '\n': out += "\\n"; break;
      case '\r': out += "\\r"; break;
      case '\t': out += "\\t"; break;
      default:
        if (c < 0x20) {
          char b[8];
          snprintf(b, sizeof b, "\\u%04x", c);
          out += b;
        } else {
          out += static_cast<char>(c);
        }
    }
  }
  return out;
}

std::string env(const char *name, const char *def = "") {
  const char *v = getenv(name);
  return v ? v : def;
}

std::string gClient, gVersion;

void plan(const std::vector<std::string> &scenarios) {
  std::string list;
  for (const auto &s : scenarios) list += (list.empty() ? "\"" : ",\"") + jsonEscape(s) + "\"";
  printf("@@LAB {\"client\":\"%s\",\"version\":\"%s\",\"plan\":[%s]}\n", jsonEscape(gClient).c_str(),
         jsonEscape(gVersion).c_str(), list.c_str());
  fflush(stdout);
}

struct Result {
  std::string scenario;
  std::string result = "PASS";  // PASS, FAIL, SKIP, ERROR
  int http = 0;                 // first non-200 status observed (client or read-back), else 200; 0 = no reply
  bool replied = false;
  std::vector<std::string> notes;
  long ms = -1;

  void fail(const std::string &why) {
    if (result == "PASS") result = "FAIL";
    notes.push_back(why);
  }
  void error(const std::string &why) {
    result = "ERROR";
    notes.push_back(why);
  }
  void note(const std::string &n) { notes.push_back(n); }
  void saw(long status) {
    replied = true;
    if (status != 200 && http == 0) http = static_cast<int>(status);
  }
  void emit() {
    if (http == 0 && replied) http = 200;
    std::string detail;
    for (const auto &n : notes) detail += (detail.empty() ? "" : "; ") + n;
    printf("@@LAB {\"client\":\"%s\",\"version\":\"%s\",\"scenario\":\"%s\",\"result\":\"%s\",\"http\":%d,\"ms\":%ld,"
           "\"detail\":\"%s\"}\n",
           jsonEscape(gClient).c_str(), jsonEscape(gVersion).c_str(), jsonEscape(scenario).c_str(), result.c_str(), http,
           ms, jsonEscape(detail).c_str());
    fflush(stdout);
  }
};

// ------------------------------------------------- independent read-back

struct HttpReply {
  int status = 0;  // 0: no response
  std::string body;
  std::string error;
};

// get sends one GET over a plain socket to addr:80 (no library, no shim)
// and reads until the server closes the connection.
HttpReply get(const std::string &addr, const std::string &path, const std::string &host) {
  HttpReply r;
  struct addrinfo hints = {};
  hints.ai_family = AF_INET;
  hints.ai_socktype = SOCK_STREAM;
  struct addrinfo *res = nullptr;
  if (getaddrinfo(addr.c_str(), "80", &hints, &res) != 0 || res == nullptr) {
    r.error = "cannot resolve " + addr;
    return r;
  }
  int fd = socket(AF_INET, SOCK_STREAM, 0);
  if (fd < 0 || ::connect(fd, res->ai_addr, res->ai_addrlen) != 0) {
    r.error = std::string("connect ") + addr + ": " + strerror(errno);
    freeaddrinfo(res);
    if (fd >= 0) close(fd);
    return r;
  }
  freeaddrinfo(res);
  std::string req = "GET " + path + " HTTP/1.1\r\nHost: " + host + "\r\nConnection: close\r\n\r\n";
  if (send(fd, req.data(), req.size(), 0) != static_cast<ssize_t>(req.size())) {
    r.error = "send failed";
    close(fd);
    return r;
  }
  std::string raw;
  char buf[4096];
  for (;;) {
    struct pollfd p = {fd, POLLIN, 0};
    if (poll(&p, 1, 10000) != 1) {
      r.error = "read timeout";
      break;
    }
    ssize_t n = recv(fd, buf, sizeof buf, 0);
    if (n <= 0) break;
    raw.append(buf, static_cast<size_t>(n));
  }
  close(fd);
  if (raw.compare(0, 9, "HTTP/1.1 ") == 0 || raw.compare(0, 9, "HTTP/1.0 ") == 0) r.status = atoi(raw.c_str() + 9);
  size_t sep = raw.find("\r\n\r\n");
  if (sep != std::string::npos) r.body = raw.substr(sep + 4);
  if (r.status == 0 && r.error.empty()) r.error = "no HTTP response";
  return r;
}

std::string clip(std::string s, size_t n = 160) {
  while (!s.empty() && (s.back() == '\n' || s.back() == '\r')) s.pop_back();
  return s.size() > n ? s.substr(0, n) + "..." : s;
}

// ------------------------------------------- compile-time API detection

template <int N>
struct Prio : Prio<N - 1> {};
template <>
struct Prio<0> {};

struct Call {
  bool available = false;
  bool returned = false;  // false: the method returns void
  long long value = 0;
};

template <typename F>
Call invoke(F &&f) {
  Call c;
  c.available = true;
  if constexpr (std::is_void_v<decltype(f())>) {
    f();
  } else {
    c.returned = true;
    c.value = static_cast<long long>(f());
  }
  return c;
}

// ExactDouble converts only to double, so a.set(n, ExactDouble{v}) is valid
// only when the library has a set() overload taking a double.
struct ExactDouble {
  double v;
  template <typename T, std::enable_if_t<std::is_same_v<T, double>, int> = 0>
  operator T() const {
    return v;
  }
};

template <typename A>
auto doBegin(A &a, unsigned int ch, char *wk, WiFiClient *c, char *rk, Prio<2>) -> decltype(a.begin(ch, wk, c, rk), Call()) {
  return invoke([&] { return a.begin(ch, wk, c, rk); });
}
template <typename A>
auto doBegin(A &a, unsigned int ch, char *wk, WiFiClient *c, char *, Prio<1>) -> decltype(a.begin(ch, wk, c), Call()) {
  return invoke([&] { return a.begin(ch, wk, c); });
}
template <typename A>
Call doBegin(A &, unsigned int, char *, WiFiClient *, char *, Prio<0>) {
  return Call();
}

template <typename A>
auto doSetText(A &a, int field, char *v, Prio<1>) -> decltype(a.set(field, v), Call()) {
  return invoke([&] { return a.set(field, v); });
}
template <typename A>
Call doSetText(A &, int, char *, Prio<0>) {
  return Call();
}

template <typename A>
auto doSetDouble(A &a, int field, double v, Prio<1>) -> decltype(a.set(field, ExactDouble{v}), Call()) {
  return invoke([&] { return a.set(field, ExactDouble{v}); });
}
template <typename A>
Call doSetDouble(A &, int, double, Prio<0>) {
  return Call();
}

template <typename A>
auto doSend(A &a, uint32_t t, Prio<2>) -> decltype(a.send(t), Call()) {
  return invoke([&] { return a.send(t); });
}
template <typename A>
auto doSend(A &a, uint32_t, Prio<1>) -> decltype(a.send(), Call()) {
  return invoke([&] { return a.send(); });
}
template <typename A>
Call doSend(A &, uint32_t, Prio<0>) {
  return Call();
}

template <typename A>
auto doBulk(A &a, char *buf, uint32_t t, Prio<2>) -> decltype(a.bulk_send(buf, t), Call()) {
  return invoke([&] { return a.bulk_send(buf, t); });
}
template <typename A>
auto doBulk(A &a, char *buf, uint32_t, Prio<1>) -> decltype(a.bulk_send(buf), Call()) {
  return invoke([&] { return a.bulk_send(buf); });
}
template <typename A>
Call doBulk(A &, char *, uint32_t, Prio<0>) {
  return Call();
}

template <typename A>
auto doRead(A &a, char *buf, int len, int n, uint32_t t, Prio<3>) -> decltype(a.read(buf, len, n, t), Call()) {
  return invoke([&] { return a.read(buf, len, n, t); });
}
template <typename A>
auto doRead(A &a, char *buf, int len, int n, uint32_t, Prio<2>) -> decltype(a.read(buf, len, n), Call()) {
  return invoke([&] { return a.read(buf, len, n); });
}
template <typename A>
auto doRead(A &a, char *buf, int len, int, uint32_t, Prio<1>) -> decltype(a.read(buf, len), Call()) {
  return invoke([&] { return a.read(buf, len); });
}
template <typename A>
Call doRead(A &, char *, int, int, uint32_t, Prio<0>) {
  return Call();
}

template <typename A>
auto doDelete(A &a, char *uk, uint32_t t, Prio<2>) -> decltype(a.delete_data(uk, t), Call()) {
  return invoke([&] { return a.delete_data(uk, t); });
}
template <typename A>
auto doDelete(A &a, char *uk, uint32_t, Prio<1>) -> decltype(a.delete_data(uk), Call()) {
  return invoke([&] { return a.delete_data(uk); });
}
template <typename A>
Call doDelete(A &, char *, uint32_t, Prio<0>) {
  return Call();
}

template <typename Id, typename A>
auto doGetChannel(A &a, char *uk, char *dk, Id &id, char *wk, int len, WiFiClient *c, uint32_t t, Prio<2>)
    -> decltype(a.getchannel(uk, dk, id, wk, len, c, t), Call()) {
  return invoke([&] { return a.getchannel(uk, dk, id, wk, len, c, t); });
}
template <typename Id, typename A>
auto doGetChannel(A &a, char *uk, char *dk, Id &id, char *wk, int len, WiFiClient *c, uint32_t, Prio<1>)
    -> decltype(a.getchannel(uk, dk, id, wk, len, c), Call()) {
  return invoke([&] { return a.getchannel(uk, dk, id, wk, len, c); });
}
template <typename Id, typename A>
Call doGetChannel(A &, char *, char *, Id &, char *, int, WiFiClient *, uint32_t, Prio<0>) {
  return Call();
}

template <typename A>
auto statusOf(A &a, Prio<1>) -> decltype(static_cast<long long>(a.status), std::optional<long long>()) {
  return static_cast<long long>(a.status);
}
template <typename A>
std::optional<long long> statusOf(A &, Prio<0>) {
  return std::nullopt;
}

// ------------------------------------------------------------- scenarios

struct Channel {
  std::string ch, wk, rk, devKey;
};

Channel channel(const std::string &prefix, const char *role) {
  std::string p = prefix + "_" + role + "_";
  return Channel{env((p + "CH").c_str()), env((p + "WK").c_str()), env((p + "RK").c_str()), env((p + "DEVKEY").c_str())};
}

std::string gHost, gIP, gUserKey;
uint32_t gTimeout = 5000;
unsigned long gLastSend = 0;

// The library refuses sends less than 4999 ms apart (SPEC 1.11); keep the
// driver's sends further apart than that.
void spaceSends() {
  if (gLastSend != 0) {
    unsigned long since = millis() - gLastSend;
    if (since < 5200) delay(5200 - since);
  }
}

std::vector<char> mutableCopy(const std::string &s) {
  std::vector<char> v(s.begin(), s.end());
  v.push_back(0);
  return v;
}

struct Session {
  WiFiClient client;
  Ambient amb;
  Call begun;
};

// begin() on a fresh library object; false (and an ERROR result) when the
// library rejects the arguments.
bool start(Session &s, const Channel &c, Result &r) {
  auto wk = mutableCopy(c.wk), rk = mutableCopy(c.rk);
  s.begun = doBegin(s.amb, static_cast<unsigned int>(strtoul(c.ch.c_str(), nullptr, 10)), wk.data(), &s.client,
                    rk.data(), Prio<2>{});
  if (!s.begun.available) {
    r.error("begin(channelId, writeKey, client) not found in this library version");
    return false;
  }
  if (s.begun.returned && s.begun.value == 0) {
    r.error("begin() returned false");
    return false;
  }
  return true;
}

void reportStatus(Session &s, Result &r, const char *call) {
  if (auto st = statusOf(s.amb, Prio<1>{})) {
    r.saw(*st);
    if (*st != 200) r.fail(std::string(call) + ": library status = " + std::to_string(*st));
  }
}

// Keys that no fixture uses (synthetic, on compat-tests/synthetic-allowlist.txt).
const char *const kWrongReadKey = "0000000000000000";
const char *const kWrongUserKey = "000000000000000000";

// A call rejected by the server must return well before its stream timeout:
// the official library reads the body of a non-200 reply up to LF too, so an
// error body without LF stalls the call for the whole timeout (SPEC A1).
const long kPromptMs = 1000;

// expectRejected checks the status the library reports (when it exposes
// one) and the reply the server gives to the same request over a plain
// socket: status want and an error body that ends with LF (SPEC A1).
void expectRejected(Session &s, Result &r, const char *call, int want, const std::string &path) {
  if (auto st = statusOf(s.amb, Prio<1>{})) {
    r.saw(*st);
    if (*st != want) r.fail(std::string(call) + ": library status = " + std::to_string(*st) + ", want " + std::to_string(want));
  }
  HttpReply rb = get(gIP, path, gHost);
  if (rb.status == 0) {
    r.error("direct request: " + rb.error);
    return;
  }
  r.saw(rb.status);
  if (rb.status != want)
    r.fail("direct request: HTTP " + std::to_string(rb.status) + ", want " + std::to_string(want));
  else if (rb.body.empty() || rb.body.back() != '\n')
    r.fail("direct request: error body \"" + jsonEscape(rb.body) + "\" does not end with LF (A1)");
}

void expectPrompt(Result &r, const char *call) {
  if (r.ms >= kPromptMs)
    r.fail(std::string(call) + " took " + std::to_string(r.ms) + " ms (limit " + std::to_string(kPromptMs) +
           " ms): it waited for its stream timeout (A1)");
  else
    r.note(std::string(call) + " took " + std::to_string(r.ms) + " ms");
}

HttpReply readBack(const Channel &c, int n) {
  return get(gIP, "/api/v2/channels/" + c.ch + "/data?readKey=" + c.rk + "&n=" + std::to_string(n), gHost);
}

void expectStored(Result &r, const Channel &c, const std::vector<std::string> &fragments) {
  HttpReply rb = readBack(c, 20);
  if (rb.status == 0) {
    r.error("read-back: " + rb.error);
    return;
  }
  r.saw(rb.status);
  if (rb.status != 200) {
    r.fail("read-back HTTP " + std::to_string(rb.status) + " " + clip(rb.body, 40));
    return;
  }
  for (const auto &f : fragments)
    if (rb.body.find(f) == std::string::npos) r.fail("read-back lacks " + f + " in " + clip(rb.body));
}

void preflight(Result &r) {
  struct addrinfo hints = {};
  hints.ai_family = AF_INET;
  struct addrinfo *res = nullptr;
  if (getaddrinfo(gHost.c_str(), nullptr, &hints, &res) != 0 || res == nullptr) {
    r.error("cannot resolve " + gHost);
  } else {
    char ip[INET_ADDRSTRLEN];
    inet_ntop(AF_INET, &reinterpret_cast<struct sockaddr_in *>(res->ai_addr)->sin_addr, ip, sizeof ip);
    freeaddrinfo(res);
    if (gIP != ip) r.error(gHost + " resolves to " + ip + ", want " + gIP);
  }
  for (const std::string &target : {gHost, gIP}) {
    HttpReply h = get(target, "/healthz", target);
    if (h.status != 0) r.saw(h.status);
    if (h.status != 200) r.error("GET http://" + target + "/healthz: " + (h.status ? std::to_string(h.status) : h.error));
  }
  if (r.result == "PASS") r.note(gHost + " = " + gIP + ", /healthz answers by name and by address");
}

void scenarioSend(const std::string &prefix, Result &r) {
  Channel c = channel(prefix, "W");
  Session s;
  if (!start(s, c, r)) return;
  char v1[] = "23.5";
  Call a = doSetText(s.amb, 1, v1, Prio<1>{});
  if (!a.available) {
    r.error("set(field, char *) not found");
    return;
  }
  Call b = doSetDouble(s.amb, 2, 21.25, Prio<1>{});
  std::string want2 = "\"d2\":21.25";
  if (!b.available) {
    char v2[] = "21.25";
    b = doSetText(s.amb, 2, v2, Prio<1>{});
    r.note("no set(field, double): d2 sent as text");
  }
  spaceSends();
  unsigned long t0 = millis();
  Call sent = doSend(s.amb, gTimeout, Prio<2>{});
  r.ms = static_cast<long>(millis() - t0);
  gLastSend = millis();
  if (!sent.available) {
    r.error("send() not found");
    return;
  }
  if (sent.returned && sent.value == 0) r.fail("send() returned false");
  reportStatus(s, r, "send()");
  expectStored(r, c, {"\"d1\":23.5," + want2});
}

void scenarioBulk(const std::string &prefix, Result &r) {
  Channel c = channel(prefix, "W");
  Session s;
  if (!start(s, c, r)) return;
  std::string body = "{\"writeKey\":\"" + c.wk +
                     "\",\"data\":[{\"created\":\"2026-11-30 09:00:00\",\"d1\":31},"
                     "{\"created\":\"2026-11-30 09:01:00\",\"d1\":32}]}";
  auto buf = mutableCopy(body);
  spaceSends();
  unsigned long t0 = millis();
  Call b = doBulk(s.amb, buf.data(), gTimeout, Prio<2>{});
  r.ms = static_cast<long>(millis() - t0);
  gLastSend = millis();
  if (!b.available) {
    r.result = "SKIP";
    r.note("bulk_send() not in this library version");
    return;
  }
  if (b.returned && b.value <= 0) r.fail("bulk_send() returned " + std::to_string(b.value));
  reportStatus(s, r, "bulk_send()");
  // 09:00 in the instance zone (Asia/Tokyo) is 00:00 UTC (SPEC C5).
  expectStored(r, c,
               {"{\"d1\":31,\"created\":\"2026-11-30T00:00:00.000Z\"}", "{\"d1\":32,\"created\":\"2026-11-30T00:01:00.000Z\"}"});
}

void scenarioRead(const std::string &prefix, Result &r) {
  Channel c = channel(prefix, "R");
  Session s;
  if (!start(s, c, r)) return;
  char buf[512];
  memset(buf, 0, sizeof buf);
  unsigned long t0 = millis();
  Call rd = doRead(s.amb, buf, static_cast<int>(sizeof buf), 1, gTimeout, Prio<3>{});
  r.ms = static_cast<long>(millis() - t0);
  if (!rd.available) {
    r.result = "SKIP";
    r.note("read() not in this library version");
    return;
  }
  if (rd.returned && rd.value == 0) r.fail("read() returned false");
  reportStatus(s, r, "read()");
  if (env("LAB_SEEDED") != "1") r.note("fixture points were not seeded (store not ready)");
  float d1 = 0, d2 = 0;
  int got = sscanf(buf, "[{\"d1\":%f,\"d2\":%f", &d1, &d2);
  double want1 = atof(env("LAB_NEWEST_D1").c_str()), want2 = atof(env("LAB_NEWEST_D2").c_str());
  if (got != 2 || d1 != static_cast<float>(want1) || d2 != static_cast<float>(want2))
    r.fail("fixed-pattern parse of \"" + clip(buf, 80) + "\" gave " + std::to_string(got) + " values");
  if (r.ms >= static_cast<long>(gTimeout) - 100)
    r.fail("read() took " + std::to_string(r.ms) + " ms: it waited for the stream timeout (T7)");
  else
    r.note("read() took " + std::to_string(r.ms) + " ms");
}

void scenarioGetChannel(const std::string &prefix, Result &r) {
  Channel c = channel(prefix, "G");
  Session s;
  auto uk = mutableCopy(gUserKey), dk = mutableCopy(c.devKey);
  char wk[20];  // the buffer size of the documented usage (SPEC C-03)
  memset(wk, 0, sizeof wk);
  unsigned long t0 = millis();
  Call g;
  unsigned long got = 0;
  {
    unsigned int id = 0;
    g = doGetChannel(s.amb, uk.data(), dk.data(), id, wk, static_cast<int>(sizeof wk), &s.client, gTimeout, Prio<2>{});
    got = id;
  }
  if (!g.available) {
    int id = 0;
    g = doGetChannel(s.amb, uk.data(), dk.data(), id, wk, static_cast<int>(sizeof wk), &s.client, gTimeout, Prio<2>{});
    got = static_cast<unsigned long>(id);
  }
  if (!g.available) {
    unsigned long id = 0;
    g = doGetChannel(s.amb, uk.data(), dk.data(), id, wk, static_cast<int>(sizeof wk), &s.client, gTimeout, Prio<2>{});
    got = id;
  }
  r.ms = static_cast<long>(millis() - t0);
  if (!g.available) {
    r.result = "SKIP";
    r.note("getchannel() not in this library version");
    return;
  }
  if (g.returned && g.value == 0) r.fail("getchannel() returned false");
  reportStatus(s, r, "getchannel()");
  if (std::to_string(got) != c.ch) r.fail("channel id " + std::to_string(got) + ", want " + c.ch);
  if (c.wk != wk) r.fail("write key \"" + jsonEscape(wk) + "\" in a 20-byte buffer, want " + c.wk + " (C-03)");
  if (r.ms >= static_cast<long>(gTimeout) - 100)
    r.fail("getchannel() took " + std::to_string(r.ms) + " ms: it waited for the stream timeout (T7)");
  else
    r.note("getchannel() took " + std::to_string(r.ms) + " ms");
}

// read() with a wrong read key on a private channel: 403, returned at once.
void scenarioReadWrongKey(const std::string &prefix, Result &r) {
  Channel c = channel(prefix, "R");
  c.rk = kWrongReadKey;
  Session s;
  if (!start(s, c, r)) return;
  char buf[512];
  memset(buf, 0, sizeof buf);
  unsigned long t0 = millis();
  Call rd = doRead(s.amb, buf, static_cast<int>(sizeof buf), 1, gTimeout, Prio<3>{});
  r.ms = static_cast<long>(millis() - t0);
  if (!rd.available) {
    r.result = "SKIP";
    r.note("read() not in this library version");
    return;
  }
  if (rd.returned && rd.value != 0) r.fail("read() returned true with a wrong read key");
  expectRejected(s, r, "read()", 403, "/api/v2/channels/" + c.ch + "/data?readKey=" + c.rk + "&n=1");
  expectPrompt(r, "read()");
}

// getchannel() with a wrong user key: 403, returned at once.
void scenarioGetChannelWrongKey(const std::string &prefix, Result &r) {
  Channel c = channel(prefix, "G");
  Session s;
  auto uk = mutableCopy(kWrongUserKey), dk = mutableCopy(c.devKey);
  char wk[20];
  memset(wk, 0, sizeof wk);
  unsigned long t0 = millis();
  Call g;
  {
    unsigned int id = 0;
    g = doGetChannel(s.amb, uk.data(), dk.data(), id, wk, static_cast<int>(sizeof wk), &s.client, gTimeout, Prio<2>{});
  }
  if (!g.available) {
    int id = 0;
    g = doGetChannel(s.amb, uk.data(), dk.data(), id, wk, static_cast<int>(sizeof wk), &s.client, gTimeout, Prio<2>{});
  }
  if (!g.available) {
    unsigned long id = 0;
    g = doGetChannel(s.amb, uk.data(), dk.data(), id, wk, static_cast<int>(sizeof wk), &s.client, gTimeout, Prio<2>{});
  }
  r.ms = static_cast<long>(millis() - t0);
  if (!g.available) {
    r.result = "SKIP";
    r.note("getchannel() not in this library version");
    return;
  }
  if (g.returned && g.value != 0) r.fail("getchannel() returned true with a wrong user key");
  expectRejected(s, r, "getchannel()", 403, "/api/v2/channels/?userKey=" + std::string(kWrongUserKey) + "&devKey=" + c.devKey);
  expectPrompt(r, "getchannel()");
}

void scenarioDelete(const std::string &prefix, Result &r) {
  Channel c = channel(prefix, "D");
  Session s;
  if (!start(s, c, r)) return;
  auto uk = mutableCopy(gUserKey);
  unsigned long t0 = millis();
  Call d = doDelete(s.amb, uk.data(), gTimeout, Prio<2>{});
  r.ms = static_cast<long>(millis() - t0);
  if (!d.available) {
    r.result = "SKIP";
    r.note("delete_data() not in this library version");
    return;
  }
  if (d.returned && d.value == 0) r.fail("delete_data() returned false");
  reportStatus(s, r, "delete_data()");
  HttpReply rb = readBack(c, 10);
  if (rb.status == 0) {
    r.error("read-back: " + rb.error);
    return;
  }
  r.saw(rb.status);
  if (rb.status != 200)
    r.fail("read-back HTTP " + std::to_string(rb.status) + " " + clip(rb.body, 40));
  else if (clip(rb.body) != "[]")
    r.fail("channel not empty after delete_data(): " + clip(rb.body));
}

}  // namespace

int main() {
  gClient = env("LAB_CLIENT", "arduino");
  gVersion = env("LAB_VERSION", "unknown");
  gHost = env("LAB_HOST", "ambidata.io");
  gIP = env("LAB_IP");
  gUserKey = env("LAB_USER_KEY");
  gTimeout = static_cast<uint32_t>(strtoul(env("LAB_TIMEOUT_MS", "5000").c_str(), nullptr, 10));
  std::string prefix = env("LAB_PREFIX", "A105");

  struct Step {
    const char *name;
    void (*fn)(const std::string &, Result &);
  };
  const Step steps[] = {
      {"send", scenarioSend},
      {"bulk_send", scenarioBulk},
      {"read", scenarioRead},
      {"getchannel", scenarioGetChannel},
      {"read_wrong_key", scenarioReadWrongKey},
      {"getchannel_wrong_key", scenarioGetChannelWrongKey},
      {"delete_data", scenarioDelete},
  };
  std::vector<std::string> names = {"preflight"};
  for (const auto &s : steps) names.push_back(s.name);
  plan(names);

  Result pre;
  pre.scenario = "preflight";
  unsigned long t0 = millis();
  preflight(pre);
  pre.ms = static_cast<long>(millis() - t0);
  pre.emit();
  for (const auto &s : steps) {
    Result r;
    r.scenario = s.name;
    s.fn(prefix, r);
    r.emit();
  }
  return 0;
}
