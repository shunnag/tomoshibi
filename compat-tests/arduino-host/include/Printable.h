// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
#ifndef TOMOSHIBI_PRINTABLE_H
#define TOMOSHIBI_PRINTABLE_H

#include <stddef.h>

class Print;

// Printable is implemented by objects that can print themselves.
class Printable {
 public:
  virtual ~Printable() {}
  virtual size_t printTo(Print &p) const = 0;
};

#endif
