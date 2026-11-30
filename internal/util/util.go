// Copyright 2023 Cloudbase Solutions SRL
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
	"crypto/rand"
	"crypto/rsa"
	"fmt"
	"strings"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore/to"
	"github.com/Azure/azure-sdk-for-go/sdk/resourcemanager/compute/armcompute/v5"
	"golang.org/x/crypto/ssh"

	"github.com/cloudbase/garm-provider-common/params"
)

const (
	ControllerIDTagName = "garm-controller-id"
	PoolIDTagName       = "garm-pool-id"
)

var (
	// GARM (v0.2.x and main) accepts from a provider only running, error, stopped and unknown
	// (runner/providers/util.IsValidProviderStatus). Any other value makes GARM drop the whole
	// reconciliation round of the scale set ("invalid status returned (pending_create)"), so the
	// transitional Azure states are reported as unknown.
	powerStateMap = map[string]string{
		"PowerState/deallocated":  "stopped",
		"PowerState/deallocating": "stopped",
		"PowerState/running":      "running",
		"PowerState/starting":     "unknown",
		"PowerState/stopped":      "stopped",
		"PowerState/stopping":     "stopped",
		"PowerState/unknown":      "unknown",
	}

	provisioningStateMap = map[string]string{
		"Creating":  "unknown",
		"Updating":  "unknown",
		"Migrating": "unknown",
		"Failed":    "error",
		"Succeeded": "running",
		"Deleting":  "unknown",
	}
)

func TagsFromBootstrapParams(bootstrapParams params.BootstrapInstance, controllerID string) (map[string]*string, error) {
	ImageDetails, err := URNToImageDetails(bootstrapParams.Image)
	if err != nil {
		return nil, fmt.Errorf("failed to parse image: %w", err)
	}

	ret := map[string]*string{
		"os_arch":           to.Ptr(string(bootstrapParams.OSArch)),
		"os_version":        to.Ptr(ImageDetails.Version),
		"os_name":           to.Ptr(ImageDetails.SKU),
		"os_type":           to.Ptr(string(bootstrapParams.OSType)),
		PoolIDTagName:       to.Ptr(bootstrapParams.PoolID),
		ControllerIDTagName: to.Ptr(controllerID),
	}

	return ret, nil
}

type ImageDetails struct {
	ID          string
	IsCommunity bool
	Offer       string
	Publisher   string
	SKU         string
	Version     string
}

// galleryProviderSegment marks the resource ID of an Azure Compute Gallery image.
const galleryProviderSegment = "/providers/microsoft.compute/galleries/"

// validateGalleryImageID checks the resource ID of an Azure Compute Gallery
// image, either an image version or an image definition (latest version):
//
//	/subscriptions/<sub>/resourceGroups/<rg>/providers/Microsoft.Compute/galleries/<gallery>/images/<definition>
//	/subscriptions/<sub>/resourceGroups/<rg>/providers/Microsoft.Compute/galleries/<gallery>/images/<definition>/versions/<version>
func validateGalleryImageID(id string) error {
	invalid := fmt.Errorf("invalid gallery image ID %q: expected /subscriptions/<sub>/resourceGroups/<rg>/providers/Microsoft.Compute/galleries/<gallery>/images/<definition>[/versions/<version>]", id)
	// key/value pairs: subscriptions/<sub>, resourceGroups/<rg>, providers/Microsoft.Compute,
	// galleries/<gallery>, images/<definition> and optionally versions/<version>.
	segments := strings.Split(strings.TrimPrefix(id, "/"), "/")
	if len(segments) != 10 && len(segments) != 12 {
		return invalid
	}
	keys := []string{"subscriptions", "resourceGroups", "providers", "galleries", "images", "versions"}
	for i := 0; i < len(segments); i += 2 {
		if !strings.EqualFold(segments[i], keys[i/2]) || segments[i+1] == "" {
			return invalid
		}
	}
	if !strings.EqualFold(segments[5], "Microsoft.Compute") {
		return invalid
	}
	return nil
}

