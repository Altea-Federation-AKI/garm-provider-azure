// Copyright 2026 Cloudbase Solutions SRL
//
//    Licensed under the Apache License, Version 2.0 (the "License"); you may
//    not use this file except in compliance with the License. You may obtain
//    a copy of the License at
//
//         http://www.apache.org/licenses/LICENSE-2.0
//
//    Unless required by applicable law or agreed to in writing, software
//    distributed under the License is distributed on an "AS IS" BASIS, WITHOUT
//    WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied. See the
//    License for the specific language governing permissions and limitations
//    under the License.

package client

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func readGolden(t *testing.T) map[string]map[string]any {
	t.Helper()
	raw, err := os.ReadFile(goldenFile)
	require.NoError(t, err)
	var golden map[string]map[string]any
	require.NoError(t, json.Unmarshal(raw, &golden))
	return golden
}

func goldenScenario(t *testing.T, name string) vmRequestScenario {
	t.Helper()
	for _, sc := range goldenScenarios() {
		if sc.name == name {
			return sc
		}
	}
	t.Fatalf("no scenario %s", name)
	return vmRequestScenario{}
}

// withExtraSpecs merges extra into the JSON extra specs of sc.
func withExtraSpecs(t *testing.T, sc vmRequestScenario, extra string) vmRequestScenario {
	t.Helper()
	merged := map[string]any{}
	require.NoError(t, json.Unmarshal([]byte(sc.extraSpecs), &merged))
	require.NoError(t, json.Unmarshal([]byte(extra), &merged))
	raw, err := json.Marshal(merged)
	require.NoError(t, err)
	sc.extraSpecs = string(raw)
	return sc
}

// TestVMRequestExplicitRegular: priority Regular sends the same request as today.
func TestVMRequestExplicitRegular(t *testing.T) {
	golden := readGolden(t)
	for _, sc := range goldenScenarios() {
		got := vmCreateRequest(t, withExtraSpecs(t, sc, `{"priority": "Regular", "spot": false}`))
		assert.Equal(t, golden[sc.name], got, sc.name)
	}
}

// TestVMRequestSpot: a Spot VM request is today's request plus priority,
// evictionPolicy and billingProfile, and nothing else.
func TestVMRequestSpot(t *testing.T) {
	golden := readGolden(t)
	tests := []struct {
		scenario       string
		extra          string
		evictionPolicy string
		maxPrice       float64
	}{
		{scenario: "shared-rg-aki-vm", extra: `{"priority": "Spot"}`, evictionPolicy: "Delete", maxPrice: -1},
		{scenario: "shared-rg-aki-vm", extra: `{"spot": true}`, evictionPolicy: "Delete", maxPrice: -1},
		{scenario: "shared-rg-aki-vm", extra: `{"priority": "Spot", "eviction_policy": "Delete", "max_price": -1}`, evictionPolicy: "Delete", maxPrice: -1},
		{scenario: "shared-rg-aki-vm", extra: `{"priority": "Spot", "eviction_policy": "Deallocate", "max_price": 0.05}`, evictionPolicy: "Deallocate", maxPrice: 0.05},
		{scenario: "per-runner-rg-defaults", extra: `{"priority": "Spot"}`, evictionPolicy: "Delete", maxPrice: -1},
		{scenario: "ephemeral-trustedlaunch", extra: `{"priority": "Spot"}`, evictionPolicy: "Delete", maxPrice: -1},
		{scenario: "shared-rg-gallery-version", extra: `{"priority": "Spot"}`, evictionPolicy: "Delete", maxPrice: -1},
	}
	for _, tt := range tests {
		t.Run(tt.scenario+" "+strings.ReplaceAll(tt.extra, " ", ""), func(t *testing.T) {
			got := vmCreateRequest(t, withExtraSpecs(t, goldenScenario(t, tt.scenario), tt.extra))
			props := got["properties"].(map[string]any)
			assert.Equal(t, "Spot", props["priority"])
			assert.Equal(t, tt.evictionPolicy, props["evictionPolicy"])
			assert.Equal(t, map[string]any{"maxPrice": tt.maxPrice}, props["billingProfile"])

			delete(props, "priority")
			delete(props, "evictionPolicy")
			delete(props, "billingProfile")
			assert.Equal(t, golden[tt.scenario], got)
		})
	}
}

// TestVMRequestGalleryDefinition: an image definition ID (latest version) goes
// into imageReference.id unchanged, the rest of the request is the same as
// with an image version ID.
func TestVMRequestGalleryDefinition(t *testing.T) {
	golden := readGolden(t)
	sc := goldenScenario(t, "shared-rg-gallery-version")
	definition := strings.TrimSuffix(sc.image, "/versions/1.0.0")
	require.NotEqual(t, sc.image, definition)
	sc.image = definition

	got := vmCreateRequest(t, sc)
	storage := got["properties"].(map[string]any)["storageProfile"].(map[string]any)
	assert.Equal(t, map[string]any{"id": definition}, storage["imageReference"])

	storage["imageReference"] = map[string]any{"id": definition + "/versions/1.0.0"}
	assert.Equal(t, golden["shared-rg-gallery-version"], got)
}
