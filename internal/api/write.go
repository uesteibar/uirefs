package api

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"

	"github.com/uesteibar/uirefs/internal/store"
)

// maxJSONBody caps a write request body.
const maxJSONBody = 1 << 20

// mutating guards a route that changes data. A web page the owner visits can
// send a cross-site request to this port: a browser cannot send
// application/json cross-site without a preflight, which this server never
// answers, and it always adds Origin. So a body must be JSON (a DELETE without
// one needs none) and an Origin that is not the request's own is refused.
// Same rule as POST /mcp; there are no CORS headers anywhere.
func mutating(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if o := r.Header.Get("Origin"); o != "" {
			if u, err := url.Parse(o); err != nil || u.Host != r.Host {
				writeErr(w, http.StatusForbidden, "cross-origin request refused")
				return
			}
		}
		if r.Method != http.MethodDelete || r.ContentLength != 0 {
			if ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); ct != "application/json" {
				writeErr(w, http.StatusUnsupportedMediaType, "content-type must be application/json")
				return
			}
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxJSONBody)
		next(w, r)
	}
}

// decodeBody reads a JSON object and rejects fields the route does not know.
func decodeBody(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return errors.New("unexpected data after the JSON object")
	}
	return nil
}

// writeStoreErr maps a store error to its HTTP status.
func writeStoreErr(w http.ResponseWriter, err error, notFound string) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeErr(w, http.StatusNotFound, notFound)
	case errors.Is(err, store.ErrInvalid):
		writeErr(w, http.StatusBadRequest, strings.TrimPrefix(err.Error(), store.ErrInvalid.Error()+": "))
	case errors.Is(err, store.ErrConflict):
		writeErr(w, http.StatusConflict, strings.TrimPrefix(err.Error(), store.ErrConflict.Error()+": "))
	default:
		writeErr(w, http.StatusInternalServerError, err.Error())
	}
}

func (s *Server) handlePatch(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var in struct {
		Title       *string   `json:"title"`
		Description *string   `json:"description"`
		Behavior    *string   `json:"behavior"`
		Note        *string   `json:"note"`
		Tags        *[]string `json:"tags"`
	}
	if err := decodeBody(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "bad JSON body: "+err.Error())
		return
	}
	ref, err := s.store.Update(r.Context(), id, store.Update{
		Title: in.Title, Description: in.Description, Behavior: in.Behavior, Note: in.Note, Tags: in.Tags,
	})
	if err != nil {
		writeStoreErr(w, err, "no such reference")
		return
	}
	writeJSON(w, http.StatusOK, detail(ref))
}

// ---- inbox ----

func (s *Server) handleInboxList(w http.ResponseWriter, r *http.Request) {
	q := store.InboxQuery{Newest: true}
	for _, st := range r.URL.Query()["status"] {
		q.Statuses = append(q.Statuses, store.InboxStatus(st))
	}
	items, err := s.store.ListInbox(r.Context(), q)
	if err != nil {
		writeStoreErr(w, err, "no such item")
		return
	}
	counts, err := s.store.InboxCounts(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "counts": counts})
}

func (s *Server) handleInboxAdd(w http.ResponseWriter, r *http.Request) {
	var in struct {
		URL  string `json:"url"`
		Note string `json:"note"`
	}
	if err := decodeBody(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "bad JSON body: "+err.Error())
		return
	}
	item, err := s.store.AddInbox(r.Context(), in.URL, in.Note)
	if err != nil {
		writeStoreErr(w, err, "no such item")
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (s *Server) handleInboxPatch(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var in struct {
		Note   *string `json:"note"`
		Answer *string `json:"answer"`
		Status *string `json:"status"`
	}
	if err := decodeBody(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "bad JSON body: "+err.Error())
		return
	}
	p := store.InboxPatch{Note: in.Note, Answer: in.Answer}
	if in.Status != nil {
		st := store.InboxStatus(*in.Status)
		p.Status = &st
	}
	item, err := s.store.PatchInbox(r.Context(), id, p)
	if err != nil {
		writeStoreErr(w, err, "no such item")
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) handleInboxDelete(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.store.DeleteInbox(r.Context(), id); err != nil {
		writeStoreErr(w, err, "no such item")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
