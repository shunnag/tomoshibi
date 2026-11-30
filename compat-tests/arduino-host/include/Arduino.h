// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
//
// Minimal host implementation of the Arduino core API, written by the
// Tomoshibi project from the public Arduino language reference and the
// ESP8266/ESP32 core documentation. It exists only so that unmodified
// client libraries can be compiled for a Linux host and run against a test
// server (DESIGN 19.1 layer 3). Timing functions use the real clock.
#ifndef TOMOSHIBI_ARDUINO_H
#define TOMOSHIBI_ARDUINO_H

#include <ctype.h>
#include <math.h>
#include <stdarg.h>
#include <stddef.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include <algorithm>

#ifndef ARDUINO
#define ARDUINO 10819
#endif

typedef uint8_t byte;
typedef bool boolean;
typedef uint16_t word;

#define HIGH 0x1
#define LOW 0x0
#define INPUT 0x0
#define OUTPUT 0x1
#define INPUT_PULLUP 0x2
#ifndef LED_BUILTIN
#define LED_BUILTIN 2
#endif

#define DEC 10
#define HEX 16
#define OCT 8
#define BIN 2

#ifndef PI
#define PI 3.1415926535897932384626433832795
#endif

using std::max;
using std::min;

template <typename T, typename L, typename H>
inline T constrain(T x, L lo, H hi) {
  return x < lo ? lo : (x > hi ? hi : x);
}

unsigned long millis(void);
unsigned long micros(void);
void delay(unsigned long ms);
void delayMicroseconds(unsigned int us);
void yield(void);

void pinMode(uint8_t pin, uint8_t mode);
void digitalWrite(uint8_t pin, uint8_t val);
int digitalRead(uint8_t pin);
int analogRead(uint8_t pin);

long random(long howbig);
long random(long howsmall, long howbig);
void randomSeed(unsigned long seed);

// AVR libc / ESP core helpers.
char *dtostrf(double val, signed char width, unsigned char prec, char *s);
char *itoa(int val, char *s, int radix);
char *ltoa(long val, char *s, int radix);
char *utoa(unsigned int val, char *s, int radix);
char *ultoa(unsigned long val, char *s, int radix);

inline bool isDigit(int c) { return isdigit(c) != 0; }
inline bool isAlpha(int c) { return isalpha(c) != 0; }
inline bool isAlphaNumeric(int c) { return isalnum(c) != 0; }
inline bool isSpace(int c) { return isspace(c) != 0; }
inline bool isWhitespace(int c) { return c == ' ' || c == '\t'; }
inline bool isHexadecimalDigit(int c) { return isxdigit(c) != 0; }
inline bool isUpperCase(int c) { return isupper(c) != 0; }
inline bool isLowerCase(int c) { return islower(c) != 0; }
inline bool isPrintable(int c) { return isprint(c) != 0; }

#include "pgmspace.h"
#include "WString.h"
#include "Print.h"
#include "Stream.h"
#include "HardwareSerial.h"

#endif
