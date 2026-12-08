package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// readAgyAllow returns the permissions.allow rules of the agy settings.json
// in home, nil when the file is missing or cannot be read as JSON. agy's
// --settings replaces this list, so an auto launch passes it on (#127).
func readAgyAllow(home string) []string {
	raw, err := os.ReadFile(filepath.Join(home, "settings.json"))
	if err != nil {
		return nil
	}
	var doc struct {
		Permissions struct {
			Allow []string `json:"allow"`
		} `json:"permissions"`
	}
	if json.Unmarshal(raw, &doc) != nil {
		return nil
	}
	var out []string
	for _, r := range doc.Permissions.Allow {
		if r = strings.TrimSpace(r); r != "" {
			out = append(out, r)
		}
	}
	return out
}
