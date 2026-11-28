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
	"io"
	"strings"
	"testing"

	"github.com/cloudbase/garm-provider-common/params"
	"github.com/stretchr/testify/require"

	"github.com/bdim404/garm-provider-alibabacloud/config"
)

func strPtr(s string) *string { return &s }

func int32Ptr(i int32) *int32 { return &i }

func float32Ptr(f float32) *float32 { return &f }

func mockTools() params.RunnerApplicationDownload {
	return params.RunnerApplicationDownload{
		OS:           strPtr("linux"),
		Architecture: strPtr("x64"),
		DownloadURL:  strPtr("https://example.com/runner.tar.gz"),
		Filename:     strPtr("runner.tar.gz"),
	}
}

func stubTools(t *testing.T) {
	orig := DefaultToolFetch
	DefaultToolFetch = func(params.OSType, params.OSArch, []params.RunnerApplicationDownload) (params.RunnerApplicationDownload, error) {
		return mockTools(), nil
	}
	t.Cleanup(func() { DefaultToolFetch = orig })
}

func testConfig() *config.Config {
	return &config.Config{
		Credentials: config.Credentials{
			CredentialType: config.CredentialTypeAccessKey,
			AccessKey:      config.AccessKeyCredentials{AccessKeyID: "id", AccessKeySecret: "secret"},
		},
		RegionID:                "cn-hangzhou",
		ZoneID:                  "cn-hangzhou-h",
		VSwitchID:               "vsw-config",
		SecurityGroupIDs:        []string{"sg-config"},
		InternetMaxBandwidthOut: 5,
		InternetChargeType:      "PayByTraffic",
	}
}

func bootstrap(extra string) params.BootstrapInstance {
	return params.BootstrapInstance{
		Name:          "garm-runner-1",
		PoolID:        "pool-1",
		OSType:        params.Linux,
		OSArch:        params.Amd64,
		Flavor:        "ecs.g7.large",
		Image:         "ubuntu_24_04_x64_20G_alibase_20250101.vhd",
		RepoURL:       "https://github.com/org/repo",
		CallbackURL:   "https://garm.example.com/api/v1/callbacks",
		MetadataURL:   "https://garm.example.com/api/v1/metadata",
		InstanceToken: "token",
		Labels:        []string{"alibabacloud"},
		ExtraSpecs:    json.RawMessage(extra),
	}
}

func TestParseExtraSpecs(t *testing.T) {
	tests := []struct {
		name   string
		raw    string
		errStr string
		check  func(*testing.T, *ExtraSpecs)
	}{
		{name: "empty", raw: ""},
		{name: "empty object", raw: "{}"},
		{
			name: "full",
			raw: `{"vswitch_id":"vsw-abc","security_group_ids":["sg-a","sg-b"],"key_pair_name":"kp","ram_role_name":"role",
				"system_disk_category":"cloud_essd","system_disk_size":40,"system_disk_performance_level":"PL1",
				"internet_max_bandwidth_out":100,"internet_charge_type":"PayByBandwidth","spot_strategy":"SpotWithPriceLimit",
				"spot_price_limit":0.5,"tags":{"team":"ci"},"disable_updates":true,"enable_boot_debug":true,
				"extra_packages":["git"],"extra_context":{"k":"v"}}`,
			check: func(t *testing.T, e *ExtraSpecs) {
				require.Equal(t, "vsw-abc", *e.VSwitchID)
				require.Equal(t, []string{"sg-a", "sg-b"}, e.SecurityGroupIDs)
				require.Equal(t, int32(40), *e.SystemDiskSize)
				require.Equal(t, float32(0.5), *e.SpotPriceLimit)
				require.Equal(t, map[string]string{"team": "ci"}, e.Tags)
				require.Equal(t, map[string]string{"k": "v"}, e.ExtraContext)
			},
		},
		{name: "unknown field", raw: `{"subnet_id":"x"}`, errStr: "schema validation failed"},
		{name: "bad vswitch", raw: `{"vswitch_id":"subnet-1"}`, errStr: "schema validation failed"},
		{name: "bad disk category", raw: `{"system_disk_category":"gp3"}`, errStr: "schema validation failed"},
		{name: "disk too small", raw: `{"system_disk_size":10}`, errStr: "schema validation failed"},
		{name: "bad spot strategy", raw: `{"spot_strategy":"Cheap"}`, errStr: "schema validation failed"},
		{name: "negative ipv6 count", raw: `{"ipv6_address_count":-1}`, errStr: "schema validation failed"},
		{name: "ipv6 count", raw: `{"ipv6_address_count":1}`, check: func(t *testing.T, e *ExtraSpecs) {
			require.Equal(t, int32(1), *e.IPv6AddressCount)
		}},
		{name: "pl without essd", raw: `{"system_disk_category":"cloud_auto","system_disk_performance_level":"PL1"}`, errStr: "only valid for cloud_essd"},
		{name: "price without strategy", raw: `{"spot_price_limit":0.1}`, errStr: "requires spot_strategy"},
		{name: "strategy without price", raw: `{"spot_strategy":"SpotWithPriceLimit"}`, errStr: "requires spot_price_limit"},
		{name: "duration without strategy", raw: `{"spot_duration":1}`, errStr: "requires a spot strategy"},
		{name: "duration with NoSpot", raw: `{"spot_strategy":"NoSpot","spot_duration":1}`, errStr: "requires a spot strategy"},
		{name: "behaviour without strategy", raw: `{"spot_interruption_behavior":"Stop"}`, errStr: "requires a spot strategy"},
		{name: "duration out of range", raw: `{"spot_strategy":"SpotAsPriceGo","spot_duration":2}`, errStr: "schema validation failed"},
		{name: "bad behaviour", raw: `{"spot_strategy":"SpotAsPriceGo","spot_interruption_behavior":"Pause"}`, errStr: "schema validation failed"},
		{name: "reserved tag", raw: `{"tags":{"GARM_POOL_ID":"x"}}`, errStr: "is reserved"},
		{name: "reserved prefix", raw: `{"tags":{"aliyun:x":"x"}}`, errStr: "reserved prefix"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e, err := ParseExtraSpecs(json.RawMessage(tt.raw))
			if tt.errStr != "" {
				require.ErrorContains(t, err, tt.errStr)
				return
			}
			require.NoError(t, err)
			if tt.check != nil {
				tt.check(t, e)
			}
		})
	}
}

