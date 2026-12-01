// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
//
// Self-test of the host shim (run by build.sh before the library is built).
#include <arpa/inet.h>
#include <netinet/in.h>
#include <sys/socket.h>
#include <unistd.h>

#include <cstdio>
#include <string>
#include <thread>

#include "Arduino.h"
#include "IPAddress.h"
#include "WiFi.h"
#include "WiFiClient.h"

static int failures = 0;

#define CHECK(cond)                                                \
  do {                                                             \
    if (!(cond)) {                                                 \
      fprintf(stderr, "selftest: %s:%d: %s\n", __FILE__, __LINE__, #cond); \
      failures++;                                                  \
    }                                                              \
  } while (0)

// MemStream serves fixed bytes and then reports "no data" forever, like a
// socket whose peer closed.
class MemStream : public Stream {
 public:
  explicit MemStream(const char *s) : data_(s) {}
  int available() override { return static_cast<int>(data_.size() - pos_); }
  int read() override { return pos_ < data_.size() ? static_cast<unsigned char>(data_[pos_++]) : -1; }
  int peek() override { return pos_ < data_.size() ? static_cast<unsigned char>(data_[pos_]) : -1; }
  size_t write(uint8_t) override { return 1; }
  using Print::write;

 private:
  std::string data_;
  size_t pos_ = 0;
};

class StringPrint : public Print {
 public:
  size_t write(uint8_t c) override {
    out += static_cast<char>(c);
    return 1;
  }
  using Print::write;
  std::string out;
};

static void testString() {
  String s("abc");
  s += 12;
  s += '-';
  s += String(2.5);
  CHECK(s == "abc12-2.50");
  CHECK(s.indexOf("12") == 3);
  CHECK(s.substring(3, 5) == "12");
  CHECK(String(255, HEX) == "ff");
  CHECK(String(-7) == "-7");
  CHECK(String("  x ").length() == 4);
  String t("  x ");
  t.trim();
  CHECK(t == "x");
  CHECK(String("42abc").toInt() == 42);
  char buf[4];
  String("hello").toCharArray(buf, sizeof buf);
  CHECK(strcmp(buf, "hel") == 0);
  CHECK(String("a") + "b" + 'c' + 1 == "abc1");
  char d[16];
  CHECK(strcmp(dtostrf(21.256, 1, 2, d), "21.26") == 0);
  CHECK(strcmp(dtostrf(-3.0, 6, 1, d), "  -3.0") == 0);
}

static void testPrint() {
  StringPrint p;
  p.print("x=");
  p.print(10);
  p.print(' ');
  p.print(3.14159);
  p.print(' ');
  p.print(255, HEX);
  p.println();
  p.printf("%s:%d", "k", 7);
  CHECK(p.out == "x=10 3.14 FF\r\nk:7");
  IPAddress ip;
  CHECK(ip.fromString("54.65.206.59"));
  CHECK(ip.toString() == "54.65.206.59");
  CHECK(ip[3] == 59);
  CHECK(!ip.fromString("1.2.3"));
}

static void testStream() {
  MemStream m("HTTP/1.1 200 OK\r\nA: b\r\n\r\n[1]\n");
  m.setTimeout(50);
  CHECK(m.find("HTTP/1.1 "));
  CHECK(m.parseInt() == 200);
  CHECK(m.find("\r\n\r\n"));
  CHECK(m.readStringUntil('\n') == "[1]");
  unsigned long t0 = millis();
  CHECK(m.readStringUntil('\n') == "");
  CHECK(millis() - t0 >= 45);  // waited for the timeout
  MemStream o("aaab");
  o.setTimeout(10);
  CHECK(o.find("aab"));
  MemStream q("xyz");
  q.setTimeout(10);
  CHECK(!q.find("nope"));
  char b[8] = {0};
  MemStream r("ab,cd");
  CHECK(r.readBytesUntil(',', b, sizeof b) == 2 && strcmp(b, "ab") == 0);
}

static void testClient() {
  int ls = socket(AF_INET, SOCK_STREAM, 0);
  struct sockaddr_in sa = {};
  sa.sin_family = AF_INET;
  sa.sin_addr.s_addr = htonl(INADDR_LOOPBACK);
  CHECK(bind(ls, reinterpret_cast<struct sockaddr *>(&sa), sizeof sa) == 0);
  socklen_t len = sizeof sa;
  getsockname(ls, reinterpret_cast<struct sockaddr *>(&sa), &len);
  listen(ls, 1);
  uint16_t port = ntohs(sa.sin_port);
  std::thread server([ls] {
    int c = accept(ls, nullptr, nullptr);
    char buf[64];
    ssize_t n = recv(c, buf, sizeof buf, 0);
    (void)n;
    const char reply[] = "HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\n[]";
    send(c, reply, sizeof reply - 1, 0);
    close(c);
  });
  WiFiClient client;
  CHECK(client.connect("127.0.0.1", port) == 1);
  client.print("GET / HTTP/1.1\r\n\r\n");
  client.setTimeout(200);
  CHECK(client.find("\r\n\r\n"));
  unsigned long t0 = millis();
  CHECK(client.readStringUntil('\n') == "[]");  // no LF: returns after the timeout
  CHECK(millis() - t0 >= 190);
  CHECK(!client.connected());
  client.stop();
  server.join();
  close(ls);
  WiFiClient refused;
  CHECK(refused.connect("127.0.0.1", port) == 0);
  CHECK(WiFi.status() == WL_CONNECTED);
}

int main() {
  testString();
  testPrint();
  testStream();
  testClient();
  if (failures) {
    fprintf(stderr, "selftest: %d failure(s)\n", failures);
    return 1;
  }
  printf("arduino-host selftest: ok\n");
  return 0;
}
