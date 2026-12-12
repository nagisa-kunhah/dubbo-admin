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

package service

import (
	"context"

	"github.com/apache/dubbo-admin/pkg/common/bizerror"
	consolectx "github.com/apache/dubbo-admin/pkg/console/context"
	"github.com/apache/dubbo-admin/pkg/console/model"
	"github.com/apache/dubbo-admin/pkg/core/loadtest"
)

func requiredLoadTestManager(ctx consolectx.Context) (*loadtest.Manager, error) {
	if ctx == nil || ctx.LoadTestManager() == nil {
		return nil, bizerror.New(bizerror.InternalError, "load test service is unavailable")
	}
	return ctx.LoadTestManager(), nil
}

func baseContext(ctx consolectx.Context) context.Context {
	if ctx != nil && ctx.AppContext() != nil {
		return ctx.AppContext()
	}
	return context.Background()
}

func GetLoadTestEnginesMeta(ctx consolectx.Context) (*loadtest.EnginesMetaResponse, error) {
	mgr, err := requiredLoadTestManager(ctx)
	if err != nil {
		return nil, err
	}
	return mgr.EnginesMeta(baseContext(ctx)), nil
}

func CreateLoadTestTask(ctx consolectx.Context, req model.CreateLoadTestTaskReq, createdBy string) (*loadtest.Task, error) {
	mgr, err := requiredLoadTestManager(ctx)
	if err != nil {
		return nil, err
	}
	return mgr.CreateTask(baseContext(ctx), req.ToTaskSpec(), createdBy)
}

func ListLoadTestTasks(ctx consolectx.Context, req model.ListLoadTestTasksReq) (*loadtest.TaskPageResult, error) {
	mgr, err := requiredLoadTestManager(ctx)
	if err != nil {
		return nil, err
	}
	return mgr.ListTasks(baseContext(ctx), req.ToFilter())
}

func GetLoadTestTask(ctx consolectx.Context, taskID string) (*loadtest.Task, error) {
	mgr, err := requiredLoadTestManager(ctx)
	if err != nil {
		return nil, err
	}
	return mgr.GetTask(baseContext(ctx), taskID)
}

func StopLoadTestTask(ctx consolectx.Context, taskID string) (*loadtest.Task, error) {
	mgr, err := requiredLoadTestManager(ctx)
	if err != nil {
		return nil, err
	}
	return mgr.StopTask(baseContext(ctx), taskID)
}

func GetLoadTestTaskReport(ctx consolectx.Context, taskID string) (*loadtest.Report, error) {
	mgr, err := requiredLoadTestManager(ctx)
	if err != nil {
		return nil, err
	}
	return mgr.GetTaskReport(baseContext(ctx), taskID)
}

func GetLoadTestReportByID(ctx consolectx.Context, reportID string) (*loadtest.Report, error) {
	mgr, err := requiredLoadTestManager(ctx)
	if err != nil {
		return nil, err
	}
	return mgr.GetReportByID(baseContext(ctx), reportID)
}
