# Garm External Provider For Alibaba Cloud

The Alibaba Cloud external provider allows [garm](https://github.com/cloudbase/garm) to create Linux and Windows runners on top of Alibaba Cloud ECS instances.

## Build

Clone the repo:

```bash
git clone https://github.com/bdim404/garm-provider-alibabacloud
```

Build the binary:

```bash
cd garm-provider-alibabacloud
go build .
```

Copy the binary on the same system where garm is running, and [point to it in the config](https://github.com/cloudbase/garm/blob/main/doc/providers.md#the-external-provider).

## Configure

The config file for this external provider is a simple toml used to configure the Alibaba Cloud credentials and the network the runners are attached to.

```toml
region_id = "ap-southeast-1"
vswitch_id = "vsw-t4n1234567890abcdefgh"
security_group_ids = ["sg-t4n1234567890abcdefg"]
internet_max_bandwidth_out = 100
internet_charge_type = "PayByTraffic"

[credentials]
    credential_type = "access_key"
    [credentials.access_key]
    access_key_id = "sample_access_key_id"
    access_key_secret = "sample_access_key_secret"
```

| Key | Required | Description |
| --- | --- | --- |
| `region_id` | yes | The region where runners are created. |
| `vswitch_id` | yes | The vSwitch the runners are attached to. |
| `security_group_ids` | yes | Security groups the runners join. |
| `zone_id` | no | The zone of the vSwitch. Inferred from the vSwitch when empty. |
| `endpoint` | no | Overrides the ECS API endpoint. |
| `resource_group_id` | no | Resource group the runners belong to. |
| `internet_max_bandwidth_out` | no | Outbound public bandwidth in Mbit/s. A value greater than 0 assigns a public IP. |
| `internet_charge_type` | no | `PayByTraffic` or `PayByBandwidth`. |
| `ipv6_address_count` | no | Number of IPv6 addresses to assign to the runner, `0` or more. Defaults to `0`, which sends no IPv6 request. |
| `fallback` | no | Per-flavor capacity fallback ladders, see [Capacity fallback](#capacity-fallback). |
| `credentials.credential_type` | yes | `access_key`, `ecs_ram_role` or `default`. |
| `credentials.access_key.access_key_id` | with `access_key` | AccessKey ID. |
| `credentials.access_key.access_key_secret` | with `access_key` | AccessKey secret. |
| `credentials.access_key.security_token` | no | STS security token. |
| `credentials.ecs_ram_role.role_name` | no | RAM role of the ECS instance garm runs on. |

Runners need outbound internet access, either through a public IP or a NAT gateway on the vSwitch.

`ipv6_address_count` only asks ECS to assign addresses from the IPv6 CIDR the vSwitch already has. This provider does not create an IPv6 gateway or enable IPv6 on the VPC; that is infrastructure you set up beforehand. Assigned IPv6 addresses are reported as public addresses of the runner.

### Capacity fallback

Spot capacity for a single instance type in a single zone runs out regularly. GARM retries the same pool rather than failing over to another one, so the provider can walk a ladder of alternative configurations inside one `CreateInstance` call before giving up.

Each `[[fallback]]` table belongs to one pool flavor, matched exactly, so an ARM pool never falls back to an x86 flavor. Its `[[fallback.step]]` entries are tried in order after the primary request:

```toml
[[fallback]]
flavor = "ecs.c9ae.xlarge"
[[fallback.step]]
instance_type = "ecs.c9i.xlarge"
spot_strategy = "SpotAsPriceGo"
vswitch_id = "vsw-t4n1234567890abcdefgh"
[[fallback.step]]
spot_strategy = "NoSpot"
```

| Key | Required | Description |
| --- | --- | --- |
| `flavor` | yes | The pool flavor this ladder belongs to. Must be unique across `[[fallback]]` tables. |
| `step.instance_type` | no | The instance type to try. |
| `step.spot_strategy` | no | `NoSpot` or `SpotAsPriceGo`. `SpotWithPriceLimit` is rejected in a step. |
| `step.vswitch_id` | no | The vSwitch to try. Setting it clears the zone, so ECS picks one from the vSwitch. |

Every step must override at least one of the three keys, and each unset key keeps the previous effective value, so the second step above retries the first step's instance type and vSwitch on demand.

A step is only tried when the previous attempt failed with a capacity error: `OperationDenied.NoStock`, `Zone.NotOnSale`, `InvalidInstanceType.ZoneNotSupported` or `InstanceType.Offline`. Any other error is returned immediately without trying further steps. When every attempt runs out of capacity, the returned error names each attempt with its instance type, spot strategy and vSwitch, and wraps all of the individual API errors.

A step that sets `NoSpot` sends no spot protection fields and no price limit. The instance name and tags are identical on every attempt; only the `ClientToken` differs, so a fallback attempt never reuses the token of a request with other parameters. The primary attempt keeps the instance name as its token, so idempotency across garm retries is unchanged. A flavor with no matching `[[fallback]]` table behaves exactly as it does without this feature: one request, one error.

If garm runs on an ECS instance with a RAM role attached, set `credential_type` to `ecs_ram_role`. The role name is optional and is discovered from the instance metadata when omitted:

```toml
[credentials]
    credential_type = "ecs_ram_role"
    [credentials.ecs_ram_role]
    role_name = "garm"
```

Setting `credential_type` to `default` uses the default credential chain of the Alibaba Cloud SDK, which reads variables such as `ALIBABA_CLOUD_ACCESS_KEY_ID` and `ALIBABA_CLOUD_ACCESS_KEY_SECRET`. By default, garm does not pass through any environment variables to the external providers. To pass them through, set the `environment_variables` option in the provider configuration:

```toml
[[provider]]
name = "alibabacloud"
description = "external provider for Alibaba Cloud"
provider_type = "external"
disable_jit_config = false
  [provider.external]
  config_file = "/etc/garm/garm-provider-alibabacloud.toml"
  provider_executable = "/opt/garm/providers/garm-provider-alibabacloud"
  environment_variables = ["ALIBABA_CLOUD_"]
```

`environment_variables` passes every variable that starts with `ALIBABA_CLOUD_` to the provider.

### Permissions

The RAM user or role needs the following permissions:

```json
{
  "Version": "1",
  "Statement": [
    {
      "Effect": "Allow",
      "Action": [
        "ecs:RunInstances",
        "ecs:DeleteInstance",
        "ecs:StartInstance",
        "ecs:StopInstance",
        "ecs:DescribeInstances",
        "ecs:DescribeImages",
        "ecs:TagResources"
      ],
      "Resource": "*"
    }
  ]
}
```

## Creating a pool

After you [add it to garm as an external provider](https://github.com/cloudbase/garm/blob/main/doc/providers.md#the-external-provider), you need to create a pool that uses it. Assuming you named your external provider as `alibabacloud` in the garm config, the following command should create a new pool:

```bash
garm-cli pool create \
    --os-type linux \
    --os-arch amd64 \
    --enabled=true \
    --flavor ecs.c7.large \
    --image acs:ubuntu_24_04_x64 \
    --min-idle-runners 0 \
    --repo 5b4f2fb0-3485-45d6-a6b3-545bad933df3 \
    --tags alibabacloud,ubuntu \
    --provider-name alibabacloud
```

This will create a new Linux runner pool for the repo with ID `5b4f2fb0-3485-45d6-a6b3-545bad933df3` on Alibaba Cloud, using the `acs:ubuntu_24_04_x64` image family and instance type `ecs.c7.large`.

The `--image` flag accepts:

- An image ID, for example `m-t4n1234567890abcdef`.
- A system image family starting with `acs:`, for example `acs:ubuntu_24_04_x64`. The latest image of the family is used.
- A custom image family prefixed with `family:`, for example `family:my-runners`.

## Tweaking the provider

Garm supports sending opaque json encoded configs to the IaaS providers it hooks into. This allows the providers to implement some very provider specific functionality that doesn't necessarily translate well to other providers.

This provider supports the following extra specs. Values set in extra specs override the provider config.

| Key | Type | Description |
| --- | --- | --- |
| `vswitch_id` | string | The vSwitch to attach the runner to. |
| `zone_id` | string | The zone of the vSwitch. |
| `security_group_ids` | array | Security groups for the runner. |
| `resource_group_id` | string | Resource group for the runner. |
| `key_pair_name` | string | The name of the SSH key pair to bind to Linux runners. |
| `ram_role_name` | string | The RAM role to attach to the runner. |
| `system_disk_category` | string | `cloud_essd`, `cloud_auto`, `cloud_essd_entry`, `cloud_efficiency`, `cloud_ssd` or `cloud`. |
| `system_disk_size` | integer | The size of the system disk in GiB, from 20 to 2048. |
| `system_disk_performance_level` | string | `PL0`, `PL1`, `PL2` or `PL3`. Only valid for `cloud_essd`. |
| `internet_max_bandwidth_out` | integer | Outbound public bandwidth in Mbit/s. |
| `internet_charge_type` | string | `PayByTraffic` or `PayByBandwidth`. |
| `ipv6_address_count` | integer | Number of IPv6 addresses to assign to the runner, `0` or more. `0` overrides the provider config and sends no IPv6 request. |
| `spot_strategy` | string | `NoSpot`, `SpotAsPriceGo` or `SpotWithPriceLimit`. |
| `spot_price_limit` | number | Maximum hourly price. Required with `SpotWithPriceLimit`. |
| `spot_duration` | integer | Spot protection period in hours, `0` or `1`. Defaults to `1` whenever a spot strategy other than `NoSpot` is set, so the instance is not released during its first hour. `0` removes that protection. |
| `spot_interruption_behavior` | string | `Terminate` or `Stop`. How a spot instance is interrupted. Left unset the API default `Terminate` applies, which releases the instance instead of keeping a stopped one. |
| `tags` | object | Additional tags added to the runner instance, at most 15. |
| `disable_updates` | boolean | Disable automatic updates on the VM. |
| `enable_boot_debug` | boolean | Enable boot debug on the VM. |
| `extra_packages` | array | Extra packages to install on the VM. |
| `runner_install_template` | string | Base64 encoded template that overrides the default runner install script. |
| `extra_context` | object | Extra context passed to the `runner_install_template`. |
| `pre_install_scripts` | object | Base64 encoded scripts run as root before the runner install script. |

The full schema can be printed with:

```bash
GARM_COMMAND=GetExtraSpecsJSONSchema \
GARM_INTERFACE_VERSION=v0.1.1 \
GARM_CONTROLLER_ID=none \
GARM_POOL_ID=none \
GARM_PROVIDER_CONFIG_FILE=/etc/garm/garm-provider-alibabacloud.toml \
    garm-provider-alibabacloud
```

An example extra specs json would look like this:

```json
{
    "system_disk_category": "cloud_essd",
    "system_disk_size": 40,
    "system_disk_performance_level": "PL0",
    "spot_strategy": "SpotAsPriceGo",
    "internet_max_bandwidth_out": 100,
    "tags": {
        "team": "ci"
    },
    "disable_updates": true
}
```

To set it on an existing pool, simply run:

```bash
garm-cli pool update --extra-specs='{"spot_strategy":"SpotAsPriceGo"}' <POOL_ID>
```

You can also set a spec when creating a new pool, using the same flag.

Workers in that pool will be created taking into account the specs you set on the pool.

The provider adds the `Name`, `GARM_POOL_ID`, `GARM_CONTROLLER_ID`, `OSType` and `OSArch` tags to every instance it creates. These keys are reserved and cannot be set through `tags`.
