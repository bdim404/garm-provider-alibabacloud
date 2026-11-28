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
package config

import (
	"encoding/json"
	"fmt"
	"regexp"

	"github.com/BurntSushi/toml"
	"github.com/aliyun/credentials-go/credentials"
	"github.com/invopop/jsonschema"
)

type CredentialType string

const (
	CredentialTypeAccessKey  CredentialType = "access_key"
	CredentialTypeECSRAMRole CredentialType = "ecs_ram_role"
	CredentialTypeDefault    CredentialType = "default"
)

var (
	vswitchIDRe       = regexp.MustCompile(`^vsw-[0-9a-z]+$`)
	securityGroupIDRe = regexp.MustCompile(`^sg-[0-9a-z]+$`)
)

func NewConfig(cfgFile string) (*Config, error) {
	var cfg Config
	if _, err := toml.DecodeFile(cfgFile, &cfg); err != nil {
		return nil, fmt.Errorf("error decoding config: %w", err)
	}
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("error validating config: %w", err)
	}
	return &cfg, nil
}

type Config struct {
	Credentials             Credentials `toml:"credentials" json:"credentials" jsonschema:"required,description=Credentials used to call the Alibaba Cloud ECS API."`
	RegionID                string      `toml:"region_id" json:"region_id" jsonschema:"required,description=The region where runners are created (e.g. cn-hangzhou)."`
	Endpoint                string      `toml:"endpoint,omitempty" json:"endpoint,omitempty" jsonschema:"description=Override the ECS API endpoint (e.g. ecs-vpc.cn-hangzhou.aliyuncs.com)."`
	ZoneID                  string      `toml:"zone_id,omitempty" json:"zone_id,omitempty" jsonschema:"description=The zone of the vSwitch. Optional; inferred from the vSwitch when empty."`
	VSwitchID               string      `toml:"vswitch_id" json:"vswitch_id" jsonschema:"required,pattern=^vsw-[0-9a-z]+$,description=The vSwitch the runners are attached to."`
	SecurityGroupIDs        []string    `toml:"security_group_ids" json:"security_group_ids" jsonschema:"required,minItems=1,description=Security groups the runners join."`
	ResourceGroupID         string      `toml:"resource_group_id,omitempty" json:"resource_group_id,omitempty" jsonschema:"description=Resource group the runners belong to."`
	InternetMaxBandwidthOut int32       `toml:"internet_max_bandwidth_out,omitempty" json:"internet_max_bandwidth_out,omitempty" jsonschema:"minimum=0,description=Outbound public bandwidth in Mbit/s. A value greater than 0 assigns a public IP."`
	InternetChargeType      string      `toml:"internet_charge_type,omitempty" json:"internet_charge_type,omitempty" jsonschema:"enum=PayByTraffic,enum=PayByBandwidth,description=Billing method for public bandwidth."`
	IPv6AddressCount        int32       `toml:"ipv6_address_count,omitempty" json:"ipv6_address_count,omitempty" jsonschema:"minimum=0,description=Number of IPv6 addresses to assign to the runner. A value greater than 0 requests IPv6; the vSwitch must already have an IPv6 CIDR."`
	Fallback                []Fallback  `toml:"fallback,omitempty" json:"fallback,omitempty" jsonschema:"description=Per-flavor ladders of alternative instance configurations tried when RunInstances reports a capacity error."`
}

type Fallback struct {
	Flavor string         `toml:"flavor" json:"flavor" jsonschema:"required,description=The pool flavor this ladder belongs to. Matched exactly, so an ARM pool never falls back to an x86 flavor."`
	Steps  []FallbackStep `toml:"step" json:"step" jsonschema:"required,minItems=1,description=Alternative configurations, tried in order after the primary request runs out of capacity."`
}

type FallbackStep struct {
	InstanceType string `toml:"instance_type,omitempty" json:"instance_type,omitempty" jsonschema:"description=The instance type to try. Defaults to the previous effective value."`
	SpotStrategy string `toml:"spot_strategy,omitempty" json:"spot_strategy,omitempty" jsonschema:"enum=NoSpot,enum=SpotAsPriceGo,description=The spot strategy to try. SpotWithPriceLimit is not allowed in a fallback step. Defaults to the previous effective value."`
	VSwitchID    string `toml:"vswitch_id,omitempty" json:"vswitch_id,omitempty" jsonschema:"pattern=^vsw-[0-9a-z]+$,description=The vSwitch to try, which clears the zone. Defaults to the previous effective value."`
}

func (f Fallback) Validate() error {
	if f.Flavor == "" {
		return fmt.Errorf("missing fallback flavor")
	}
	if len(f.Steps) == 0 {
		return fmt.Errorf("fallback for flavor %s has no steps", f.Flavor)
	}
	for i, step := range f.Steps {
		if err := step.Validate(); err != nil {
			return fmt.Errorf("invalid fallback step %d for flavor %s: %w", i+1, f.Flavor, err)
		}
	}
	return nil
}

