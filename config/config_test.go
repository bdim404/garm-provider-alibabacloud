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
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/BurntSushi/toml"
	"github.com/stretchr/testify/require"
)

func validConfig() Config {
	return Config{
		Credentials: Credentials{
			CredentialType: CredentialTypeAccessKey,
			AccessKey:      AccessKeyCredentials{AccessKeyID: "id", AccessKeySecret: "secret"},
		},
		RegionID:         "cn-hangzhou",
		VSwitchID:        "vsw-bp1abc",
		SecurityGroupIDs: []string{"sg-bp1abc"},
	}
}

func TestNewConfig(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	data := `
region_id = "cn-hangzhou"
vswitch_id = "vsw-bp1abc"
security_group_ids = ["sg-bp1abc", "sg-bp1def"]
internet_max_bandwidth_out = 10
internet_charge_type = "PayByTraffic"

[credentials]
credential_type = "access_key"

[credentials.access_key]
access_key_id = "id"
access_key_secret = "secret"
`
	require.NoError(t, os.WriteFile(path, []byte(data), 0o600))

	cfg, err := NewConfig(path)
	require.NoError(t, err)
	require.Equal(t, "cn-hangzhou", cfg.RegionID)
	require.Equal(t, []string{"sg-bp1abc", "sg-bp1def"}, cfg.SecurityGroupIDs)
	require.Equal(t, int32(10), cfg.InternetMaxBandwidthOut)
	require.Equal(t, "id", cfg.Credentials.AccessKey.AccessKeyID)
}

func TestNewConfigMissingFile(t *testing.T) {
	_, err := NewConfig(filepath.Join(t.TempDir(), "nope.toml"))
	require.Error(t, err)
}

func TestValidate(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Config)
		errStr string
	}{
		{"valid", func(*Config) {}, ""},
		{"missing region", func(c *Config) { c.RegionID = "" }, "missing region_id"},
		{"missing vswitch", func(c *Config) { c.VSwitchID = "" }, "missing vswitch_id"},
		{"bad vswitch", func(c *Config) { c.VSwitchID = "subnet-1" }, "invalid vswitch_id"},
		{"missing sg", func(c *Config) { c.SecurityGroupIDs = nil }, "missing security_group_ids"},
		{"bad sg", func(c *Config) { c.SecurityGroupIDs = []string{"x"} }, "invalid security group id"},
		{"negative bandwidth", func(c *Config) { c.InternetMaxBandwidthOut = -1 }, "must not be negative"},
		{"bad charge type", func(c *Config) { c.InternetChargeType = "Free" }, "invalid internet_charge_type"},
		{"negative ipv6 count", func(c *Config) { c.IPv6AddressCount = -1 }, "ipv6_address_count must not be negative"},
		{"ipv6 count", func(c *Config) { c.IPv6AddressCount = 1 }, ""},
		{"missing cred type", func(c *Config) { c.Credentials.CredentialType = "" }, "missing credential_type"},
		{"unknown cred type", func(c *Config) { c.Credentials.CredentialType = "magic" }, "unknown credential type"},
		{"missing ak", func(c *Config) { c.Credentials.AccessKey.AccessKeyID = "" }, "missing access_key_id"},
		{"missing sk", func(c *Config) { c.Credentials.AccessKey.AccessKeySecret = "" }, "missing access_key_secret"},
		{"ram role", func(c *Config) { c.Credentials = Credentials{CredentialType: CredentialTypeECSRAMRole} }, ""},
		{"default chain", func(c *Config) { c.Credentials = Credentials{CredentialType: CredentialTypeDefault} }, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := validConfig()
			tt.mutate(&cfg)
			err := cfg.Validate()
			if tt.errStr == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tt.errStr)
		})
	}
}

func TestGetCredentialAccessKey(t *testing.T) {
	cfg := validConfig()
	cred, err := cfg.Credentials.GetCredential()
	require.NoError(t, err)
	c, err := cred.GetCredential()
	require.NoError(t, err)
	require.Equal(t, "id", *c.AccessKeyId)
	require.Equal(t, "secret", *c.AccessKeySecret)
}

func TestGetCredentialSTS(t *testing.T) {
	cfg := validConfig()
	cfg.Credentials.AccessKey.SecurityToken = "token"
	cred, err := cfg.Credentials.GetCredential()
	require.NoError(t, err)
	c, err := cred.GetCredential()
	require.NoError(t, err)
	require.Equal(t, "token", *c.SecurityToken)
}

func TestJSONSchema(t *testing.T) {
	s, err := JSONSchema()
	require.NoError(t, err)
	var m map[string]any
	require.NoError(t, json.Unmarshal([]byte(s), &m))
	require.Contains(t, s, "vswitch_id")
	require.Contains(t, s, "security_group_ids")
	require.Contains(t, s, "ipv6_address_count")
	require.Contains(t, s, "fallback")
	require.Contains(t, s, "instance_type")
}

