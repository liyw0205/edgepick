package updater

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
)

func persistentIdentityMatches(before, after map[string]string, backupDir, dataDir string) bool {
	if len(before) != len(after) {
		return false
	}
	for name, oldHash := range before {
		newHash, ok := after[name]
		if !ok {
			return false
		}
		if oldHash == newHash {
			continue
		}
		if name != "config.json" || !expectedConfigMigration(filepath.Join(backupDir, name), filepath.Join(dataDir, name)) {
			return false
		}
	}
	return true
}

func expectedConfigMigration(beforePath, afterPath string) bool {
	beforeData, err := os.ReadFile(beforePath)
	if err != nil {
		return false
	}
	afterData, err := os.ReadFile(afterPath)
	if err != nil {
		return false
	}
	var before, after map[string]any
	if json.Unmarshal(beforeData, &before) != nil || json.Unmarshal(afterData, &after) != nil {
		return false
	}
	if number(before["schemaVersion"]) != 1 || number(after["schemaVersion"]) != 2 {
		return false
	}
	after["schemaVersion"] = before["schemaVersion"]
	beforeOptimization, ok := before["optimization"].(map[string]any)
	if !ok {
		return false
	}
	afterOptimization, ok := after["optimization"].(map[string]any)
	if !ok {
		return false
	}
	if number(beforeOptimization["topN"]) == 50 {
		if number(afterOptimization["topN"]) != 100 {
			return false
		}
		afterOptimization["topN"] = beforeOptimization["topN"]
	}
	if beforeOptimization["sortMetric"] == "tcpMeanMs" {
		if afterOptimization["sortMetric"] != "proxyMeanMs" {
			return false
		}
		afterOptimization["sortMetric"] = beforeOptimization["sortMetric"]
	}
	if _, existed := beforeOptimization["perRegionLimit"]; !existed {
		if number(afterOptimization["perRegionLimit"]) != 10 {
			return false
		}
		delete(afterOptimization, "perRegionLimit")
	}
	return reflect.DeepEqual(before, after)
}

func number(value any) int {
	n, ok := value.(float64)
	if !ok {
		return 0
	}
	return int(n)
}
