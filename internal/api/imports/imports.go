// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package imports

import (
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"github.com/shunnag/tomoshibi/internal/api/httpx"
	"github.com/shunnag/tomoshibi/internal/core"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/importer"
)

// Handlers serves the data-import endpoints.
type Handlers struct {
	Imports *importer.DataImports
}

// Register adds the routes to r.
func (h *Handlers) Register(r *httpx.Router) {
	r.Handle("POST", "/channels/{ch}/imports", h.upload)
	r.Handle("GET", "/imports/{id}", h.get)
	r.Handle("POST", "/imports/{id}/commit", h.commit)
	r.Handle("DELETE", "/imports/{id}", h.rollback)
}

// IsUpload reports whether a request is an import upload, the only
// native-API request that may carry a multipart body (httpx.Guard).
func IsUpload(r *http.Request) bool {
	if r.Method != http.MethodPost {
		return false
	}
	rest, ok := strings.CutPrefix(r.URL.Path, "/api/t1/channels/")
	if !ok {
		return false
	}
	id, ok := strings.CutSuffix(rest, "/imports")
	if !ok || id == "" || len(id) > 10 {
		return false
	}
	for i := 0; i < len(id); i++ {
		if id[i] < '0' || id[i] > '9' {
			return false
		}
	}
	return true
}

// maxZoneBytes bounds the zone member of the upload form.
const maxZoneBytes = 64

// codeInsufficientStorage is the problem code of a refused upload when
// the import directory or its volume has no room (507).
const codeInsufficientStorage = "insufficient_storage"

// busyRetryAfter is the Retry-After of a busy answer (429), in seconds.
const busyRetryAfter = "5"

func problem(w http.ResponseWriter, r *http.Request, err error) {
	var tl *importer.TooLargeError
	var ce *importer.ConflictError
	var se *importer.SpaceError
	switch {
	case errors.Is(err, importer.ErrNotFound):
		httpx.WriteError(w, r, core.ErrNotFound)
	case errors.Is(err, importer.ErrForbidden):
		httpx.WriteError(w, r, core.ErrForbidden)
	case errors.Is(err, importer.ErrBusy):
		w.Header().Set("Retry-After", busyRetryAfter)
		httpx.WriteProblem(w, httpx.NewProblem(http.StatusTooManyRequests, httpx.CodeRateLimited,
			"another import of this account is in progress, or the server is busy with imports; try again shortly"))
	case errors.As(err, &se):
		httpx.WriteProblem(w, httpx.NewProblem(http.StatusInsufficientStorage, codeInsufficientStorage, se.Reason))
	case errors.As(err, &tl):
		httpx.WriteProblem(w, httpx.NewProblem(http.StatusRequestEntityTooLarge, httpx.CodeTooLarge,
			fmt.Sprintf("the file is larger than %d MiB", tl.Max>>20)))
	case errors.As(err, &ce):
		httpx.WriteProblem(w, httpx.NewProblem(http.StatusConflict, httpx.CodeConflict, ce.Reason))
	default:
		httpx.WriteError(w, r, err)
	}
}

type pointJSON struct {
	TS       int64              `json:"ts"`
	Seq      int64              `json:"seq"`
	Created  string             `json:"created"`
	Values   map[string]float64 `json:"values"`
	Location *[2]float64        `json:"location,omitempty"`
	Comment  string             `json:"comment,omitempty"`
}

type rowErrorJSON struct {
	Line    int    `json:"line,omitempty"`
	Message string `json:"message"`
}

// batchJSON is components/schemas/ImportBatch. rows is the number of data
// rows in the file while the batch is a preview, and the number of stored
// rows afterwards.
type batchJSON struct {
	ID         int64          `json:"id"`
	Channel    int64          `json:"channel"`
	Filename   string         `json:"filename"`
	State      string         `json:"state"`
	Rows       int64          `json:"rows"`
	Dialect    string         `json:"dialect,omitempty"`
	Zone       string         `json:"zone,omitempty"`
	Fields     []string       `json:"fields,omitempty"`
	Preview    []pointJSON    `json:"preview,omitempty"`
	Errors     []rowErrorJSON `json:"errors,omitempty"`
	ErrorCount int            `json:"errorCount"`
	Skipped    int64          `json:"skipped"`
	Warnings   []string       `json:"warnings,omitempty"` // last-data
	Created    string         `json:"created"`
}

