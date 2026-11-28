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
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	openapiutil "github.com/alibabacloud-go/darabonba-openapi/v2/utils"
	ecs "github.com/alibabacloud-go/ecs-20140526/v7/client"
	"github.com/alibabacloud-go/tea/dara"
	"github.com/alibabacloud-go/tea/tea"
	garmErrors "github.com/cloudbase/garm-provider-common/errors"

	"github.com/bdim404/garm-provider-alibabacloud/config"
	"github.com/bdim404/garm-provider-alibabacloud/internal/spec"
)

const (
	pageSize          = 100
	maxClientTokenLen = 64
)

type Instance = ecs.DescribeInstancesResponseBodyInstancesInstance

type ECSAPI interface {
	RunInstancesWithContext(ctx context.Context, request *ecs.RunInstancesRequest, runtime *dara.RuntimeOptions) (*ecs.RunInstancesResponse, error)
	DescribeInstancesWithContext(ctx context.Context, request *ecs.DescribeInstancesRequest, runtime *dara.RuntimeOptions) (*ecs.DescribeInstancesResponse, error)
	DeleteInstanceWithContext(ctx context.Context, request *ecs.DeleteInstanceRequest, runtime *dara.RuntimeOptions) (*ecs.DeleteInstanceResponse, error)
	StartInstanceWithContext(ctx context.Context, request *ecs.StartInstanceRequest, runtime *dara.RuntimeOptions) (*ecs.StartInstanceResponse, error)
	StopInstanceWithContext(ctx context.Context, request *ecs.StopInstanceRequest, runtime *dara.RuntimeOptions) (*ecs.StopInstanceResponse, error)
	DescribeImagesWithContext(ctx context.Context, request *ecs.DescribeImagesRequest, runtime *dara.RuntimeOptions) (*ecs.DescribeImagesResponse, error)
}

type Client struct {
	cfg *config.Config
	api ECSAPI
}

func New(cfg *config.Config) (*Client, error) {
	cred, err := cfg.Credentials.GetCredential()
	if err != nil {
		return nil, fmt.Errorf("failed to build credentials: %w", err)
	}
	apiCfg := &openapiutil.Config{
		Credential: cred,
		RegionId:   dara.String(cfg.RegionID),
	}
	if cfg.Endpoint != "" {
		apiCfg.Endpoint = dara.String(cfg.Endpoint)
	}
	api, err := ecs.NewClient(apiCfg)
	if err != nil {
		return nil, fmt.Errorf("failed to create ECS client: %w", err)
	}
	return &Client{cfg: cfg, api: api}, nil
}

func NewWithAPI(cfg *config.Config, api ECSAPI) *Client {
	return &Client{cfg: cfg, api: api}
}

func (c *Client) Config() *config.Config {
	return c.cfg
}

func runtime() *dara.RuntimeOptions {
	return &dara.RuntimeOptions{}
}

func ErrorCode(err error) string {
	var teaErr *tea.SDKError
	if errors.As(err, &teaErr) {
		return dara.StringValue(teaErr.Code)
	}
	var daraErr *dara.SDKError
	if errors.As(err, &daraErr) {
		return dara.StringValue(daraErr.Code)
	}
	return ""
}

func IsNotFound(err error) bool {
	code := ErrorCode(err)
	return code == "InvalidInstanceId.NotFound" || code == "InvalidInstanceId.NotExist"
}

var RunInstancesCapacityErrorCodes = []string{
	"OperationDenied.NoStock",
	"Zone.NotOnSale",
	"InvalidInstanceType.ZoneNotSupported",
	"InstanceType.Offline",
}

func IsCapacityError(err error) bool {
	code := ErrorCode(err)
	for _, c := range RunInstancesCapacityErrorCodes {
		if code == c {
			return true
		}
	}
	return false
}

