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
package client

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"testing"

	ecs "github.com/alibabacloud-go/ecs-20140526/v7/client"
	"github.com/alibabacloud-go/tea/dara"
	"github.com/alibabacloud-go/tea/tea"
	garmErrors "github.com/cloudbase/garm-provider-common/errors"
	"github.com/cloudbase/garm-provider-common/params"
	"github.com/stretchr/testify/require"

	"github.com/bdim404/garm-provider-alibabacloud/config"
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

func sdkErr(code string) error {
	return tea.NewSDKError(map[string]interface{}{"code": code, "message": code})
}

func testSpec() *spec.RunnerSpec {
	s := "x"
	return &spec.RunnerSpec{
		RegionID:                   "cn-hangzhou",
		ZoneID:                     "cn-hangzhou-h",
		VSwitchID:                  "vsw-1",
		SecurityGroupIDs:           []string{"sg-1", "sg-2"},
		ResourceGroupID:            "rg-1",
		KeyPairName:                "kp",
		RAMRoleName:                "role",
		SystemDiskCategory:         "cloud_essd",
		SystemDiskSize:             40,
		SystemDiskPerformanceLevel: "PL0",
		InternetMaxBandwidthOut:    10,
		InternetChargeType:         "PayByTraffic",
		SpotStrategy:               "SpotAsPriceGo",
		Tags:                       map[string]string{"team": "ci"},
		ControllerID:               "ctrl",
		Tools: params.RunnerApplicationDownload{
			OS: &s, Architecture: &s, DownloadURL: &s, Filename: &s,
		},
		BootstrapParams: params.BootstrapInstance{
			Name:          "garm-abc",
			PoolID:        "pool",
			OSType:        params.Linux,
			OSArch:        params.Amd64,
			Flavor:        "ecs.g7.large",
			Image:         "ubuntu.vhd",
			RepoURL:       "https://github.com/o/r",
			CallbackURL:   "https://garm/cb",
			MetadataURL:   "https://garm/md",
			InstanceToken: "t",
		},
	}
}

func TestNew(t *testing.T) {
	c, err := New(testConfig())
	require.NoError(t, err)
	require.NotNil(t, c.api)
}

func TestCreateRunningInstance(t *testing.T) {
	fake := &FakeECS{
		RunFn: func(r *ecs.RunInstancesRequest) (*ecs.RunInstancesResponse, error) {
			return &ecs.RunInstancesResponse{Body: &ecs.RunInstancesResponseBody{
				InstanceIdSets: &ecs.RunInstancesResponseBodyInstanceIdSets{InstanceIdSet: []*string{dara.String("i-new")}},
			}}, nil
		},
	}
	c := NewWithAPI(testConfig(), fake)
	id, err := c.CreateRunningInstance(context.Background(), testSpec())
	require.NoError(t, err)
	require.Equal(t, "i-new", id)
	require.Len(t, fake.RunCalls, 1)

	r := fake.RunCalls[0]
	require.Equal(t, "cn-hangzhou", *r.RegionId)
	require.Equal(t, "cn-hangzhou-h", *r.ZoneId)
	require.Equal(t, "ecs.g7.large", *r.InstanceType)
	require.Equal(t, "ubuntu.vhd", *r.ImageId)
	require.Nil(t, r.ImageFamily)
	require.Equal(t, "garm-abc", *r.InstanceName)
	require.Equal(t, "garm-abc", *r.HostName)
	require.Equal(t, "garm-abc", *r.ClientToken)
	require.Equal(t, "PostPaid", *r.InstanceChargeType)
	require.Equal(t, "vsw-1", *r.VSwitchId)
	require.Equal(t, []string{"sg-1", "sg-2"}, dara.StringSliceValue(r.SecurityGroupIds))
	require.Equal(t, "rg-1", *r.ResourceGroupId)
	require.Equal(t, "kp", *r.KeyPairName)
	require.Equal(t, "role", *r.RamRoleName)
	require.Equal(t, int32(10), *r.InternetMaxBandwidthOut)
	require.Equal(t, "PayByTraffic", *r.InternetChargeType)
	require.Equal(t, "SpotAsPriceGo", *r.SpotStrategy)
	require.Equal(t, int32(1), *r.SpotDuration)
	require.Equal(t, int32(1), *r.Amount)
	require.Equal(t, "cloud_essd", *r.SystemDisk.Category)
	require.Equal(t, "40", *r.SystemDisk.Size)
	require.Equal(t, "PL0", *r.SystemDisk.PerformanceLevel)

	_, err = base64.StdEncoding.DecodeString(*r.UserData)
	require.NoError(t, err)

	tags := map[string]string{}
	for _, tg := range r.Tag {
		tags[*tg.Key] = *tg.Value
	}
	require.Equal(t, map[string]string{
		"Name":               "garm-abc",
		"GARM_POOL_ID":       "pool",
		"GARM_CONTROLLER_ID": "ctrl",
		"OSType":             "linux",
		"OSArch":             "amd64",
		"team":               "ci",
	}, tags)
}