func URNToImageDetails(urn string) (ImageDetails, error) {
	if urn == "" {
		return ImageDetails{}, fmt.Errorf("invalid image URN: empty")
	}
	// Gallery reference
	if urn[0] == '/' {
		// One of:
		// /CommunityGalleries/<gallery>/Images/<name>/Versions/<version>
		// /subscriptions/<subscription>/resourceGroups/<group>/providers/Microsoft.Compute/galleries/<gallery>/images/<name>/versions/<version>
		// /subscriptions/<subscription>/resourceGroups/<group>/providers/Microsoft.Compute/galleries/<gallery>/images/<name> (latest version)
		// any other resource ID (e.g. a managed image) is passed through as is.
		if strings.Contains(strings.ToLower(urn), galleryProviderSegment) {
			if err := validateGalleryImageID(urn); err != nil {
				return ImageDetails{}, err
			}
		}
		return ImageDetails{
			ID:          urn,
			IsCommunity: strings.HasPrefix(urn, "/CommunityGalleries/"),
		}, nil
	}

	// MicrosoftWindowsServer:WindowsServer:2022-Datacenter:latest
	fields := strings.Split(urn, ":")
	if len(fields) != 4 {
		return ImageDetails{}, fmt.Errorf("invalid image URN: %s", urn)
	}

	return ImageDetails{
		Publisher: fields[0],
		Offer:     fields[1],
		SKU:       fields[2],
		Version:   fields[3],
	}, nil
}

func AzurePowerStateToGarmPowerState(vm armcompute.VirtualMachine) string {
	if vm.Properties != nil && vm.Properties.InstanceView != nil && vm.Properties.InstanceView.Statuses != nil {
		for _, val := range vm.Properties.InstanceView.Statuses {
			if val.Code != nil {
				code, ok := powerStateMap[*val.Code]
				if ok {
					return code
				}
			}
		}
	}

	if vm.Properties != nil && vm.Properties.ProvisioningState != nil {
		if status, ok := provisioningStateMap[*vm.Properties.ProvisioningState]; ok {
			return status
		}
	}

	return "unknown"
}

func AzureInstanceToParamsInstance(vm armcompute.VirtualMachine) (params.ProviderInstance, error) {
	if vm.Name == nil {
		return params.ProviderInstance{}, fmt.Errorf("missing VM name")
	}
	os_type, ok := vm.Tags["os_type"]
	if !ok {
		return params.ProviderInstance{}, fmt.Errorf("missing os_type tag in VM")
	}
	os_arch, ok := vm.Tags["os_arch"]
	if !ok {
		return params.ProviderInstance{}, fmt.Errorf("missing os_arch tag in VM")
	}
	os_version, ok := vm.Tags["os_version"]
	if !ok {
		return params.ProviderInstance{}, fmt.Errorf("missing os_version tag in VM")
	}
	os_name, ok := vm.Tags["os_name"]
	if !ok {
		return params.ProviderInstance{}, fmt.Errorf("missing os_name tag in VM")
	}
	return params.ProviderInstance{
		ProviderID: *vm.Name,
		Name:       *vm.Name,
		OSType:     params.OSType(*os_type),
		OSArch:     params.OSArch(*os_arch),
		OSName:     *os_name,
		OSVersion:  *os_version,
		Status:     params.InstanceStatus(AzurePowerStateToGarmPowerState(vm)),
	}, nil
}

// GenerateFakeKey generates a SSH key pair, returns the public key, and
// discards the private key. This is useful for droplets that don't need a
// public key, since DO & Azure insists on requiring one.
func GenerateFakeKey() (string, error) {
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return "", err
	}
	sshKey, err := ssh.NewPublicKey(&rsaKey.PublicKey)
	if err != nil {
		return "", err
	}
	return string(ssh.MarshalAuthorizedKey(sshKey)), nil
}
