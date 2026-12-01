// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
//
// Arduino String class (public Arduino language reference), implemented on
// std::string.
#ifndef TOMOSHIBI_WSTRING_H
#define TOMOSHIBI_WSTRING_H

#include <stddef.h>

#include <string>

class __FlashStringHelper;
#define FPSTR(p) (reinterpret_cast<const __FlashStringHelper *>(p))
#define F(s) FPSTR(s)

class String {
 public:
  String(const char *cstr = "");
  String(const char *cstr, unsigned int length);
  String(const String &str) = default;
  String(String &&str) noexcept = default;
  String(const __FlashStringHelper *str);
  explicit String(char c);
  explicit String(unsigned char value, unsigned char base = 10);
  explicit String(int value, unsigned char base = 10);
  explicit String(unsigned int value, unsigned char base = 10);
  explicit String(long value, unsigned char base = 10);
  explicit String(unsigned long value, unsigned char base = 10);
  explicit String(long long value, unsigned char base = 10);
  explicit String(unsigned long long value, unsigned char base = 10);
  explicit String(float value, unsigned char decimalPlaces = 2);
  explicit String(double value, unsigned char decimalPlaces = 2);
  ~String() = default;

  String &operator=(const String &rhs) = default;
  String &operator=(String &&rhs) noexcept = default;
  String &operator=(const char *cstr);
  String &operator=(const __FlashStringHelper *str);
  String &operator=(char c);

  unsigned char reserve(unsigned int size);
  unsigned int length() const { return static_cast<unsigned int>(s_.size()); }
  bool isEmpty() const { return s_.empty(); }

  unsigned char concat(const String &str);
  unsigned char concat(const char *cstr);
  unsigned char concat(const char *cstr, unsigned int length);
  unsigned char concat(const __FlashStringHelper *str);
  unsigned char concat(char c);
  unsigned char concat(unsigned char num);
  unsigned char concat(int num);
  unsigned char concat(unsigned int num);
  unsigned char concat(long num);
  unsigned char concat(unsigned long num);
  unsigned char concat(long long num);
  unsigned char concat(unsigned long long num);
  unsigned char concat(float num);
  unsigned char concat(double num);

  template <typename T>
  String &operator+=(const T &rhs) {
    concat(rhs);
    return *this;
  }
  String &operator+=(const char *cstr) {
    concat(cstr);
    return *this;
  }

  int compareTo(const String &s) const;
  bool equals(const String &s) const { return s_ == s.s_; }
  bool equals(const char *cstr) const;
  bool equalsIgnoreCase(const String &s) const;
  bool operator==(const String &rhs) const { return equals(rhs); }
  bool operator==(const char *cstr) const { return equals(cstr); }
  bool operator!=(const String &rhs) const { return !equals(rhs); }
  bool operator!=(const char *cstr) const { return !equals(cstr); }
  bool operator<(const String &rhs) const { return compareTo(rhs) < 0; }
  bool operator>(const String &rhs) const { return compareTo(rhs) > 0; }
  bool operator<=(const String &rhs) const { return compareTo(rhs) <= 0; }
  bool operator>=(const String &rhs) const { return compareTo(rhs) >= 0; }
  bool startsWith(const String &prefix) const;
  bool startsWith(const String &prefix, unsigned int offset) const;
  bool endsWith(const String &suffix) const;

  char charAt(unsigned int index) const;
  void setCharAt(unsigned int index, char c);
  char operator[](unsigned int index) const;
  char &operator[](unsigned int index);
  void getBytes(unsigned char *buf, unsigned int bufsize, unsigned int index = 0) const;
  void toCharArray(char *buf, unsigned int bufsize, unsigned int index = 0) const;
  const char *c_str() const { return s_.c_str(); }
  char *begin() { return &s_[0]; }
  char *end() { return &s_[0] + s_.size(); }
  const char *begin() const { return c_str(); }
  const char *end() const { return c_str() + s_.size(); }

  int indexOf(char ch) const { return indexOf(ch, 0); }
  int indexOf(char ch, unsigned int fromIndex) const;
  int indexOf(const String &str) const { return indexOf(str, 0); }
  int indexOf(const String &str, unsigned int fromIndex) const;
  int lastIndexOf(char ch) const;
  int lastIndexOf(char ch, unsigned int fromIndex) const;
  int lastIndexOf(const String &str) const;
  int lastIndexOf(const String &str, unsigned int fromIndex) const;
  String substring(unsigned int beginIndex) const;
  String substring(unsigned int beginIndex, unsigned int endIndex) const;

  void replace(char find, char replace);
  void replace(const String &find, const String &replace);
  void remove(unsigned int index);
  void remove(unsigned int index, unsigned int count);
  void toLowerCase();
  void toUpperCase();
  void trim();

  long toInt() const;
  float toFloat() const;
  double toDouble() const;

  const std::string &str() const { return s_; }

 private:
  std::string s_;
};

String operator+(const String &lhs, const String &rhs);
String operator+(const String &lhs, const char *rhs);
String operator+(const char *lhs, const String &rhs);
String operator+(const String &lhs, char rhs);
String operator+(const String &lhs, unsigned char rhs);
String operator+(const String &lhs, int rhs);
String operator+(const String &lhs, unsigned int rhs);
String operator+(const String &lhs, long rhs);
String operator+(const String &lhs, unsigned long rhs);
String operator+(const String &lhs, float rhs);
String operator+(const String &lhs, double rhs);
String operator+(const String &lhs, const __FlashStringHelper *rhs);
inline bool operator==(const char *lhs, const String &rhs) { return rhs.equals(lhs); }
inline bool operator!=(const char *lhs, const String &rhs) { return !rhs.equals(lhs); }

#endif