func TestCreateRunningInstanceMinimal(t *testing.T) {
	fake := &FakeECS{
		RunFn: func(r *ecs.RunInstancesRequest) (*ecs.RunInstancesResponse, error) {
			return &ecs.RunInstancesResponse{Body: &ecs.RunInstancesResponseBody{
				InstanceIdSets: &ecs.RunInstancesResponseBodyInstanceIdSets{InstanceIdSet: []*string{dara.String("i-new")}},
			}}, nil
		},
	}
	s := testSpec()
	s.ZoneID = ""
	s.SystemDiskCategory = ""
	s.SystemDiskSize = 0
	s.SystemDiskPerformanceLevel = ""
	s.InternetMaxBandwidthOut = 0
	s.SpotStrategy = ""
	s.KeyPairName = ""
	s.RAMRoleName = ""
	s.ResourceGroupID = ""
	s.BootstrapParams.Image = "acs:ubuntu_24_04_x64"

	_, err := NewWithAPI(testConfig(), fake).CreateRunningInstance(context.Background(), s)
	require.NoError(t, err)
	r := fake.RunCalls[0]
	require.Nil(t, r.ImageId)
	require.Equal(t, "acs:ubuntu_24_04_x64", *r.ImageFamily)
	require.Nil(t, r.ZoneId)
	require.Nil(t, r.SystemDisk)
	require.Nil(t, r.InternetMaxBandwidthOut)
	require.Nil(t, r.InternetChargeType)
	require.Nil(t, r.SpotStrategy)
	require.Nil(t, r.SpotDuration)
	require.Nil(t, r.SpotInterruptionBehavior)
	require.Nil(t, r.KeyPairName)
	require.Nil(t, r.RamRoleName)
	require.Nil(t, r.ResourceGroupId)
}