func TestGetRunnerSpecDefaults(t *testing.T) {
	stubTools(t)
	s, err := GetRunnerSpecFromBootstrapParams(testConfig(), bootstrap(""), "ctrl")
	require.NoError(t, err)
	require.Equal(t, "cn-hangzhou", s.RegionID)
	require.Equal(t, "cn-hangzhou-h", s.ZoneID)
	require.Equal(t, "vsw-config", s.VSwitchID)
	require.Equal(t, []string{"sg-config"}, s.SecurityGroupIDs)
	require.Equal(t, int32(5), s.InternetMaxBandwidthOut)
	require.Equal(t, "PayByTraffic", s.InternetChargeType)
	require.Equal(t, "ctrl", s.ControllerID)
	require.Equal(t, mockTools(), s.Tools)
}

func TestGetRunnerSpecOverrides(t *testing.T) {
	stubTools(t)
	s, err := GetRunnerSpecFromBootstrapParams(testConfig(), bootstrap(`{"vswitch_id":"vsw-extra","security_group_ids":["sg-extra"],"internet_max_bandwidth_out":0,"key_pair_name":"kp","system_disk_category":"cloud_essd","system_disk_size":60,"disable_updates":true,"extra_packages":["jq"]}`), "ctrl")
	require.NoError(t, err)
	require.Equal(t, "vsw-extra", s.VSwitchID)
	require.Equal(t, "", s.ZoneID)
	require.Equal(t, []string{"sg-extra"}, s.SecurityGroupIDs)
	require.Equal(t, int32(0), s.InternetMaxBandwidthOut)
	require.Equal(t, "kp", s.KeyPairName)
	require.Equal(t, "cloud_essd", s.SystemDiskCategory)
	require.Equal(t, int32(60), s.SystemDiskSize)
	require.True(t, s.DisableUpdates)
	require.Equal(t, []string{"jq"}, s.ExtraPackages)
}

func TestGetRunnerSpecVSwitchWithZone(t *testing.T) {
	stubTools(t)
	s, err := GetRunnerSpecFromBootstrapParams(testConfig(), bootstrap(`{"vswitch_id":"vsw-extra","zone_id":"cn-hangzhou-k"}`), "ctrl")
	require.NoError(t, err)
	require.Equal(t, "cn-hangzhou-k", s.ZoneID)
}

func TestGetRunnerSpecValidation(t *testing.T) {
	stubTools(t)
	tests := []struct {
		name   string
		mutate func(*params.BootstrapInstance)
		errStr string
	}{
		{"missing name", func(b *params.BootstrapInstance) { b.Name = "" }, "missing bootstrap params"},
		{"missing image", func(b *params.BootstrapInstance) { b.Image = "" }, "missing image"},
		{"missing flavor", func(b *params.BootstrapInstance) { b.Flavor = "" }, "missing flavor"},
		{"bad extra specs", func(b *params.BootstrapInstance) { b.ExtraSpecs = json.RawMessage(`{"nope":1}`) }, "error loading extra specs"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := bootstrap("")
			tt.mutate(&b)
			_, err := GetRunnerSpecFromBootstrapParams(testConfig(), b, "ctrl")
			require.ErrorContains(t, err, tt.errStr)
		})
	}
}

