// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
//
// Arduino Print class (public Arduino reference): formatted output on top of
// write(uint8_t) and write(const uint8_t *, size_t).
#ifndef TOMOSHIBI_PRINT_H
#define TOMOSHIBI_PRINT_H

#include <stddef.h>
#include <stdint.h>
#include <string.h>

#include "Printable.h"
#include "WString.h"

class Print {
 public:
  virtual ~Print() {}
  virtual size_t write(uint8_t c) = 0;
  virtual size_t write(const uint8_t *buffer, size_t size);
  size_t write(const char *str) {
    return str == nullptr ? 0 : write(reinterpret_cast<const uint8_t *>(str), strlen(str));
  }
  size_t write(const char *buffer, size_t size) {
    return write(reinterpret_cast<const uint8_t *>(buffer), size);
  }
  virtual int availableForWrite() { return 0; }
  virtual void flush() {}
  int getWriteError() const { return writeError_; }
  void clearWriteError() { writeError_ = 0; }

  size_t print(const __FlashStringHelper *s);
  size_t print(const String &s);
  size_t print(const char s[]);
  size_t print(char c);
  size_t print(unsigned char n, int base = 10);
  size_t print(int n, int base = 10);
  size_t print(unsigned int n, int base = 10);
  size_t print(long n, int base = 10);
  size_t print(unsigned long n, int base = 10);
  size_t print(long long n, int base = 10);
  size_t print(unsigned long long n, int base = 10);
  size_t print(double n, int digits = 2);
  size_t print(const Printable &p);

  size_t println(const __FlashStringHelper *s);
  size_t println(const String &s);
  size_t println(const char s[]);
  size_t println(char c);
  size_t println(unsigned char n, int base = 10);
  size_t println(int n, int base = 10);
  size_t println(unsigned int n, int base = 10);
  size_t println(long n, int base = 10);
  size_t println(unsigned long n, int base = 10);
  size_t println(long long n, int base = 10);
  size_t println(unsigned long long n, int base = 10);
  size_t println(double n, int digits = 2);
  size_t println(const Printable &p);
  size_t println(void);

  size_t printf(const char *format, ...) __attribute__((format(printf, 2, 3)));

 protected:
  void setWriteError(int err = 1) { writeError_ = err; }

 private:
  int writeError_ = 0;
};

#endif
