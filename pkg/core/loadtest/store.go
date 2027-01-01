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

package loadtest

import (
	"context"
	"errors"
)

var (
	ErrTaskNotFound   = errors.New("load test task not found")
	ErrReportNotFound = errors.New("load test report not found")
)

// Store abstracts persistence for load test tasks and unified structured reports.
type Store interface {
	IsPersistent() bool
	// CreateTask assigns task.TaskID on success. Callers must leave it empty.
	CreateTask(ctx context.Context, task *Task) error
	UpdateTask(ctx context.Context, task *Task) error
	GetTask(ctx context.Context, taskID string) (*Task, error)
	ListTasks(ctx context.Context, filter ListTasksFilter) (*TaskPageResult, error)
	// FinalizeTask publishes the terminal task and its report atomically.
	FinalizeTask(ctx context.Context, task *Task, report *Report) error
	GetReportByTaskID(ctx context.Context, taskID string) (*Report, error)
	GetReportByID(ctx context.Context, reportID string) (*Report, error)
	MarkIncompleteTasksInterrupted(ctx context.Context, reason string) (int64, error)
}

func validateFinalization(task *Task, report *Report) error {
	if task == nil || !task.Status.IsTerminal() || task.TaskID == "" || task.ReportID == "" ||
		report == nil || report.Live || report.TaskID != task.TaskID || report.ReportID != task.ReportID ||
		report.Task.TaskID != task.TaskID || report.Task.Status != task.Status {
		return errors.New("loadtest: expected matching terminal task and report")
	}
	return nil
}
