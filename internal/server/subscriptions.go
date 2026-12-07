package server

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/liyw0205/edgepick/internal/subscription"
)

func (s *Server) subscriptionHTTP(w http.ResponseWriter, r *http.Request) {
	key := r.URL.Query().Get("token")
	if key == "" {
		key = strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	}
	sub, ok := s.App.Subscriptions.Authorize(key)
	if !ok {
		fail(w, 401, "subscription_auth", "invalid subscription key")
		return
	}
	format, err := subscription.SelectFormat(r.URL.Path, r.URL.Query().Get("format"), r.UserAgent())
	if err != nil {
		status := 422
		if r.URL.Path != "/sub" && r.URL.Query().Get("format") != "" {
			status = 400
		}
		fail(w, status, "format", err.Error())
		return
	}
	data, contentType, etag, err := s.App.Subscriptions.Content(sub, format)
	if err != nil {
		fail(w, 503, "subscription_unavailable", "no published subscription available; generate it in management")
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Set("Vary", "User-Agent")
	w.Header().Set("ETag", etag)
	w.Header().Set("profile-update-interval", "6")
	for _, match := range strings.Split(r.Header.Get("If-None-Match"), ",") {
		if strings.TrimSpace(match) == etag || strings.TrimSpace(match) == "*" {
			w.WriteHeader(304)
			return
		}
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	if r.Method != "HEAD" {
		_, _ = w.Write(data)
	}
}

func (s *Server) subscriptionAPI(w http.ResponseWriter, r *http.Request) bool {
	path := r.URL.Path
	if path == "/api/clients" && r.Method == "GET" {
		respond(w, 200, map[string]any{"items": subscription.Clients})
		return true
	}
	if path == "/api/subscriptions" {
		if r.Method == "GET" {
			respond(w, 200, map[string]any{"items": s.App.Subscriptions.List()})
			return true
		}
		if r.Method == "POST" {
			var body subscription.Subscription
			if !decode(w, r, &body) {
				return true
			}
			item, err := s.App.Subscriptions.Save(body, true)
			if err != nil {
				fail(w, 422, "subscription", err.Error())
			} else {
				respond(w, 201, item)
			}
			return true
		}
	}
	if !strings.HasPrefix(path, "/api/subscriptions/") {
		return false
	}
	rest := strings.TrimPrefix(path, "/api/subscriptions/")
	parts := strings.Split(rest, "/")
	id := parts[0]
	if len(parts) == 2 && parts[1] == "publication" && r.Method == "GET" {
		info, err := s.App.Subscriptions.PublicationInfo(id)
		if err != nil {
			fail(w, 404, "subscription", err.Error())
		} else {
			respond(w, 200, info)
		}
		return true
	}
	if len(parts) == 2 && parts[1] == "nodes" && r.Method == "GET" {
		items, revision, err := s.App.Subscriptions.Nodes(id)
		if err != nil {
			fail(w, 404, "subscription", err.Error())
		} else {
			respond(w, 200, map[string]any{"items": items, "revision": revision})
		}
		return true
	}
	if len(parts) == 1 && r.Method == "PATCH" {
		var body subscription.Subscription
		if !decode(w, r, &body) {
			return true
		}
		body.ID = id
		item, err := s.App.Subscriptions.Save(body, false)
		if err != nil {
			fail(w, 409, "subscription", err.Error())
		} else {
			respond(w, 200, item)
		}
		return true
	}
	if len(parts) == 1 && r.Method == "DELETE" {
		if err := s.App.Subscriptions.Delete(id); err != nil {
			status := 404
			if strings.Contains(err.Error(), "cannot be deleted") {
				status = 422
			}
			fail(w, status, "subscription", err.Error())
		} else {
			respond(w, 200, map[string]bool{"ok": true})
		}
		return true
	}
	if len(parts) != 2 || r.Method != "POST" {
		return false
	}
	switch parts[1] {
	case "generate":
		item, err := s.App.Subscriptions.Generate(r.Context(), s.App.Config(), id)
		if err != nil {
			respond(w, 422, map[string]any{"error": map[string]string{"code": "subscription", "message": err.Error()}, "report": item.GenerationReport})
		} else {
			respond(w, 200, item)
		}
		return true
	case "rotate-key":
		if err := s.App.Subscriptions.Rotate(id); err != nil {
			fail(w, 404, "subscription", "subscription not found")
		} else {
			respond(w, 200, map[string]bool{"ok": true})
		}
		return true
	case "links":
		var body struct {
			BaseURL string `json:"baseUrl"`
		}
		if !decode(w, r, &body) {
			return true
		}
		links, err := s.App.Subscriptions.Links(id, body.BaseURL)
		if err != nil {
			fail(w, 422, "links", err.Error())
		} else {
			respond(w, 200, map[string]any{"links": links})
		}
		return true
	}
	return false
}
