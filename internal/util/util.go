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
	"fmt"

	ecs "github.com/alibabacloud-go/ecs-20140526/v7/client"
	"github.com/alibabacloud-go/tea/dara"
	"github.com/cloudbase/garm-provider-common/params"

	"github.com/bdim404/garm-provider-alibabacloud/internal/spec"
)

func InstanceStatus(status string) params.InstanceStatus {
	switch status {
	case "Pending", "Starting", "Running", "Stopping":
		return params.InstanceRunning
	case "Stopped":
		return params.InstanceStopped
	default:
		return params.InstanceStatusUnknown
	}
}

func ToProviderInstance(inst *ecs.DescribeInstancesResponseBodyInstancesInstance) (params.ProviderInstance, error) {
	if inst == nil || dara.StringValue(inst.InstanceId) == "" {
		return params.ProviderInstance{}, fmt.Errorf("instance ID is nil")
	}

	out := params.ProviderInstance{
		ProviderID: dara.StringValue(inst.InstanceId),
		Name:       dara.StringValue(inst.InstanceName),
		OSName:     dara.StringValue(inst.OSNameEn),
		Status:     InstanceStatus(dara.StringValue(inst.Status)),
	}

	if inst.Tags != nil {
		for _, t := range inst.Tags.Tag {
			if t == nil {
				continue
			}
			v := dara.StringValue(t.TagValue)
			switch dara.StringValue(t.TagKey) {
			case spec.TagName:
				out.Name = v
			case spec.TagOSType:
				out.OSType = params.OSType(v)
			case spec.TagOSArch:
				out.OSArch = params.OSArch(v)
			}
		}
	}

	if inst.VpcAttributes != nil && inst.VpcAttributes.PrivateIpAddress != nil {
		for _, ip := range inst.VpcAttributes.PrivateIpAddress.IpAddress {
			if addr := dara.StringValue(ip); addr != "" {
				out.Addresses = append(out.Addresses, params.Address{Address: addr, Type: params.PrivateAddress})
			}
		}
	}
	if inst.PublicIpAddress != nil {
		for _, ip := range inst.PublicIpAddress.IpAddress {
			if addr := dara.StringValue(ip); addr != "" {
				out.Addresses = append(out.Addresses, params.Address{Address: addr, Type: params.PublicAddress})
			}
		}
	}
	if inst.EipAddress != nil {
		if addr := dara.StringValue(inst.EipAddress.IpAddress); addr != "" {
			out.Addresses = append(out.Addresses, params.Address{Address: addr, Type: params.PublicAddress})
		}
	}
	if inst.NetworkInterfaces != nil {
		for _, ni := range inst.NetworkInterfaces.NetworkInterface {
			if ni == nil || ni.Ipv6Sets == nil {
				continue
			}
			for _, set := range ni.Ipv6Sets.Ipv6Set {
				if set == nil {
					continue
				}
				if addr := dara.StringValue(set.Ipv6Address); addr != "" {
					out.Addresses = append(out.Addresses, params.Address{Address: addr, Type: params.PublicAddress})
				}
			}
		}
	}

	return out, nil
}