func TestCreateRunningInstanceSpotOptions(t *testing.T) {
	newFake := func() *FakeECS {
		return &FakeECS{
			RunFn: func(r *ecs.RunInstancesRequest) (*ecs.RunInstancesResponse, error) {
				return &ecs.RunInstancesResponse{Body: &ecs.RunInstancesResponseBody{
					InstanceIdSets: &ecs.RunInstancesResponseBodyInstanceIdSets{InstanceIdSet: []*string{dara.String("i-new")}},
				}}, nil
			},
		}
	}

	t.Run("explicit duration and behaviour", func(t *testing.T) {
		fake := newFake()
		s := testSpec()
		s.SpotDuration = dara.Int32(0)
		s.SpotInterruptionBehavior = "Stop"
		_, err := NewWithAPI(testConfig(), fake).CreateRunningInstance(context.Background(), s)
		require.NoError(t, err)
		r := fake.RunCalls[0]
		require.Equal(t, int32(0), *r.SpotDuration)
		require.Equal(t, "Stop", *r.SpotInterruptionBehavior)
	})

	t.Run("unprotected when duration is zero", func(t *testing.T) {
		fake := newFake()
		s := testSpec()
		s.SpotDuration = dara.Int32(0)
		_, err := NewWithAPI(testConfig(), fake).CreateRunningInstance(context.Background(), s)
		require.NoError(t, err)
		require.Equal(t, int32(0), *fake.RunCalls[0].SpotDuration)
	})

	t.Run("NoSpot sends no protection fields", func(t *testing.T) {
		fake := newFake()
		s := testSpec()
		s.SpotStrategy = "NoSpot"
		s.SpotDuration = dara.Int32(1)
		s.SpotInterruptionBehavior = "Stop"
		_, err := NewWithAPI(testConfig(), fake).CreateRunningInstance(context.Background(), s)
		require.NoError(t, err)
		r := fake.RunCalls[0]
		require.Equal(t, "NoSpot", *r.SpotStrategy)
		require.Nil(t, r.SpotDuration)
		require.Nil(t, r.SpotInterruptionBehavior)
	})
}

func TestCreateRunningInstanceErrors(t *testing.T) {
	c := NewWithAPI(testConfig(), &FakeECS{})
	_, err := c.CreateRunningInstance(context.Background(), nil)
	require.ErrorContains(t, err, "nil runner spec")

	_, err = c.CreateRunningInstance(context.Background(), testSpec())
	require.ErrorContains(t, err, "empty response")

	c = NewWithAPI(testConfig(), &FakeECS{RunFn: func(*ecs.RunInstancesRequest) (*ecs.RunInstancesResponse, error) {
		return nil, sdkErr("InvalidInstanceType.NotSupported")
	}})
	_, err = c.CreateRunningInstance(context.Background(), testSpec())
	require.ErrorContains(t, err, "InvalidInstanceType.NotSupported")
}

func TestDescribePagination(t *testing.T) {
	fake := &FakeECS{DescribeFn: func(r *ecs.DescribeInstancesRequest) (*ecs.DescribeInstancesResponse, error) {
		if r.NextToken == nil {
			return DescribeResponse("page2", FakeInstance("i-1", "a", "Running", nil)), nil
		}
		return DescribeResponse("", FakeInstance("i-2", "b", "Running", nil)), nil
	}}
	c := NewWithAPI(testConfig(), fake)
	out, err := c.ListPoolInstances(context.Background(), "ctrl", "pool")
	require.NoError(t, err)
	require.Len(t, out, 2)
	require.Len(t, fake.DescribeCalls, 2)
	require.Equal(t, "page2", *fake.DescribeCalls[1].NextToken)
	require.Equal(t, int32(100), *fake.DescribeCalls[0].MaxResults)
	require.Equal(t, "cn-hangzhou", *fake.DescribeCalls[0].RegionId)

	tags := map[string]string{}
	for _, tg := range fake.DescribeCalls[0].Tag {
		tags[*tg.Key] = *tg.Value
	}
	require.Equal(t, map[string]string{"GARM_CONTROLLER_ID": "ctrl", "GARM_POOL_ID": "pool"}, tags)
}

func TestGetInstance(t *testing.T) {
	fake := &FakeECS{DescribeFn: func(r *ecs.DescribeInstancesRequest) (*ecs.DescribeInstancesResponse, error) {
		if *r.InstanceIds == `["i-1"]` {
			return DescribeResponse("", FakeInstance("i-1", "a", "Running", nil)), nil
		}
		return DescribeResponse(""), nil
	}}
	c := NewWithAPI(testConfig(), fake)
	inst, err := c.GetInstance(context.Background(), "i-1")
	require.NoError(t, err)
	require.Equal(t, "i-1", *inst.InstanceId)

	_, err = c.GetInstance(context.Background(), "i-2")
	require.ErrorIs(t, err, garmErrors.ErrNotFound)
}