func (c *Client) CreateRunningInstance(ctx context.Context, s *spec.RunnerSpec) (string, error) {
	if s == nil {
		return "", fmt.Errorf("invalid nil runner spec")
	}
	candidates := []*spec.RunnerSpec{s}
	for _, step := range c.cfg.FallbackSteps(s.BootstrapParams.Flavor) {
		candidates = append(candidates, s.WithFallbackStep(step))
	}

	var errs []error
	for i, cand := range candidates {
		instanceID, err := c.runInstance(ctx, cand, fallbackClientToken(cand.BootstrapParams.Name, i))
		if err == nil {
			return instanceID, nil
		}
		if len(candidates) == 1 || !IsCapacityError(err) {
			return "", err
		}
		errs = append(errs, fmt.Errorf("attempt %d (instance_type %s, spot_strategy %s, vswitch_id %s): %w",
			i+1, cand.BootstrapParams.Flavor, cand.SpotStrategy, cand.VSwitchID, err))
	}
	return "", fmt.Errorf("all %d attempts ran out of capacity: %w", len(candidates), errors.Join(errs...))
}

func fallbackClientToken(name string, attempt int) string {
	if attempt == 0 {
		return name
	}
	suffix := fmt.Sprintf("-f%d", attempt)
	if len(name) > maxClientTokenLen-len(suffix) {
		name = name[:maxClientTokenLen-len(suffix)]
	}
	return name + suffix
}

func (c *Client) runInstance(ctx context.Context, s *spec.RunnerSpec, clientToken string) (string, error) {
	udata, err := s.ComposeUserData()
	if err != nil {
		return "", fmt.Errorf("failed to compose user data: %w", err)
	}

	req := &ecs.RunInstancesRequest{
		RegionId:           dara.String(s.RegionID),
		InstanceType:       dara.String(s.BootstrapParams.Flavor),
		InstanceName:       dara.String(s.BootstrapParams.Name),
		InstanceChargeType: dara.String("PostPaid"),
		VSwitchId:          dara.String(s.VSwitchID),
		SecurityGroupIds:   dara.StringSlice(s.SecurityGroupIDs),
		UserData:           dara.String(udata),
		Amount:             dara.Int32(1),
		ClientToken:        dara.String(clientToken),
		Description:        dara.String(fmt.Sprintf("GARM runner %s", s.BootstrapParams.Name)),
	}

	imageID, imageFamily := s.ImageRef()
	if imageID != "" {
		req.ImageId = dara.String(imageID)
	} else {
		req.ImageFamily = dara.String(imageFamily)
	}
	if hn := s.HostName(); hn != "" {
		req.HostName = dara.String(hn)
	}
	if s.ZoneID != "" {
		req.ZoneId = dara.String(s.ZoneID)
	}
	if s.ResourceGroupID != "" {
		req.ResourceGroupId = dara.String(s.ResourceGroupID)
	}
	if s.KeyPairName != "" {
		req.KeyPairName = dara.String(s.KeyPairName)
	}
	if s.RAMRoleName != "" {
		req.RamRoleName = dara.String(s.RAMRoleName)
	}
	if s.InternetMaxBandwidthOut > 0 {
		req.InternetMaxBandwidthOut = dara.Int32(s.InternetMaxBandwidthOut)
		if s.InternetChargeType != "" {
			req.InternetChargeType = dara.String(s.InternetChargeType)
		}
	}
	if s.IPv6AddressCount > 0 {
		req.Ipv6AddressCount = dara.Int32(s.IPv6AddressCount)
	}
	if s.SpotStrategy != "" {
		req.SpotStrategy = dara.String(s.SpotStrategy)
		if s.SpotPriceLimit != nil {
			req.SpotPriceLimit = s.SpotPriceLimit
		}
		if s.SpotStrategy != "NoSpot" {
			spotDuration := int32(1)
			if s.SpotDuration != nil {
				spotDuration = *s.SpotDuration
			}
			req.SpotDuration = dara.Int32(spotDuration)
			if s.SpotInterruptionBehavior != "" {
				req.SpotInterruptionBehavior = dara.String(s.SpotInterruptionBehavior)
			}
		}
	}

	disk := &ecs.RunInstancesRequestSystemDisk{}
	diskSet := false
	if s.SystemDiskCategory != "" {
		disk.Category = dara.String(s.SystemDiskCategory)
		diskSet = true
	}
	if s.SystemDiskSize > 0 {
		disk.Size = dara.String(strconv.Itoa(int(s.SystemDiskSize)))
		diskSet = true
	}
	if s.SystemDiskPerformanceLevel != "" {
		disk.PerformanceLevel = dara.String(s.SystemDiskPerformanceLevel)
		diskSet = true
	}
	if diskSet {
		req.SystemDisk = disk
	}

	for _, t := range s.AllTags() {
		req.Tag = append(req.Tag, &ecs.RunInstancesRequestTag{
			Key:   dara.String(t.Key),
			Value: dara.String(t.Value),
		})
	}

	resp, err := c.api.RunInstancesWithContext(ctx, req, runtime())
	if err != nil {
		return "", fmt.Errorf("RunInstances: %w", err)
	}
	if resp == nil || resp.Body == nil || resp.Body.InstanceIdSets == nil || len(resp.Body.InstanceIdSets.InstanceIdSet) == 0 {
		return "", fmt.Errorf("RunInstances: empty response")
	}
	return dara.StringValue(resp.Body.InstanceIdSets.InstanceIdSet[0]), nil
}

