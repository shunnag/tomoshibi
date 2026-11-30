// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package app

import (
	"strconv"

	"github.com/shunnag/tomoshibi/internal/core"
)

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func coreChannelInput() core.ChannelInput { return core.ChannelInput{} }
