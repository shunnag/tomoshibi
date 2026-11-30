// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
//
// Arduino Stream class (public Arduino reference). Reads that wait for data
// poll read() until the stream timeout (default 1000 ms, setTimeout) has
// passed since the call started, as the reference describes.
#ifndef TOMOSHIBI_STREAM_H
#define TOMOSHIBI_STREAM_H

#include <stddef.h>
#include <stdint.h>

#include "Print.h"
#include "WString.h"

class Stream : public Print {
 public:
  virtual int available() = 0;
  virtual int read() = 0;
  virtual int peek() = 0;

  void setTimeout(unsigned long timeout) { timeout_ = timeout; }
  unsigned long getTimeout() const { return timeout_; }

  bool find(const char *target);
  bool find(const uint8_t *target) { return find(reinterpret_cast<const char *>(target)); }
  bool find(const char *target, size_t length);
  bool find(const uint8_t *target, size_t length) { return find(reinterpret_cast<const char *>(target), length); }
  bool find(char target);
  bool findUntil(const char *target, const char *terminator);
  bool findUntil(const char *target, size_t targetLen, const char *terminator, size_t termLen);

  long parseInt();
  float parseFloat();

  size_t readBytes(char *buffer, size_t length);
  size_t readBytes(uint8_t *buffer, size_t length) { return readBytes(reinterpret_cast<char *>(buffer), length); }
  size_t readBytesUntil(char terminator, char *buffer, size_t length);
  size_t readBytesUntil(char terminator, uint8_t *buffer, size_t length) {
    return readBytesUntil(terminator, reinterpret_cast<char *>(buffer), length);
  }
  String readString();
  String readStringUntil(char terminator);

 protected:
  int timedRead();
  int timedPeek();
  int peekNextDigit(bool allowDot);

  unsigned long timeout_ = 1000;
};

#endif