// batchOf renders a batch; warnings are worded in lang ("ja" or "en").
func batchOf(p importer.Preview, lang string) batchJSON {
	b := p.Batch
	out := batchJSON{ID: b.ID, Channel: b.Channel, Filename: b.Filename, State: string(b.State), Rows: b.Rows,
		Dialect: p.Dialect, Zone: p.Zone, Fields: p.Fields, ErrorCount: p.ErrorCount, Skipped: p.Skipped,
		Created: httpx.Time(b.Created)}
	if b.State == domain.ImportPreview && p.Dialect != "" {
		out.Rows = int64(p.Parsed)
	}
	for _, pt := range p.First {
		j := pointJSON{TS: pt.Created, Seq: pt.Seq, Created: httpx.TimeMs(pt.Created), Values: map[string]float64{}, Comment: pt.Cmnt}
		for i := range 8 {
			if v, ok := pt.Value(i); ok {
				j.Values["d"+strconv.Itoa(i+1)] = v
			}
		}
		if pt.HasLoc {
			j.Location = &[2]float64{pt.Lng, pt.Lat}
		}
		out.Preview = append(out.Preview, j)
	}
	for _, e := range p.Errors {
		out.Errors = append(out.Errors, rowErrorJSON{Line: e.Line, Message: e.Msg})
	}
	// --- last-data ---
	for _, w := range p.Warnings {
		out.Warnings = append(out.Warnings, w.Text(lang))
	}
	// --- end last-data ---
	return out
}

func channelID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("ch"), 10, 64)
	if err != nil || id < 1 || id > importer.MaxChannelID {
		return 0, core.ErrNotFound
	}
	return id, nil
}

func batchID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		return 0, core.ErrNotFound
	}
	return id, nil
}

// upload reads the multipart form (members file and zone, in any order),
// stages the file and answers its preview. The account's import slot is
// taken, and the room for the file checked, before the body is read.
func (h *Handlers) upload(w http.ResponseWriter, r *http.Request) {
	p, ok := httpx.RequireUser(w, r)
	if !ok {
		return
	}
	ch, err := channelID(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := h.Imports.CanImport(r.Context(), p.Actor, ch); err != nil {
		problem(w, r, err)
		return
	}
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "multipart/form-data" {
		httpx.WriteProblem(w, httpx.NewProblem(http.StatusUnsupportedMediaType, httpx.CodeUnsupportedMediaType, "send the file as multipart/form-data"))
		return
	}
	end, err := h.Imports.Begin(p.Actor, true)
	if err != nil {
		problem(w, r, err)
		return
	}
	defer end()
	r.Body = http.MaxBytesReader(w, r.Body, importer.MaxUploadBytes+1<<20)
	mr, err := r.MultipartReader()
	if err != nil {
		httpx.WriteError(w, r, domain.Invalid("file", "invalid", "the multipart body cannot be read"))
		return
	}
	var staged *importer.Staged
	defer func() { staged.Discard() }()
	var filename, zone string
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			problem(w, r, uploadError(err))
			return
		}
		switch part.FormName() {
		case "file":
			if staged != nil {
				httpx.WriteError(w, r, domain.Invalid("file", "invalid", "send one file"))
				return
			}
			filename = part.FileName()
			if staged, err = h.Imports.Stage(part); err != nil {
				problem(w, r, uploadError(err))
				return
			}
		case "zone":
			b, err := io.ReadAll(io.LimitReader(part, maxZoneBytes+1))
			if err != nil {
				problem(w, r, uploadError(err))
				return
			}
			if len(b) > maxZoneBytes {
				httpx.WriteError(w, r, domain.Invalid("zone", "invalid", "unknown IANA time zone"))
				return
			}
			zone = strings.TrimSpace(string(b))
		default:
			httpx.WriteError(w, r, domain.Invalid(part.FormName(), "unknown", "unknown member"))
			return
		}
	}
	if staged == nil {
		httpx.WriteError(w, r, domain.Invalid("file", "required", "choose a file"))
		return
	}
	pv, err := h.Imports.Upload(r.Context(), p.Actor, ch, filename, staged, zone)
	staged = nil
	if err != nil {
		problem(w, r, err)
		return
	}
	w.Header().Set("Location", fmt.Sprintf("/api/t1/imports/%d", pv.Batch.ID))
	httpx.WriteJSON(w, http.StatusCreated, batchOf(pv, p.User.Locale))
}

// uploadError keeps the size limit of the body reader recognisable.
func uploadError(err error) error {
	var mbe *http.MaxBytesError
	if errors.As(err, &mbe) {
		return &importer.TooLargeError{Max: importer.MaxUploadBytes}
	}
	return err
}

func (h *Handlers) get(w http.ResponseWriter, r *http.Request) {
	p, ok := httpx.RequireUser(w, r)
	if !ok {
		return
	}
	id, err := batchID(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	pv, err := h.Imports.Get(r.Context(), p.Actor, id)
	if err != nil {
		problem(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, batchOf(pv, p.User.Locale))
}

type commitRequest struct {
	FieldNames bool `json:"fieldNames"`
}

func (h *Handlers) commit(w http.ResponseWriter, r *http.Request) {
	p, ok := httpx.RequireUser(w, r)
	if !ok {
		return
	}
	id, err := batchID(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var in commitRequest
	if _, err := httpx.DecodeOptionalJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	pv, err := h.Imports.Commit(r.Context(), p.Actor, id, in.FieldNames)
	if err != nil {
		problem(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, batchOf(pv, p.User.Locale))
}

func (h *Handlers) rollback(w http.ResponseWriter, r *http.Request) {
	p, ok := httpx.RequireUser(w, r)
	if !ok {
		return
	}
	id, err := batchID(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := h.Imports.Rollback(r.Context(), p.Actor, id); err != nil {
		problem(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