func (c *Client) describe(ctx context.Context, base *ecs.DescribeInstancesRequest) ([]*Instance, error) {
	var out []*Instance
	var token *string
	for {
		req := *base
		req.RegionId = dara.String(c.cfg.RegionID)
		req.MaxResults = dara.Int32(pageSize)
		req.NextToken = token
		resp, err := c.api.DescribeInstancesWithContext(ctx, &req, runtime())
		if err != nil {
			return nil, err
		}
		if resp == nil || resp.Body == nil {
			return out, nil
		}
		if resp.Body.Instances != nil {
			out = append(out, resp.Body.Instances.Instance...)
		}
		if dara.StringValue(resp.Body.NextToken) == "" {
			return out, nil
		}
		token = resp.Body.NextToken
	}
}

func tagFilters(tags map[string]string) []*ecs.DescribeInstancesRequestTag {
	var out []*ecs.DescribeInstancesRequestTag
	for _, k := range []string{spec.TagControllerID, spec.TagPoolID, spec.TagName} {
		if v, ok := tags[k]; ok {
			out = append(out, &ecs.DescribeInstancesRequestTag{Key: dara.String(k), Value: dara.String(v)})
		}
	}
	return out
}

func (c *Client) GetInstance(ctx context.Context, instanceID string) (*Instance, error) {
	ids, err := json.Marshal([]string{instanceID})
	if err != nil {
		return nil, err
	}
	instances, err := c.describe(ctx, &ecs.DescribeInstancesRequest{InstanceIds: dara.String(string(ids))})
	if err != nil {
		return nil, fmt.Errorf("failed to get instance %s: %w", instanceID, err)
	}
	for _, inst := range instances {
		if dara.StringValue(inst.InstanceId) == instanceID {
			return inst, nil
		}
	}
	return nil, fmt.Errorf("no such instance %s: %w", instanceID, garmErrors.ErrNotFound)
}

func (c *Client) FindInstancesByName(ctx context.Context, controllerID, name string) ([]*Instance, error) {
	tags := map[string]string{spec.TagName: name}
	if controllerID != "" {
		tags[spec.TagControllerID] = controllerID
	}
	instances, err := c.describe(ctx, &ecs.DescribeInstancesRequest{Tag: tagFilters(tags)})
	if err != nil {
		return nil, fmt.Errorf("failed to find instances by name %s: %w", name, err)
	}
	return instances, nil
}

