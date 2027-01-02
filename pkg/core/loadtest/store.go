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
	"fmt"
)

const (
	defaultListTasksPageSize = 20
	maxListTasksPageSize     = 200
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

func normalizeListPagination(offset, pageSize int) (int, int) {
	if offset < 0 {
		offset = 0
	}
	if pageSize <= 0 {
		pageSize = defaultListTasksPageSize
	} else if pageSize > maxListTasksPageSize {
		pageSize = maxListTasksPageSize
	}
	return offset, pageSize
}

func validateFinalization(task *Task, report *Report) error {
	if task == nil {
		return errors.New("loadtest: task is nil")
	}
	if !task.Status.IsTerminal() {
		return fmt.Errorf("loadtest: task status %q is not terminal", task.Status)
	}
	if task.TaskID == "" {
		return errors.New("loadtest: taskId is empty")
	}
	if task.ReportID == "" {
		return errors.New("loadtest: reportId is empty")
	}
	if report == nil {
		return errors.New("loadtest: report is nil")
	}
	if report.Live {
		return errors.New("loadtest: final report must not be live")
	}
	if report.TaskID != task.TaskID {
		return fmt.Errorf("loadtest: report taskId %q does not match taskId %q", report.TaskID, task.TaskID)
	}
	if report.ReportID != task.ReportID {
		return fmt.Errorf("loadtest: report reportId %q does not match reportId %q", report.ReportID, task.ReportID)
	}
	if report.Task.TaskID != task.TaskID || report.Task.Status != task.Status {
		return fmt.Errorf("loadtest: report task snapshot (%q, %q) does not match task (%q, %q)",
			report.Task.TaskID, report.Task.Status, task.TaskID, task.Status)
	}
	if report.HasMeasurement != task.HasMeasurement {
		return fmt.Errorf("loadtest: report hasMeasurement (%v) does not match task hasMeasurement (%v)",
			report.HasMeasurement, task.HasMeasurement)
	}
	if report.IsPartial != task.IsPartial {
		return fmt.Errorf("loadtest: report isPartial (%v) does not match task isPartial (%v)",
			report.IsPartial, task.IsPartial)
	}
	if report.HasMeasurement && report.Summary == nil {
		return errors.New("loadtest: report with hasMeasurement=true must include summary")
	}
	if !report.HasMeasurement && report.Summary != nil {
		return errors.New("loadtest: report with hasMeasurement=false must not include summary")
	}
	return nil
}
