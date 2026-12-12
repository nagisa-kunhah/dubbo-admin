/*
 * Licensed to the Apache Software Foundation (ASF) under one or more
 * contributor license agreements.  See the NOTICE file distributed with
 * this work for additional information regarding copyright ownership.
 * The ASF licenses this file to You under the Apache License, Version 2.0
 * (the "License"); you may not use this file except in compliance with
 * the License.  You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package model

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/apache/dubbo-admin/pkg/core/loadtest"
)

type CreateLoadTestTaskReq struct {
	Name         string            `json:"name"`
	Engine       string            `json:"engine"`
	Mesh         string            `json:"mesh"`
	ServiceName  string            `json:"serviceName"`
	Group        string            `json:"group"`
	Version      string            `json:"version"`
	MethodName   string            `json:"methodName"`
	Signature    string            `json:"signature"`
	InstanceName string            `json:"instanceName"`
	Profile      string            `json:"profile"`
	Concurrency  int               `json:"concurrency"`
	DurationSec  int               `json:"durationSec"`
	WarmupSec    int               `json:"warmupSec"`
	TimeoutMs    int64             `json:"timeoutMs"`
	PayloadMode  string            `json:"payloadMode"`
	Args         []json.RawMessage `json:"args"`
	DatasetText  string            `json:"datasetText"`
	Attachments  map[string]string `json:"attachments"`
}

func (r *CreateLoadTestTaskReq) Validate(queryMesh string) error {
	r.Mesh = strings.TrimSpace(r.Mesh)
	if r.Mesh == "" {
		r.Mesh = strings.TrimSpace(queryMesh)
	}
	if r.Mesh == "" {
		return fmt.Errorf("mesh is required")
	}
	r.ServiceName = strings.TrimSpace(r.ServiceName)
	if r.ServiceName == "" {
		return fmt.Errorf("serviceName is required")
	}
	r.MethodName = strings.TrimSpace(r.MethodName)
	if r.MethodName == "" {
		return fmt.Errorf("methodName is required")
	}
	r.Signature = strings.TrimSpace(r.Signature)
	if r.Signature == "" {
		return fmt.Errorf("signature is required")
	}
	r.InstanceName = strings.TrimSpace(r.InstanceName)
	if r.InstanceName == "" {
		return fmt.Errorf("instanceName is required")
	}
	if r.Concurrency <= 0 {
		return fmt.Errorf("concurrency must be greater than 0")
	}
	if r.DurationSec <= 0 {
		return fmt.Errorf("durationSec must be greater than 0")
	}
	if r.WarmupSec < 0 {
		return fmt.Errorf("warmupSec must be greater than or equal to 0")
	}
	r.Group = strings.TrimSpace(r.Group)
	r.Version = strings.TrimSpace(r.Version)
	r.Name = strings.TrimSpace(r.Name)
	r.Engine = strings.TrimSpace(r.Engine)
	r.Profile = strings.TrimSpace(r.Profile)
	r.PayloadMode = strings.TrimSpace(r.PayloadMode)
	return nil
}

func (r *CreateLoadTestTaskReq) ToTaskSpec() loadtest.TaskSpec {
	return loadtest.TaskSpec{
		Name:   r.Name,
		Engine: r.Engine,
		Target: loadtest.TargetSpec{
			Mesh:         r.Mesh,
			ServiceName:  r.ServiceName,
			Group:        r.Group,
			Version:      r.Version,
			MethodName:   r.MethodName,
			Signature:    r.Signature,
			InstanceName: r.InstanceName,
		},
		Load: loadtest.LoadConfig{
			Profile:     loadtest.LoadProfile(r.Profile),
			Concurrency: r.Concurrency,
			DurationSec: r.DurationSec,
			WarmupSec:   r.WarmupSec,
			TimeoutMs:   r.TimeoutMs,
		},
		Payload: loadtest.PayloadConfig{
			Mode:        loadtest.PayloadMode(r.PayloadMode),
			Args:        r.Args,
			DatasetText: r.DatasetText,
			Attachments: r.Attachments,
		},
	}
}

type ListLoadTestTasksReq struct {
	Mesh        string `form:"mesh" json:"mesh"`
	ServiceName string `form:"serviceName" json:"serviceName"`
	Group       string `form:"group" json:"group"`
	Version     string `form:"version" json:"version"`
	Status      string `form:"status" json:"status"`
	PageOffset  int    `form:"pageOffset" json:"pageOffset"`
	PageSize    int    `form:"pageSize" json:"pageSize"`
}

func (r *ListLoadTestTasksReq) ToFilter() loadtest.ListTasksFilter {
	pageSize := r.PageSize
	if pageSize <= 0 {
		pageSize = 20
	}
	pageOffset := r.PageOffset
	if pageOffset < 0 {
		pageOffset = 0
	}
	return loadtest.ListTasksFilter{
		Mesh:        strings.TrimSpace(r.Mesh),
		ServiceName: strings.TrimSpace(r.ServiceName),
		Group:       strings.TrimSpace(r.Group),
		Version:     strings.TrimSpace(r.Version),
		Status:      loadtest.TaskStatus(strings.TrimSpace(r.Status)),
		PageOffset:  pageOffset,
		PageSize:    pageSize,
	}
}
