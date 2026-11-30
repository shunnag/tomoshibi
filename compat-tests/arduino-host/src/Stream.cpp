// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
#include "Stream.h"

#include <string>

#include "Arduino.h"

int Stream::timedRead() {
  unsigned long start = millis();
  do {
    int c = read();
    if (c >= 0) return c;
    yield();
  } while (millis() - start < timeout_);
  return -1;
}

int Stream::timedPeek() {
  unsigned long start = millis();
  do {
    int c = peek();
    if (c >= 0) return c;
    yield();
  } while (millis() - start < timeout_);
  return -1;
}

int Stream::peekNextDigit(bool allowDot) {
  for (;;) {
    int c = timedPeek();
    if (c < 0 || c == '-' || (c >= '0' && c <= '9') || (allowDot && c == '.')) return c;
    read();
  }
}

bool Stream::find(const char *target) { return findUntil(target, nullptr); }
bool Stream::find(const char *target, size_t length) { return findUntil(target, length, nullptr, 0); }
bool Stream::find(char target) {
  char t[2] = {target, 0};
  return find(t);
}

bool Stream::findUntil(const char *target, const char *terminator) {
  return findUntil(target, target ? strlen(target) : 0, terminator, terminator ? strlen(terminator) : 0);
}

// Reads until target has been seen (true) or terminator has been seen or
// the timeout expired (false). Matching compares the most recent bytes, so
// overlapping prefixes are handled.
bool Stream::findUntil(const char *target, size_t targetLen, const char *terminator, size_t termLen) {
  if (target == nullptr || targetLen == 0) return true;
  std::string window;
  size_t keep = std::max(targetLen, termLen);
  for (;;) {
    int c = timedRead();
    if (c < 0) return false;
    window.push_back(static_cast<char>(c));
    if (window.size() > keep) window.erase(0, window.size() - keep);
    if (window.size() >= targetLen && window.compare(window.size() - targetLen, targetLen, target, targetLen) == 0)
      return true;
    if (terminator != nullptr && termLen > 0 && window.size() >= termLen &&
        window.compare(window.size() - termLen, termLen, terminator, termLen) == 0)
      return false;
  }
}

long Stream::parseInt() {
  bool neg = false, any = false;
  long value = 0;
  int c = peekNextDigit(false);
  if (c < 0) return 0;
  for (;;) {
    if (c == '-' && !any) {
      neg = true;
    } else if (c >= '0' && c <= '9') {
      value = value * 10 + (c - '0');
      any = true;
    } else {
      break;
    }
    read();
    c = timedPeek();
  }
  return neg ? -value : value;
}

float Stream::parseFloat() {
  std::string text;
  int c = peekNextDigit(true);
  if (c < 0) return 0;
  while (c == '-' || c == '.' || (c >= '0' && c <= '9')) {
    text.push_back(static_cast<char>(c));
    read();
    c = timedPeek();
  }
  return static_cast<float>(atof(text.c_str()));
}

size_t Stream::readBytes(char *buffer, size_t length) {
  size_t n = 0;
  while (n < length) {
    int c = timedRead();
    if (c < 0) break;
    buffer[n++] = static_cast<char>(c);
  }
  return n;
}

size_t Stream::readBytesUntil(char terminator, char *buffer, size_t length) {
  size_t n = 0;
  while (n < length) {
    int c = timedRead();
    if (c < 0 || c == terminator) break;
    buffer[n++] = static_cast<char>(c);
  }
  return n;
}

String Stream::readString() {
  String out;
  int c = timedRead();
  while (c >= 0) {
    out += static_cast<char>(c);
    c = timedRead();
  }
  return out;
}

String Stream::readStringUntil(char terminator) {
  String out;
  int c = timedRead();
  while (c >= 0 && c != terminator) {
    out += static_cast<char>(c);
    c = timedRead();
  }
  return out;
}
