// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package encode

import (
	"strconv"

	"github.com/shunnag/tomoshibi/internal/compat/jsnum"
	"github.com/shunnag/tomoshibi/internal/domain"
)

var fieldNames = [...]string{"d1", "d2", "d3", "d4", "d5", "d6", "d7", "d8"}

// AppendChannel appends a channel object in the owner shape (owner true) or
// the public shape (SPEC 1.8 and 2.2 as amended by A3).
//
// Public shape, the archived member set and order: ch, user, created,
// modified, lastpost, charts, dataperday, chName, chDesc, d1..d8, public,
// showlocation, loc, photoid, phototitle, bd, d_ch, then lastdata when the
// channel has data. showlocation and phototitle are always emitted; bd is
// absent only after the owner deleted the default board (SPEC 2.2).
//
// Owner shape: ch, readKey, writeKey, the public members in the same order
// up to d_ch, then thresh, prop, devkeys, alive (when set), dmons (when
// set), createdZone and lastdata. thresh and prop are owner-only.
func AppendChannel(dst []byte, v domain.ChannelView, owner bool) []byte {
	ch := &v.Channel
	dst = append(dst, `{"ch":`...)
	dst = appendID(dst, ch.ID)
	if owner {
		dst = append(dst, `,"readKey":`...)
		dst = AppendString(dst, ch.ReadKey)
		dst = append(dst, `,"writeKey":`...)
		dst = AppendString(dst, ch.WriteKey)
	}
	dst = append(dst, `,"user":`...)
	dst = appendID(dst, ch.UserID)
	dst = append(dst, `,"created":`...)
	dst = AppendTime(dst, ch.Created.UnixMilli())
	dst = append(dst, `,"modified":`...)
	dst = AppendTime(dst, ch.Modified.UnixMilli())
	dst = append(dst, `,"lastpost":`...)
	dst = AppendTime(dst, v.State.LastPost)
	dst = append(dst, `,"charts":`...)
	dst = strconv.AppendInt(dst, v.Charts, 10)
	dst = append(dst, `,"dataperday":`...)
	dst = strconv.AppendInt(dst, v.DataPerDay, 10)
	dst = append(dst, `,"chName":`...)
	dst = AppendString(dst, ch.Name)
	dst = append(dst, `,"chDesc":`...)
	dst = AppendString(dst, ch.Desc)
	for i, field := range ch.Fields {
		dst = append(dst, ',')
		dst = AppendString(dst, fieldNames[i])
		dst = append(dst, `:{"name":`...)
		dst = AppendString(dst, field.Name)
		dst = append(dst, `,"color":`...)
		color := field.Color
		if color == "" {
			color = fieldNames[i][1:]
		}
		dst = AppendString(dst, color)
		dst = append(dst, '}')
	}
	dst = append(dst, `,"public":`...)
	dst = strconv.AppendBool(dst, ch.Public)
	dst = append(dst, `,"showlocation":`...)
	dst = strconv.AppendBool(dst, ch.ShowLocation)
	dst = append(dst, `,"loc":`...)
	dst = appendLocation(dst, ch.Lng, ch.Lat)
	dst = append(dst, `,"photoid":`...)
	dst = AppendString(dst, ch.PhotoID)
	dst = append(dst, `,"phototitle":`...)
	dst = AppendString(dst, ch.PhotoTitle)
	if ch.DefaultBoard != 0 {
		dst = append(dst, `,"bd":`...)
		dst = appendID(dst, ch.DefaultBoard)
	}
	dst = append(dst, `,"d_ch":true`...)
	if owner {
		dst = append(dst, `,"thresh":`...)
		dst = appendThresholds(dst, ch.Thresh)
		dst = append(dst, `,"prop":`...)
		dst = appendStrings(dst, ch.Prop)
		dst = append(dst, `,"devkeys":`...)
		dst = appendStrings(dst, ch.DevKeys)
		if v.Alive != nil {
			dst = append(dst, `,"alive":{"alive":`...)
			dst = strconv.AppendInt(dst, int64(v.Alive.AliveMinutes), 10)
			dst = appendMonitorTail(dst, v.Alive)
		}
		if len(v.DataRules) > 0 {
			dst = append(dst, `,"dmons":`...)
			dst = appendDataRules(dst, v.DataRules)
		}
		dst = append(dst, `,"createdZone":`...)
		zone := ch.CreatedZone
		if zone == "" {
			zone = domain.ZoneAuto
		}
		dst = AppendString(dst, string(zone))
	}
	if p := v.State.LastPoint; p != nil {
		dst = append(dst, `,"lastdata":`...)
		dst = appendPoint(dst, *p, domain.SyntheticID(ch.ID, p.Seq))
	}
	return append(dst, '}')
}

func appendThresholds(dst []byte, thresholds map[string]float64) []byte {
	dst = append(dst, '{')
	first := true
	for _, field := range fieldNames {
		if value, ok := thresholds[field]; ok {
			if !first {
				dst = append(dst, ',')
			}
			first = false
			dst = AppendString(dst, field)
			dst = append(dst, ':')
			dst = jsnum.AppendFloat(dst, value)
		}
	}
	return append(dst, '}')
}

func appendStrings(dst []byte, items []string) []byte {
	dst = append(dst, '[')
	for i, s := range items {
		if i != 0 {
			dst = append(dst, ',')
		}
		dst = AppendString(dst, s)
	}
	return append(dst, ']')
}

func appendDataRules(dst []byte, rules []domain.Monitor) []byte {
	dst = append(dst, '[')
	for i := range rules {
		if i != 0 {
			dst = append(dst, ',')
		}
		m := &rules[i]
		dst = append(dst, `{"field":`...)
		dst = AppendString(dst, m.Rule.Field)
		dst = append(dst, `,"num":`...)
		dst = strconv.AppendInt(dst, int64(m.Rule.Num), 10)
		dst = append(dst, `,"calc":`...)
		dst = AppendString(dst, m.Rule.Calc)
		dst = append(dst, `,"eval":`...)
		dst = AppendString(dst, m.Rule.Eval)
		dst = append(dst, `,"val1":`...)
		dst = jsnum.AppendFloat(dst, m.Rule.Val1)
		dst = append(dst, `,"val2":`...)
		dst = jsnum.AppendFloat(dst, m.Rule.Val2)
		dst = appendMonitorTail(dst, m)
	}
	return append(dst, ']')
}

func appendMonitorTail(dst []byte, m *domain.Monitor) []byte {
	dst = append(dst, `,"notify":`...)
	if m.NotifyID == 0 {
		dst = append(dst, `""`...)
	} else {
		dst = appendID(dst, m.NotifyID)
	}
	dst = append(dst, `,"active":`...)
	dst = strconv.AppendBool(dst, m.Active)
	dst = append(dst, `,"notified":`...)
	dst = strconv.AppendBool(dst, m.Notified)
	return append(dst, '}')
}

// AppendChannels appends a JSON array of owner-shape channels in list order.
func AppendChannels(dst []byte, vs []domain.ChannelView) []byte {
	dst = append(dst, '[')
	for i := range vs {
		if i != 0 {
			dst = append(dst, ',')
		}
		dst = AppendChannel(dst, vs[i], true)
	}
	return append(dst, ']')
}