func TestFindOneInstance(t *testing.T) {
	fake := &FakeECS{DescribeFn: func(r *ecs.DescribeInstancesRequest) (*ecs.DescribeInstancesResponse, error) {
		if r.InstanceIds != nil {
			return DescribeResponse(""), nil
		}
		for _, tg := range r.Tag {
			if *tg.Key == spec.TagName {
				switch *tg.Value {
				case "one", "i-looks-like-id":
					return DescribeResponse("", FakeInstance("i-1", *tg.Value, "Running", nil)), nil
				case "two":
					return DescribeResponse("", FakeInstance("i-1", "two", "Running", nil), FakeInstance("i-2", "two", "Running", nil)), nil
				}
			}
		}
		return DescribeResponse(""), nil
	}}
	c := NewWithAPI(testConfig(), fake)

	inst, err := c.FindOneInstance(context.Background(), "ctrl", "one")
	require.NoError(t, err)
	require.Equal(t, "i-1", *inst.InstanceId)

	inst, err = c.FindOneInstance(context.Background(), "ctrl", "i-looks-like-id")
	require.NoError(t, err)
	require.Equal(t, "i-1", *inst.InstanceId)

	_, err = c.FindOneInstance(context.Background(), "ctrl", "two")
	require.ErrorContains(t, err, "more than one")

	_, err = c.FindOneInstance(context.Background(), "ctrl", "none")
	require.ErrorIs(t, err, garmErrors.ErrNotFound)
}

func TestFindOneInstanceAPIError(t *testing.T) {
	c := NewWithAPI(testConfig(), &FakeECS{DescribeFn: func(*ecs.DescribeInstancesRequest) (*ecs.DescribeInstancesResponse, error) {
		return nil, sdkErr("Throttling")
	}})
	_, err := c.FindOneInstance(context.Background(), "ctrl", "i-1")
	require.ErrorContains(t, err, "Throttling")
	require.False(t, errors.Is(err, garmErrors.ErrNotFound))
}

func TestListControllerInstancesRequiresID(t *testing.T) {
	_, err := NewWithAPI(testConfig(), &FakeECS{}).ListControllerInstances(context.Background(), "")
	require.ErrorContains(t, err, "missing controller ID")
}

func TestDeleteInstance(t *testing.T) {
	fake := &FakeECS{}
	c := NewWithAPI(testConfig(), fake)
	require.NoError(t, c.DeleteInstance(context.Background(), "i-1"))
	require.True(t, *fake.DeleteCalls[0].Force)
	require.True(t, *fake.DeleteCalls[0].ForceStop)

	fake.DeleteFn = func(*ecs.DeleteInstanceRequest) (*ecs.DeleteInstanceResponse, error) {
		return nil, sdkErr("InvalidInstanceId.NotFound")
	}
	require.NoError(t, c.DeleteInstance(context.Background(), "i-1"))

	fake.DeleteFn = func(*ecs.DeleteInstanceRequest) (*ecs.DeleteInstanceResponse, error) {
		return nil, sdkErr("IncorrectInstanceStatus.Initializing")
	}
	require.ErrorContains(t, c.DeleteInstance(context.Background(), "i-1"), "IncorrectInstanceStatus.Initializing")
}

func TestStartStop(t *testing.T) {
	fake := &FakeECS{}
	c := NewWithAPI(testConfig(), fake)
	require.NoError(t, c.StartInstance(context.Background(), "i-1"))
	require.Equal(t, "i-1", *fake.StartCalls[0].InstanceId)
	require.NoError(t, c.StopInstance(context.Background(), "i-1", true))
	require.True(t, *fake.StopCalls[0].ForceStop)
}

