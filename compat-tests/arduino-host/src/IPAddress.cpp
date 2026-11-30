// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
#include "IPAddress.h"

#include <stdio.h>
#include <string.h>

#include "Print.h"

IPAddress::IPAddress(uint32_t address) { memcpy(bytes_, &address, 4); }

IPAddress::operator uint32_t() const {
  uint32_t v;
  memcpy(&v, bytes_, 4);
  return v;
}

bool IPAddress::operator==(const IPAddress &rhs) const { return memcmp(bytes_, rhs.bytes_, 4) == 0; }

bool IPAddress::fromString(const char *address) {
  unsigned int a, b, c, d;
  char tail;
  if (address == nullptr || sscanf(address, "%u.%u.%u.%u%c", &a, &b, &c, &d, &tail) != 4) return false;
  if (a > 255 || b > 255 || c > 255 || d > 255) return false;
  bytes_[0] = static_cast<uint8_t>(a);
  bytes_[1] = static_cast<uint8_t>(b);
  bytes_[2] = static_cast<uint8_t>(c);
  bytes_[3] = static_cast<uint8_t>(d);
  return true;
}

String IPAddress::toString() const {
  char buf[16];
  snprintf(buf, sizeof buf, "%u.%u.%u.%u", bytes_[0], bytes_[1], bytes_[2], bytes_[3]);
  return String(buf);
}

size_t IPAddress::printTo(Print &p) const { return p.print(toString()); }
