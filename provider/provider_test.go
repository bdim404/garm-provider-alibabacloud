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
package provider

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	ecs "github.com/alibabacloud-go/ecs-20140526/v7/client"
	"github.com/alibabacloud-go/tea/dara"
	"github.com/alibabacloud-go/tea/tea"
	"github.com/cloudbase/garm-provider-common/params"
	"github.com/stretchr/testify/require"

	"github.com/bdim404/garm-provider-alibabacloud/config"
	"github.com/bdim404/garm-provider-alibabacloud/internal/client"
	"github.com/bdim404/garm-provider-alibabacloud/internal/spec"
)

func testConfig() *config.Config {
	return &config.Config{
		Credentials: config.Credentials{
			CredentialType: config.CredentialTypeAccessKey,
			AccessKey:      config.AccessKeyCredentials{AccessKeyID: "id", AccessKeySecret: "secret"},
		},
		RegionID:         "cn-hangzhou",
		VSwitchID:        "vsw-config",
		SecurityGroupIDs: []string{"sg-config"},
	}
}

func newProvider(fake *client.FakeECS) *AlibabaCloudProvider {
	return NewWithClient("ctrl", client.NewWithAPI(testConfig(), fake))
}

func stubTools(t *testing.T) {
	orig := spec.DefaultToolFetch
	s := "x"
	spec.DefaultToolFetch = func(params.OSType, params.OSArch, []params.RunnerApplicationDownload) (params.RunnerApplicationDownload, error) {
		return params.RunnerApplicationDownload{OS: &s, Architecture: &s, DownloadURL: &s, Filename: &s}, nil
	}
	t.Cleanup(func() { spec.DefaultToolFetch = orig })
}

func byID(instances map[string]*client.Instance) func(*ecs.DescribeInstancesRequest) (*ecs.DescribeInstancesResponse, error) {
	return func(r *ecs.DescribeInstancesRequest) (*ecs.DescribeInstancesResponse, error) {
		if r.InstanceIds != nil {
			var ids []string
			_ = json.Unmarshal([]byte(*r.InstanceIds), &ids)
			if inst, ok := instances[ids[0]]; ok {
				return client.DescribeResponse("", inst), nil
			}
			return client.DescribeResponse(""), nil
		}
		for _, tg := range r.Tag {
			if *tg.Key == spec.TagName {
				for _, inst := range instances {
					if *inst.InstanceName == *tg.Value {
						return client.DescribeResponse("", inst), nil
					}
				}
				return client.DescribeResponse(""), nil
			}
		}
		var all []*client.Instance
		for _, inst := range instances {
			all = append(all, inst)
		}
		return client.DescribeResponse("", all...), nil
	}
}

func TestNewAlibabaCloudProvider(t *testing.T) {
	path := filepath.Join(t.TempDir(), "c.toml")
	require.NoError(t, os.WriteFile(path, []byte(`
region_id = "cn-hangzhou"
vswitch_id = "vsw-a"
security_group_ids = ["sg-a"]
[credentials]
credential_type = "access_key"
[credentials.access_key]
access_key_id = "id"
access_key_secret = "secret"
`), 0o600))
	p, err := NewAlibabaCloudProvider(path, "ctrl")
	require.NoError(t, err)
	require.Equal(t, "ctrl", p.controllerID)

	_, err = NewAlibabaCloudProvider(filepath.Join(t.TempDir(), "missing.toml"), "ctrl")
	require.Error(t, err)
}

func TestCreateInstance(t *testing.T) {
	stubTools(t)
	fake := &client.FakeECS{RunFn: func(*ecs.RunInstancesRequest) (*ecs.RunInstancesResponse, error) {
		return &ecs.RunInstancesResponse{Body: &ecs.RunInstancesResponseBody{
			InstanceIdSets: &ecs.RunInstancesResponseBodyInstanceIdSets{InstanceIdSet: []*string{dara.String("i-new")}},
		}}, nil
	}}
	p := newProvider(fake)
	out, err := p.CreateInstance(context.Background(), params.BootstrapInstance{
		Name:          "garm-1",
		PoolID:        "pool",
		OSType:        params.Linux,
		OSArch:        params.Amd64,
		Flavor:        "ecs.g7.large",
		Image:         "ubuntu.vhd",
		RepoURL:       "https://github.com/o/r",
		CallbackURL:   "https://garm/cb",
		MetadataURL:   "https://garm/md",
		InstanceToken: "t",
	})
	require.NoError(t, err)
	require.Equal(t, params.ProviderInstance{
		ProviderID: "i-new",
		Name:       "garm-1",
		OSType:     params.Linux,
		OSArch:     params.Amd64,
		Status:     params.InstanceRunning,
	}, out)
}

