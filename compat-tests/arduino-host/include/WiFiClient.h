// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
//
// TCP client of the ESP8266/ESP32 Arduino cores, backed by a POSIX socket.
// Behaviour follows the core documentation: connect() returns 1 on success;
// read() returns -1 at once when no byte is buffered; connected() stays true
// while unread bytes remain, also after the peer has closed.
#ifndef TOMOSHIBI_WIFICLIENT_H
#define TOMOSHIBI_WIFICLIENT_H

#include <stddef.h>
#include <stdint.h>

#include <memory>

#include "Arduino.h"
#include "Client.h"
#include "IPAddress.h"

class WiFiClient : public Client {
 public:
  WiFiClient();
  WiFiClient(const WiFiClient &other) = default;  // copies share the socket, as in the cores
  WiFiClient &operator=(const WiFiClient &other) = default;
  ~WiFiClient() override;

  int connect(IPAddress ip, uint16_t port) override;
  int connect(const char *host, uint16_t port) override;
  int connect(const String &host, uint16_t port) { return connect(host.c_str(), port); }
  size_t write(uint8_t c) override;
  size_t write(const uint8_t *buf, size_t size) override;
  using Print::write;
  int available() override;
  int read() override;
  int read(uint8_t *buf, size_t size) override;
  int read(char *buf, size_t size) { return read(reinterpret_cast<uint8_t *>(buf), size); }
  int peek() override;
  void flush() override {}
  void stop() override;
  uint8_t connected() override;
  operator bool() override { return connected() != 0; }

  uint8_t status() { return connected() ? 4 : 0; }
  void setNoDelay(bool nodelay);
  bool getNoDelay() const { return nodelay_; }
  void setSync(bool sync) { (void)sync; }
  int availableForWrite() override { return connected() ? 1460 : 0; }
  IPAddress remoteIP();
  uint16_t remotePort();
  IPAddress localIP();
  uint16_t localPort();

  // Statistics for the lab driver (not part of the Arduino API).
  struct Stats {
    unsigned long connects = 0;
    unsigned long writes = 0;
    unsigned long bytesWritten = 0;
  };
  static const Stats &stats();

 private:
  struct Socket;
  std::shared_ptr<Socket> sock_;
  bool nodelay_ = false;
};

#endif
