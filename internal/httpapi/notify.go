package httpapi

import (
	"net/http"
	"strconv"

	"github.com/krmylmz/hybrid-pm/internal/project"
)

// Notification center, preferences and watchers (FR-901..FR-903).

func (a *api) listNotifications(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	page, err := a.projects.ListNotifications(r.Context(), actor(r), r.URL.Query().Get("unread") == "true", limit)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (a *api) readNotifications(w http.ResponseWriter, r *http.Request) {
	var in project.ReadNotifications
	if !decode(w, r, &in) {
		return
	}
	n, err := a.projects.MarkNotificationsRead(r.Context(), actor(r), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"updated": n})
}

func (a *api) notificationPrefs(w http.ResponseWriter, r *http.Request) {
	items, err := a.projects.NotificationPrefs(r.Context(), actor(r))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (a *api) setNotificationPrefs(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Items []project.NotificationPref `json:"items"`
	}
	if !decode(w, r, &in) {
		return
	}
	items, err := a.projects.SetNotificationPrefs(r.Context(), actor(r), in.Items)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (a *api) listWatchers(w http.ResponseWriter, r *http.Request) {
	out, err := a.projects.ListWatchers(r.Context(), actor(r), r.PathValue("ref"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *api) setWatching(on bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		out, err := a.projects.SetWatching(r.Context(), actor(r), r.PathValue("ref"), on)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, out)
	}
}