func TestCreateInstanceFallback(t *testing.T) {
	stubTools(t)
	cfg := testConfig()
	cfg.Fallback = []config.Fallback{{
		Flavor: "ecs.g7.large",
		Steps:  []config.FallbackStep{{InstanceType: "ecs.c9i.xlarge", SpotStrategy: "NoSpot", VSwitchID: "vsw-fallback"}},
	}}
	fake := &client.FakeECS{RunFn: func(r *ecs.RunInstancesRequest) (*ecs.RunInstancesResponse, error) {
		if *r.InstanceType == "ecs.g7.large" {
			return nil, tea.NewSDKError(map[string]interface{}{"code": "OperationDenied.NoStock"})
		}
		return client.RunResponse("i-fallback"), nil
	}}
	p := NewWithClient("ctrl", client.NewWithAPI(cfg, fake))
	out, err := p.CreateInstance(context.Background(), params.BootstrapInstance{
		Name:          "garm-1",
		PoolID:        "pool",
		OSType:        params.Linux,
		OSArch:        params.Amd64,
		Flavor:        "ecs.g7.large",
		Image:         "ubuntu.vhd",
		RepoURL:       "https://github.com/o/r",
		CallbackURL:   "https://garm/cb",
		MetadataURL:   "https://garm/md",
		InstanceToken: "t",
	})
	require.NoError(t, err)
	require.Equal(t, params.ProviderInstance{
		ProviderID: "i-fallback",
		Name:       "garm-1",
		OSType:     params.Linux,
		OSArch:     params.Amd64,
		Status:     params.InstanceRunning,
	}, out)
	require.Len(t, fake.RunCalls, 2)
	require.Equal(t, "ecs.c9i.xlarge", *fake.RunCalls[1].InstanceType)
	require.Equal(t, "NoSpot", *fake.RunCalls[1].SpotStrategy)
	require.Equal(t, "vsw-fallback", *fake.RunCalls[1].VSwitchId)
	require.Equal(t, "garm-1-f1", *fake.RunCalls[1].ClientToken)
	require.Equal(t, "garm-1", *fake.RunCalls[0].ClientToken)
}

func TestCreateInstanceIPv6(t *testing.T) {
	stubTools(t)
	cfg := testConfig()
	cfg.IPv6AddressCount = 1
	fake := &client.FakeECS{RunFn: func(*ecs.RunInstancesRequest) (*ecs.RunInstancesResponse, error) {
		return client.RunResponse("i-new"), nil
	}}
	p := NewWithClient("ctrl", client.NewWithAPI(cfg, fake))
	_, err := p.CreateInstance(context.Background(), params.BootstrapInstance{
		Name:          "garm-1",
		PoolID:        "pool",
		OSType:        params.Linux,
		OSArch:        params.Amd64,
		Flavor:        "ecs.g7.large",
		Image:         "ubuntu.vhd",
		RepoURL:       "https://github.com/o/r",
		CallbackURL:   "https://garm/cb",
		MetadataURL:   "https://garm/md",
		InstanceToken: "t",
		ExtraSpecs:    json.RawMessage(`{"ipv6_address_count":2}`),
	})
	require.NoError(t, err)
	require.Equal(t, int32(2), *fake.RunCalls[0].Ipv6AddressCount)
}

func TestCreateInstanceBadSpec(t *testing.T) {
	stubTools(t)
	_, err := newProvider(&client.FakeECS{}).CreateInstance(context.Background(), params.BootstrapInstance{Name: "garm-1"})
	require.ErrorContains(t, err, "failed to get runner spec")
}

func TestDeleteInstance(t *testing.T) {
	fake := &client.FakeECS{DescribeFn: byID(map[string]*client.Instance{
		"i-1": client.FakeInstance("i-1", "garm-1", "Running", nil),
	})}
	p := newProvider(fake)

	require.NoError(t, p.DeleteInstance(context.Background(), "i-1"))
	require.NoError(t, p.DeleteInstance(context.Background(), "garm-1"))
	require.Len(t, fake.DeleteCalls, 2)
	require.Equal(t, "i-1", *fake.DeleteCalls[1].InstanceId)

	require.NoError(t, p.DeleteInstance(context.Background(), "garm-missing"))
	require.Len(t, fake.DeleteCalls, 2)
}

func TestGetInstance(t *testing.T) {
	fake := &client.FakeECS{DescribeFn: byID(map[string]*client.Instance{
		"i-1": client.FakeInstance("i-1", "garm-1", "Stopped", map[string]string{"Name": "garm-1", "OSType": "linux"}),
	})}
	out, err := newProvider(fake).GetInstance(context.Background(), "i-1")
	require.NoError(t, err)
	require.Equal(t, "i-1", out.ProviderID)
	require.Equal(t, params.InstanceStopped, out.Status)
	require.Equal(t, params.Linux, out.OSType)

	_, err = newProvider(fake).GetInstance(context.Background(), "i-404")
	require.Error(t, err)
}

func TestListInstances(t *testing.T) {
	fake := &client.FakeECS{DescribeFn: func(*ecs.DescribeInstancesRequest) (*ecs.DescribeInstancesResponse, error) {
		return client.DescribeResponse("",
			client.FakeInstance("i-1", "a", "Running", nil),
			client.FakeInstance("i-2", "b", "Stopped", nil),
		), nil
	}}
	out, err := newProvider(fake).ListInstances(context.Background(), "pool")
	require.NoError(t, err)
	require.Len(t, out, 2)
	require.Equal(t, "i-2", out[1].ProviderID)
}

