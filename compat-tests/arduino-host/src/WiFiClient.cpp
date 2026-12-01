// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
#include "WiFiClient.h"

#include "WiFi.h"

#include <arpa/inet.h>
#include <errno.h>
#include <fcntl.h>
#include <netdb.h>
#include <netinet/in.h>
#include <netinet/tcp.h>
#include <poll.h>
#include <sys/ioctl.h>
#include <sys/socket.h>
#include <unistd.h>

#ifndef MSG_NOSIGNAL
#define MSG_NOSIGNAL 0
#endif

namespace {
WiFiClient::Stats gStats;
const int kConnectTimeoutMs = 5000;

int connectAddr(const struct sockaddr *addr, socklen_t len) {
  int fd = socket(AF_INET, SOCK_STREAM, 0);
  if (fd < 0) return -1;
#ifdef SO_NOSIGPIPE
  int one = 1;
  setsockopt(fd, SOL_SOCKET, SO_NOSIGPIPE, &one, sizeof one);
#endif
  int flags = fcntl(fd, F_GETFL, 0);
  fcntl(fd, F_SETFL, flags | O_NONBLOCK);
  int rc = ::connect(fd, addr, len);
  if (rc < 0 && errno == EINPROGRESS) {
    struct pollfd p = {fd, POLLOUT, 0};
    rc = poll(&p, 1, kConnectTimeoutMs) == 1 ? 0 : -1;
    int err = 0;
    socklen_t elen = sizeof err;
    if (rc == 0 && (getsockopt(fd, SOL_SOCKET, SO_ERROR, &err, &elen) != 0 || err != 0)) rc = -1;
  }
  if (rc != 0) {
    close(fd);
    return -1;
  }
  fcntl(fd, F_SETFL, flags);  // blocking writes, as the cores' write() blocks until sent
  return fd;
}
}  // namespace

struct WiFiClient::Socket {
  int fd = -1;
  ~Socket() {
    if (fd >= 0) close(fd);
  }
};

WiFiClient::WiFiClient() = default;
WiFiClient::~WiFiClient() = default;

const WiFiClient::Stats &WiFiClient::stats() { return gStats; }

int WiFiClient::connect(IPAddress ip, uint16_t port) {
  stop();
  struct sockaddr_in sa = {};
  sa.sin_family = AF_INET;
  sa.sin_port = htons(port);
  memcpy(&sa.sin_addr.s_addr, ip.raw(), 4);
  int fd = connectAddr(reinterpret_cast<struct sockaddr *>(&sa), sizeof sa);
  if (fd < 0) return 0;
  sock_ = std::make_shared<Socket>();
  sock_->fd = fd;
  setNoDelay(nodelay_);
  gStats.connects++;
  return 1;
}

int WiFiClient::connect(const char *host, uint16_t port) {
  IPAddress ip;
  if (ip.fromString(host)) return connect(ip, port);
  if (!WiFi.hostByName(host, ip)) return 0;
  return connect(ip, port);
}

size_t WiFiClient::write(uint8_t c) { return write(&c, 1); }

size_t WiFiClient::write(const uint8_t *buf, size_t size) {
  if (!sock_ || sock_->fd < 0) return 0;
  size_t sent = 0;
  while (sent < size) {
    ssize_t n = send(sock_->fd, buf + sent, size - sent, MSG_NOSIGNAL);
    if (n <= 0) {
      if (n < 0 && errno == EINTR) continue;
      break;
    }
    sent += static_cast<size_t>(n);
  }
  gStats.writes++;
  gStats.bytesWritten += sent;
  return sent;
}

int WiFiClient::available() {
  if (!sock_ || sock_->fd < 0) return 0;
  int n = 0;
  if (ioctl(sock_->fd, FIONREAD, &n) != 0) return 0;
  return n;
}

int WiFiClient::read() {
  uint8_t c;
  return read(&c, 1) == 1 ? c : -1;
}

int WiFiClient::read(uint8_t *buf, size_t size) {
  if (!sock_ || sock_->fd < 0 || size == 0) return -1;
  ssize_t n = recv(sock_->fd, buf, size, MSG_DONTWAIT);
  return n > 0 ? static_cast<int>(n) : -1;
}

int WiFiClient::peek() {
  if (!sock_ || sock_->fd < 0) return -1;
  uint8_t c;
  ssize_t n = recv(sock_->fd, &c, 1, MSG_DONTWAIT | MSG_PEEK);
  return n == 1 ? c : -1;
}

void WiFiClient::stop() { sock_.reset(); }

uint8_t WiFiClient::connected() {
  if (!sock_ || sock_->fd < 0) return 0;
  if (available() > 0) return 1;
  uint8_t c;
  ssize_t n = recv(sock_->fd, &c, 1, MSG_DONTWAIT | MSG_PEEK);
  if (n == 0) return 0;  // orderly shutdown by the peer and nothing left to read
  if (n < 0 && errno != EAGAIN && errno != EWOULDBLOCK) return 0;
  return 1;
}

void WiFiClient::setNoDelay(bool nodelay) {
  nodelay_ = nodelay;
  if (sock_ && sock_->fd >= 0) {
    int v = nodelay ? 1 : 0;
    setsockopt(sock_->fd, IPPROTO_TCP, TCP_NODELAY, &v, sizeof v);
  }
}

static IPAddress addrOf(const struct sockaddr_in &sa) {
  const uint8_t *b = reinterpret_cast<const uint8_t *>(&sa.sin_addr.s_addr);
  return IPAddress(b[0], b[1], b[2], b[3]);
}

IPAddress WiFiClient::remoteIP() {
  struct sockaddr_in sa = {};
  socklen_t len = sizeof sa;
  if (!sock_ || getpeername(sock_->fd, reinterpret_cast<struct sockaddr *>(&sa), &len) != 0) return IPAddress();
  return addrOf(sa);
}

uint16_t WiFiClient::remotePort() {
  struct sockaddr_in sa = {};
  socklen_t len = sizeof sa;
  if (!sock_ || getpeername(sock_->fd, reinterpret_cast<struct sockaddr *>(&sa), &len) != 0) return 0;
  return ntohs(sa.sin_port);
}

IPAddress WiFiClient::localIP() {
  struct sockaddr_in sa = {};
  socklen_t len = sizeof sa;
  if (!sock_ || getsockname(sock_->fd, reinterpret_cast<struct sockaddr *>(&sa), &len) != 0) return IPAddress();
  return addrOf(sa);
}

uint16_t WiFiClient::localPort() {
  struct sockaddr_in sa = {};
  socklen_t len = sizeof sa;
  if (!sock_ || getsockname(sock_->fd, reinterpret_cast<struct sockaddr *>(&sa), &len) != 0) return 0;
  return ntohs(sa.sin_port);
}
