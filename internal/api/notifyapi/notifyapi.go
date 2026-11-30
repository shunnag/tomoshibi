// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package notifyapi

import (
	"context"
	"net/http"
	"strconv"

	"github.com/shunnag/tomoshibi/internal/api/httpx"
	"github.com/shunnag/tomoshibi/internal/core"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/notifysvc"
)

// Service is the target management these handlers use
// (notifysvc.Service implements it).
type Service interface {
	List(ctx context.Context, a domain.Actor) ([]notifysvc.View, error)
	Create(ctx context.Context, a domain.Actor, in notifysvc.Input) (notifysvc.View, error)
	Update(ctx context.Context, a domain.Actor, id int64, in notifysvc.Input) (notifysvc.View, error)
	Delete(ctx context.Context, a domain.Actor, id int64) error
	Test(ctx context.Context, a domain.Actor, id int64) (notifysvc.Result, error)
	Log(ctx context.Context, a domain.Actor, id int64) ([]domain.OutboxItem, error)
}

// Handlers serves notification targets, the test action and the delivery
// log. Every endpoint needs a logged-in account; targets of other users
// do not exist (404) unless the caller is an administrator.
type Handlers struct {
	Targets Service
}

// Register adds the routes to r.
func (h *Handlers) Register(r *httpx.Router) {
	r.Handle("GET", "/notify-targets", h.list)
	r.Handle("POST", "/notify-targets", h.create)
	r.Handle("PATCH", "/notify-targets/{id}", h.patch)
	r.Handle("DELETE", "/notify-targets/{id}", h.delete)
	r.Handle("POST", "/notify-targets/{id}/test", h.test)
	r.Handle("GET", "/notify-targets/{id}/log", h.log)
}

func targetID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		return 0, core.ErrNotFound
	}
	return id, nil
}

// targetJSON is components/schemas/NotifyTarget.
type targetJSON struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Service     string `json:"service"`
	Preset      string `json:"preset,omitempty"`
	ParamMasked string `json:"paramMasked"`
	Usable      bool   `json:"usable"`
	Problem     string `json:"problem,omitempty"`
	Created     string `json:"created"`
}

func targetOf(v notifysvc.View) targetJSON {
	t := v.Target
	j := targetJSON{ID: t.ID, Name: t.Name, Service: string(t.Service), ParamMasked: v.Masked, Usable: v.Usable,
		Problem: v.Problem, Created: httpx.Time(t.Created)}
	if t.Service == domain.ServiceWebhook {
		j.Preset = t.Preset
	}
	return j
}

// targetInput is components/schemas/NotifyTargetInput (and, without
// service, NotifyTargetPatch).
type targetInput struct {
	Name      *string `json:"name"`
	Service   *string `json:"service"`
	Preset    *string `json:"preset"`
	Param     *string `json:"param"`
	Recipient *string `json:"recipient"`
	Secret    *string `json:"secret"`
}

type patchInput struct {
	Name      *string `json:"name"`
	Preset    *string `json:"preset"`
	Param     *string `json:"param"`
	Recipient *string `json:"recipient"`
	Secret    *string `json:"secret"`
}

// resultJSON is components/schemas/DeliveryResult.
type resultJSON struct {
	OK     bool   `json:"ok"`
	Status int    `json:"status"`
	Detail string `json:"detail,omitempty"`
}

// logJSON is components/schemas/DeliveryLogEntry.
type logJSON struct {
	ID        int64   `json:"id"`
	Kind      string  `json:"kind"`
	State     string  `json:"state"`
	Attempts  int     `json:"attempts"`
	LastError string  `json:"lastError,omitempty"`
	Created   string  `json:"created"`
	SentAt    *string `json:"sentAt"`
}

func (h *Handlers) list(w http.ResponseWriter, r *http.Request) {
	p, ok := httpx.RequireUser(w, r)
	if !ok {
		return
	}
	views, err := h.Targets.List(r.Context(), p.Actor)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out := make([]targetJSON, 0, len(views))
	for _, v := range views {
		out = append(out, targetOf(v))
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *Handlers) create(w http.ResponseWriter, r *http.Request) {
	p, ok := httpx.RequireUser(w, r)
	if !ok {
		return
	}
	var in targetInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.Service == nil {
		httpx.WriteError(w, r, domain.Invalid("service", "required", "required"))
		return
	}
	v, err := h.Targets.Create(r.Context(), p.Actor, notifysvc.Input(in))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/t1/notify-targets/"+strconv.FormatInt(v.Target.ID, 10))
	httpx.WriteJSON(w, http.StatusCreated, targetOf(v))
}

// withID checks the session and reads {id}.
func withID(w http.ResponseWriter, r *http.Request) (domain.Actor, int64, bool) {
	p, ok := httpx.RequireUser(w, r)
	if !ok {
		return domain.Actor{}, 0, false
	}
	id, err := targetID(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return domain.Actor{}, 0, false
	}
	return p.Actor, id, true
}

func (h *Handlers) patch(w http.ResponseWriter, r *http.Request) {
	a, id, ok := withID(w, r)
	if !ok {
		return
	}
	var in patchInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	v, err := h.Targets.Update(r.Context(), a, id, notifysvc.Input{Name: in.Name, Preset: in.Preset, Param: in.Param,
		Recipient: in.Recipient, Secret: in.Secret})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, targetOf(v))
}

func (h *Handlers) delete(w http.ResponseWriter, r *http.Request) {
	a, id, ok := withID(w, r)
	if !ok {
		return
	}
	if err := h.Targets.Delete(r.Context(), a, id); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handlers) test(w http.ResponseWriter, r *http.Request) {
	a, id, ok := withID(w, r)
	if !ok {
		return
	}
	res, err := h.Targets.Test(r.Context(), a, id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, resultJSON(res))
}

func (h *Handlers) log(w http.ResponseWriter, r *http.Request) {
	a, id, ok := withID(w, r)
	if !ok {
		return
	}
	items, err := h.Targets.Log(r.Context(), a, id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out := make([]logJSON, 0, len(items))
	for _, it := range items {
		j := logJSON{ID: it.ID, Kind: it.Kind, State: string(it.State), Attempts: it.Attempts, LastError: it.LastError,
			Created: httpx.Time(it.Created)}
		if it.SentAt != nil {
			s := httpx.Time(*it.SentAt)
			j.SentAt = &s
		}
		out = append(out, j)
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}
