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

package spec

import (
	"encoding/json"
	"testing"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore/to"
	"github.com/Azure/azure-sdk-for-go/sdk/resourcemanager/compute/armcompute/v5"
	"github.com/cloudbase/garm-provider-common/params"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cloudbase/garm-provider-azure/config"
)

const (
	testGalleryDefinitionID = "/subscriptions/00000000-0000-0000-0000-000000000000/resourceGroups/rg-images/providers/Microsoft.Compute/galleries/gal/images/ubuntu-ci"
	testGalleryVersionID    = testGalleryDefinitionID + "/versions/1.0.0"
)

func spotTestBootstrap(image, extraSpecs string) params.BootstrapInstance {
	tools := params.RunnerApplicationDownload{
		OS:                to.Ptr("linux"),
		Architecture:      to.Ptr("x64"),
		DownloadURL:       to.Ptr("http://test.com"),
		Filename:          to.Ptr("runner.tar.gz"),
		SHA256Checksum:    to.Ptr("sha256:1123"),
		TempDownloadToken: to.Ptr("test-token"),
	}
	return params.BootstrapInstance{
		Name:          "garm-test",
		InstanceToken: "test-token",
		OSArch:        params.Amd64,
		OSType:        params.Linux,
		Image:         image,
		Flavor:        "Standard_D2ds_v6",
		Tools:         []params.RunnerApplicationDownload{tools},
		ExtraSpecs:    json.RawMessage(extraSpecs),
	}
}

func spotTestConfig() *config.Config {
	return &config.Config{
		Location:                "westeurope",
		ResourceGroup:           "ci-vms-rg",
		DisableIsolatedNetworks: true,
		VnetSubnetID:            sharedRGSubnetID,
	}
}

func TestSpotExtraSpecs(t *testing.T) {
	tests := []struct {
		name       string
		extraSpecs string
		spot       bool
		eviction   armcompute.VirtualMachineEvictionPolicyTypes
		maxPrice   float64
		errString  string
	}{
		{name: "no extra specs", extraSpecs: `{}`},
		{name: "regular", extraSpecs: `{"priority": "Regular"}`},
		{name: "spot false", extraSpecs: `{"spot": false}`},
		{name: "spot defaults", extraSpecs: `{"priority": "Spot"}`, spot: true, eviction: "Delete", maxPrice: -1},
		{name: "spot shorthand", extraSpecs: `{"spot": true}`, spot: true, eviction: "Delete", maxPrice: -1},
		{name: "spot shorthand and priority", extraSpecs: `{"spot": true, "priority": "Spot"}`, spot: true, eviction: "Delete", maxPrice: -1},
		{name: "spot explicit", extraSpecs: `{"priority": "Spot", "eviction_policy": "Delete", "max_price": -1}`, spot: true, eviction: "Delete", maxPrice: -1},
		{name: "spot deallocate and price", extraSpecs: `{"priority": "Spot", "eviction_policy": "Deallocate", "max_price": 0.05}`, spot: true, eviction: "Deallocate", maxPrice: 0.05},
		{name: "spot conflicts with regular", extraSpecs: `{"spot": true, "priority": "Regular"}`, errString: "conflicts with priority"},
		{name: "eviction without spot", extraSpecs: `{"eviction_policy": "Delete"}`, errString: "eviction_policy is only valid with priority \"Spot\""},
		{name: "eviction with regular", extraSpecs: `{"priority": "Regular", "eviction_policy": "Delete"}`, errString: "eviction_policy is only valid"},
		{name: "max price without spot", extraSpecs: `{"max_price": -1}`, errString: "max_price is only valid with priority \"Spot\""},
		{name: "max price zero", extraSpecs: `{"priority": "Spot", "max_price": 0}`, errString: "invalid max_price 0"},
		{name: "max price negative", extraSpecs: `{"priority": "Spot", "max_price": -2}`, errString: "invalid max_price -2"},
		{name: "priority lower case", extraSpecs: `{"priority": "spot"}`, errString: "priority must be one of the following"},
		{name: "priority unknown", extraSpecs: `{"priority": "Low"}`, errString: "priority must be one of the following"},
		{name: "eviction unknown", extraSpecs: `{"priority": "Spot", "eviction_policy": "Stop"}`, errString: "eviction_policy must be one of the following"},
		{name: "max price wrong type", extraSpecs: `{"priority": "Spot", "max_price": "-1"}`, errString: "max_price: Invalid type"},
		{name: "priority wrong type", extraSpecs: `{"priority": true}`, errString: "priority: Invalid type"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := GetRunnerSpecFromBootstrapParams(spotTestBootstrap("Canonical:ubuntu-24_04-lts:server:latest", tt.extraSpecs), "controller", spotTestConfig())
			if tt.errString != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.errString)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.spot, got.Spot)
			assert.Equal(t, tt.eviction, got.EvictionPolicy)
			assert.Equal(t, tt.maxPrice, got.MaxPrice)
		})
	}
}

