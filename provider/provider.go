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
	"errors"
	"fmt"

	"github.com/alibabacloud-go/tea/dara"
	garmErrors "github.com/cloudbase/garm-provider-common/errors"
	"github.com/cloudbase/garm-provider-common/execution/common"
	executionv010 "github.com/cloudbase/garm-provider-common/execution/v0.1.0"
	executionv011 "github.com/cloudbase/garm-provider-common/execution/v0.1.1"
	"github.com/cloudbase/garm-provider-common/params"

	"github.com/bdim404/garm-provider-alibabacloud/config"
	"github.com/bdim404/garm-provider-alibabacloud/internal/client"
	"github.com/bdim404/garm-provider-alibabacloud/internal/spec"
	"github.com/bdim404/garm-provider-alibabacloud/internal/util"
)

var (
	_ executionv010.ExternalProvider = &AlibabaCloudProvider{}
	_ executionv011.ExternalProvider = &AlibabaCloudProvider{}
)

var Version = "v0.0.0-unknown"

type AlibabaCloudProvider struct {
	controllerID string
	cli          *client.Client
}

func NewAlibabaCloudProvider(configPath, controllerID string) (*AlibabaCloudProvider, error) {
	cfg, err := config.NewConfig(configPath)
	if err != nil {
		return nil, fmt.Errorf("error loading config: %w", err)
	}
	cli, err := client.New(cfg)
	if err != nil {
		return nil, fmt.Errorf("failed to create Alibaba Cloud client: %w", err)
	}
	return &AlibabaCloudProvider{controllerID: controllerID, cli: cli}, nil
}

func NewWithClient(controllerID string, cli *client.Client) *AlibabaCloudProvider {
	return &AlibabaCloudProvider{controllerID: controllerID, cli: cli}
}

func (a *AlibabaCloudProvider) CreateInstance(ctx context.Context, bootstrapParams params.BootstrapInstance) (params.ProviderInstance, error) {
	s, err := spec.GetRunnerSpecFromBootstrapParams(a.cli.Config(), bootstrapParams, a.controllerID)
	if err != nil {
		return params.ProviderInstance{}, fmt.Errorf("failed to get runner spec: %w", err)
	}

	instanceID, err := a.cli.CreateRunningInstance(ctx, s)
	if err != nil {
		return params.ProviderInstance{}, fmt.Errorf("failed to create instance: %w", err)
	}

	return params.ProviderInstance{
		ProviderID: instanceID,
		Name:       s.BootstrapParams.Name,
		OSType:     s.BootstrapParams.OSType,
		OSArch:     s.BootstrapParams.OSArch,
		Status:     params.InstanceRunning,
	}, nil
}

func (a *AlibabaCloudProvider) DeleteInstance(ctx context.Context, instance string) error {
	inst, err := a.cli.FindOneInstance(ctx, a.controllerID, instance)
	if err != nil {
		if errors.Is(err, garmErrors.ErrNotFound) {
			return nil
		}
		return fmt.Errorf("failed to determine instance: %w", err)
	}
	if err := a.cli.DeleteInstance(ctx, dara.StringValue(inst.InstanceId)); err != nil {
		return fmt.Errorf("failed to delete instance: %w", err)
	}
	return nil
}

func (a *AlibabaCloudProvider) GetInstance(ctx context.Context, instance string) (params.ProviderInstance, error) {
	inst, err := a.cli.FindOneInstance(ctx, a.controllerID, instance)
	if err != nil {
		return params.ProviderInstance{}, fmt.Errorf("failed to get VM details: %w", err)
	}
	out, err := util.ToProviderInstance(inst)
	if err != nil {
		return params.ProviderInstance{}, fmt.Errorf("failed to convert instance: %w", err)
	}
	return out, nil
}

func (a *AlibabaCloudProvider) ListInstances(ctx context.Context, poolID string) ([]params.ProviderInstance, error) {
	instances, err := a.cli.ListPoolInstances(ctx, a.controllerID, poolID)
	if err != nil {
		return nil, fmt.Errorf("failed to list instances: %w", err)
	}
	out := make([]params.ProviderInstance, 0, len(instances))
	for _, inst := range instances {
		pi, err := util.ToProviderInstance(inst)
		if err != nil {
			return nil, fmt.Errorf("failed to convert instance: %w", err)
		}
		out = append(out, pi)
	}
	return out, nil
}

func (a *AlibabaCloudProvider) RemoveAllInstances(ctx context.Context) error {
	instances, err := a.cli.ListControllerInstances(ctx, a.controllerID)
	if err != nil {
		return fmt.Errorf("failed to list instances: %w", err)
	}
	var errs []error
	for _, inst := range instances {
		if err := a.cli.DeleteInstance(ctx, dara.StringValue(inst.InstanceId)); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (a *AlibabaCloudProvider) Stop(ctx context.Context, instance string, force bool) error {
	inst, err := a.cli.FindOneInstance(ctx, a.controllerID, instance)
	if err != nil {
		return fmt.Errorf("failed to determine instance: %w", err)
	}
	switch dara.StringValue(inst.Status) {
	case "Stopped", "Stopping":
		return nil
	}
	return a.cli.StopInstance(ctx, dara.StringValue(inst.InstanceId), force)
}

func (a *AlibabaCloudProvider) Start(ctx context.Context, instance string) error {
	inst, err := a.cli.FindOneInstance(ctx, a.controllerID, instance)
	if err != nil {
		return fmt.Errorf("failed to determine instance: %w", err)
	}
	switch status := dara.StringValue(inst.Status); status {
	case "Running", "Starting", "Pending":
		return nil
	case "Stopping":
		return fmt.Errorf("instance %s cannot be started in %s state", instance, status)
	}
	return a.cli.StartInstance(ctx, dara.StringValue(inst.InstanceId))
}

func (a *AlibabaCloudProvider) GetVersion(ctx context.Context) string {
	return Version
}

func (a *AlibabaCloudProvider) GetSupportedInterfaceVersions(ctx context.Context) []string {
	return []string{common.Version010, common.Version011}
}

func (a *AlibabaCloudProvider) ValidatePoolInfo(ctx context.Context, image string, flavor string, providerConfig string, extraspecs string) error {
	if _, err := spec.ParseExtraSpecs([]byte(extraspecs)); err != nil {
		return err
	}
	if imageID, _ := spec.ImageRef(image); imageID != "" {
		if err := a.cli.CheckImage(ctx, imageID); err != nil {
			return err
		}
	}
	return nil
}

func (a *AlibabaCloudProvider) GetConfigJSONSchema(ctx context.Context) (string, error) {
	return config.JSONSchema()
}

func (a *AlibabaCloudProvider) GetExtraSpecsJSONSchema(ctx context.Context) (string, error) {
	return spec.ExtraSpecsJSONSchemaString()
}
