package server

import (
	"net/http"
	"strings"
	"time"

	"github.com/liyw0205/edgepick/internal/scheduler"
)

func (s *Server) scheduleAPI(w http.ResponseWriter, r *http.Request) bool {
	path := r.URL.Path
	if path == "/api/schedules" && r.Method == "GET" {
		respond(w, 200, map[string]any{"items": s.App.Scheduler.List()})
		return true
	}
	if path == "/api/schedules/preview" && r.Method == "POST" {
		var body scheduler.Schedule
		if !decode(w, r, &body) {
			return true
		}
		now := time.Now()
		times := []time.Time{}
		for i := 0; i < 5; i++ {
			next, err := scheduler.Next(body, now)
			if err != nil {
				fail(w, 422, "schedule", err.Error())
				return true
			}
			times = append(times, next)
			now = next
		}
		respond(w, 200, map[string]any{"times": times})
		return true
	}
	create := path == "/api/schedules" && r.Method == "POST"
	id := strings.TrimPrefix(path, "/api/schedules/")
	if strings.HasSuffix(id, "/run") && r.Method == "POST" {
		job, err := s.App.Scheduler.RunNow(strings.TrimSuffix(id, "/run"))
		if err != nil {
			fail(w, 409, "schedule", err.Error())
		} else {
			respond(w, 202, job)
		}
		return true
	}
	if !create && (!strings.HasPrefix(path, "/api/schedules/") || strings.Contains(id, "/")) {
		return false
	}
	if create || r.Method == "PATCH" {
		var body scheduler.Schedule
		if !decode(w, r, &body) {
			return true
		}
		if !create {
			body.ID = id
		}
		item, err := s.App.Scheduler.Save(body, create)
		if err != nil {
			status := 422
			if !create {
				status = 409
			}
			fail(w, status, "schedule", err.Error())
		} else {
			respond(w, 200, item)
		}
		return true
	}
	if r.Method == "DELETE" {
		if err := s.App.Scheduler.Remove(id); err != nil {
			fail(w, 404, "schedule", "schedule not found")
		} else {
			respond(w, 200, map[string]bool{"ok": true})
		}
		return true
	}
	return false
}
