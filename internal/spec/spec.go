// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 bdim404
//
//	Licensed under the Apache License, Version 2.0 (the "License"); you may
//	not use this file except in compliance with the License. You may obtain
//	a copy of the License at
//
//	     http://www.apache.org/licenses/LICENSE-2.0
//
//	Unless required by applicable law or agreed to in writing, software
//	distributed under the License is distributed on an "AS IS" BASIS, WITHOUT
//	WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied. See the
//	License for the specific language governing permissions and limitations
//	under the License.
package spec

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/cloudbase/garm-provider-common/cloudconfig"
	"github.com/cloudbase/garm-provider-common/params"
	"github.com/cloudbase/garm-provider-common/util"
	"github.com/invopop/jsonschema"
	"github.com/xeipuuv/gojsonschema"

	"github.com/bdim404/garm-provider-alibabacloud/config"
)

const (
	TagName         = "Name"
	TagPoolID       = "GARM_POOL_ID"
	TagControllerID = "GARM_CONTROLLER_ID"
	TagOSType       = "OSType"
	TagOSArch       = "OSArch"

	maxUserDataBytes   = 32 * 1024
	compressThreshold  = 16 * 1024
	maxCustomTags      = 15
	imageFamilyPrefix  = "family:"
	systemFamilyPrefix = "acs:"
)

var reservedTags = map[string]bool{
	TagName:         true,
	TagPoolID:       true,
	TagControllerID: true,
	TagOSType:       true,
	TagOSArch:       true,
}

var hostNameRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9.-]{0,62}[a-zA-Z0-9]$`)

type ToolFetchFunc func(osType params.OSType, osArch params.OSArch, tools []params.RunnerApplicationDownload) (params.RunnerApplicationDownload, error)

var DefaultToolFetch ToolFetchFunc = util.GetTools

type ExtraSpecs struct {
	VSwitchID                  *string           `json:"vswitch_id,omitempty" jsonschema:"pattern=^vsw-[0-9a-z]+$,description=The vSwitch to attach the runner to. Overrides the provider config."`
	ZoneID                     *string           `json:"zone_id,omitempty" jsonschema:"description=The zone of the vSwitch. Overrides the provider config."`
	SecurityGroupIDs           []string          `json:"security_group_ids,omitempty" jsonschema:"description=Security groups for the runner. Overrides the provider config."`
	ResourceGroupID            *string           `json:"resource_group_id,omitempty" jsonschema:"description=Resource group for the runner. Overrides the provider config."`
	KeyPairName                *string           `json:"key_pair_name,omitempty" jsonschema:"description=The name of the SSH key pair to bind to Linux runners."`
	RAMRoleName                *string           `json:"ram_role_name,omitempty" jsonschema:"description=The RAM role to attach to the runner."`
	SystemDiskCategory         *string           `json:"system_disk_category,omitempty" jsonschema:"enum=cloud_essd,enum=cloud_auto,enum=cloud_essd_entry,enum=cloud_efficiency,enum=cloud_ssd,enum=cloud,description=The category of the system disk."`
	SystemDiskSize             *int32            `json:"system_disk_size,omitempty" jsonschema:"minimum=20,maximum=2048,description=The size of the system disk in GiB."`
	SystemDiskPerformanceLevel *string           `json:"system_disk_performance_level,omitempty" jsonschema:"enum=PL0,enum=PL1,enum=PL2,enum=PL3,description=Performance level of an ESSD system disk."`
	InternetMaxBandwidthOut    *int32            `json:"internet_max_bandwidth_out,omitempty" jsonschema:"minimum=0,description=Outbound public bandwidth in Mbit/s. A value greater than 0 assigns a public IP."`
	InternetChargeType         *string           `json:"internet_charge_type,omitempty" jsonschema:"enum=PayByTraffic,enum=PayByBandwidth,description=Billing method for public bandwidth."`
	IPv6AddressCount           *int32            `json:"ipv6_address_count,omitempty" jsonschema:"minimum=0,description=Number of IPv6 addresses to assign to the runner. A value greater than 0 requests IPv6; the vSwitch must already have an IPv6 CIDR."`
	SpotStrategy               *string           `json:"spot_strategy,omitempty" jsonschema:"enum=NoSpot,enum=SpotAsPriceGo,enum=SpotWithPriceLimit,description=Spot (preemptible) instance strategy."`
	SpotPriceLimit             *float32          `json:"spot_price_limit,omitempty" jsonschema:"minimum=0,description=Maximum hourly price. Only valid with spot_strategy SpotWithPriceLimit."`
	SpotDuration               *int32            `json:"spot_duration,omitempty" jsonschema:"minimum=0,maximum=1,description=Spot protection period in hours. 1 keeps the instance from being released for one hour, 0 gives no protection. Defaults to 1 whenever a spot strategy other than NoSpot is set."`
	SpotInterruptionBehavior   *string           `json:"spot_interruption_behavior,omitempty" jsonschema:"enum=Terminate,enum=Stop,description=How a spot instance is interrupted. Terminate releases it, Stop puts it into economical stop mode."`
	Tags                       map[string]string `json:"tags,omitempty" jsonschema:"description=Additional tags added to the runner instance."`
	DisableUpdates             *bool             `json:"disable_updates,omitempty" jsonschema:"description=Disable automatic updates on the VM."`
	EnableBootDebug            *bool             `json:"enable_boot_debug,omitempty" jsonschema:"description=Enable boot debug on the VM."`
	ExtraPackages              []string          `json:"extra_packages,omitempty" jsonschema:"description=Extra packages to install on the VM."`
	cloudconfig.CloudConfigSpec
}

func ExtraSpecsJSONSchema() *jsonschema.Schema {
	reflector := jsonschema.Reflector{AllowAdditionalProperties: false}
	return reflector.Reflect(ExtraSpecs{})
}

func ExtraSpecsJSONSchemaString() (string, error) {
	b, err := json.MarshalIndent(ExtraSpecsJSONSchema(), "", "  ")
	if err != nil {
		return "", fmt.Errorf("failed to marshal extra specs schema: %w", err)
	}
	return string(b), nil
}

func ValidateExtraSpecs(raw json.RawMessage) error {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	result, err := gojsonschema.Validate(
		gojsonschema.NewGoLoader(ExtraSpecsJSONSchema()),
		gojsonschema.NewBytesLoader(raw),
	)
	if err != nil {
		return fmt.Errorf("failed to validate schema: %w", err)
	}
	if !result.Valid() {
		return fmt.Errorf("schema validation failed: %s", result.Errors())
	}
	return nil
}

func ParseExtraSpecs(raw json.RawMessage) (*ExtraSpecs, error) {
	if err := ValidateExtraSpecs(raw); err != nil {
		return nil, fmt.Errorf("failed to validate extra specs: %w", err)
	}
	specs := &ExtraSpecs{}
	if len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, specs); err != nil {
			return nil, fmt.Errorf("failed to unmarshal extra specs: %w", err)
		}
	}
	if err := specs.Validate(); err != nil {
		return nil, fmt.Errorf("invalid extra specs: %w", err)
	}
	return specs, nil
}

func (e *ExtraSpecs) Validate() error {
	category := ""
	if e.SystemDiskCategory != nil {
		category = *e.SystemDiskCategory
	}
	if e.SystemDiskPerformanceLevel != nil && *e.SystemDiskPerformanceLevel != "" && category != "cloud_essd" {
		return fmt.Errorf("system_disk_performance_level is only valid for cloud_essd disks")
	}
	strategy := ""
	if e.SpotStrategy != nil {
		strategy = *e.SpotStrategy
	}
	if e.SpotPriceLimit != nil && strategy != "SpotWithPriceLimit" {
		return fmt.Errorf("spot_price_limit requires spot_strategy SpotWithPriceLimit")
	}
	if strategy == "SpotWithPriceLimit" && e.SpotPriceLimit == nil {
		return fmt.Errorf("spot_strategy SpotWithPriceLimit requires spot_price_limit")
	}
	if e.SpotDuration != nil && (strategy == "" || strategy == "NoSpot") {
		return fmt.Errorf("spot_duration requires a spot strategy other than NoSpot")
	}
	if e.SpotInterruptionBehavior != nil && (strategy == "" || strategy == "NoSpot") {
		return fmt.Errorf("spot_interruption_behavior requires a spot strategy other than NoSpot")
	}
	if len(e.Tags) > maxCustomTags {
		return fmt.Errorf("at most %d custom tags are allowed", maxCustomTags)
	}
	for k := range e.Tags {
		if reservedTags[k] {
			return fmt.Errorf("tag %q is reserved", k)
		}
		lower := strings.ToLower(k)
		if strings.HasPrefix(lower, "aliyun") || strings.HasPrefix(lower, "acs:") {
			return fmt.Errorf("tag %q uses a reserved prefix", k)
		}
	}
	return nil
}

type RunnerSpec struct {
	RegionID                   string
	ZoneID                     string
	VSwitchID                  string
	SecurityGroupIDs           []string
	ResourceGroupID            string
	KeyPairName                string
	RAMRoleName                string
	SystemDiskCategory         string
	SystemDiskSize             int32
	SystemDiskPerformanceLevel string
	InternetMaxBandwidthOut    int32
	InternetChargeType         string
	IPv6AddressCount           int32
	SpotStrategy               string
	SpotPriceLimit             *float32
	SpotDuration               *int32
	SpotInterruptionBehavior   string
	Tags                       map[string]string
	DisableUpdates             bool
	EnableBootDebug            bool
	ExtraPackages              []string
	Tools                      params.RunnerApplicationDownload
	BootstrapParams            params.BootstrapInstance
	ControllerID               string
}

func GetRunnerSpecFromBootstrapParams(cfg *config.Config, data params.BootstrapInstance, controllerID string) (*RunnerSpec, error) {
	tools, err := DefaultToolFetch(data.OSType, data.OSArch, data.Tools)
	if err != nil {
		return nil, fmt.Errorf("failed to get tools: %w", err)
	}

	extra, err := ParseExtraSpecs(data.ExtraSpecs)
	if err != nil {
		return nil, fmt.Errorf("error loading extra specs: %w", err)
	}

	s := &RunnerSpec{
		RegionID:                cfg.RegionID,
		ZoneID:                  cfg.ZoneID,
		VSwitchID:               cfg.VSwitchID,
		SecurityGroupIDs:        cfg.SecurityGroupIDs,
		ResourceGroupID:         cfg.ResourceGroupID,
		InternetMaxBandwidthOut: cfg.InternetMaxBandwidthOut,
		InternetChargeType:      cfg.InternetChargeType,
		IPv6AddressCount:        cfg.IPv6AddressCount,
		Tools:                   tools,
		BootstrapParams:         data,
		ControllerID:            controllerID,
	}
	s.MergeExtraSpecs(extra)

	if err := s.Validate(); err != nil {
		return nil, fmt.Errorf("error validating spec: %w", err)
	}
	return s, nil
}

func (r *RunnerSpec) MergeExtraSpecs(e *ExtraSpecs) {
	if e == nil {
		return
	}
	if e.VSwitchID != nil && *e.VSwitchID != "" {
		r.VSwitchID = *e.VSwitchID
		if e.ZoneID == nil {
			r.ZoneID = ""
		}
	}
	if e.ZoneID != nil {
		r.ZoneID = *e.ZoneID
	}
	if len(e.SecurityGroupIDs) > 0 {
		r.SecurityGroupIDs = e.SecurityGroupIDs
	}
	if e.ResourceGroupID != nil {
		r.ResourceGroupID = *e.ResourceGroupID
	}
	if e.KeyPairName != nil {
		r.KeyPairName = *e.KeyPairName
	}
	if e.RAMRoleName != nil {
		r.RAMRoleName = *e.RAMRoleName
	}
	if e.SystemDiskCategory != nil {
		r.SystemDiskCategory = *e.SystemDiskCategory
	}
	if e.SystemDiskSize != nil {
		r.SystemDiskSize = *e.SystemDiskSize
	}
	if e.SystemDiskPerformanceLevel != nil {
		r.SystemDiskPerformanceLevel = *e.SystemDiskPerformanceLevel
	}
	if e.InternetMaxBandwidthOut != nil {
		r.InternetMaxBandwidthOut = *e.InternetMaxBandwidthOut
	}
	if e.InternetChargeType != nil {
		r.InternetChargeType = *e.InternetChargeType
	}
	if e.IPv6AddressCount != nil {
		r.IPv6AddressCount = *e.IPv6AddressCount
	}
	if e.SpotStrategy != nil {
		r.SpotStrategy = *e.SpotStrategy
	}
	if e.SpotPriceLimit != nil {
		r.SpotPriceLimit = e.SpotPriceLimit
	}
	if e.SpotDuration != nil {
		r.SpotDuration = e.SpotDuration
	}
	if e.SpotInterruptionBehavior != nil {
		r.SpotInterruptionBehavior = *e.SpotInterruptionBehavior
	}
	if len(e.Tags) > 0 {
		r.Tags = e.Tags
	}
	if e.DisableUpdates != nil {
		r.DisableUpdates = *e.DisableUpdates
	}
	if e.EnableBootDebug != nil {
		r.EnableBootDebug = *e.EnableBootDebug
	}
	if len(e.ExtraPackages) > 0 {
		r.ExtraPackages = e.ExtraPackages
	}
}

func (r *RunnerSpec) WithFallbackStep(step config.FallbackStep) *RunnerSpec {
	out := *r
	if step.InstanceType != "" {
		out.BootstrapParams.Flavor = step.InstanceType
	}
	if step.SpotStrategy != "" {
		out.SpotStrategy = step.SpotStrategy
		out.SpotPriceLimit = nil
		if step.SpotStrategy == "NoSpot" {
			out.SpotDuration = nil
			out.SpotInterruptionBehavior = ""
		}
	}
	if step.VSwitchID != "" {
		out.VSwitchID = step.VSwitchID
		out.ZoneID = ""
	}
	return &out
}

func (r *RunnerSpec) Validate() error {
	if r.RegionID == "" {
		return fmt.Errorf("missing region")
	}
	if r.BootstrapParams.Name == "" {
		return fmt.Errorf("missing bootstrap params")
	}
	if r.BootstrapParams.Image == "" {
		return fmt.Errorf("missing image")
	}
	if r.BootstrapParams.Flavor == "" {
		return fmt.Errorf("missing flavor")
	}
	if r.VSwitchID == "" {
		return fmt.Errorf("missing vswitch")
	}
	if len(r.SecurityGroupIDs) == 0 {
		return fmt.Errorf("missing security groups")
	}
	return nil
}

func (r *RunnerSpec) ImageRef() (imageID string, imageFamily string) {
	return ImageRef(r.BootstrapParams.Image)
}

func ImageRef(img string) (imageID string, imageFamily string) {
	switch {
	case strings.HasPrefix(img, imageFamilyPrefix):
		return "", strings.TrimPrefix(img, imageFamilyPrefix)
	case strings.HasPrefix(img, systemFamilyPrefix):
		return "", img
	default:
		return img, ""
	}
}

func (r *RunnerSpec) HostName() string {
	if r.BootstrapParams.OSType != params.Linux {
		return ""
	}
	if hostNameRe.MatchString(r.BootstrapParams.Name) {
		return r.BootstrapParams.Name
	}
	return ""
}

func (r *RunnerSpec) AllTags() []Tag {
	tags := []Tag{
		{Key: TagName, Value: r.BootstrapParams.Name},
		{Key: TagPoolID, Value: r.BootstrapParams.PoolID},
		{Key: TagControllerID, Value: r.ControllerID},
		{Key: TagOSType, Value: string(r.BootstrapParams.OSType)},
		{Key: TagOSArch, Value: string(r.BootstrapParams.OSArch)},
	}
	keys := make([]string, 0, len(r.Tags))
	for k := range r.Tags {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		tags = append(tags, Tag{Key: k, Value: r.Tags[k]})
	}
	return tags
}

type Tag struct {
	Key   string
	Value string
}

func (r *RunnerSpec) ComposeUserData() (string, error) {
	bp := r.BootstrapParams
	bp.UserDataOptions.DisableUpdatesOnBoot = r.DisableUpdates
	bp.UserDataOptions.ExtraPackages = r.ExtraPackages
	bp.UserDataOptions.EnableBootDebug = r.EnableBootDebug

	var udata []byte
	switch bp.OSType {
	case params.Linux:
		cloudCfg, err := cloudconfig.GetCloudConfig(bp, r.Tools, bp.Name)
		if err != nil {
			return "", fmt.Errorf("failed to generate userdata: %w", err)
		}
		udata = []byte(cloudCfg)
		if len(udata) > compressThreshold {
			var b bytes.Buffer
			gz := gzip.NewWriter(&b)
			if _, err := gz.Write(udata); err != nil {
				return "", fmt.Errorf("failed to compress userdata: %w", err)
			}
			if err := gz.Close(); err != nil {
				return "", fmt.Errorf("failed to compress userdata: %w", err)
			}
			udata = b.Bytes()
		}
	case params.Windows:
		script, err := cloudconfig.GetCloudConfig(bp, r.Tools, bp.Name)
		if err != nil {
			return "", fmt.Errorf("failed to generate userdata: %w", err)
		}
		udata = []byte("[powershell]\n" + script)
	default:
		return "", fmt.Errorf("unsupported OS type for cloud config: %s", bp.OSType)
	}

	if len(udata) > maxUserDataBytes {
		return "", fmt.Errorf("userdata is %d bytes, exceeds the ECS limit of %d bytes", len(udata), maxUserDataBytes)
	}
	return base64.StdEncoding.EncodeToString(udata), nil
}
