// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package core

import (
	"log/slog"
	"sync"
	"time"

	"github.com/shunnag/tomoshibi/internal/config"
)

// zones caches loaded time zones by IANA name.
var zones sync.Map // name -> *time.Location

// loadZone loads an IANA time zone, cached. "Local" is refused: the host's
// zone is never an instance or viewer setting.
func loadZone(name string) (*time.Location, error) {
	if v, ok := zones.Load(name); ok {
		return v.(*time.Location), nil
	}
	if name == "" || name == "Local" {
		return nil, errUnknownZone
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, err
	}
	zones.Store(name, loc)
	return loc, nil
}

// instanceZone returns the instance time zone; an unknown name falls back
// as in DeviceService (JST for the default name, else UTC) and is logged.
func instanceZone(s config.Snapshot, log *slog.Logger) *time.Location {
	name := s.String(config.KeyInstanceTimezone)
	loc, err := loadZone(name)
	if err == nil {
		return loc
	}
	if log != nil {
		log.Warn("unknown instance time zone; using a fixed offset", "zone", name, "err", err)
	}
	if name == "Asia/Tokyo" {
		return time.FixedZone("JST", 9*3600)
	}
	return time.UTC
}

type zoneError struct{}

func (zoneError) Error() string { return "core: unknown time zone" }

var errUnknownZone error = zoneError{}
