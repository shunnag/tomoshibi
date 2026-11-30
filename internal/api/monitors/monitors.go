// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package monitors

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/shunnag/tomoshibi/internal/api/httpx"
	"github.com/shunnag/tomoshibi/internal/core"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/monitorsvc"
)

// Service is the monitor management these handlers use
// (monitorsvc.Service implements it).
type Service interface {
	Overview(ctx context.Context, a domain.Actor) ([]monitorsvc.ChannelMonitors, error)
	Alive(ctx context.Context, a domain.Actor, ch int64) (monitorsvc.AliveView, error)
	PutAlive(ctx context.Context, a domain.Actor, ch int64, in monitorsvc.Input) (monitorsvc.AliveView, error)
	DeleteAlive(ctx context.Context, a domain.Actor, ch int64) error
	DataRules(ctx context.Context, a domain.Actor, ch int64) ([]domain.Monitor, error)
	AddDataRule(ctx context.Context, a domain.Actor, ch int64, in monitorsvc.Input) (domain.Monitor, error)
	UpdateDataRule(ctx context.Context, a domain.Actor, ch int64, index int, in monitorsvc.Input) (domain.Monitor, error)
	DeleteDataRule(ctx context.Context, a domain.Actor, ch int64, index int) error
}

// Handlers serves the monitor endpoints (SPEC 2.9, 4.11). Every endpoint
// needs a logged-in account; monitors of channels the caller does not
// manage do not exist (404).
type Handlers struct {
	Monitors Service
}

// Register adds the routes to r.
func (h *Handlers) Register(r *httpx.Router) {
	r.Handle("GET", "/monitors", h.overview)
	r.Handle("GET", "/channels/{ch}/monitors/alive", h.alive)
	r.Handle("PUT", "/channels/{ch}/monitors/alive", h.putAlive)
	r.Handle("DELETE", "/channels/{ch}/monitors/alive", h.deleteAlive)
	r.Handle("GET", "/channels/{ch}/monitors/data", h.data)
	r.Handle("POST", "/channels/{ch}/monitors/data", h.addData)
	r.Handle("PATCH", "/channels/{ch}/monitors/data/{index}", h.patchData)
	r.Handle("DELETE", "/channels/{ch}/monitors/data/{index}", h.deleteData)
}

// maxChannelID: channel ids stay below 2^31 (SPEC 1.2).
const maxChannelID = 1<<31 - 1

func channelID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("ch"), 10, 64)
	if err != nil || id < 1 || id > maxChannelID {
		return 0, core.ErrNotFound
	}
	return id, nil
}

func ruleIndex(r *http.Request) (int, error) {
	i, err := strconv.Atoi(r.PathValue("index"))
	if err != nil || i < 0 {
		return 0, core.ErrNotFound
	}
	return i, nil
}

// aliveJSON is components/schemas/AliveMonitor.
type aliveJSON struct {
	Channel  int64   `json:"channel"`
	Minutes  int     `json:"minutes"`
	Notify   *int64  `json:"notify"`
	Active   bool    `json:"active"`
	Notified bool    `json:"notified"`
	LastPost *string `json:"lastPost"`
}

// dataJSON is components/schemas/DataMonitor.
type dataJSON struct {
	Index    int     `json:"index"`
	Field    string  `json:"field"`
	Num      int     `json:"num"`
	Calc     string  `json:"calc"`
	Eval     string  `json:"eval"`
	Val1     float64 `json:"val1"`
	Val2     float64 `json:"val2"`
	Notify   *int64  `json:"notify"`
	Active   bool    `json:"active"`
	Notified bool    `json:"notified"`
}

type fieldJSON struct {
	Name  string `json:"name"`
	Color string `json:"color"`
}

// channelMonitorsJSON is components/schemas/ChannelMonitors.
type channelMonitorsJSON struct {
	Channel  int64       `json:"channel"`
	Name     string      `json:"name"`
	Fields   []fieldJSON `json:"fields"`
	LastPost *string     `json:"lastPost"`
	Alive    *aliveJSON  `json:"alive"`
	Data     []dataJSON  `json:"data"`
}

func notifyOf(id int64) *int64 {
	if id == 0 {
		return nil
	}
	return &id
}

func lastPostOf(ms int64) *string {
	if ms == 0 {
		return nil
	}
	s := httpx.TimeMs(ms)
	return &s
}

func aliveOf(m domain.Monitor, lastPost int64) aliveJSON {
	return aliveJSON{Channel: m.Channel, Minutes: m.AliveMinutes, Notify: notifyOf(m.NotifyID), Active: m.Active,
		Notified: m.Notified, LastPost: lastPostOf(lastPost)}
}

