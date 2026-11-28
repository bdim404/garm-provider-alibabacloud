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
	"sync"

	ecs "github.com/alibabacloud-go/ecs-20140526/v7/client"
	"github.com/alibabacloud-go/tea/dara"
)

type FakeECS struct {
	mu sync.Mutex

	RunFn            func(*ecs.RunInstancesRequest) (*ecs.RunInstancesResponse, error)
	DescribeFn       func(*ecs.DescribeInstancesRequest) (*ecs.DescribeInstancesResponse, error)
	DeleteFn         func(*ecs.DeleteInstanceRequest) (*ecs.DeleteInstanceResponse, error)
	StartFn          func(*ecs.StartInstanceRequest) (*ecs.StartInstanceResponse, error)
	StopFn           func(*ecs.StopInstanceRequest) (*ecs.StopInstanceResponse, error)
	DescribeImagesFn func(*ecs.DescribeImagesRequest) (*ecs.DescribeImagesResponse, error)

	RunCalls      []*ecs.RunInstancesRequest
	DescribeCalls []*ecs.DescribeInstancesRequest
	DeleteCalls   []*ecs.DeleteInstanceRequest
	StartCalls    []*ecs.StartInstanceRequest
	StopCalls     []*ecs.StopInstanceRequest
	ImageCalls    []*ecs.DescribeImagesRequest
}

var _ ECSAPI = &FakeECS{}

func (f *FakeECS) RunInstancesWithContext(_ context.Context, r *ecs.RunInstancesRequest, _ *dara.RuntimeOptions) (*ecs.RunInstancesResponse, error) {
	f.mu.Lock()
	f.RunCalls = append(f.RunCalls, r)
	f.mu.Unlock()
	if f.RunFn == nil {
		return &ecs.RunInstancesResponse{}, nil
	}
	return f.RunFn(r)
}

func (f *FakeECS) DescribeInstancesWithContext(_ context.Context, r *ecs.DescribeInstancesRequest, _ *dara.RuntimeOptions) (*ecs.DescribeInstancesResponse, error) {
	f.mu.Lock()
	f.DescribeCalls = append(f.DescribeCalls, r)
	f.mu.Unlock()
	if f.DescribeFn == nil {
		return &ecs.DescribeInstancesResponse{}, nil
	}
	return f.DescribeFn(r)
}

func (f *FakeECS) DeleteInstanceWithContext(_ context.Context, r *ecs.DeleteInstanceRequest, _ *dara.RuntimeOptions) (*ecs.DeleteInstanceResponse, error) {
	f.mu.Lock()
	f.DeleteCalls = append(f.DeleteCalls, r)
	f.mu.Unlock()
	if f.DeleteFn == nil {
		return &ecs.DeleteInstanceResponse{}, nil
	}
	return f.DeleteFn(r)
}

func (f *FakeECS) StartInstanceWithContext(_ context.Context, r *ecs.StartInstanceRequest, _ *dara.RuntimeOptions) (*ecs.StartInstanceResponse, error) {
	f.mu.Lock()
	f.StartCalls = append(f.StartCalls, r)
	f.mu.Unlock()
	if f.StartFn == nil {
		return &ecs.StartInstanceResponse{}, nil
	}
	return f.StartFn(r)
}

func (f *FakeECS) StopInstanceWithContext(_ context.Context, r *ecs.StopInstanceRequest, _ *dara.RuntimeOptions) (*ecs.StopInstanceResponse, error) {
	f.mu.Lock()
	f.StopCalls = append(f.StopCalls, r)
	f.mu.Unlock()
	if f.StopFn == nil {
		return &ecs.StopInstanceResponse{}, nil
	}
	return f.StopFn(r)
}

func (f *FakeECS) DescribeImagesWithContext(_ context.Context, r *ecs.DescribeImagesRequest, _ *dara.RuntimeOptions) (*ecs.DescribeImagesResponse, error) {
	f.mu.Lock()
	f.ImageCalls = append(f.ImageCalls, r)
	f.mu.Unlock()
	if f.DescribeImagesFn == nil {
		return &ecs.DescribeImagesResponse{}, nil
	}
	return f.DescribeImagesFn(r)
}

func DescribeResponse(next string, instances ...*Instance) *ecs.DescribeInstancesResponse {
	body := &ecs.DescribeInstancesResponseBody{
		Instances: &ecs.DescribeInstancesResponseBodyInstances{Instance: instances},
	}
	if next != "" {
		body.NextToken = dara.String(next)
	}
	return &ecs.DescribeInstancesResponse{Body: body}
}

func RunResponse(id string) *ecs.RunInstancesResponse {
	return &ecs.RunInstancesResponse{Body: &ecs.RunInstancesResponseBody{
		InstanceIdSets: &ecs.RunInstancesResponseBodyInstanceIdSets{InstanceIdSet: []*string{dara.String(id)}},
	}}
}

func FakeInstance(id, name, status string, tags map[string]string) *Instance {
	inst := &Instance{
		InstanceId:   dara.String(id),
		InstanceName: dara.String(name),
		Status:       dara.String(status),
		Tags:         &ecs.DescribeInstancesResponseBodyInstancesInstanceTags{},
	}
	for k, v := range tags {
		inst.Tags.Tag = append(inst.Tags.Tag, &ecs.DescribeInstancesResponseBodyInstancesInstanceTagsTag{
			TagKey:   dara.String(k),
			TagValue: dara.String(v),
		})
	}
	return inst
}
