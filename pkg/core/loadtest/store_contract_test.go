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
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func runStoreContractSuite(t *testing.T, newStore func(t *testing.T) Store) {
	t.Helper()

	t.Run("CRUDAndInvalidIDs", func(t *testing.T) {
		ctx := context.Background()
		s := newStore(t)
		now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

		require.Error(t, s.CreateTask(ctx, nil))
		require.Error(t, s.CreateTask(ctx, &Task{TaskID: "1", Status: StatusQueued, CreatedAt: now, UpdatedAt: now}))
		require.Error(t, s.UpdateTask(ctx, nil))

		for _, badID := range []string{"", "0", "-1", "01", "abc", "999"} {
			_, err := s.GetTask(ctx, badID)
			require.ErrorIs(t, err, ErrTaskNotFound, "badID=%q", badID)
			require.ErrorIs(t, s.UpdateTask(ctx, &Task{TaskID: badID, Status: StatusRunning, UpdatedAt: now}), ErrTaskNotFound, "badID=%q", badID)
			_, err = s.GetReportByTaskID(ctx, badID)
			require.ErrorIs(t, err, ErrReportNotFound, "badID=%q", badID)
		}
		_, err := s.GetReportByID(ctx, "")
		require.ErrorIs(t, err, ErrReportNotFound)

		task := &Task{
			Name:   "crud-demo",
			Engine: EngineNameK6,
			Status: StatusQueued,
			Phase:  PhaseNone,
			Target: TargetSnapshot{
				TargetSpec: TargetSpec{
					Mesh:         "default",
					ServiceName:  "org.apache.dubbo.DemoService",
					Group:        "g1",
					Version:      "1.0.0",
					MethodName:   "sayHello",
					Signature:    "sayHello(java.lang.String)",
					InstanceName: "demo-1",
				},
				ParameterTypes: []string{"java.lang.String"},
			},
			Load:           LoadConfig{Profile: LoadProfileConstantVUs, Concurrency: 4, DurationSec: 10, TimeoutMs: 1000},
			PayloadSummary: PayloadSummary{Mode: PayloadModeFixed},
			CreatedAt:      now,
			UpdatedAt:      now,
		}
		require.NoError(t, s.CreateTask(ctx, task))
		require.NotEmpty(t, task.TaskID)

		got, err := s.GetTask(ctx, task.TaskID)
		require.NoError(t, err)
		require.Equal(t, task.TaskID, got.TaskID)
		require.Equal(t, "crud-demo", got.Name)
		require.Equal(t, StatusQueued, got.Status)
		require.Equal(t, []string{"java.lang.String"}, got.Target.ParameterTypes)

		started := now.Add(time.Second)
		task.Status = StatusRunning
		task.Phase = PhaseMeasurement
		task.StartedAt = &started
		task.UpdatedAt = started
		require.NoError(t, s.UpdateTask(ctx, task))
		// Idempotent update with unchanged fields must succeed.
		require.NoError(t, s.UpdateTask(ctx, task))

		got, err = s.GetTask(ctx, task.TaskID)
		require.NoError(t, err)
		require.Equal(t, StatusRunning, got.Status)
		require.Equal(t, PhaseMeasurement, got.Phase)
		require.NotNil(t, got.StartedAt)
		require.True(t, got.StartedAt.Equal(started))
	})

	t.Run("ListTasksFilterSortAndPagination", func(t *testing.T) {
		ctx := context.Background()
		s := newStore(t)
		base := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

		// Create 12 tasks; tasks 1..10 share base timestamp to verify numeric TaskID DESC ordering ("10" > "2").
		var ids []string
		for i := 1; i <= 12; i++ {
			createdAt := base
			mesh := "m1"
			svc := "svc-a"
			group := "g1"
			version := "v1"
			status := StatusCompleted
			if i == 11 {
				createdAt = base.Add(time.Second)
				mesh = "m2"
				svc = "svc-b"
				group = "g2"
				version = "v2"
				status = StatusFailed
			} else if i == 12 {
				createdAt = base.Add(-time.Second)
				status = StatusRunning
			}
			task := &Task{
				Name:   fmt.Sprintf("task-%d", i),
				Engine: EngineNameK6,
				Status: status,
				Phase:  PhaseNone,
				Target: TargetSnapshot{
					TargetSpec: TargetSpec{
						Mesh:        mesh,
						ServiceName: svc,
						Group:       group,
						Version:     version,
					},
				},
				CreatedAt: createdAt,
				UpdatedAt: createdAt,
			}
			require.NoError(t, s.CreateTask(ctx, task))
			ids = append(ids, task.TaskID)
		}

		// Full sorted order: #11 (base+1s), then #10..#1 (same base, TaskID DESC), then #12 (base-1s).
		page, err := s.ListTasks(ctx, ListTasksFilter{PageOffset: -5, PageSize: 0})
		require.NoError(t, err)
		require.Equal(t, int64(12), page.Total)
		require.Len(t, page.Items, 12)
		require.Equal(t, ids[10], page.Items[0].TaskID) // #11
		require.Equal(t, ids[9], page.Items[1].TaskID)  // #10 (numeric 10 > 9 > ... > 2 > 1)
		require.Equal(t, ids[0], page.Items[10].TaskID) // #1
		require.Equal(t, ids[11], page.Items[11].TaskID)

		// Offset & limit paging.
		page2, err := s.ListTasks(ctx, ListTasksFilter{PageOffset: 1, PageSize: 3})
		require.NoError(t, err)
		require.Equal(t, int64(12), page2.Total)
		require.Len(t, page2.Items, 3)
		require.Equal(t, ids[9], page2.Items[0].TaskID)
		require.Equal(t, ids[8], page2.Items[1].TaskID)
		require.Equal(t, ids[7], page2.Items[2].TaskID)

		// Offset beyond total returns empty non-nil slice.
		emptyPage, err := s.ListTasks(ctx, ListTasksFilter{PageOffset: 100, PageSize: 10})
		require.NoError(t, err)
		require.Equal(t, int64(12), emptyPage.Total)
		require.NotNil(t, emptyPage.Items)
		require.Empty(t, emptyPage.Items)

		// Combined filters.
		filtered, err := s.ListTasks(ctx, ListTasksFilter{
			Mesh:        "m2",
			ServiceName: "svc-b",
			Group:       "g2",
			Version:     "v2",
			Status:      StatusFailed,
		})
		require.NoError(t, err)
		require.Equal(t, int64(1), filtered.Total)
		require.Len(t, filtered.Items, 1)
		require.Equal(t, ids[10], filtered.Items[0].TaskID)
	})

	t.Run("ListTasksPageSizeCappedAtMax", func(t *testing.T) {
		ctx := context.Background()
		s := newStore(t)
		base := time.Date(2026, 12, 1, 13, 0, 0, 0, time.UTC)

		totalTasks := maxListTasksPageSize + 5
		for i := 0; i < totalTasks; i++ {
			task := &Task{
				Name:      fmt.Sprintf("cap-%d", i),
				Engine:    EngineNameK6,
				Status:    StatusQueued,
				CreatedAt: base.Add(time.Duration(i) * time.Millisecond),
				UpdatedAt: base,
			}
			require.NoError(t, s.CreateTask(ctx, task))
		}

		page, err := s.ListTasks(ctx, ListTasksFilter{PageSize: maxListTasksPageSize + 500})
		require.NoError(t, err)
		require.Equal(t, int64(totalTasks), page.Total)
		require.Len(t, page.Items, maxListTasksPageSize)
	})

	t.Run("MarkIncompleteTasksInterrupted", func(t *testing.T) {
		ctx := context.Background()
		s := newStore(t)
		now := time.Date(2026, 12, 1, 14, 0, 0, 0, time.UTC)

		// Non-terminal statuses should be marked interrupted.
		var nonTerminalIDs []string
		for i, st := range NonTerminalStatuses() {
			errMsg := ""
			if i == 0 {
				errMsg = "pre-existing reason"
			}
			task := &Task{
				Name:         fmt.Sprintf("nt-%s", st),
				Engine:       EngineNameK6,
				Status:       st,
				ErrorMessage: errMsg,
				CreatedAt:    now,
				UpdatedAt:    now,
			}
			require.NoError(t, s.CreateTask(ctx, task))
			nonTerminalIDs = append(nonTerminalIDs, task.TaskID)
		}

		// Terminal statuses must remain untouched.
		terminalStatuses := []TaskStatus{StatusCompleted, StatusStopped, StatusFailed, StatusInterrupted}
		var terminalIDs []string
		for _, st := range terminalStatuses {
			task := &Task{
				Name:         fmt.Sprintf("term-%s", st),
				Engine:       EngineNameK6,
				Status:       st,
				ErrorMessage: "terminal-msg",
				CreatedAt:    now,
				UpdatedAt:    now,
			}
			require.NoError(t, s.CreateTask(ctx, task))
			terminalIDs = append(terminalIDs, task.TaskID)
		}

		affected, err := s.MarkIncompleteTasksInterrupted(ctx, "admin restarted")
		require.NoError(t, err)
		require.Equal(t, int64(len(NonTerminalStatuses())), affected)

		for i, id := range nonTerminalIDs {
			got, err := s.GetTask(ctx, id)
			require.NoError(t, err)
			require.Equal(t, StatusInterrupted, got.Status)
			require.True(t, got.IsPartial)
			require.NotNil(t, got.FinishedAt)
			if i == 0 {
				require.Equal(t, "pre-existing reason", got.ErrorMessage)
			} else {
				require.Equal(t, "admin restarted", got.ErrorMessage)
			}
		}

		for i, id := range terminalIDs {
			got, err := s.GetTask(ctx, id)
			require.NoError(t, err)
			require.Equal(t, terminalStatuses[i], got.Status)
			require.Equal(t, "terminal-msg", got.ErrorMessage)
			require.False(t, got.IsPartial)
		}
	})

	t.Run("FinalizeValidationAndCanonicalOrdering", func(t *testing.T) {
		ctx := context.Background()
		s := newStore(t)
		now := time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC)

		task := &Task{Status: StatusFinalizing, CreatedAt: now, UpdatedAt: now}
		require.NoError(t, s.CreateTask(ctx, task))

		validTask := func() *Task {
			cp := *task
			cp.Status = StatusCompleted
			cp.ReportID = "rep-valid"
			cp.HasMeasurement = true
			cp.Summary = &ReportSummary{TotalRequests: 5, SuccessCount: 3, FailureCount: 2}
			return &cp
		}
		validReport := func(tk *Task) *Report {
			return &Report{
				SchemaVersion:  ReportSchemaVersion,
				TaskID:         tk.TaskID,
				ReportID:       tk.ReportID,
				IsPartial:      tk.IsPartial,
				HasMeasurement: tk.HasMeasurement,
				Task:           BuildReportTaskSnapshot(tk),
				Summary:        tk.Summary,
				Timeline: []TimelineBucket{
					{BucketIndex: 2, Timestamp: now.Add(2 * time.Second), TotalRequests: 2},
					{BucketIndex: 0, Timestamp: now, TotalRequests: 3},
				},
				Errors: []ErrorCategoryStat{
					{Outcome: OutcomeRPCError, ErrorCode: "E2", Count: 1},
					{Outcome: OutcomeTimeout, ErrorCode: "E1", Count: 2},
				},
				GeneratedAt: now,
			}
		}

		// Negative validation checks.
		require.ErrorContains(t, s.FinalizeTask(ctx, nil, nil), "task is nil")
		tkNonTerm := validTask()
		tkNonTerm.Status = StatusRunning
		require.ErrorContains(t, s.FinalizeTask(ctx, tkNonTerm, validReport(tkNonTerm)), "not terminal")

		tkLive := validTask()
		repLive := validReport(tkLive)
		repLive.Live = true
		require.ErrorContains(t, s.FinalizeTask(ctx, tkLive, repLive), "must not be live")

		tkMismatchHas := validTask()
		repMismatchHas := validReport(tkMismatchHas)
		repMismatchHas.HasMeasurement = false
		repMismatchHas.Summary = nil
		require.ErrorContains(t, s.FinalizeTask(ctx, tkMismatchHas, repMismatchHas), "hasMeasurement")

		tkMismatchPartial := validTask()
		repMismatchPartial := validReport(tkMismatchPartial)
		repMismatchPartial.IsPartial = true
		require.ErrorContains(t, s.FinalizeTask(ctx, tkMismatchPartial, repMismatchPartial), "isPartial")

		tkNilSum := validTask()
		repNilSum := validReport(tkNilSum)
		repNilSum.Summary = nil
		require.ErrorContains(t, s.FinalizeTask(ctx, tkNilSum, repNilSum), "must include summary")

		// Valid finalize normalizes timeline & error ordering on both stores.
		tkOK := validTask()
		require.NoError(t, s.FinalizeTask(ctx, tkOK, validReport(tkOK)))
		saved, err := s.GetReportByID(ctx, tkOK.ReportID)
		require.NoError(t, err)
		require.Len(t, saved.Timeline, 2)
		require.Equal(t, 0, saved.Timeline[0].BucketIndex)
		require.Equal(t, 2, saved.Timeline[1].BucketIndex)
		require.Len(t, saved.Errors, 2)
		require.Equal(t, "E1", saved.Errors[0].ErrorCode)
		require.Equal(t, "E2", saved.Errors[1].ErrorCode)
	})
}

