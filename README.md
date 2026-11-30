# Garm External Provider For Azure

The Azure external provider allows [garm](https://github.com/cloudbase/garm) to create Linux and Windows runners on top of Azure virtual machines.

## Build

Clone the repo:

```bash
git clone https://github.com/cloudbase/garm-provider-azure
```

Build the binary:

```bash
cd garm-provider-azure
go build .
```

Copy the binary on the same system where garm is running, and [point to it in the config](https://github.com/cloudbase/garm/blob/main/doc/config.md#provider-configuration).

## Configure

The config file for this external provider is a simple toml used to configure the azure credentials it needs to spin up virtual machines.

For now, service principals, azure managed identities and workload identities are supported. An example can be found [in the testdata folder](./testdata/config.toml).

```toml
location = "westeurope"
use_ephemeral_storage = true
virtual_network_cidr = "10.0.0.0/16"
use_accelerated_networking = true

[credentials]
subscription_id = "sample_sub_id"

    # The workload identity can be used when other methods are not available
    # or if a more precise selection of the workload on which to apply permissions is needed.
    # This seems to be the latest recommended method from Azure.
    # More information here: https://learn.microsoft.com/en-us/entra/workload-id/workload-identities-overview
    [credentials.workload_identity]
    tenant_id = "sample_tenant_id"
    client_id = "sample_client_id"
    federated_token_file = "/path/to/federated_token_file"

    # The service principal credentials can be used when azure managed identity
    # is not available.
    [credentials.service_principal]
    # you can create a SP using:
    # az ad sp create-for-rbac --scopes /subscriptions/<subscription ID> --role Contributor
    tenant_id = "sample_tenant_id"
    client_id = "sample_client_id"
    client_secret = "super secret client secret"

    # The managed identity token source is always added to the chain of possible authentication
    # sources. The client ID can be overwritten if needed.
    [credentials.managed_identity]
    # The client ID to use. This config value is optional.
    client_id = "sample_client_id"
```

### Shared resource group

By default every runner gets its own resource group (with its own virtual network, unless `disable_isolated_networks` is set), so the provider needs permission to create resource groups in the subscription.

Set `resource_group` to create all runners in one existing resource group instead:

```toml
location = "westeurope"
resource_group = "ci-vms-rg"
disable_isolated_networks = true
vnet_subnet_id = "/subscriptions/<sub>/resourceGroups/<rg>/providers/Microsoft.Network/virtualNetworks/<vnet>/subnets/<subnet>"
```

In this mode:

* each runner is a VM, its OS disk and its NIC, all named after the runner, in `resource_group`; the OS disk and the NIC are deleted together with the VM;
* runners must use an existing subnet (`vnet_subnet_id` with `disable_isolated_networks = true`, in the config or in the pool extra specs);
* no per-runner network security group is created: traffic is governed by the NSG of the subnet, so `open_inbound_ports` and `allocate_public_ip` are rejected;
* instances are listed only in `resource_group`, not across the subscription.

The provider identity then only needs the built-in `Virtual Machine Contributor` role on `resource_group` and on the subnet (for `subnets/join/action`); with `use_ephemeral_storage` it also needs `Microsoft.Compute/skus/read` on the subscription.

## Creating a pool

After you [add it to garm as an external provider](https://github.com/cloudbase/garm/blob/main/doc/config.md#provider-configuration), you need to create a pool that uses it. Assuming you named your external provider as ```azure``` in the garm config, the following command should create a new pool:

```bash
garm-cli pool create \
    --os-type windows \
    --enabled=true \
    --flavor Standard_F2s \
    --image MicrosoftWindowsServer:WindowsServer:2022-Datacenter:latest \
    --min-idle-runners 1 \
    --repo f0b1c1c8-b605-4560-adb7-79b95e2e470c \
    --tags azure,golang,win2 \
    --provider-name azure
```

This will create a new Windows runner pool for the repo with ID ```f0b1c1c8-b605-4560-adb7-79b95e2e470c``` on azure, using the image ```MicrosoftWindowsServer:WindowsServer:2022-Datacenter:latest``` and VM size ```Standard_F2s```. You can, of course, tweak the values in the above command to suit your needs.

Here an example for a Linux pool (x86-64 architecture):

```bash
garm-cli pool create \
   --enabled=true \
   --flavor Standard_F8s \
   --min-idle-runners 1 --max-runners 8 \
   --image Canonical:0001-com-ubuntu-server-jammy:22_04-lts-gen2:22.04.202206040 \
   --org=a2f1c7c8-b605-4560-adb7-79b95e2e462d \
   --tags=azure,ubuntu,amd64 \
   --provider-name azure
```

And another example for an arm64 (aarch64) based Linux pool:

```bash
garm-cli pool create \
   --enabled=true \
   --os-arch arm64 \
   --flavor Standard_D2ps_v6 \
   --min-idle-runners 0 --max-runners 4 \
   --image Canonical:0001-com-ubuntu-server-jammy:22_04-lts-arm64:22.04.202206040 \
   --org=a2f1c7c8-b605-4560-adb7-79b95e2e462d \
   --tags=azure,ubuntu,arm64 \
   --provider-name azure
```

Always find a recent image to use. For example to see available Debian images, run something like `az vm image list --all --publisher Debian --offer debian-11 --all | less`.

### Images from an Azure Compute Gallery

Instead of a marketplace URN (`Publisher:Offer:Sku:Version`), `--image` accepts the resource ID of an image in an Azure Compute Gallery:

* an image version: `/subscriptions/<sub>/resourceGroups/<rg>/providers/Microsoft.Compute/galleries/<gallery>/images/<definition>/versions/<version>`;
* an image definition, for its latest version: `/subscriptions/<sub>/resourceGroups/<rg>/providers/Microsoft.Compute/galleries/<gallery>/images/<definition>`.

The ID is passed to Azure as `imageReference.id`. A malformed gallery ID (for example `.../versions/` without a version) is rejected when the runner is created. Community gallery IDs (`/CommunityGalleries/...`) and other resource IDs, such as managed images, are passed through as before.

The provider identity needs to read the image: the built-in role `Compute Gallery Image Reader` (`Microsoft.Compute/galleries/images/read` and `Microsoft.Compute/galleries/images/versions/read`) on the image definition is enough, both for a version ID and for the latest version. `Virtual Machine Contributor` does not include it.

The image must fit the VM the provider creates:

* **generalized** image (`osState: Generalized`) with cloud-init: the provider always sets the OS profile (admin user, SSH key, custom data), which Azure rejects for specialized images;
* the OS type of the image definition matches the pool `--os-type`, its architecture matches `--os-arch`, and its Hyper-V generation is supported by the flavor (v6 sizes such as `Standard_D2ds_v6` run only `V2` images);
* the security type of the image definition matches the extra specs: `TrustedLaunch` requires `"trustedlaunch": true`, `ConfidentialVM` requires `"confidential": true`, while `TrustedLaunchSupported` (or no security type) works with or without `trustedlaunch`;
* the image version is replicated to the provider `location`; with an image definition ID, Azure picks the highest version not marked `excludeFromLatest`;
* the image has no purchase plan: the provider does not send `plan`.

The `os_name` and `os_version` tags of the VM are empty for gallery images, as before.

Each VM is created in it's own resource group with it's own virtual network, separate from all other runners.

## Tweaking the provider

Garm supports sending opaque json encoded configs to the IaaS providers it hooks into. This allows the providers to implement some very provider specific functionality that doesn't necessarily translate well to other providers. Features that may exists on Azure, may not exist on AWS or OpenStack and vice versa.

To this end, this provider supports the following extra specs schema:

```json
{
	"$schema": "http://cloudbase.it/garm-provider-azure/schemas/extra_specs#",
	"type": "object",
	"description": "Schema defining supported extra specs for the Garm Azure Provider",
	"properties": {
		"spot": {
			"type": "boolean",
			"description": "Launch the VM as an Azure Spot VM. Shorthand for priority Spot; defaults to false."
		},
		"priority": {
			"type": "string",
			"enum": ["Regular", "Spot"],
			"description": "VM priority: Regular (default) or Spot."
		},
		"eviction_policy": {
			"type": "string",
			"enum": ["Delete", "Deallocate"],
			"description": "Eviction policy of a Spot VM. Default is Delete. Only valid with priority Spot."
		},
		"max_price": {
			"type": "number",
			"description": "Maximum price per hour in US dollars of a Spot VM: -1 (default) caps it at the pay-as-you-go price; otherwise a value greater than 0. Only valid with priority Spot."
		},
		"allocate_public_ip": {
			"type": "boolean",
			"description": "Allocate a public IP to the VM."
		},
		"confidential": {
			"type": "boolean",
			"description": "The selected virtual machine size is confidential."
		},
		"trustedlaunch": {
			"type": "boolean",
			"description": "The selected virtual machine uses TrustedLaunch."
		},
		"use_ephemeral_storage": {
			"type": "boolean",
			"description": "Use ephemeral storage for the VM."
		},
		"use_accelerated_networking": {
			"type": "boolean",
			"description": "Use accelerated networking for the VM."
		},
		"open_inbound_ports": {
			"type": "object",
			"description": "A map of protocol to list of inbound ports to open.",
			"properties": {
				"Tcp": {
					"type": "array",
					"description": "List of ports to open.",
					"items": {
						"type": "integer",
						"minimum": 1,
						"maximum": 65535
					}
				},
				"Udp": {
					"type": "array",
					"description": "List of ports to open.",
					"items": {
						"type": "integer",
						"minimum": 1,
						"maximum": 65535
					}
				}
			}
		},
		"storage_account_type": {
			"type": "string",
			"description": "Azure storage account type. Default is Standard_LRS."
		},
		"virtual_network_cidr": {
			"type": "string",
			"description": "The CIDR for the virtual network."
		},
		"disk_size_gb": {
			"type": "integer",
			"description": "The size of the root disk in GB. Default is 127 GB."
		},
		"extra_tags": {
			"type": "object",
			"description": "Extra tags that will get added to all VMs spawned in a pool."
		},
		"ssh_public_keys": {
			"type": "array",
			"description": "SSH public keys to add to the admin user on Linux runners.",
			"items": {
				"type": "string"
			}
		},
		"vnet_subnet_id": {
			"type": "string",
			"description": "The ID of the subnet to use for the VM. Must be in the same region as the VM. This is required if disable_isolated_networks is set to true, otherwise it is ignored."
		},
		"disable_updates": {
			"type": "boolean",
			"description": "Disable automatic updates on the VM."
		},
		"enable_boot_debug": {
			"type": "boolean",
			"description": "Enable boot debug on the VM."
		},
		"extra_packages": {
			"type": "array",
			"description": "Extra packages to install on the VM.",
			"items": {
				"type": "string"
			}
		},
		"runner_install_template": {
			"type": "string",
			"description": "This option can be used to override the default runner install template. If used, the caller is responsible for the correctness of the template as well as the suitability of the template for the target OS. Use the extra_context extra spec if your template has variables in it that need to be expanded."
		},
		"extra_context": {
			"type": "object",
			"description": "Extra context that will be passed to the runner_install_template.",
			"additionalProperties": {
				"type": "string"
			}
		},
		"pre_install_scripts": {
			"type": "object",
			"description": "A map of pre-install scripts that will be run before the runner install script. These will run as root and can be used to prep a generic image before we attempt to install the runner. The key of the map is the name of the script as it will be written to disk. The value is a byte array with the contents of the script."
		},
		"disable_isolated_networks": {
			"type": "boolean",
			"description": "Disable network isolation for the VM."
		}
	},
	"additionalProperties": false
}
```

An example extra specs json would look like this:

```json
{
    "allocate_public_ip": true,
    "open_inbound_ports": {
        "Tcp": [22, 80]
    },
    "storage_account_type": "Standard_LRS",
    "disk_size_gb": 200,
    "extra_tags": {
        "my_custom_tag": "some value"
    },
    "ssh_public_keys": [
        "ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAACAQC2oT7j/+elHY9U2ibgk2R...."
    ],
    "vnet_subnet_id": "/subscriptions/00000000-0000-0000-0000-000000000000/resourceGroups/myResourceGroup/providers/Microsoft.Network/virtualNetworks/myVnet/subnets/mySubnet",
    "disable_network_isolation": true
}
```

### Spot VMs

Without the extra specs below, VMs are regular (pay-as-you-go) VMs and the request sent to Azure is the same as in earlier versions.

| Extra spec | Values | Default |
|---|---|---|
| `priority` | `"Regular"`, `"Spot"` | `"Regular"` |
| `eviction_policy` | `"Delete"`, `"Deallocate"` | `"Delete"` (Spot only) |
| `max_price` | `-1` or a price per hour in US dollars greater than 0 | `-1` (Spot only) |
| `spot` | `true`, `false`; `true` is the same as `"priority": "Spot"` | `false` |

`eviction_policy` and `max_price` are rejected unless the VM is a Spot VM, and `"spot": true` is rejected together with `"priority": "Regular"`. `max_price: -1` caps the price at the pay-as-you-go price of the size, so the VM is never evicted for price, only for capacity. Spot does not guarantee capacity: creation fails when there is no Spot capacity or Spot vCPU quota (`Standard Low Priority vCPUs` / spot quota of the region), and Azure may evict the VM at any time with 30 seconds of notice.

Use `Delete` for runners: an evicted VM is deleted (in shared resource group mode its OS disk and NIC go with it), and garm then sees the instance as gone. `Deallocate` keeps a stopped VM whose disk is still billed, and it is rejected with `use_ephemeral_storage`, which Azure supports only with `Delete`.

```json
{"priority": "Spot", "eviction_policy": "Delete", "max_price": -1}
```

To set it on an existing pool, simply run:

```bash
garm-cli pool update --extra-specs='{"allocate_public_ip": true}' <POOL_ID>
```

You can also set a spec when creating a new pool, using the same flag.

Workers in that pool will be created taking into account the specs you set on the pool.