func TestSpotDeallocateRejectedWithEphemeralDisk(t *testing.T) {
	_, err := GetRunnerSpecFromBootstrapParams(spotTestBootstrap("Canonical:ubuntu-24_04-lts:server:latest",
		`{"priority": "Spot", "eviction_policy": "Deallocate", "use_ephemeral_storage": true}`), "controller", spotTestConfig())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "Deallocate is not supported with ephemeral OS disks")

	_, err = GetRunnerSpecFromBootstrapParams(spotTestBootstrap("Canonical:ubuntu-24_04-lts:server:latest",
		`{"priority": "Spot", "use_ephemeral_storage": true}`), "controller", spotTestConfig())
	require.NoError(t, err)
}

func TestSpotVMProperties(t *testing.T) {
	sizeSpec := VMSizeEphemeralDiskSizeLimits{ResourceDiskSizeGB: 75}
	tests := []struct {
		name       string
		extraSpecs string
		spot       bool
		eviction   armcompute.VirtualMachineEvictionPolicyTypes
		maxPrice   float64
	}{
		{name: "unset", extraSpecs: `{}`},
		{name: "regular", extraSpecs: `{"priority": "Regular"}`},
		{name: "spot defaults", extraSpecs: `{"priority": "Spot"}`, spot: true, eviction: "Delete", maxPrice: -1},
		{name: "spot deallocate and price", extraSpecs: `{"priority": "Spot", "eviction_policy": "Deallocate", "max_price": 0.12345}`, spot: true, eviction: "Deallocate", maxPrice: 0.12345},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, err := GetRunnerSpecFromBootstrapParams(spotTestBootstrap("Canonical:ubuntu-24_04-lts:server:latest", tt.extraSpecs), "controller", spotTestConfig())
			require.NoError(t, err)
			props, err := s.GetNewVMProperties("nic-id", sizeSpec)
			require.NoError(t, err)
			if !tt.spot {
				assert.Nil(t, props.Priority)
				assert.Nil(t, props.EvictionPolicy)
				assert.Nil(t, props.BillingProfile)
				return
			}
			require.NotNil(t, props.Priority)
			require.NotNil(t, props.EvictionPolicy)
			require.NotNil(t, props.BillingProfile)
			require.NotNil(t, props.BillingProfile.MaxPrice)
			assert.Equal(t, armcompute.VirtualMachinePriorityTypesSpot, *props.Priority)
			assert.Equal(t, tt.eviction, *props.EvictionPolicy)
			assert.Equal(t, tt.maxPrice, *props.BillingProfile.MaxPrice)
		})
	}
}

func TestImageReferenceVMProperties(t *testing.T) {
	sizeSpec := VMSizeEphemeralDiskSizeLimits{ResourceDiskSizeGB: 75}
	tests := []struct {
		name      string
		image     string
		want      armcompute.ImageReference
		errString string
	}{
		{
			name:  "marketplace URN",
			image: "Canonical:ubuntu-24_04-lts:server:24.04.202610250",
			want: armcompute.ImageReference{
				Publisher: to.Ptr("Canonical"),
				Offer:     to.Ptr("ubuntu-24_04-lts"),
				SKU:       to.Ptr("server"),
				Version:   to.Ptr("24.04.202610250"),
			},
		},
		{
			name:  "gallery image version ID",
			image: testGalleryVersionID,
			want:  armcompute.ImageReference{ID: to.Ptr(testGalleryVersionID)},
		},
		{
			name:  "gallery image definition ID (latest version)",
			image: testGalleryDefinitionID,
			want:  armcompute.ImageReference{ID: to.Ptr(testGalleryDefinitionID)},
		},
		{
			name:      "malformed gallery ID",
			image:     testGalleryDefinitionID + "/versions",
			errString: "invalid gallery image ID",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, err := GetRunnerSpecFromBootstrapParams(spotTestBootstrap(tt.image, `{"priority": "Spot"}`), "controller", spotTestConfig())
			if tt.errString != "" {
				// A malformed image is rejected while building the runner spec.
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.errString)
				return
			}
			require.NoError(t, err)
			props, err := s.GetNewVMProperties("nic-id", sizeSpec)
			require.NoError(t, err)
			assert.Equal(t, tt.want, *props.StorageProfile.ImageReference)
			assert.Equal(t, armcompute.VirtualMachinePriorityTypesSpot, *props.Priority)
		})
	}
}

func TestSpotJSONSchema(t *testing.T) {
	schema := generateJSONSchema()
	props := schema.Definitions["extraSpecs"].Properties
	for _, name := range []string{"spot", "priority", "eviction_policy", "max_price"} {
		_, ok := props.Get(name)
		assert.True(t, ok, name)
	}
	priority, _ := props.Get("priority")
	assert.Equal(t, []any{"Regular", "Spot"}, priority.Enum)
	eviction, _ := props.Get("eviction_policy")
	assert.Equal(t, []any{"Delete", "Deallocate"}, eviction.Enum)
	maxPrice, _ := props.Get("max_price")
	assert.Equal(t, "number", maxPrice.Type)
}