func (f FallbackStep) Validate() error {
	if f.InstanceType == "" && f.SpotStrategy == "" && f.VSwitchID == "" {
		return fmt.Errorf("step must override instance_type, spot_strategy or vswitch_id")
	}
	if f.VSwitchID != "" && !vswitchIDRe.MatchString(f.VSwitchID) {
		return fmt.Errorf("invalid vswitch_id: %s", f.VSwitchID)
	}
	switch f.SpotStrategy {
	case "", "NoSpot", "SpotAsPriceGo":
	default:
		return fmt.Errorf("invalid spot_strategy: %s", f.SpotStrategy)
	}
	return nil
}

func (c *Config) FallbackSteps(flavor string) []FallbackStep {
	for _, f := range c.Fallback {
		if f.Flavor == flavor {
			return f.Steps
		}
	}
	return nil
}

func (c *Config) Validate() error {
	if err := c.Credentials.Validate(); err != nil {
		return fmt.Errorf("failed to validate credentials: %w", err)
	}
	if c.RegionID == "" {
		return fmt.Errorf("missing region_id")
	}
	if c.VSwitchID == "" {
		return fmt.Errorf("missing vswitch_id")
	}
	if !vswitchIDRe.MatchString(c.VSwitchID) {
		return fmt.Errorf("invalid vswitch_id: %s", c.VSwitchID)
	}
	if len(c.SecurityGroupIDs) == 0 {
		return fmt.Errorf("missing security_group_ids")
	}
	for _, sg := range c.SecurityGroupIDs {
		if !securityGroupIDRe.MatchString(sg) {
			return fmt.Errorf("invalid security group id: %s", sg)
		}
	}
	if c.InternetMaxBandwidthOut < 0 {
		return fmt.Errorf("internet_max_bandwidth_out must not be negative")
	}
	switch c.InternetChargeType {
	case "", "PayByTraffic", "PayByBandwidth":
	default:
		return fmt.Errorf("invalid internet_charge_type: %s", c.InternetChargeType)
	}
	if c.IPv6AddressCount < 0 {
		return fmt.Errorf("ipv6_address_count must not be negative")
	}
	seen := map[string]bool{}
	for _, f := range c.Fallback {
		if err := f.Validate(); err != nil {
			return err
		}
		if seen[f.Flavor] {
			return fmt.Errorf("duplicate fallback flavor: %s", f.Flavor)
		}
		seen[f.Flavor] = true
	}
	return nil
}

type AccessKeyCredentials struct {
	AccessKeyID     string `toml:"access_key_id" json:"access_key_id"`
	AccessKeySecret string `toml:"access_key_secret" json:"access_key_secret"`
	SecurityToken   string `toml:"security_token,omitempty" json:"security_token,omitempty"`
}

func (c AccessKeyCredentials) Validate() error {
	if c.AccessKeyID == "" {
		return fmt.Errorf("missing access_key_id")
	}
	if c.AccessKeySecret == "" {
		return fmt.Errorf("missing access_key_secret")
	}
	return nil
}

type ECSRAMRoleCredentials struct {
	RoleName string `toml:"role_name,omitempty" json:"role_name,omitempty"`
}

type Credentials struct {
	CredentialType CredentialType        `toml:"credential_type" json:"credential_type" jsonschema:"required,enum=access_key,enum=ecs_ram_role,enum=default"`
	AccessKey      AccessKeyCredentials  `toml:"access_key,omitempty" json:"access_key,omitempty"`
	ECSRAMRole     ECSRAMRoleCredentials `toml:"ecs_ram_role,omitempty" json:"ecs_ram_role,omitempty"`
}

func (c Credentials) Validate() error {
	switch c.CredentialType {
	case CredentialTypeAccessKey:
		return c.AccessKey.Validate()
	case CredentialTypeECSRAMRole, CredentialTypeDefault:
		return nil
	case "":
		return fmt.Errorf("missing credential_type")
	default:
		return fmt.Errorf("unknown credential type: %s", c.CredentialType)
	}
}

func (c Credentials) GetCredential() (credentials.Credential, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	switch c.CredentialType {
	case CredentialTypeAccessKey:
		cfg := new(credentials.Config).
			SetAccessKeyId(c.AccessKey.AccessKeyID).
			SetAccessKeySecret(c.AccessKey.AccessKeySecret)
		if c.AccessKey.SecurityToken != "" {
			cfg.SetType("sts").SetSecurityToken(c.AccessKey.SecurityToken)
		} else {
			cfg.SetType("access_key")
		}
		return credentials.NewCredential(cfg)
	case CredentialTypeECSRAMRole:
		cfg := new(credentials.Config).SetType("ecs_ram_role")
		if c.ECSRAMRole.RoleName != "" {
			cfg.SetRoleName(c.ECSRAMRole.RoleName)
		}
		return credentials.NewCredential(cfg)
	default:
		return credentials.NewCredential(nil)
	}
}

func JSONSchema() (string, error) {
	reflector := jsonschema.Reflector{AllowAdditionalProperties: false}
	schema := reflector.Reflect(Config{})
	b, err := json.MarshalIndent(schema, "", "  ")
	if err != nil {
		return "", fmt.Errorf("failed to marshal config schema: %w", err)
	}
	return string(b), nil
}
