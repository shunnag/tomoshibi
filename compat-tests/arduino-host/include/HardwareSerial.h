// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
//
// The Serial object: output goes to the host's standard error so that the
// lab driver's standard output carries only result lines.
#ifndef TOMOSHIBI_HARDWARESERIAL_H
#define TOMOSHIBI_HARDWARESERIAL_H

#include "Stream.h"

class HardwareSerial : public Stream {
 public:
  void begin(unsigned long baud) { (void)baud; }
  void begin(unsigned long baud, int config) { (void)baud, (void)config; }
  void end() {}
  int available() override { return 0; }
  int read() override { return -1; }
  int peek() override { return -1; }
  void flush() override;
  size_t write(uint8_t c) override;
  size_t write(const uint8_t *buffer, size_t size) override;
  using Print::write;
  void setDebugOutput(bool on) { (void)on; }
  explicit operator bool() const { return true; }
};

extern HardwareSerial Serial;

#endif