func (c *Client) FindOneInstance(ctx context.Context, controllerID, nameOrID string) (*Instance, error) {
	if strings.HasPrefix(nameOrID, "i-") {
		inst, err := c.GetInstance(ctx, nameOrID)
		if err == nil {
			return inst, nil
		}
		if !errors.Is(err, garmErrors.ErrNotFound) {
			return nil, err
		}
	}
	instances, err := c.FindInstancesByName(ctx, controllerID, nameOrID)
	if err != nil {
		return nil, err
	}
	switch len(instances) {
	case 0:
		return nil, fmt.Errorf("no such instance %s: %w", nameOrID, garmErrors.ErrNotFound)
	case 1:
		return instances[0], nil
	default:
		return nil, fmt.Errorf("found more than one instance with name %s", nameOrID)
	}
}

func (c *Client) ListPoolInstances(ctx context.Context, controllerID, poolID string) ([]*Instance, error) {
	tags := map[string]string{spec.TagPoolID: poolID}
	if controllerID != "" {
		tags[spec.TagControllerID] = controllerID
	}
	instances, err := c.describe(ctx, &ecs.DescribeInstancesRequest{Tag: tagFilters(tags)})
	if err != nil {
		return nil, fmt.Errorf("failed to list instances for pool %s: %w", poolID, err)
	}
	return instances, nil
}

func (c *Client) ListControllerInstances(ctx context.Context, controllerID string) ([]*Instance, error) {
	if controllerID == "" {
		return nil, fmt.Errorf("missing controller ID")
	}
	instances, err := c.describe(ctx, &ecs.DescribeInstancesRequest{
		Tag: tagFilters(map[string]string{spec.TagControllerID: controllerID}),
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list instances for controller %s: %w", controllerID, err)
	}
	return instances, nil
}

func (c *Client) DeleteInstance(ctx context.Context, instanceID string) error {
	_, err := c.api.DeleteInstanceWithContext(ctx, &ecs.DeleteInstanceRequest{
		InstanceId: dara.String(instanceID),
		Force:      dara.Bool(true),
		ForceStop:  dara.Bool(true),
	}, runtime())
	if err != nil {
		if IsNotFound(err) {
			return nil
		}
		return fmt.Errorf("failed to delete instance %s: %w", instanceID, err)
	}
	return nil
}

func (c *Client) StartInstance(ctx context.Context, instanceID string) error {
	if _, err := c.api.StartInstanceWithContext(ctx, &ecs.StartInstanceRequest{
		InstanceId: dara.String(instanceID),
	}, runtime()); err != nil {
		return fmt.Errorf("failed to start instance %s: %w", instanceID, err)
	}
	return nil
}

func (c *Client) StopInstance(ctx context.Context, instanceID string, force bool) error {
	if _, err := c.api.StopInstanceWithContext(ctx, &ecs.StopInstanceRequest{
		InstanceId: dara.String(instanceID),
		ForceStop:  dara.Bool(force),
	}, runtime()); err != nil {
		return fmt.Errorf("failed to stop instance %s: %w", instanceID, err)
	}
	return nil
}

func (c *Client) CheckImage(ctx context.Context, imageID string) error {
	resp, err := c.api.DescribeImagesWithContext(ctx, &ecs.DescribeImagesRequest{
		RegionId:    dara.String(c.cfg.RegionID),
		ImageId:     dara.String(imageID),
		ShowExpired: dara.Bool(true),
	}, runtime())
	if err != nil {
		return fmt.Errorf("failed to describe image %s: %w", imageID, err)
	}
	if resp == nil || resp.Body == nil || resp.Body.Images == nil {
		return fmt.Errorf("image %s not found in region %s", imageID, c.cfg.RegionID)
	}
	for _, img := range resp.Body.Images.Image {
		if dara.StringValue(img.ImageId) == imageID {
			return nil
		}
	}
	return fmt.Errorf("image %s not found in region %s", imageID, c.cfg.RegionID)
}