func dataOf(m domain.Monitor) dataJSON {
	r := m.Rule
	return dataJSON{Index: m.Pos, Field: r.Field, Num: r.Num, Calc: r.Calc, Eval: r.Eval, Val1: r.Val1, Val2: r.Val2,
		Notify: notifyOf(m.NotifyID), Active: m.Active, Notified: m.Notified}
}

// aliveInput is components/schemas/AliveMonitorInput.
type aliveInput struct {
	Minutes json.RawMessage `json:"minutes"`
	Notify  json.RawMessage `json:"notify"`
	Active  json.RawMessage `json:"active"`
}

// dataInput is components/schemas/DataMonitorInput.
type dataInput struct {
	Field  json.RawMessage `json:"field"`
	Num    json.RawMessage `json:"num"`
	Calc   json.RawMessage `json:"calc"`
	Eval   json.RawMessage `json:"eval"`
	Val1   json.RawMessage `json:"val1"`
	Val2   json.RawMessage `json:"val2"`
	Notify json.RawMessage `json:"notify"`
	Active json.RawMessage `json:"active"`
}

func (in dataInput) input() monitorsvc.Input {
	return monitorsvc.Input{Field: in.Field, Num: in.Num, Calc: in.Calc, Eval: in.Eval, Val1: in.Val1, Val2: in.Val2,
		Notify: in.Notify, Active: in.Active}
}

func (h *Handlers) overview(w http.ResponseWriter, r *http.Request) {
	p, ok := httpx.RequireUser(w, r)
	if !ok {
		return
	}
	all, err := h.Monitors.Overview(r.Context(), p.Actor)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out := make([]channelMonitorsJSON, 0, len(all))
	for _, c := range all {
		j := channelMonitorsJSON{Channel: c.Channel.ID, Name: c.Channel.Name, LastPost: lastPostOf(c.LastPost), Data: []dataJSON{}}
		for _, f := range c.Channel.Fields {
			j.Fields = append(j.Fields, fieldJSON(f))
		}
		if c.Alive != nil {
			a := aliveOf(*c.Alive, c.LastPost)
			j.Alive = &a
		}
		for _, m := range c.Data {
			j.Data = append(j.Data, dataOf(m))
		}
		out = append(out, j)
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// begin checks the session and reads {ch}.
func begin(w http.ResponseWriter, r *http.Request) (domain.Actor, int64, bool) {
	p, ok := httpx.RequireUser(w, r)
	if !ok {
		return domain.Actor{}, 0, false
	}
	ch, err := channelID(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return domain.Actor{}, 0, false
	}
	return p.Actor, ch, true
}

func (h *Handlers) alive(w http.ResponseWriter, r *http.Request) {
	a, ch, ok := begin(w, r)
	if !ok {
		return
	}
	v, err := h.Monitors.Alive(r.Context(), a, ch)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, aliveOf(v.Monitor, v.LastPost))
}

func (h *Handlers) putAlive(w http.ResponseWriter, r *http.Request) {
	a, ch, ok := begin(w, r)
	if !ok {
		return
	}
	var in aliveInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	v, err := h.Monitors.PutAlive(r.Context(), a, ch, monitorsvc.Input{Minutes: in.Minutes, Notify: in.Notify, Active: in.Active})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, aliveOf(v.Monitor, v.LastPost))
}

func (h *Handlers) deleteAlive(w http.ResponseWriter, r *http.Request) {
	a, ch, ok := begin(w, r)
	if !ok {
		return
	}
	if err := h.Monitors.DeleteAlive(r.Context(), a, ch); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handlers) data(w http.ResponseWriter, r *http.Request) {
	a, ch, ok := begin(w, r)
	if !ok {
		return
	}
	rules, err := h.Monitors.DataRules(r.Context(), a, ch)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out := make([]dataJSON, 0, len(rules))
	for _, m := range rules {
		out = append(out, dataOf(m))
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *Handlers) addData(w http.ResponseWriter, r *http.Request) {
	a, ch, ok := begin(w, r)
	if !ok {
		return
	}
	var in dataInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	m, err := h.Monitors.AddDataRule(r.Context(), a, ch, in.input())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, dataOf(m))
}

func (h *Handlers) patchData(w http.ResponseWriter, r *http.Request) {
	a, ch, ok := begin(w, r)
	if !ok {
		return
	}
	index, err := ruleIndex(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var in dataInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	m, err := h.Monitors.UpdateDataRule(r.Context(), a, ch, index, in.input())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, dataOf(m))
}

func (h *Handlers) deleteData(w http.ResponseWriter, r *http.Request) {
	a, ch, ok := begin(w, r)
	if !ok {
		return
	}
	index, err := ruleIndex(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := h.Monitors.DeleteDataRule(r.Context(), a, ch, index); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
