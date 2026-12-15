package httpapi

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/krmylmz/hybrid-pm/internal/project"
)

// Work item collaboration (FR-309, FR-311): comments, attachments,
// checklist and activity.

// uploadPath is the one API write that takes a raw file body
// (application/octet-stream). That type is not a CORS "simple" one, so a
// cross-site form cannot send it either (see requireJSON).
var uploadPath = regexp.MustCompile(`^/api/v1/work-items/[^/]+/attachments$`)

// inlineTypes are shown in the browser; everything else downloads.
var inlineTypes = map[string]bool{"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true,
	"application/pdf": true, "text/plain": true}

func (a *api) listComments(w http.ResponseWriter, r *http.Request) {
	items, err := a.projects.ListComments(r.Context(), actor(r), r.PathValue("ref"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (a *api) addComment(w http.ResponseWriter, r *http.Request) {
	var in project.CommentInput
	if !decode(w, r, &in) {
		return
	}
	c, err := a.projects.AddComment(r.Context(), actor(r), r.PathValue("ref"), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, c)
}

func (a *api) updateComment(w http.ResponseWriter, r *http.Request) {
	var in project.CommentInput
	if !decode(w, r, &in) {
		return
	}
	c, err := a.projects.UpdateComment(r.Context(), actor(r), r.PathValue("id"), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (a *api) deleteComment(w http.ResponseWriter, r *http.Request) {
	if err := a.projects.DeleteComment(r.Context(), actor(r), r.PathValue("id")); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) listAttachments(w http.ResponseWriter, r *http.Request) {
	items, err := a.projects.ListAttachments(r.Context(), actor(r), r.PathValue("ref"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// addAttachment takes the raw file as the body; X-File-Name (URL-encoded)
// names it and X-File-Type gives its media type.
func (a *api) addAttachment(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, project.MaxAttachmentBytes))
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		writeError(w, http.StatusRequestEntityTooLarge, "too_large", "a file may be at most 10 MB")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "could not read the file")
		return
	}
	name, err := url.QueryUnescape(r.Header.Get("X-File-Name"))
	if err != nil {
		name = r.Header.Get("X-File-Name")
	}
	t, err := a.projects.AddAttachment(r.Context(), actor(r), r.PathValue("ref"), name, r.Header.Get("X-File-Type"), data)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, t)
}

func (a *api) getAttachment(w http.ResponseWriter, r *http.Request) {
	t, data, err := a.projects.GetAttachment(r.Context(), actor(r), r.PathValue("id"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	ct, disp := "application/octet-stream", "attachment"
	if inlineTypes[t.ContentType] {
		ct, disp = t.ContentType, "inline"
	}
	h := w.Header()
	h.Set("Content-Type", ct)
	h.Set("Content-Length", strconv.Itoa(len(data)))
	h.Set("Content-Disposition", mime.FormatMediaType(disp, map[string]string{"filename": t.FileName}))
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "sandbox; default-src 'none'; img-src 'self'; style-src 'unsafe-inline'")
	h.Set("Cache-Control", "private, max-age=3600")
	h.Set("ETag", `"`+t.SHA256+`"`)
	if strings.Contains(r.Header.Get("If-None-Match"), t.SHA256) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	_, _ = w.Write(data)
}

func (a *api) deleteAttachment(w http.ResponseWriter, r *http.Request) {
	if err := a.projects.DeleteAttachment(r.Context(), actor(r), r.PathValue("id")); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) listChecklist(w http.ResponseWriter, r *http.Request) {
	items, err := a.projects.ListChecklist(r.Context(), actor(r), r.PathValue("ref"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (a *api) addChecklistItem(w http.ResponseWriter, r *http.Request) {
	var in project.ChecklistCreate
	if !decode(w, r, &in) {
		return
	}
	c, err := a.projects.AddChecklistItem(r.Context(), actor(r), r.PathValue("ref"), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, c)
}

func (a *api) updateChecklistItem(w http.ResponseWriter, r *http.Request) {
	var in project.ChecklistPatch
	if !decode(w, r, &in) {
		return
	}
	c, err := a.projects.UpdateChecklistItem(r.Context(), actor(r), r.PathValue("id"), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (a *api) deleteChecklistItem(w http.ResponseWriter, r *http.Request) {
	if err := a.projects.DeleteChecklistItem(r.Context(), actor(r), r.PathValue("id")); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) workItemActivity(w http.ResponseWriter, r *http.Request) {
	items, err := a.projects.WorkItemActivity(r.Context(), actor(r), r.PathValue("ref"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}
