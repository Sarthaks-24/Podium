package httpapi

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Sarthaks-24/podium/internal/auth"
	"github.com/Sarthaks-24/podium/internal/export"
	"github.com/Sarthaks-24/podium/internal/httpx"
)

const (
	minExportReason = 10
	maxExportReason = 500
)

func (d Deps) exportRoutes(mux *http.ServeMux, admin func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("POST /api/admin/people/{id}/export", admin(d.exportPersonData))
}

func (d Deps) exportService() *export.Service {
	if d.Export != nil {
		return d.Export
	}
	return &export.Service{DB: d.DB, Now: d.now}
}

// exportPersonData is POST /api/admin/people/{id}/export.
func (d Deps) exportPersonData(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u := auth.UserFrom(ctx)
	org, err := d.Auth.Organisation(ctx)
	if err != nil {
		httpx.InternalError(d.Log, w, r, err)
		return
	}
	if !org.ExportAllowed(u.Role) {
		httpx.WriteError(w, http.StatusForbidden, "export_not_allowed", "Only the owner can export personal data.")
		return
	}

	id, ok := httpx.ParseID(r.PathValue("id"))
	if !ok {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "There is no account with that id.")
		return
	}

	var req struct {
		Sections []string `json:"sections"`
		Format   string   `json:"format"`
		Reason   string   `json:"reason"`
	}
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}

	fields := map[string]string{}
	sections, err := export.NormalizeSections(req.Sections)
	if err != nil {
		fields["sections"] = "Choose at least one valid section to export."
	}
	if req.Format != export.FormatJSON && req.Format != export.FormatZip {
		fields["format"] = "Choose json or zip."
	}
	reason := strings.TrimSpace(req.Reason)
	if n := utf8.RuneCountInString(reason); n < minExportReason || n > maxExportReason {
		fields["reason"] = "Give a reason between 10 and 500 characters."
	}
	if len(fields) > 0 {
		httpx.WriteJSON(w, http.StatusBadRequest, map[string]httpx.APIError{
			"error": {Code: "bad_request", Message: "Fix the marked fields and try again.", Fields: fields},
		})
		return
	}

	var subjectEmail string
	err = d.DB.QueryRowContext(ctx, `SELECT email FROM users WHERE id = ?`, id).Scan(&subjectEmail)
	if errors.Is(err, sql.ErrNoRows) {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "There is no account with that id.")
		return
	}
	if err != nil {
		httpx.InternalError(d.Log, w, r, err)
		return
	}

	data, name, err := d.exportService().Build(ctx, id, sections, req.Format)
	switch {
	case errors.Is(err, export.ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, "not_found", "There is no account with that id.")
		return
	case errors.Is(err, export.ErrBusy):
		httpx.WriteError(w, http.StatusConflict, "export_busy", "Another personal data export is already running. Try again in a moment.")
		return
	case errors.Is(err, export.ErrTooLarge):
		httpx.WriteError(w, http.StatusRequestEntityTooLarge, "export_too_large", "This export is larger than 50 MB. Export fewer sections at a time.")
		return
	case err != nil:
		httpx.InternalError(d.Log, w, r, err)
		return
	}

	actCtx := auth.WithActor(ctx, auth.Actor{ID: u.ID, Email: u.Email, Role: u.Role})
	details := map[string]any{
		"subject_email": subjectEmail,
		"sections":      sections,
		"format":        req.Format,
		"reason":        reason,
		"bytes":         len(data),
	}
	if err := auth.RecordSite(actCtx, d.DB, d.now(), auth.AuditPersonalDataExported, subjectEmail, details); err != nil {
		httpx.InternalError(d.Log, w, r, err)
		return
	}

	ct := "application/json; charset=utf-8"
	if req.Format == export.FormatZip {
		ct = "application/zip"
	}
	httpx.Attachment(w, ct, name)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(http.StatusOK)
	w.Write(data)
}
