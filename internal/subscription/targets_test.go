package subscription

import (
	"testing"

	"github.com/liyw0205/edgepick/internal/config"
)

func TestResolveSubscriptionTarget(t *testing.T) {
	c := config.Default()
	c.Edgetunnel.Host = "legacy.example.com"
	c.Targets = []config.ConnectionTarget{{ID: "alternate", Name: "Alternate", Edgetunnel: config.Edgetunnel{Host: "alternate.example.com", UUID: "00000000-0000-4000-8000-000000000001", WSPath: "/ws"}}}
	legacy, err := ResolveSubscriptionTarget(c, Subscription{})
	if err != nil || legacy.Host != "legacy.example.com" {
		t.Fatalf("legacy resolve = %#v, %v", legacy, err)
	}
	selected, err := ResolveSubscriptionTarget(c, Subscription{TargetID: "alternate"})
	if err != nil || selected.Host != "alternate.example.com" {
		t.Fatalf("explicit resolve = %#v, %v", selected, err)
	}
	if _, err := ResolveSubscriptionTarget(c, Subscription{TargetID: "missing"}); err == nil {
		t.Fatal("accepted missing target")
	}
	if CacheNamespace("") == CacheNamespace("alternate") {
		t.Fatal("target cache namespace collided")
	}
	if CacheNamespace("alternate", "home") == CacheNamespace("alternate", "work") {
		t.Fatal("network profiles shared a target cache namespace")
	}
}