func TestImageRef(t *testing.T) {
	id, fam := ImageRef("ubuntu_24_04_x64_20G_alibase_20250101.vhd")
	require.Equal(t, "ubuntu_24_04_x64_20G_alibase_20250101.vhd", id)
	require.Equal(t, "", fam)

	id, fam = ImageRef("acs:ubuntu_24_04_x64")
	require.Equal(t, "", id)
	require.Equal(t, "acs:ubuntu_24_04_x64", fam)

	id, fam = ImageRef("family:my-runners")
	require.Equal(t, "", id)
	require.Equal(t, "my-runners", fam)
}

func TestHostName(t *testing.T) {
	s := &RunnerSpec{BootstrapParams: params.BootstrapInstance{Name: "garm-abc123", OSType: params.Linux}}
	require.Equal(t, "garm-abc123", s.HostName())

	s.BootstrapParams.Name = "garm_bad_name"
	require.Equal(t, "", s.HostName())

	s.BootstrapParams.Name = "garm-abc123"
	s.BootstrapParams.OSType = params.Windows
	require.Equal(t, "", s.HostName())
}

func TestAllTags(t *testing.T) {
	s := &RunnerSpec{
		ControllerID:    "ctrl",
		Tags:            map[string]string{"z": "1", "a": "2"},
		BootstrapParams: params.BootstrapInstance{Name: "n", PoolID: "p", OSType: params.Linux, OSArch: params.Arm64},
	}
	require.Equal(t, []Tag{
		{TagName, "n"},
		{TagPoolID, "p"},
		{TagControllerID, "ctrl"},
		{TagOSType, "linux"},
		{TagOSArch, "arm64"},
		{"a", "2"},
		{"z", "1"},
	}, s.AllTags())
}

func TestComposeUserDataLinux(t *testing.T) {
	stubTools(t)
	s, err := GetRunnerSpecFromBootstrapParams(testConfig(), bootstrap(`{"extra_packages":["jq"]}`), "ctrl")
	require.NoError(t, err)
	encoded, err := s.ComposeUserData()
	require.NoError(t, err)
	raw, err := base64.StdEncoding.DecodeString(encoded)
	require.NoError(t, err)
	if len(raw) > 2 && raw[0] == 0x1f && raw[1] == 0x8b {
		gz, err := gzip.NewReader(bytes.NewReader(raw))
		require.NoError(t, err)
		raw, err = io.ReadAll(gz)
		require.NoError(t, err)
	}
	require.True(t, strings.HasPrefix(string(raw), "#cloud-config"))
	require.Contains(t, string(raw), "jq")
}

func TestComposeUserDataWindows(t *testing.T) {
	stubTools(t)
	b := bootstrap("")
	b.OSType = params.Windows
	s, err := GetRunnerSpecFromBootstrapParams(testConfig(), b, "ctrl")
	require.NoError(t, err)
	encoded, err := s.ComposeUserData()
	require.NoError(t, err)
	raw, err := base64.StdEncoding.DecodeString(encoded)
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(string(raw), "[powershell]\n"))
}

func TestComposeUserDataUnsupportedOS(t *testing.T) {
	s := &RunnerSpec{BootstrapParams: params.BootstrapInstance{OSType: "plan9"}}
	_, err := s.ComposeUserData()
	require.ErrorContains(t, err, "unsupported OS type")
}

func TestExtraSpecsJSONSchemaString(t *testing.T) {
	s, err := ExtraSpecsJSONSchemaString()
	require.NoError(t, err)
	require.Contains(t, s, "vswitch_id")
	require.Contains(t, s, "spot_strategy")
	require.Contains(t, s, "ipv6_address_count")
}

