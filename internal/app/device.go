// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package app

import (
	"github.com/shunnag/tomoshibi/internal/core"
)

// newDevice builds the service behind the class-K routes of /api/v2
// (DESIGN 8.1) over the store. The App is its settings source, so a
// reloaded settings snapshot applies to the next request; the App also
// flushes its rejection counters (FlushCounters).
func (a *App) newDevice() *core.DeviceService {
	return core.NewDevice(a.Store, a, a.log)
}