func TestCheckImage(t *testing.T) {
	fake := &FakeECS{DescribeImagesFn: func(r *ecs.DescribeImagesRequest) (*ecs.DescribeImagesResponse, error) {
		if *r.ImageId == "good" {
			return &ecs.DescribeImagesResponse{Body: &ecs.DescribeImagesResponseBody{
				Images: &ecs.DescribeImagesResponseBodyImages{Image: []*ecs.DescribeImagesResponseBodyImagesImage{{ImageId: dara.String("good")}}},
			}}, nil
		}
		return &ecs.DescribeImagesResponse{Body: &ecs.DescribeImagesResponseBody{}}, nil
	}}
	c := NewWithAPI(testConfig(), fake)
	require.NoError(t, c.CheckImage(context.Background(), "good"))
	require.ErrorContains(t, c.CheckImage(context.Background(), "bad"), "not found")
}

func TestIsCapacityError(t *testing.T) {
	for _, code := range []string{
		"OperationDenied.NoStock",
		"Zone.NotOnSale",
		"InvalidInstanceType.ZoneNotSupported",
		"InstanceType.Offline",
	} {
		t.Run(code, func(t *testing.T) {
			require.True(t, IsCapacityError(sdkErr(code)))
			require.True(t, IsCapacityError(dara.NewSDKError(map[string]interface{}{"code": code})))
			require.True(t, IsCapacityError(fmt.Errorf("RunInstances: %w", sdkErr(code))))
		})
	}
	require.False(t, IsCapacityError(sdkErr("Throttling")))
	require.False(t, IsCapacityError(sdkErr("InvalidInstanceType.NotSupported")))
	require.False(t, IsCapacityError(sdkErr("OperationDenied")))
	require.False(t, IsCapacityError(errors.New("plain")))
	require.False(t, IsCapacityError(nil))
}

func fallbackConfig(steps ...config.FallbackStep) *config.Config {
	cfg := testConfig()
	cfg.Fallback = []config.Fallback{{Flavor: "ecs.g7.large", Steps: steps}}
	return cfg
}

func TestCreateRunningInstanceFallback(t *testing.T) {
	cfg := fallbackConfig(config.FallbackStep{
		InstanceType: "ecs.c9i.xlarge",
		SpotStrategy: "SpotAsPriceGo",
		VSwitchID:    "vsw-2",
	})
	fake := &FakeECS{RunFn: func(r *ecs.RunInstancesRequest) (*ecs.RunInstancesResponse, error) {
		if *r.InstanceType == "ecs.g7.large" {
			return nil, sdkErr("OperationDenied.NoStock")
		}
		return RunResponse("i-fallback"), nil
	}}
	id, err := NewWithAPI(cfg, fake).CreateRunningInstance(context.Background(), testSpec())
	require.NoError(t, err)
	require.Equal(t, "i-fallback", id)
	require.Len(t, fake.RunCalls, 2)

	first := fake.RunCalls[0]
	require.Equal(t, "ecs.g7.large", *first.InstanceType)
	require.Equal(t, "garm-abc", *first.ClientToken)
	require.Equal(t, "vsw-1", *first.VSwitchId)
	require.Equal(t, "cn-hangzhou-h", *first.ZoneId)
	require.Equal(t, "SpotAsPriceGo", *first.SpotStrategy)
	require.Equal(t, int32(1), *first.SpotDuration)

	second := fake.RunCalls[1]
	require.Equal(t, "ecs.c9i.xlarge", *second.InstanceType)
	require.Equal(t, "SpotAsPriceGo", *second.SpotStrategy)
	require.Equal(t, "vsw-2", *second.VSwitchId)
	require.Nil(t, second.ZoneId)
	require.Equal(t, "garm-abc-f1", *second.ClientToken)
	require.Equal(t, "garm-abc", *second.InstanceName)
	require.Equal(t, first.Tag, second.Tag)
	require.Equal(t, int32(1), *second.SpotDuration)
}

