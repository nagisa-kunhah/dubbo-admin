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
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"sync"
	"time"
)

// MemoryStore provides non-persistent in-memory task and report storage for dev/testing.
type MemoryStore struct {
	mu           sync.RWMutex
	lastTaskID   int64
	tasks        map[string]*Task
	reportsByID  map[string]*Report
	reportByTask map[string]string
}

var _ Store = (*MemoryStore)(nil)

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		tasks:        make(map[string]*Task),
		reportsByID:  make(map[string]*Report),
		reportByTask: make(map[string]string),
	}
}

func (s *MemoryStore) IsPersistent() bool {
	return false
}

func (s *MemoryStore) CreateTask(_ context.Context, task *Task) error {
	if task == nil || task.TaskID != "" {
		return fmt.Errorf("new task must have no ID")
	}
	cloned := cloneTask(task)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastTaskID++
	task.TaskID = strconv.FormatInt(s.lastTaskID, 10)
	cloned.TaskID = task.TaskID
	s.tasks[cloned.TaskID] = cloned
	return nil
}

func (s *MemoryStore) UpdateTask(_ context.Context, task *Task) error {
	if task == nil {
		return fmt.Errorf("task is nil")
	}
	if task.TaskID == "" {
		return ErrTaskNotFound
	}
	cloned := cloneTask(task)
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.tasks[cloned.TaskID]; !exists {
		return ErrTaskNotFound
	}
	s.tasks[cloned.TaskID] = cloned
	return nil
}

func (s *MemoryStore) GetTask(_ context.Context, taskID string) (*Task, error) {
	s.mu.RLock()
	task, exists := s.tasks[taskID]
	s.mu.RUnlock()
	if !exists {
		return nil, ErrTaskNotFound
	}
	return cloneTask(task), nil
}

func (s *MemoryStore) ListTasks(_ context.Context, filter ListTasksFilter) (*TaskPageResult, error) {
	s.mu.RLock()
	matched := make([]*Task, 0, len(s.tasks))
	for _, task := range s.tasks {
		if filter.Mesh != "" && task.Target.Mesh != filter.Mesh {
			continue
		}
		if filter.ServiceName != "" && task.Target.ServiceName != filter.ServiceName {
			continue
		}
		if filter.Group != "" && task.Target.Group != filter.Group {
			continue
		}
		if filter.Version != "" && task.Target.Version != filter.Version {
			continue
		}
		if filter.Status != "" && task.Status != filter.Status {
			continue
		}
		matched = append(matched, task)
	}
	s.mu.RUnlock()

	sort.Slice(matched, func(i, j int) bool {
		if !matched[i].CreatedAt.Equal(matched[j].CreatedAt) {
			return matched[i].CreatedAt.After(matched[j].CreatedAt)
		}
		a, b := matched[i].TaskID, matched[j].TaskID
		if len(a) != len(b) { // Decimal IDs without leading zeroes.
			return len(a) > len(b)
		}
		return a > b
	})

	total := int64(len(matched))
	offset, pageSize := normalizeListPagination(filter.PageOffset, filter.PageSize)
	if offset >= len(matched) {
		return &TaskPageResult{Total: total, Items: []*Task{}}, nil
	}
	end := offset + pageSize
	if end > len(matched) {
		end = len(matched)
	}
	items := make([]*Task, 0, end-offset)
	for _, task := range matched[offset:end] {
		items = append(items, cloneTask(task))
	}
	return &TaskPageResult{
		Total: total,
		Items: items,
	}, nil
}

func (s *MemoryStore) FinalizeTask(_ context.Context, task *Task, report *Report) error {
	if err := validateFinalization(task, report); err != nil {
		return err
	}
	final := cloneTask(task)
	cloned := cloneReport(report)
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.tasks[final.TaskID]; !ok {
		return ErrTaskNotFound
	}
	if existing, ok := s.reportsByID[cloned.ReportID]; ok && existing.TaskID != cloned.TaskID {
		return fmt.Errorf("loadtest: report %q already belongs to task %s", cloned.ReportID, existing.TaskID)
	}
	if oldReportID, ok := s.reportByTask[cloned.TaskID]; ok && oldReportID != cloned.ReportID {
		delete(s.reportsByID, oldReportID)
	}
	s.tasks[final.TaskID] = final
	s.reportsByID[cloned.ReportID] = cloned
	s.reportByTask[cloned.TaskID] = cloned.ReportID
	return nil
}

