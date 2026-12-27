package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

type catalogModel struct {
	Model       string `json:"modelID"`
	DisplayName string `json:"displayName"`
	Description string `json:"description"`
}

func localCatalogModels(dataDir string) ([]catalogModel, bool) {
	dataDir = strings.TrimSpace(dataDir)
	if dataDir == "" {
		return nil, false
	}
	raw, err := os.ReadFile(filepath.Join(dataDir, "model-catalog.json"))
	if err != nil {
		return nil, false
	}
	var file struct {
		State struct {
			Catalog struct {
				Groups []struct {
					Models []catalogModel `json:"models"`
				} `json:"groups"`
			} `json:"catalog"`
		} `json:"state"`
	}
	if json.Unmarshal(raw, &file) != nil {
		return nil, false
	}
	seen := make(map[string]bool)
	var models []catalogModel
	for _, group := range file.State.Catalog.Groups {
		for _, model := range group.Models {
			id := strings.TrimSpace(model.Model)
			if id == "" || seen[id] {
				continue
			}
			seen[id] = true
			model.Model = id
			models = append(models, model)
		}
	}
	if len(models) == 0 {
		return nil, false
	}
	return models, true
}