func TestCreateRunningInstanceFallbackNonCapacityError(t *testing.T) {
	cfg := fallbackConfig(config.FallbackStep{InstanceType: "ecs.c9i.xlarge"})
	fake := &FakeECS{RunFn: func(*ecs.RunInstancesRequest) (*ecs.RunInstancesResponse, error) {
		return nil, sdkErr("Throttling")
	}}
	_, err := NewWithAPI(cfg, fake).CreateRunningInstance(context.Background(), testSpec())
	require.ErrorContains(t, err, "Throttling")
	require.Len(t, fake.RunCalls, 1)
}

func TestCreateRunningInstanceFallbackAllCapacity(t *testing.T) {
	cfg := fallbackConfig(
		config.FallbackStep{InstanceType: "ecs.c9i.xlarge", VSwitchID: "vsw-2"},
		config.FallbackStep{InstanceType: "ecs.c8i.xlarge", SpotStrategy: "NoSpot", VSwitchID: "vsw-3"},
	)
	codes := []string{"OperationDenied.NoStock", "Zone.NotOnSale", "InstanceType.Offline"}
	fake := &FakeECS{RunFn: func(r *ecs.RunInstancesRequest) (*ecs.RunInstancesResponse, error) {
		switch *r.InstanceType {
		case "ecs.g7.large":
			return nil, sdkErr("OperationDenied.NoStock")
		case "ecs.c9i.xlarge":
			return nil, sdkErr("Zone.NotOnSale")
		default:
			return nil, sdkErr("InstanceType.Offline")
		}
	}}
	_, err := NewWithAPI(cfg, fake).CreateRunningInstance(context.Background(), testSpec())
	require.Error(t, err)
	require.Len(t, fake.RunCalls, 3)

	msg := err.Error()
	require.Contains(t, msg, "all 3 attempts ran out of capacity")
	require.Contains(t, msg, "attempt 1 (instance_type ecs.g7.large, spot_strategy SpotAsPriceGo, vswitch_id vsw-1)")
	require.Contains(t, msg, "attempt 2 (instance_type ecs.c9i.xlarge, spot_strategy SpotAsPriceGo, vswitch_id vsw-2)")
	require.Contains(t, msg, "attempt 3 (instance_type ecs.c8i.xlarge, spot_strategy NoSpot, vswitch_id vsw-3)")
	for _, code := range codes {
		require.ErrorContains(t, err, code)
	}
	require.Equal(t, "garm-abc", *fake.RunCalls[0].ClientToken)
	require.Equal(t, "garm-abc-f1", *fake.RunCalls[1].ClientToken)
	require.Equal(t, "garm-abc-f2", *fake.RunCalls[2].ClientToken)
}

func TestCreateRunningInstanceFallbackNoSpotStep(t *testing.T) {
	cfg := fallbackConfig(config.FallbackStep{SpotStrategy: "NoSpot"})
	s := testSpec()
	s.SpotStrategy = "SpotWithPriceLimit"
	s.SpotPriceLimit = dara.Float32(0.5)
	s.SpotDuration = dara.Int32(1)
	s.SpotInterruptionBehavior = "Stop"

	fake := &FakeECS{RunFn: func(r *ecs.RunInstancesRequest) (*ecs.RunInstancesResponse, error) {
		if *r.SpotStrategy != "NoSpot" {
			return nil, sdkErr("OperationDenied.NoStock")
		}
		return RunResponse("i-ondemand"), nil
	}}
	id, err := NewWithAPI(cfg, fake).CreateRunningInstance(context.Background(), s)
	require.NoError(t, err)
	require.Equal(t, "i-ondemand", id)
	require.Len(t, fake.RunCalls, 2)

	require.Equal(t, "SpotWithPriceLimit", *fake.RunCalls[0].SpotStrategy)
	require.Equal(t, float32(0.5), *fake.RunCalls[0].SpotPriceLimit)

	second := fake.RunCalls[1]
	require.Equal(t, "NoSpot", *second.SpotStrategy)
	require.Nil(t, second.SpotDuration)
	require.Nil(t, second.SpotInterruptionBehavior)
	require.Nil(t, second.SpotPriceLimit)
	require.Equal(t, "ecs.g7.large", *second.InstanceType)
	require.Equal(t, "vsw-1", *second.VSwitchId)
	require.Equal(t, "cn-hangzhou-h", *second.ZoneId)
}

