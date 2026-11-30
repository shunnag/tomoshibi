// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
//
// WiFi object of the ESP8266/ESP32 cores. On the host the network is always
// up; begin() and status() report a connected station.
#ifndef TOMOSHIBI_WIFI_H
#define TOMOSHIBI_WIFI_H

#include <stdint.h>

#include "Arduino.h"
#include "IPAddress.h"
#include "WiFiClient.h"

typedef enum {
  WL_NO_SHIELD = 255,
  WL_IDLE_STATUS = 0,
  WL_NO_SSID_AVAIL = 1,
  WL_SCAN_COMPLETED = 2,
  WL_CONNECTED = 3,
  WL_CONNECT_FAILED = 4,
  WL_CONNECTION_LOST = 5,
  WL_DISCONNECTED = 6
} wl_status_t;

typedef enum { WIFI_OFF = 0, WIFI_STA = 1, WIFI_AP = 2, WIFI_AP_STA = 3 } WiFiMode_t;

class WiFiClass {
 public:
  wl_status_t begin(const char *ssid, const char *passphrase = nullptr) {
    (void)ssid, (void)passphrase;
    return WL_CONNECTED;
  }
  wl_status_t status() { return WL_CONNECTED; }
  bool isConnected() { return true; }
  bool mode(WiFiMode_t m) {
    (void)m;
    return true;
  }
  bool disconnect(bool wifioff = false) {
    (void)wifioff;
    return true;
  }
  bool config(IPAddress local, IPAddress gateway, IPAddress subnet) {
    (void)local, (void)gateway, (void)subnet;
    return true;
  }
  void setSleep(bool on) { (void)on; }
  IPAddress localIP();
  String macAddress();
  uint8_t *macAddress(uint8_t *mac);
  int hostByName(const char *host, IPAddress &result);
  int32_t RSSI() { return -50; }
};

extern WiFiClass WiFi;

#endif
