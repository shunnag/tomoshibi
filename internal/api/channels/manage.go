// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package channels

import (
	"net/http"

	"github.com/shunnag/tomoshibi/internal/api/httpx"
	"github.com/shunnag/tomoshibi/internal/core"
)

// registerManage adds the channel management routes (M3):
// DELETE /channels/{ch}, POST /channels/{ch}/keys/{which}/regenerate,
// PUT /channels/{ch}/device-keys and DELETE /channels/{ch}/points (all
// data). Owners and administrators only.
func (h *Handlers) registerManage(r *httpx.Router) {
	r.Handle("DELETE", "/channels/{ch}", h.remove)
	r.Handle("POST", "/channels/{ch}/keys/{which}/regenerate", h.regenerate)
	r.Handle("PUT", "/channels/{ch}/device-keys", h.deviceKeys)
	r.Handle("DELETE", "/channels/{ch}/points", h.deleteData)
}

func (h *Handlers) remove(w http.ResponseWriter, r *http.Request) {
	p, ok := httpx.RequireUser(w, r)
	if !ok {
		return
	}
	id, err := channelID(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := h.Channels.Delete(r.Context(), p.Actor, id); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// regenerate replaces the read or write key and answers with both keys
// revealed (the caller has to copy the new one to its devices). A key
// name other than read or write names no resource.
func (h *Handlers) regenerate(w http.ResponseWriter, r *http.Request) {
	p, ok := httpx.RequireUser(w, r)
	if !ok {
		return
	}
	id, err := channelID(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	which := r.PathValue("which")
	if which != "read" && which != "write" {
		httpx.WriteError(w, r, core.ErrNotFound)
		return
	}
	c, err := h.Channels.RegenerateKey(r.Context(), p.Actor, id, which)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, keysJSON{ReadKey: c.ReadKey, WriteKey: c.WriteKey})
}

// deviceKeysJSON is components/schemas/DeviceKeys.
type deviceKeysJSON struct {
	DeviceKeys *[]string `json:"deviceKeys"`
}

func (h *Handlers) deviceKeys(w http.ResponseWriter, r *http.Request) {
	p, ok := httpx.RequireUser(w, r)
	if !ok {
		return
	}
	id, err := channelID(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var body deviceKeysJSON
	if err := httpx.DecodeJSON(w, r, &body); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if body.DeviceKeys == nil {
		httpx.WriteError(w, r, core.ErrInvalid)
		return
	}
	if err := h.Channels.SetDeviceKeys(r.Context(), p.Actor, id, *body.DeviceKeys); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	v, err := h.Channels.Get(r.Context(), p.Actor, id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	keys := v.Channel.DevKeys
	if keys == nil {
		keys = []string{}
	}
	httpx.WriteJSON(w, http.StatusOK, deviceKeysJSON{DeviceKeys: &keys})
}

// deleteData removes every data point of the channel (SPEC 1.10).
func (h *Handlers) deleteData(w http.ResponseWriter, r *http.Request) {
	p, ok := httpx.RequireUser(w, r)
	if !ok {
		return
	}
	id, err := channelID(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := h.Points.DeleteAll(r.Context(), p.Actor, id); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
