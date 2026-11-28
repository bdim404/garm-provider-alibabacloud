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
package util

import (
	"testing"

	ecs "github.com/alibabacloud-go/ecs-20140526/v7/client"
	"github.com/alibabacloud-go/tea/dara"
	"github.com/cloudbase/garm-provider-common/params"
	"github.com/stretchr/testify/require"
)

func TestInstanceStatus(t *testing.T) {
	require.Equal(t, params.InstanceRunning, InstanceStatus("Pending"))
	require.Equal(t, params.InstanceRunning, InstanceStatus("Starting"))
	require.Equal(t, params.InstanceRunning, InstanceStatus("Running"))
	require.Equal(t, params.InstanceRunning, InstanceStatus("Stopping"))
	require.Equal(t, params.InstanceStopped, InstanceStatus("Stopped"))
	require.Equal(t, params.InstanceStatusUnknown, InstanceStatus("Weird"))
}

func TestToProviderInstance(t *testing.T) {
	inst := &ecs.DescribeInstancesResponseBodyInstancesInstance{
		InstanceId:   dara.String("i-1"),
		InstanceName: dara.String("ecs-name"),
		OSNameEn:     dara.String("Ubuntu 24.04 64 bit"),
		Status:       dara.String("Running"),
		Tags: &ecs.DescribeInstancesResponseBodyInstancesInstanceTags{Tag: []*ecs.DescribeInstancesResponseBodyInstancesInstanceTagsTag{
			{TagKey: dara.String("Name"), TagValue: dara.String("garm-1")},
			{TagKey: dara.String("OSType"), TagValue: dara.String("linux")},
			{TagKey: dara.String("OSArch"), TagValue: dara.String("arm64")},
			nil,
		}},
		VpcAttributes: &ecs.DescribeInstancesResponseBodyInstancesInstanceVpcAttributes{
			PrivateIpAddress: &ecs.DescribeInstancesResponseBodyInstancesInstanceVpcAttributesPrivateIpAddress{IpAddress: []*string{dara.String("10.0.0.5")}},
		},
		PublicIpAddress: &ecs.DescribeInstancesResponseBodyInstancesInstancePublicIpAddress{IpAddress: []*string{dara.String("47.1.1.1")}},
		EipAddress:      &ecs.DescribeInstancesResponseBodyInstancesInstanceEipAddress{IpAddress: dara.String("")},
	}
	out, err := ToProviderInstance(inst)
	require.NoError(t, err)
	require.Equal(t, params.ProviderInstance{
		ProviderID: "i-1",
		Name:       "garm-1",
		OSType:     params.Linux,
		OSArch:     params.Arm64,
		OSName:     "Ubuntu 24.04 64 bit",
		Status:     params.InstanceRunning,
		Addresses: []params.Address{
			{Address: "10.0.0.5", Type: params.PrivateAddress},
			{Address: "47.1.1.1", Type: params.PublicAddress},
		},
	}, out)
}

func TestToProviderInstanceEIP(t *testing.T) {
	out, err := ToProviderInstance(&ecs.DescribeInstancesResponseBodyInstancesInstance{
		InstanceId: dara.String("i-1"),
		Status:     dara.String("Stopped"),
		EipAddress: &ecs.DescribeInstancesResponseBodyInstancesInstanceEipAddress{IpAddress: dara.String("8.8.8.8")},
	})
	require.NoError(t, err)
	require.Equal(t, params.InstanceStopped, out.Status)
	require.Equal(t, []params.Address{{Address: "8.8.8.8", Type: params.PublicAddress}}, out.Addresses)
}

func TestToProviderInstanceIPv6(t *testing.T) {
	inst := &ecs.DescribeInstancesResponseBodyInstancesInstance{
		InstanceId: dara.String("i-1"),
		Status:     dara.String("Running"),
		VpcAttributes: &ecs.DescribeInstancesResponseBodyInstancesInstanceVpcAttributes{
			PrivateIpAddress: &ecs.DescribeInstancesResponseBodyInstancesInstanceVpcAttributesPrivateIpAddress{IpAddress: []*string{dara.String("10.0.0.5")}},
		},
		NetworkInterfaces: &ecs.DescribeInstancesResponseBodyInstancesInstanceNetworkInterfaces{
			NetworkInterface: []*ecs.DescribeInstancesResponseBodyInstancesInstanceNetworkInterfacesNetworkInterface{
				{Ipv6Sets: &ecs.DescribeInstancesResponseBodyInstancesInstanceNetworkInterfacesNetworkInterfaceIpv6Sets{
					Ipv6Set: []*ecs.DescribeInstancesResponseBodyInstancesInstanceNetworkInterfacesNetworkInterfaceIpv6SetsIpv6Set{
						{Ipv6Address: dara.String("2408:4003::1")},
						{Ipv6Address: dara.String("")},
						nil,
					},
				}},
				{Ipv6Sets: &ecs.DescribeInstancesResponseBodyInstancesInstanceNetworkInterfacesNetworkInterfaceIpv6Sets{
					Ipv6Set: []*ecs.DescribeInstancesResponseBodyInstancesInstanceNetworkInterfacesNetworkInterfaceIpv6SetsIpv6Set{
						{Ipv6Address: dara.String("2408:4003::2")},
					},
				}},
				{},
				nil,
			},
		},
	}
	out, err := ToProviderInstance(inst)
	require.NoError(t, err)
	require.Equal(t, []params.Address{
		{Address: "10.0.0.5", Type: params.PrivateAddress},
		{Address: "2408:4003::1", Type: params.PublicAddress},
		{Address: "2408:4003::2", Type: params.PublicAddress},
	}, out.Addresses)
}

func TestToProviderInstanceNoIPv6(t *testing.T) {
	out, err := ToProviderInstance(&ecs.DescribeInstancesResponseBodyInstancesInstance{
		InstanceId: dara.String("i-1"),
		Status:     dara.String("Running"),
		NetworkInterfaces: &ecs.DescribeInstancesResponseBodyInstancesInstanceNetworkInterfaces{
			NetworkInterface: []*ecs.DescribeInstancesResponseBodyInstancesInstanceNetworkInterfacesNetworkInterface{{}},
		},
	})
	require.NoError(t, err)
	require.Empty(t, out.Addresses)
}

func TestToProviderInstanceNil(t *testing.T) {
	_, err := ToProviderInstance(nil)
	require.Error(t, err)
	_, err = ToProviderInstance(&ecs.DescribeInstancesResponseBodyInstancesInstance{})
	require.Error(t, err)
}