func TestRunnerSpecIPv6(t *testing.T) {
	stubTools(t)

	t.Run("config default", func(t *testing.T) {
		cfg := testConfig()
		cfg.IPv6AddressCount = 1
		s, err := GetRunnerSpecFromBootstrapParams(cfg, bootstrap(""), "ctrl")
		require.NoError(t, err)
		require.Equal(t, int32(1), s.IPv6AddressCount)
	})

	t.Run("unset", func(t *testing.T) {
		s, err := GetRunnerSpecFromBootstrapParams(testConfig(), bootstrap(""), "ctrl")
		require.NoError(t, err)
		require.Equal(t, int32(0), s.IPv6AddressCount)
	})

	t.Run("extra spec overrides", func(t *testing.T) {
		cfg := testConfig()
		cfg.IPv6AddressCount = 1
		s, err := GetRunnerSpecFromBootstrapParams(cfg, bootstrap(`{"ipv6_address_count":3}`), "ctrl")
		require.NoError(t, err)
		require.Equal(t, int32(3), s.IPv6AddressCount)
	})

	t.Run("zero overrides", func(t *testing.T) {
		cfg := testConfig()
		cfg.IPv6AddressCount = 1
		s, err := GetRunnerSpecFromBootstrapParams(cfg, bootstrap(`{"ipv6_address_count":0}`), "ctrl")
		require.NoError(t, err)
		require.Equal(t, int32(0), s.IPv6AddressCount)
	})
}

func TestWithFallbackStep(t *testing.T) {
	base := func() *RunnerSpec {
		return &RunnerSpec{
			RegionID:                 "cn-hangzhou",
			ZoneID:                   "cn-hangzhou-h",
			VSwitchID:                "vsw-1",
			SecurityGroupIDs:         []string{"sg-1"},
			SpotStrategy:             "SpotWithPriceLimit",
			SpotPriceLimit:           float32Ptr(0.5),
			SpotDuration:             int32Ptr(1),
			SpotInterruptionBehavior: "Stop",
			IPv6AddressCount:         1,
			BootstrapParams:          params.BootstrapInstance{Name: "garm-abc", Flavor: "ecs.g7.large", OSType: params.Linux, OSArch: params.Amd64},
		}
	}

	t.Run("empty step keeps everything", func(t *testing.T) {
		s := base()
		out := s.WithFallbackStep(config.FallbackStep{})
		require.Equal(t, s, out)
	})

	t.Run("instance type only", func(t *testing.T) {
		s := base()
		out := s.WithFallbackStep(config.FallbackStep{InstanceType: "ecs.c9i.xlarge"})
		require.Equal(t, "ecs.c9i.xlarge", out.BootstrapParams.Flavor)
		require.Equal(t, "vsw-1", out.VSwitchID)
		require.Equal(t, "cn-hangzhou-h", out.ZoneID)
		require.Equal(t, "SpotWithPriceLimit", out.SpotStrategy)
		require.Equal(t, float32(0.5), *out.SpotPriceLimit)
		require.Equal(t, "garm-abc", out.BootstrapParams.Name)
		require.Equal(t, int32(1), out.IPv6AddressCount)
		require.Equal(t, "ecs.g7.large", s.BootstrapParams.Flavor)
	})

	t.Run("vswitch clears zone", func(t *testing.T) {
		out := base().WithFallbackStep(config.FallbackStep{VSwitchID: "vsw-2"})
		require.Equal(t, "vsw-2", out.VSwitchID)
		require.Equal(t, "", out.ZoneID)
		require.Equal(t, "ecs.g7.large", out.BootstrapParams.Flavor)
	})

	t.Run("NoSpot clears spot options", func(t *testing.T) {
		out := base().WithFallbackStep(config.FallbackStep{SpotStrategy: "NoSpot"})
		require.Equal(t, "NoSpot", out.SpotStrategy)
		require.Nil(t, out.SpotPriceLimit)
		require.Nil(t, out.SpotDuration)
		require.Equal(t, "", out.SpotInterruptionBehavior)
	})

	t.Run("SpotAsPriceGo keeps protection but drops price limit", func(t *testing.T) {
		out := base().WithFallbackStep(config.FallbackStep{SpotStrategy: "SpotAsPriceGo"})
		require.Equal(t, "SpotAsPriceGo", out.SpotStrategy)
		require.Nil(t, out.SpotPriceLimit)
		require.Equal(t, int32(1), *out.SpotDuration)
		require.Equal(t, "Stop", out.SpotInterruptionBehavior)
	})

	t.Run("original spec is untouched", func(t *testing.T) {
		s := base()
		s.WithFallbackStep(config.FallbackStep{InstanceType: "other", SpotStrategy: "NoSpot", VSwitchID: "vsw-2"})
		require.Equal(t, "ecs.g7.large", s.BootstrapParams.Flavor)
		require.Equal(t, "SpotWithPriceLimit", s.SpotStrategy)
		require.Equal(t, "vsw-1", s.VSwitchID)
		require.Equal(t, "cn-hangzhou-h", s.ZoneID)
		require.NotNil(t, s.SpotPriceLimit)
	})
}
