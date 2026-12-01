// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
#include "WString.h"

#include <ctype.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <strings.h>

#include "Arduino.h"

namespace {
std::string fmtInt(unsigned long long v, bool neg, unsigned char base) {
  if (base < 2 || base > 36) base = 10;
  char tmp[72];
  int i = 0;
  do {
    int d = static_cast<int>(v % base);
    tmp[i++] = static_cast<char>(d < 10 ? '0' + d : 'a' + d - 10);
    v /= base;
  } while (v != 0);
  std::string out;
  if (neg) out += '-';
  while (i > 0) out += tmp[--i];
  return out;
}
std::string fmtSigned(long long v, unsigned char base) {
  if (v < 0 && base == 10) return fmtInt(0ULL - static_cast<unsigned long long>(v), true, base);
  return fmtInt(static_cast<unsigned long long>(v), false, base);
}
std::string fmtDouble(double v, unsigned char places) {
  char buf[400];
  snprintf(buf, sizeof buf, "%.*f", static_cast<int>(places), v);
  return buf;
}
}  // namespace

String::String(const char *cstr) : s_(cstr ? cstr : "") {}
String::String(const char *cstr, unsigned int length) : s_(cstr ? std::string(cstr, length) : std::string()) {}
String::String(const __FlashStringHelper *str) : String(reinterpret_cast<const char *>(str)) {}
String::String(char c) : s_(1, c) {}
String::String(unsigned char value, unsigned char base) : s_(fmtInt(value, false, base)) {}
String::String(int value, unsigned char base) : s_(fmtSigned(value, base)) {}
String::String(unsigned int value, unsigned char base) : s_(fmtInt(value, false, base)) {}
String::String(long value, unsigned char base) : s_(fmtSigned(value, base)) {}
String::String(unsigned long value, unsigned char base) : s_(fmtInt(value, false, base)) {}
String::String(long long value, unsigned char base) : s_(fmtSigned(value, base)) {}
String::String(unsigned long long value, unsigned char base) : s_(fmtInt(value, false, base)) {}
String::String(float value, unsigned char decimalPlaces) : s_(fmtDouble(value, decimalPlaces)) {}
String::String(double value, unsigned char decimalPlaces) : s_(fmtDouble(value, decimalPlaces)) {}

String &String::operator=(const char *cstr) {
  s_ = cstr ? cstr : "";
  return *this;
}
String &String::operator=(const __FlashStringHelper *str) { return *this = reinterpret_cast<const char *>(str); }
String &String::operator=(char c) {
  s_.assign(1, c);
  return *this;
}

unsigned char String::reserve(unsigned int size) {
  s_.reserve(size);
  return 1;
}

unsigned char String::concat(const String &str) {
  s_ += str.s_;
  return 1;
}
unsigned char String::concat(const char *cstr) {
  if (cstr == nullptr) return 0;
  s_ += cstr;
  return 1;
}
unsigned char String::concat(const char *cstr, unsigned int length) {
  if (cstr == nullptr) return 0;
  s_.append(cstr, length);
  return 1;
}
unsigned char String::concat(const __FlashStringHelper *str) { return concat(reinterpret_cast<const char *>(str)); }
unsigned char String::concat(char c) {
  s_ += c;
  return 1;
}
unsigned char String::concat(unsigned char num) { return concat(String(num)); }
unsigned char String::concat(int num) { return concat(String(num)); }
unsigned char String::concat(unsigned int num) { return concat(String(num)); }
unsigned char String::concat(long num) { return concat(String(num)); }
unsigned char String::concat(unsigned long num) { return concat(String(num)); }
unsigned char String::concat(long long num) { return concat(String(num)); }
unsigned char String::concat(unsigned long long num) { return concat(String(num)); }
unsigned char String::concat(float num) { return concat(String(num)); }
unsigned char String::concat(double num) { return concat(String(num)); }

int String::compareTo(const String &s) const { return strcmp(c_str(), s.c_str()); }
bool String::equals(const char *cstr) const { return s_ == (cstr ? cstr : ""); }
bool String::equalsIgnoreCase(const String &s) const {
  return s_.size() == s.s_.size() && strcasecmp(c_str(), s.c_str()) == 0;
}
bool String::startsWith(const String &prefix) const { return startsWith(prefix, 0); }
bool String::startsWith(const String &prefix, unsigned int offset) const {
  return offset <= s_.size() && s_.compare(offset, prefix.s_.size(), prefix.s_) == 0;
}
bool String::endsWith(const String &suffix) const {
  return suffix.s_.size() <= s_.size() && s_.compare(s_.size() - suffix.s_.size(), suffix.s_.size(), suffix.s_) == 0;
}

