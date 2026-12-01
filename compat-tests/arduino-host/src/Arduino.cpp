// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
//
// Timing, misc core functions, the Serial and WiFi objects.
#include "Arduino.h"

#include <ifaddrs.h>
#include <netdb.h>
#include <netinet/in.h>
#include <sys/socket.h>
#include <unistd.h>

#include <chrono>
#include <random>
#include <thread>

#include "WiFi.h"

namespace {
const std::chrono::steady_clock::time_point kStart = std::chrono::steady_clock::now();
std::mt19937 rng(12345);
}  // namespace

unsigned long millis(void) {
  return static_cast<unsigned long>(
      std::chrono::duration_cast<std::chrono::milliseconds>(std::chrono::steady_clock::now() - kStart).count());
}

unsigned long micros(void) {
  return static_cast<unsigned long>(
      std::chrono::duration_cast<std::chrono::microseconds>(std::chrono::steady_clock::now() - kStart).count());
}

void delay(unsigned long ms) { std::this_thread::sleep_for(std::chrono::milliseconds(ms)); }
void delayMicroseconds(unsigned int us) { std::this_thread::sleep_for(std::chrono::microseconds(us)); }

// On the cores yield() lets the network stack run; on a host it gives up the
// CPU for a moment so that polling loops do not spin.
void yield(void) { std::this_thread::sleep_for(std::chrono::microseconds(500)); }

void pinMode(uint8_t, uint8_t) {}
void digitalWrite(uint8_t, uint8_t) {}
int digitalRead(uint8_t) { return LOW; }
int analogRead(uint8_t) { return 0; }

long random(long howbig) {
  if (howbig <= 0) return 0;
  return static_cast<long>(rng() % static_cast<unsigned long>(howbig));
}
long random(long howsmall, long howbig) {
  if (howsmall >= howbig) return howsmall;
  return howsmall + random(howbig - howsmall);
}
void randomSeed(unsigned long seed) { rng.seed(static_cast<unsigned int>(seed)); }

char *dtostrf(double val, signed char width, unsigned char prec, char *s) {
  sprintf(s, "%*.*f", static_cast<int>(width), static_cast<int>(prec), val);
  return s;
}

static char *convert(unsigned long long v, bool neg, char *s, int radix) {
  if (radix < 2 || radix > 36) {
    s[0] = 0;
    return s;
  }
  char tmp[72];
  int i = 0;
  do {
    int d = static_cast<int>(v % radix);
    tmp[i++] = static_cast<char>(d < 10 ? '0' + d : 'a' + d - 10);
    v /= radix;
  } while (v != 0);
  int j = 0;
  if (neg) s[j++] = '-';
  while (i > 0) s[j++] = tmp[--i];
  s[j] = 0;
  return s;
}

char *itoa(int val, char *s, int radix) { return ltoa(val, s, radix); }
char *ltoa(long val, char *s, int radix) {
  if (radix == 10 && val < 0) return convert(0ULL - static_cast<unsigned long long>(val), true, s, radix);
  return convert(static_cast<unsigned long>(val), false, s, radix);
}
char *utoa(unsigned int val, char *s, int radix) { return convert(val, false, s, radix); }
char *ultoa(unsigned long val, char *s, int radix) { return convert(val, false, s, radix); }

HardwareSerial Serial;

void HardwareSerial::flush() { fflush(stderr); }
size_t HardwareSerial::write(uint8_t c) { return fputc(c, stderr) == EOF ? 0 : 1; }
size_t HardwareSerial::write(const uint8_t *buffer, size_t size) { return fwrite(buffer, 1, size, stderr); }

WiFiClass WiFi;

IPAddress WiFiClass::localIP() {
  struct ifaddrs *list = nullptr;
  IPAddress out;
  if (getifaddrs(&list) != 0) return out;
  for (struct ifaddrs *i = list; i != nullptr; i = i->ifa_next) {
    if (i->ifa_addr == nullptr || i->ifa_addr->sa_family != AF_INET) continue;
    const uint8_t *b = reinterpret_cast<const uint8_t *>(
        &reinterpret_cast<const struct sockaddr_in *>(i->ifa_addr)->sin_addr.s_addr);
    if (b[0] == 127) continue;
    out = IPAddress(b[0], b[1], b[2], b[3]);
    break;
  }
  freeifaddrs(list);
  return out;
}

String WiFiClass::macAddress() { return String("02:00:00:00:00:01"); }

uint8_t *WiFiClass::macAddress(uint8_t *mac) {
  const uint8_t m[6] = {0x02, 0, 0, 0, 0, 0x01};
  memcpy(mac, m, 6);
  return mac;
}

int WiFiClass::hostByName(const char *host, IPAddress &result) {
  struct addrinfo hints = {};
  hints.ai_family = AF_INET;
  hints.ai_socktype = SOCK_STREAM;
  struct addrinfo *res = nullptr;
  if (getaddrinfo(host, nullptr, &hints, &res) != 0 || res == nullptr) return 0;
  const uint8_t *b = reinterpret_cast<const uint8_t *>(
      &reinterpret_cast<const struct sockaddr_in *>(res->ai_addr)->sin_addr.s_addr);
  result = IPAddress(b[0], b[1], b[2], b[3]);
  freeaddrinfo(res);
  return 1;
}
