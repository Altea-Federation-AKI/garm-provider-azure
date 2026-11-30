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

package util

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestURNToImageDetailsGallery(t *testing.T) {
	const def = "/subscriptions/00000000-0000-0000-0000-000000000000/resourceGroups/rg-images/providers/Microsoft.Compute/galleries/gal/images/ubuntu-ci"
	tests := []struct {
		name      string
		urn       string
		want      ImageDetails
		errString string
	}{
		{
			name: "marketplace URN",
			urn:  "Canonical:ubuntu-24_04-lts:server:24.04.202610250",
			want: ImageDetails{Publisher: "Canonical", Offer: "ubuntu-24_04-lts", SKU: "server", Version: "24.04.202610250"},
		},
		{name: "gallery image version", urn: def + "/versions/1.0.0", want: ImageDetails{ID: def + "/versions/1.0.0"}},
		{name: "gallery image definition (latest)", urn: def, want: ImageDetails{ID: def}},
		{
			name: "gallery ID with lower case segments",
			urn:  "/subscriptions/s/resourcegroups/rg/providers/microsoft.compute/galleries/gal/images/def/versions/1.0.0",
			want: ImageDetails{ID: "/subscriptions/s/resourcegroups/rg/providers/microsoft.compute/galleries/gal/images/def/versions/1.0.0"},
		},
		{
			name: "managed image ID passes through",
			urn:  "/subscriptions/s/resourceGroups/rg/providers/Microsoft.Compute/images/my-image",
			want: ImageDetails{ID: "/subscriptions/s/resourceGroups/rg/providers/Microsoft.Compute/images/my-image"},
		},
		{
			name: "community gallery",
			urn:  "/CommunityGalleries/gal-123/Images/img/Versions/1.0.0",
			want: ImageDetails{ID: "/CommunityGalleries/gal-123/Images/img/Versions/1.0.0", IsCommunity: true},
		},
		{name: "gallery without image", urn: "/subscriptions/s/resourceGroups/rg/providers/Microsoft.Compute/galleries/gal", errString: "invalid gallery image ID"},
		{name: "gallery with empty version", urn: def + "/versions/", errString: "invalid gallery image ID"},
		{name: "gallery with versions and no version", urn: def + "/versions", errString: "invalid gallery image ID"},
		{name: "gallery with trailing slash", urn: def + "/", errString: "invalid gallery image ID"},
		{name: "gallery with wrong segment", urn: "/subscriptions/s/resourceGroups/rg/providers/Microsoft.Compute/galleries/gal/definitions/def", errString: "invalid gallery image ID"},
		{name: "gallery with extra segments", urn: def + "/versions/1.0.0/extra/x", errString: "invalid gallery image ID"},
		{name: "empty", urn: "", errString: "invalid image URN"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := URNToImageDetails(tt.urn)
			if tt.errString != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.errString)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}