func TestValidateFallback(t *testing.T) {
	tests := []struct {
		name     string
		fallback []Fallback
		errStr   string
	}{
		{"none", nil, ""},
		{
			"all fields",
			[]Fallback{{Flavor: "ecs.c9ae.xlarge", Steps: []FallbackStep{
				{InstanceType: "ecs.c9i.xlarge", SpotStrategy: "SpotAsPriceGo", VSwitchID: "vsw-bp1def"},
			}}},
			"",
		},
		{"instance type only", []Fallback{{Flavor: "f", Steps: []FallbackStep{{InstanceType: "ecs.c9i.xlarge"}}}}, ""},
		{"spot only", []Fallback{{Flavor: "f", Steps: []FallbackStep{{SpotStrategy: "NoSpot"}}}}, ""},
		{"vswitch only", []Fallback{{Flavor: "f", Steps: []FallbackStep{{VSwitchID: "vsw-bp1def"}}}}, ""},
		{
			"ordered steps",
			[]Fallback{{Flavor: "f", Steps: []FallbackStep{{InstanceType: "a"}, {SpotStrategy: "NoSpot"}}}},
			"",
		},
		{
			"distinct flavors",
			[]Fallback{
				{Flavor: "f1", Steps: []FallbackStep{{InstanceType: "a"}}},
				{Flavor: "f2", Steps: []FallbackStep{{InstanceType: "b"}}},
			},
			"",
		},
		{"missing flavor", []Fallback{{Steps: []FallbackStep{{InstanceType: "a"}}}}, "missing fallback flavor"},
		{"no steps", []Fallback{{Flavor: "f"}}, "has no steps"},
		{"empty steps", []Fallback{{Flavor: "f", Steps: []FallbackStep{}}}, "has no steps"},
		{"empty step", []Fallback{{Flavor: "f", Steps: []FallbackStep{{}}}}, "must override"},
		{"bad vswitch", []Fallback{{Flavor: "f", Steps: []FallbackStep{{VSwitchID: "subnet-1"}}}}, "invalid vswitch_id"},
		{
			"price limit strategy",
			[]Fallback{{Flavor: "f", Steps: []FallbackStep{{SpotStrategy: "SpotWithPriceLimit"}}}},
			"invalid spot_strategy",
		},
		{"unknown strategy", []Fallback{{Flavor: "f", Steps: []FallbackStep{{SpotStrategy: "Cheap"}}}}, "invalid spot_strategy"},
		{
			"second step invalid",
			[]Fallback{{Flavor: "f", Steps: []FallbackStep{{InstanceType: "a"}, {}}}},
			"invalid fallback step 2",
		},
		{
			"duplicate flavor",
			[]Fallback{
				{Flavor: "f", Steps: []FallbackStep{{InstanceType: "a"}}},
				{Flavor: "f", Steps: []FallbackStep{{InstanceType: "b"}}},
			},
			"duplicate fallback flavor",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := validConfig()
			cfg.Fallback = tt.fallback
			err := cfg.Validate()
			if tt.errStr == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tt.errStr)
		})
	}
}

func TestFallbackSteps(t *testing.T) {
	cfg := validConfig()
	cfg.Fallback = []Fallback{
		{Flavor: "ecs.c9ae.xlarge", Steps: []FallbackStep{{InstanceType: "ecs.c9i.xlarge"}}},
		{Flavor: "ecs.c8y.xlarge", Steps: []FallbackStep{{InstanceType: "ecs.c8y.large"}, {SpotStrategy: "NoSpot"}}},
	}
	require.Equal(t, []FallbackStep{{InstanceType: "ecs.c9i.xlarge"}}, cfg.FallbackSteps("ecs.c9ae.xlarge"))
	require.Len(t, cfg.FallbackSteps("ecs.c8y.xlarge"), 2)
	require.Nil(t, cfg.FallbackSteps("ecs.c9ae.XLARGE"))
	require.Nil(t, cfg.FallbackSteps("ecs.g7.large"))
	require.Nil(t, cfg.FallbackSteps(""))
}

func TestNewConfigFallbackRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	data := `
region_id = "cn-hangzhou"
vswitch_id = "vsw-bp1abc"
security_group_ids = ["sg-bp1abc"]
ipv6_address_count = 1

[credentials]
credential_type = "access_key"
[credentials.access_key]
access_key_id = "id"
access_key_secret = "secret"

[[fallback]]
flavor = "ecs.c9ae.xlarge"
[[fallback.step]]
instance_type = "ecs.c9i.xlarge"
spot_strategy = "SpotAsPriceGo"
vswitch_id = "vsw-bp1def"
[[fallback.step]]
spot_strategy = "NoSpot"

[[fallback]]
flavor = "ecs.c8y.xlarge"
[[fallback.step]]
instance_type = "ecs.c8y.large"
`
	require.NoError(t, os.WriteFile(path, []byte(data), 0o600))

	cfg, err := NewConfig(path)
	require.NoError(t, err)
	require.Equal(t, int32(1), cfg.IPv6AddressCount)
	require.Equal(t, []Fallback{
		{Flavor: "ecs.c9ae.xlarge", Steps: []FallbackStep{
			{InstanceType: "ecs.c9i.xlarge", SpotStrategy: "SpotAsPriceGo", VSwitchID: "vsw-bp1def"},
			{SpotStrategy: "NoSpot"},
		}},
		{Flavor: "ecs.c8y.xlarge", Steps: []FallbackStep{{InstanceType: "ecs.c8y.large"}}},
	}, cfg.Fallback)

	var buf bytes.Buffer
	require.NoError(t, toml.NewEncoder(&buf).Encode(cfg))
	var again Config
	_, err = toml.Decode(buf.String(), &again)
	require.NoError(t, err)
	require.NoError(t, again.Validate())
	require.Equal(t, cfg.Fallback, again.Fallback)
	require.Equal(t, cfg.IPv6AddressCount, again.IPv6AddressCount)
}

func TestNewConfigRejectsBadFallback(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	require.NoError(t, os.WriteFile(path, []byte(`
region_id = "cn-hangzhou"
vswitch_id = "vsw-bp1abc"
security_group_ids = ["sg-bp1abc"]
[credentials]
credential_type = "access_key"
[credentials.access_key]
access_key_id = "id"
access_key_secret = "secret"
[[fallback]]
flavor = "ecs.c9ae.xlarge"
[[fallback.step]]
spot_strategy = "SpotWithPriceLimit"
`), 0o600))
	_, err := NewConfig(path)
	require.ErrorContains(t, err, "invalid spot_strategy")
}