func (s *MemoryStore) GetReportByTaskID(_ context.Context, taskID string) (*Report, error) {
	s.mu.RLock()
	reportID, exists := s.reportByTask[taskID]
	if !exists {
		s.mu.RUnlock()
		return nil, ErrReportNotFound
	}
	report, ok := s.reportsByID[reportID]
	s.mu.RUnlock()
	if !ok {
		return nil, ErrReportNotFound
	}
	return cloneReport(report), nil
}

func (s *MemoryStore) GetReportByID(_ context.Context, reportID string) (*Report, error) {
	if reportID == "" {
		return nil, ErrReportNotFound
	}
	s.mu.RLock()
	report, ok := s.reportsByID[reportID]
	s.mu.RUnlock()
	if !ok {
		return nil, ErrReportNotFound
	}
	return cloneReport(report), nil
}

func (s *MemoryStore) MarkIncompleteTasksInterrupted(_ context.Context, reason string) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	var count int64
	for id, task := range s.tasks {
		if !task.Status.IsTerminal() {
			updated := *task
			updated.Status = StatusInterrupted
			updated.IsPartial = true
			if updated.ErrorMessage == "" {
				updated.ErrorMessage = reason
			}
			finishedAt := now
			updated.FinishedAt = &finishedAt
			updated.UpdatedAt = now
			s.tasks[id] = &updated
			count++
		}
	}
	return count, nil
}

func cloneTask(task *Task) *Task {
	if task == nil {
		return nil
	}
	out := *task
	out.Target.ParameterTypes = slices.Clone(task.Target.ParameterTypes)
	out.Payload = clonePayloadConfig(task.Payload)
	out.Summary = cloneReportSummary(task.Summary)
	out.CreatedAt = task.CreatedAt.UTC()
	out.StartedAt = cloneTimePtr(task.StartedAt)
	out.MeasuredStartedAt = cloneTimePtr(task.MeasuredStartedAt)
	out.FinishedAt = cloneTimePtr(task.FinishedAt)
	out.UpdatedAt = task.UpdatedAt.UTC()
	return &out
}

func clonePayloadConfig(src PayloadConfig) PayloadConfig {
	out := PayloadConfig{
		Mode:        src.Mode,
		DatasetText: src.DatasetText,
	}
	if src.Args != nil {
		out.Args = make([]json.RawMessage, len(src.Args))
		for i, arg := range src.Args {
			if arg != nil {
				cp := make(json.RawMessage, len(arg))
				copy(cp, arg)
				out.Args[i] = cp
			}
		}
	}
	if src.Attachments != nil {
		out.Attachments = make(map[string]string, len(src.Attachments))
		for k, v := range src.Attachments {
			out.Attachments[k] = v
		}
	}
	return out
}

func cloneReportSummary(src *ReportSummary) *ReportSummary {
	if src == nil {
		return nil
	}
	cp := *src
	return &cp
}

func cloneReportTaskSnapshot(src ReportTaskSnapshot) ReportTaskSnapshot {
	out := src
	out.Target.ParameterTypes = slices.Clone(src.Target.ParameterTypes)
	out.CreatedAt = src.CreatedAt.UTC()
	out.StartedAt = cloneTimePtr(src.StartedAt)
	out.MeasuredStartedAt = cloneTimePtr(src.MeasuredStartedAt)
	out.FinishedAt = cloneTimePtr(src.FinishedAt)
	out.UpdatedAt = src.UpdatedAt.UTC()
	return out
}

func cloneReport(report *Report) *Report {
	if report == nil {
		return nil
	}
	out := *report
	out.Task = cloneReportTaskSnapshot(report.Task)
	out.Summary = cloneReportSummary(report.Summary)
	out.Timeline = normalizeTimeline(report.Timeline)
	out.Errors = normalizeErrorStats(report.Errors)
	out.GeneratedAt = report.GeneratedAt.UTC()
	return &out
}
