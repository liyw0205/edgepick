package config

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

var targetIDPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)
var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
var fingerprintPattern = regexp.MustCompile(`^(?i)(?:[0-9a-f]{64}|(?:[0-9a-f]{2}:){31}[0-9a-f]{2})$`)

// NormalizeConfigTargets canonicalizes optional target/network collections while
// preserving the legacy global Edgetunnel settings unchanged.
func NormalizeConfigTargets(c Config) Config {
	if len(c.Targets) == 0 {
		c.Targets = nil
	}
	if len(c.Networks) == 0 {
		c.Networks = nil
	}
	for i := range c.Targets {
		c.Targets[i].ID = strings.TrimSpace(c.Targets[i].ID)
		c.Targets[i].Name = strings.TrimSpace(c.Targets[i].Name)
		c.Targets[i].Host = strings.TrimSpace(c.Targets[i].Host)
		c.Targets[i].ServerName = strings.TrimSpace(c.Targets[i].ServerName)
	}
	for i := range c.Networks {
		c.Networks[i].ID = strings.TrimSpace(c.Networks[i].ID)
		c.Networks[i].Name = strings.TrimSpace(c.Networks[i].Name)
		c.Networks[i].Fingerprint = strings.ToLower(strings.TrimSpace(c.Networks[i].Fingerprint))
	}
	return c
}

// ValidateConfigTargets validates opt-in endpoint and manually-entered network data.
func ValidateConfigTargets(c Config) error {
	if len(c.Targets) > 64 || len(c.Networks) > 64 {
		return errors.New("target or network profile limit reached")
	}
	ids, hosts, uuids := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, t := range c.Targets {
		e := t.Edgetunnel
		if !targetIDPattern.MatchString(t.ID) || ids[t.ID] || strings.TrimSpace(t.Name) == "" || len(t.Name) > 128 {
			return errors.New("invalid or duplicate target ID/name")
		}
		ids[t.ID] = true
		if !ValidHost(e.Host) || hosts[strings.ToLower(e.Host)] {
			return errors.New("invalid or duplicate target host")
		}
		hosts[strings.ToLower(e.Host)] = true
		if !uuidPattern.MatchString(e.UUID) || uuids[strings.ToLower(e.UUID)] {
			return errors.New("invalid or duplicate target UUID")
		}
		uuids[strings.ToLower(e.UUID)] = true
		if e.ServerName != "" && !ValidHost(e.ServerName) {
			return errors.New("invalid target TLS server name")
		}
		if !strings.HasPrefix(e.WSPath, "/") || strings.ContainsAny(e.WSPath, "\r\n\x00#") || strings.IndexFunc(e.WSPath, func(r rune) bool { return r < 32 || r == 127 }) >= 0 || len(e.WSPath) > 4096 {
			return errors.New("invalid target WS path")
		}
	}
	networkIDs, fingerprints := map[string]bool{}, map[string]bool{}
	for _, n := range c.Networks {
		fingerprint := strings.ToLower(strings.ReplaceAll(n.Fingerprint, ":", ""))
		if !targetIDPattern.MatchString(n.ID) || networkIDs[n.ID] || strings.TrimSpace(n.Name) == "" || len(n.Name) > 128 {
			return errors.New("invalid or duplicate network profile ID/name")
		}
		networkIDs[n.ID] = true
		if !fingerprintPattern.MatchString(n.Fingerprint) || fingerprints[fingerprint] {
			return errors.New("invalid or duplicate network fingerprint")
		}
		fingerprints[fingerprint] = true
	}
	return nil
}

// Target returns a configured target by ID.
func (c Config) Target(id string) (Edgetunnel, bool) {
	for _, t := range c.Targets {
		if t.ID == id {
			return t.Edgetunnel, true
		}
	}
	return Edgetunnel{}, false
}

// CacheNamespace makes target-specific cache identity stable and collision-safe.
func CacheNamespace(targetID string, networkID ...string) string {
	network := ""
	if len(networkID) > 0 {
		network = networkID[0]
	}
	if targetID == "" {
		// Keep the legacy cache key byte-for-byte compatible.
		if network == "" {
			return ""
		}
		return "network:" + network
	}
	namespace := "target:" + targetID
	if network != "" {
		namespace += ":network:" + network
	}
	return namespace
}

// ValidateNetworkFingerprint is exported for consumers validating profiles alone.
func ValidateNetworkFingerprint(value string) error {
	if !fingerprintPattern.MatchString(strings.TrimSpace(value)) {
		return fmt.Errorf("invalid network fingerprint")
	}
	return nil
}