func TestListInstancesEmpty(t *testing.T) {
	out, err := newProvider(&client.FakeECS{}).ListInstances(context.Background(), "pool")
	require.NoError(t, err)
	require.NotNil(t, out)
	b, _ := json.Marshal(out)
	require.Equal(t, "[]", string(b))
}

func TestRemoveAllInstances(t *testing.T) {
	fake := &client.FakeECS{
		DescribeFn: func(*ecs.DescribeInstancesRequest) (*ecs.DescribeInstancesResponse, error) {
			return client.DescribeResponse("",
				client.FakeInstance("i-1", "a", "Running", nil),
				client.FakeInstance("i-2", "b", "Running", nil),
			), nil
		},
		DeleteFn: func(r *ecs.DeleteInstanceRequest) (*ecs.DeleteInstanceResponse, error) {
			if *r.InstanceId == "i-2" {
				return nil, tea.NewSDKError(map[string]interface{}{"code": "Boom"})
			}
			return &ecs.DeleteInstanceResponse{}, nil
		},
	}
	err := newProvider(fake).RemoveAllInstances(context.Background())
	require.ErrorContains(t, err, "Boom")
	require.Len(t, fake.DeleteCalls, 2)
	for _, tg := range fake.DescribeCalls[0].Tag {
		require.Equal(t, spec.TagControllerID, *tg.Key)
		require.Equal(t, "ctrl", *tg.Value)
	}
}

func TestStartStop(t *testing.T) {
	instances := map[string]*client.Instance{
		"i-run":      client.FakeInstance("i-run", "run", "Running", nil),
		"i-stopped":  client.FakeInstance("i-stopped", "stopped", "Stopped", nil),
		"i-stopping": client.FakeInstance("i-stopping", "stopping", "Stopping", nil),
	}
	fake := &client.FakeECS{DescribeFn: byID(instances)}
	p := newProvider(fake)
	ctx := context.Background()

	require.NoError(t, p.Start(ctx, "i-run"))
	require.Empty(t, fake.StartCalls)
	require.NoError(t, p.Start(ctx, "i-stopped"))
	require.Len(t, fake.StartCalls, 1)
	require.ErrorContains(t, p.Start(ctx, "i-stopping"), "cannot be started")

	require.NoError(t, p.Stop(ctx, "i-stopped", true))
	require.NoError(t, p.Stop(ctx, "i-stopping", true))
	require.Empty(t, fake.StopCalls)
	require.NoError(t, p.Stop(ctx, "i-run", false))
	require.Len(t, fake.StopCalls, 1)
	require.False(t, *fake.StopCalls[0].ForceStop)

	require.Error(t, p.Start(ctx, "i-missing"))
	require.Error(t, p.Stop(ctx, "i-missing", true))
}

func TestValidatePoolInfo(t *testing.T) {
	fake := &client.FakeECS{DescribeImagesFn: func(r *ecs.DescribeImagesRequest) (*ecs.DescribeImagesResponse, error) {
		if *r.ImageId == "good.vhd" {
			return &ecs.DescribeImagesResponse{Body: &ecs.DescribeImagesResponseBody{
				Images: &ecs.DescribeImagesResponseBodyImages{Image: []*ecs.DescribeImagesResponseBodyImagesImage{{ImageId: dara.String("good.vhd")}}},
			}}, nil
		}
		return &ecs.DescribeImagesResponse{Body: &ecs.DescribeImagesResponseBody{}}, nil
	}}
	p := newProvider(fake)
	ctx := context.Background()

	require.NoError(t, p.ValidatePoolInfo(ctx, "", "", "", ""))
	require.NoError(t, p.ValidatePoolInfo(ctx, "good.vhd", "ecs.g7.large", "", `{"system_disk_size":40}`))
	require.NoError(t, p.ValidatePoolInfo(ctx, "acs:ubuntu_24_04_x64", "", "", ""))
	require.ErrorContains(t, p.ValidatePoolInfo(ctx, "bad.vhd", "", "", ""), "not found")
	require.ErrorContains(t, p.ValidatePoolInfo(ctx, "", "", "", `{"bogus":1}`), "schema validation failed")
	require.ErrorContains(t, p.ValidatePoolInfo(ctx, "", "", "", `{"spot_strategy":"SpotWithPriceLimit"}`), "requires spot_price_limit")
	require.Len(t, fake.ImageCalls, 2)
}

func TestSchemasAndVersions(t *testing.T) {
	p := newProvider(&client.FakeECS{})
	ctx := context.Background()
	require.Equal(t, Version, p.GetVersion(ctx))
	require.Equal(t, []string{"v0.1.0", "v0.1.1"}, p.GetSupportedInterfaceVersions(ctx))

	cs, err := p.GetConfigJSONSchema(ctx)
	require.NoError(t, err)
	require.True(t, json.Valid([]byte(cs)))

	es, err := p.GetExtraSpecsJSONSchema(ctx)
	require.NoError(t, err)
	require.True(t, json.Valid([]byte(es)))
}
