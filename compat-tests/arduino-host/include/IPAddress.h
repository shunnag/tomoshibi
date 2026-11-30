// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
//
// IPv4 address type of the Arduino networking API.
#ifndef TOMOSHIBI_IPADDRESS_H
#define TOMOSHIBI_IPADDRESS_H

#include <stdint.h>

#include "Printable.h"
#include "WString.h"

class IPAddress : public Printable {
 public:
  IPAddress() : IPAddress(0, 0, 0, 0) {}
  IPAddress(uint8_t a, uint8_t b, uint8_t c, uint8_t d) : bytes_{a, b, c, d} {}
  explicit IPAddress(uint32_t address);  // network byte order in memory, as the cores do
  explicit IPAddress(const uint8_t *address) : bytes_{address[0], address[1], address[2], address[3]} {}

  bool fromString(const char *address);
  bool fromString(const String &address) { return fromString(address.c_str()); }
  String toString() const;
  operator uint32_t() const;
  bool operator==(const IPAddress &rhs) const;
  bool operator!=(const IPAddress &rhs) const { return !(*this == rhs); }
  uint8_t operator[](int index) const { return bytes_[index]; }
  uint8_t &operator[](int index) { return bytes_[index]; }
  const uint8_t *raw() const { return bytes_; }
  size_t printTo(Print &p) const override;

 private:
  uint8_t bytes_[4];
};

#endif