func TestMemoryStoreContract(t *testing.T) {
	runStoreContractSuite(t, func(t *testing.T) Store {
		return NewMemoryStore()
	})
}

func TestMemoryStoreConcurrencyAndDeepCloneIsolation(t *testing.T) {
	ctx := context.Background()
	s := NewMemoryStore()
	now := time.Date(2026, 12, 1, 16, 0, 0, 0, time.UTC)

	task := &Task{
		Name:   "race-test",
		Engine: EngineNameK6,
		Status: StatusRunning,
		Phase:  PhaseMeasurement,
		Target: TargetSnapshot{
			TargetSpec:     TargetSpec{Mesh: "default", ServiceName: "svc"},
			ParameterTypes: []string{"java.lang.String"},
		},
		Payload: PayloadConfig{
			Mode:        PayloadModeFixed,
			Args:        []json.RawMessage{json.RawMessage(`"hello"`)},
			Attachments: map[string]string{"k": "v"},
		},
		CreatedAt: now,
		UpdatedAt: now,
	}
	require.NoError(t, s.CreateTask(ctx, task))

	// Mutating caller's slices/maps after CreateTask must not affect stored state.
	task.Target.ParameterTypes[0] = "mutated"
	task.Payload.Args[0][1] = 'X'
	task.Payload.Attachments["k"] = "mutated"

	got, err := s.GetTask(ctx, task.TaskID)
	require.NoError(t, err)
	require.Equal(t, "java.lang.String", got.Target.ParameterTypes[0])
	require.Equal(t, `"hello"`, string(got.Payload.Args[0]))
	require.Equal(t, "v", got.Payload.Attachments["k"])

	// Mutating returned task must not affect stored state either.
	got.Payload.Attachments["k"] = "mutated-again"
	got2, err := s.GetTask(ctx, task.TaskID)
	require.NoError(t, err)
	require.Equal(t, "v", got2.Payload.Attachments["k"])

	// Concurrent reads + MarkIncompleteTasksInterrupted + UpdateTask must be race-free.
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				tk, err := s.GetTask(ctx, task.TaskID)
				if err == nil && tk.Payload.Attachments != nil {
					tk.Payload.Attachments["local"] = "ok"
				}
				_, _ = s.ListTasks(ctx, ListTasksFilter{Mesh: "default"})
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for j := 0; j < 50; j++ {
			_, _ = s.MarkIncompleteTasksInterrupted(ctx, "restart")
			cp := *got2
			cp.Status = StatusRunning
			cp.UpdatedAt = time.Now().UTC()
			_ = s.UpdateTask(ctx, &cp)
		}
	}()
	wg.Wait()
}