func TestCreateRunningInstanceFallbackOtherFlavor(t *testing.T) {
	cfg := testConfig()
	cfg.Fallback = []config.Fallback{{
		Flavor: "ecs.c8y.xlarge",
		Steps:  []config.FallbackStep{{InstanceType: "ecs.c8y.large"}},
	}}
	fake := &FakeECS{RunFn: func(*ecs.RunInstancesRequest) (*ecs.RunInstancesResponse, error) {
		return nil, sdkErr("OperationDenied.NoStock")
	}}
	_, err := NewWithAPI(cfg, fake).CreateRunningInstance(context.Background(), testSpec())
	require.ErrorContains(t, err, "RunInstances: ")
	require.NotContains(t, err.Error(), "attempts ran out of capacity")
	require.Len(t, fake.RunCalls, 1)
	require.Equal(t, "garm-abc", *fake.RunCalls[0].ClientToken)
}

func TestCreateRunningInstanceFallbackClientTokenLength(t *testing.T) {
	cfg := fallbackConfig(
		config.FallbackStep{InstanceType: "ecs.c9i.xlarge"},
		config.FallbackStep{InstanceType: "ecs.c8i.xlarge"},
	)
	fake := &FakeECS{RunFn: func(*ecs.RunInstancesRequest) (*ecs.RunInstancesResponse, error) {
		return nil, sdkErr("OperationDenied.NoStock")
	}}
	s := testSpec()
	s.BootstrapParams.Name = strings.Repeat("n", 80)
	_, err := NewWithAPI(cfg, fake).CreateRunningInstance(context.Background(), s)
	require.Error(t, err)
	require.Len(t, fake.RunCalls, 3)
	require.Equal(t, strings.Repeat("n", 80), *fake.RunCalls[0].ClientToken)
	for i, want := range []string{"-f1", "-f2"} {
		token := *fake.RunCalls[i+1].ClientToken
		require.Len(t, token, 64)
		require.True(t, strings.HasSuffix(token, want))
		require.Equal(t, strings.Repeat("n", 80), *fake.RunCalls[i+1].InstanceName)
	}
}

func TestCreateRunningInstanceIPv6(t *testing.T) {
	newFake := func() *FakeECS {
		return &FakeECS{RunFn: func(*ecs.RunInstancesRequest) (*ecs.RunInstancesResponse, error) {
			return RunResponse("i-new"), nil
		}}
	}

	t.Run("count is sent", func(t *testing.T) {
		fake := newFake()
		s := testSpec()
		s.IPv6AddressCount = 2
		_, err := NewWithAPI(testConfig(), fake).CreateRunningInstance(context.Background(), s)
		require.NoError(t, err)
		require.Equal(t, int32(2), *fake.RunCalls[0].Ipv6AddressCount)
	})

	t.Run("zero sends nothing", func(t *testing.T) {
		fake := newFake()
		_, err := NewWithAPI(testConfig(), fake).CreateRunningInstance(context.Background(), testSpec())
		require.NoError(t, err)
		require.Nil(t, fake.RunCalls[0].Ipv6AddressCount)
	})
}

func TestErrorCode(t *testing.T) {
	require.Equal(t, "X", ErrorCode(sdkErr("X")))
	require.Equal(t, "Y", ErrorCode(dara.NewSDKError(map[string]interface{}{"code": "Y"})))
	require.Equal(t, "", ErrorCode(errors.New("plain")))
	require.True(t, IsNotFound(sdkErr("InvalidInstanceId.NotFound")))
	require.False(t, IsNotFound(sdkErr("Throttling")))
}
