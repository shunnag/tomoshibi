// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
#include "Print.h"

#include <math.h>
#include <stdarg.h>
#include <stdio.h>

#include <vector>

#include "Arduino.h"

size_t Print::write(const uint8_t *buffer, size_t size) {
  size_t n = 0;
  while (size--) {
    if (write(*buffer++) == 0) break;
    n++;
  }
  return n;
}

namespace {
size_t printNumber(Print &p, unsigned long long n, bool neg, int base) {
  char buf[72];
  if (base < 2) base = 10;
  int i = 0;
  do {
    int d = static_cast<int>(n % base);
    buf[i++] = static_cast<char>(d < 10 ? '0' + d : 'A' + d - 10);
    n /= base;
  } while (n != 0);
  if (neg) buf[i++] = '-';
  char out[72];
  for (int j = 0; j < i; j++) out[j] = buf[i - 1 - j];
  return p.write(out, i);
}
size_t printSigned(Print &p, long long n, int base) {
  if (base == 0) return p.write(static_cast<uint8_t>(n));
  if (base == 10 && n < 0) return printNumber(p, 0ULL - static_cast<unsigned long long>(n), true, 10);
  return printNumber(p, static_cast<unsigned long long>(n), false, base);
}
size_t printUnsigned(Print &p, unsigned long long n, int base) {
  if (base == 0) return p.write(static_cast<uint8_t>(n));
  return printNumber(p, n, false, base);
}
}  // namespace

size_t Print::print(const __FlashStringHelper *s) { return print(reinterpret_cast<const char *>(s)); }
size_t Print::print(const String &s) { return write(s.c_str(), s.length()); }
size_t Print::print(const char s[]) { return write(s); }
size_t Print::print(char c) { return write(static_cast<uint8_t>(c)); }
size_t Print::print(unsigned char n, int base) { return printUnsigned(*this, n, base); }
size_t Print::print(int n, int base) { return printSigned(*this, n, base); }
size_t Print::print(unsigned int n, int base) { return printUnsigned(*this, n, base); }
size_t Print::print(long n, int base) { return printSigned(*this, n, base); }
size_t Print::print(unsigned long n, int base) { return printUnsigned(*this, n, base); }
size_t Print::print(long long n, int base) { return printSigned(*this, n, base); }
size_t Print::print(unsigned long long n, int base) { return printUnsigned(*this, n, base); }
size_t Print::print(double n, int digits) {
  if (isnan(n)) return print("nan");
  if (isinf(n)) return print("inf");
  char buf[400];
  int len = snprintf(buf, sizeof buf, "%.*f", digits < 0 ? 0 : digits, n);
  return write(buf, static_cast<size_t>(len));
}
size_t Print::print(const Printable &p) { return p.printTo(*this); }

size_t Print::println(void) { return write("\r\n"); }
size_t Print::println(const __FlashStringHelper *s) { return print(s) + println(); }
size_t Print::println(const String &s) { return print(s) + println(); }
size_t Print::println(const char s[]) { return print(s) + println(); }
size_t Print::println(char c) { return print(c) + println(); }
size_t Print::println(unsigned char n, int base) { return print(n, base) + println(); }
size_t Print::println(int n, int base) { return print(n, base) + println(); }
size_t Print::println(unsigned int n, int base) { return print(n, base) + println(); }
size_t Print::println(long n, int base) { return print(n, base) + println(); }
size_t Print::println(unsigned long n, int base) { return print(n, base) + println(); }
size_t Print::println(long long n, int base) { return print(n, base) + println(); }
size_t Print::println(unsigned long long n, int base) { return print(n, base) + println(); }
size_t Print::println(double n, int digits) { return print(n, digits) + println(); }
size_t Print::println(const Printable &p) { return print(p) + println(); }

size_t Print::printf(const char *format, ...) {
  va_list ap;
  va_start(ap, format);
  va_list ap2;
  va_copy(ap2, ap);
  int len = vsnprintf(nullptr, 0, format, ap);
  va_end(ap);
  if (len < 0) {
    va_end(ap2);
    return 0;
  }
  std::vector<char> buf(static_cast<size_t>(len) + 1);
  vsnprintf(buf.data(), buf.size(), format, ap2);
  va_end(ap2);
  return write(buf.data(), static_cast<size_t>(len));
}