char String::charAt(unsigned int index) const { return index < s_.size() ? s_[index] : 0; }
void String::setCharAt(unsigned int index, char c) {
  if (index < s_.size()) s_[index] = c;
}
char String::operator[](unsigned int index) const { return charAt(index); }
char &String::operator[](unsigned int index) {
  static char dummy;
  if (index >= s_.size()) {
    dummy = 0;
    return dummy;
  }
  return s_[index];
}
void String::getBytes(unsigned char *buf, unsigned int bufsize, unsigned int index) const {
  if (bufsize == 0 || buf == nullptr) return;
  if (index >= s_.size()) {
    buf[0] = 0;
    return;
  }
  size_t n = std::min<size_t>(bufsize - 1, s_.size() - index);
  memcpy(buf, s_.data() + index, n);
  buf[n] = 0;
}
void String::toCharArray(char *buf, unsigned int bufsize, unsigned int index) const {
  getBytes(reinterpret_cast<unsigned char *>(buf), bufsize, index);
}

int String::indexOf(char ch, unsigned int fromIndex) const {
  size_t p = s_.find(ch, fromIndex);
  return p == std::string::npos ? -1 : static_cast<int>(p);
}
int String::indexOf(const String &str, unsigned int fromIndex) const {
  size_t p = s_.find(str.s_, fromIndex);
  return p == std::string::npos ? -1 : static_cast<int>(p);
}
int String::lastIndexOf(char ch) const {
  size_t p = s_.rfind(ch);
  return p == std::string::npos ? -1 : static_cast<int>(p);
}
int String::lastIndexOf(char ch, unsigned int fromIndex) const {
  size_t p = s_.rfind(ch, fromIndex);
  return p == std::string::npos ? -1 : static_cast<int>(p);
}
int String::lastIndexOf(const String &str) const {
  size_t p = s_.rfind(str.s_);
  return p == std::string::npos ? -1 : static_cast<int>(p);
}
int String::lastIndexOf(const String &str, unsigned int fromIndex) const {
  size_t p = s_.rfind(str.s_, fromIndex);
  return p == std::string::npos ? -1 : static_cast<int>(p);
}
String String::substring(unsigned int beginIndex) const { return substring(beginIndex, length()); }
String String::substring(unsigned int beginIndex, unsigned int endIndex) const {
  if (beginIndex > endIndex) std::swap(beginIndex, endIndex);
  if (beginIndex >= s_.size()) return String();
  if (endIndex > s_.size()) endIndex = length();
  String out;
  out.s_ = s_.substr(beginIndex, endIndex - beginIndex);
  return out;
}

void String::replace(char find, char repl) {
  for (char &c : s_)
    if (c == find) c = repl;
}
void String::replace(const String &find, const String &repl) {
  if (find.s_.empty()) return;
  size_t pos = 0;
  while ((pos = s_.find(find.s_, pos)) != std::string::npos) {
    s_.replace(pos, find.s_.size(), repl.s_);
    pos += repl.s_.size();
  }
}
void String::remove(unsigned int index) { remove(index, length()); }
void String::remove(unsigned int index, unsigned int count) {
  if (index >= s_.size()) return;
  s_.erase(index, count);
}
void String::toLowerCase() {
  for (char &c : s_) c = static_cast<char>(tolower(static_cast<unsigned char>(c)));
}
void String::toUpperCase() {
  for (char &c : s_) c = static_cast<char>(toupper(static_cast<unsigned char>(c)));
}
void String::trim() {
  size_t b = 0, e = s_.size();
  while (b < e && isspace(static_cast<unsigned char>(s_[b]))) b++;
  while (e > b && isspace(static_cast<unsigned char>(s_[e - 1]))) e--;
  s_ = s_.substr(b, e - b);
}

long String::toInt() const { return atol(c_str()); }
float String::toFloat() const { return static_cast<float>(atof(c_str())); }
double String::toDouble() const { return atof(c_str()); }

String operator+(const String &lhs, const String &rhs) {
  String out(lhs);
  out.concat(rhs);
  return out;
}
String operator+(const String &lhs, const char *rhs) {
  String out(lhs);
  out.concat(rhs);
  return out;
}
String operator+(const char *lhs, const String &rhs) {
  String out(lhs);
  out.concat(rhs);
  return out;
}
String operator+(const String &lhs, char rhs) {
  String out(lhs);
  out.concat(rhs);
  return out;
}
String operator+(const String &lhs, unsigned char rhs) { return lhs + String(rhs); }
String operator+(const String &lhs, int rhs) { return lhs + String(rhs); }
String operator+(const String &lhs, unsigned int rhs) { return lhs + String(rhs); }
String operator+(const String &lhs, long rhs) { return lhs + String(rhs); }
String operator+(const String &lhs, unsigned long rhs) { return lhs + String(rhs); }
String operator+(const String &lhs, float rhs) { return lhs + String(rhs); }
String operator+(const String &lhs, double rhs) { return lhs + String(rhs); }
String operator+(const String &lhs, const __FlashStringHelper *rhs) { return lhs + String(rhs); }
