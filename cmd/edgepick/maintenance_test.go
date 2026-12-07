package main

import (
	"bufio"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/liyw0205/edgepick/internal/app"
	"github.com/liyw0205/edgepick/internal/server"
	"github.com/liyw0205/edgepick/internal/service"
)

func TestMaintenanceMenuDeletesOnlyConfirmedPreview(t *testing.T) {
	for _, scenario := range []string{"unchanged", "changed", "cancelled"} {
		t.Run(scenario, func(t *testing.T) {
			a, err := app.OpenIdle(t.TempDir(), "test")
			if err != nil {
				t.Fatal(err)
			}
			defer a.Close()
			stale := func(letter string) string {
				path := "sources/" + strings.Repeat(letter, 64) + ".json"
				if err := a.Store.Write(path, []byte("obsolete fixture")); err != nil {
					t.Fatal(err)
				}
				old := time.Now().Add(-90 * 24 * time.Hour)
				if err := os.Chtimes(a.Store.Path(path), old, old); err != nil {
					t.Fatal(err)
				}
				return path
			}
			original := stale("a")
			previewed := make(chan struct{})
			var once sync.Once
			handler := server.New(a, fstest.MapFS{"index.html": {Data: []byte("fixture")}})
			h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				handler.ServeHTTP(w, r)
				if r.Method == "GET" && r.URL.Path == "/api/storage/retention" {
					once.Do(func() { close(previewed) })
				}
			}))
			defer h.Close()
			if err := a.Store.WriteJSON("instance.json", service.Instance{Address: strings.TrimPrefix(h.URL, "http://"), ID: a.InstanceID, PID: os.Getpid()}); err != nil {
				t.Fatal(err)
			}
			reader, writer := io.Pipe()
			defer reader.Close()
			defer writer.Close()
			done := make(chan error, 1)
			go func() { done <- maintenanceMenu(a.Store.Dir, bufio.NewReader(reader)) }()
			if _, err := io.WriteString(writer, "2\n"); err != nil {
				t.Fatal(err)
			}
			select {
			case <-previewed:
			case err := <-done:
				t.Fatalf("menu stopped before preview: %v", err)
			case <-time.After(3 * time.Second):
				t.Fatal("menu did not preview cleanup")
			}
			added := ""
			if scenario == "changed" {
				added = stale("b")
			}
			answer := "yes\n"
			if scenario == "cancelled" {
				answer = "no\n"
			}
			if _, err := io.WriteString(writer, answer); err != nil {
				t.Fatal(err)
			}
			select {
			case err = <-done:
			case <-time.After(3 * time.Second):
				t.Fatal("menu did not finish")
			}
			if scenario == "changed" && err == nil {
				t.Fatal("cleanup accepted a different set after confirmation")
			}
			if scenario != "changed" && err != nil {
				t.Fatal(err)
			}
			_, statErr := os.Stat(a.Store.Path(original))
			if scenario == "unchanged" {
				if !errors.Is(statErr, os.ErrNotExist) {
					t.Fatalf("confirmed item was not removed: %v", statErr)
				}
			} else if statErr != nil {
				t.Fatalf("unconfirmed item removed: %v", statErr)
			}
			if added != "" {
				if _, err := os.Stat(a.Store.Path(added)); err != nil {
					t.Fatalf("new item removed without being reviewed: %v", err)
				}
			}
		})
	}
}
