//go:build cgo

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
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestFinalizeTaskRollsBackReportAndDetails(t *testing.T) {
	ctx := context.Background()
	db, err := gorm.Open(sqlite.Open(":memory:"))
	require.NoError(t, err)
	pool, err := db.DB()
	require.NoError(t, err)
	pool.SetMaxOpenConns(1)
	t.Cleanup(func() { pool.Close() })
	s, err := NewGormStore(db)
	require.NoError(t, err)
	task := &Task{Status: StatusFinalizing, ReportID: "r1", CreatedAt: time.Now()}
	require.NoError(t, s.CreateTask(ctx, task))
	task.Status = StatusCompleted
	task.UpdatedAt = time.Now()
	task.HasMeasurement = true
	task.Summary = &ReportSummary{TotalRequests: 1, FailureCount: 1}
	report := &Report{
		TaskID: task.TaskID, ReportID: task.ReportID,
		Task: BuildReportTaskSnapshot(task), GeneratedAt: time.Now(),
		Summary: task.Summary, HasMeasurement: true,
		Timeline: []TimelineBucket{{Timestamp: time.Now(), TotalRequests: 1}},
		Errors:   []ErrorCategoryStat{{Count: 1}},
	}

	require.NoError(t, db.Exec(`CREATE TRIGGER fail_final BEFORE UPDATE ON loadtest_tasks
 WHEN NEW.status = 'completed' BEGIN SELECT RAISE(ABORT, 'forced final update failure'); END`).Error)
	require.ErrorContains(t, s.FinalizeTask(ctx, task, report), "forced final update failure")
	current, err := s.GetTask(ctx, task.TaskID)
	require.NoError(t, err)
	require.Equal(t, StatusFinalizing, current.Status)
	var count int64
	require.NoError(t, db.Model(&reportRecord{}).Count(&count).Error)
	require.Zero(t, count)
	require.NoError(t, db.Exec("DROP TRIGGER fail_final").Error)
	require.NoError(t, s.FinalizeTask(ctx, task, report))
	current, err = s.GetTask(ctx, task.TaskID)
	require.NoError(t, err)
	require.Equal(t, StatusCompleted, current.Status)
	require.Equal(t, task.Summary, current.Summary)
	saved, err := s.GetReportByTaskID(ctx, task.TaskID)
	require.NoError(t, err)
	require.Equal(t, current.Status, saved.Task.Status)
	require.Len(t, saved.Timeline, 1)
	require.Len(t, saved.Errors, 1)
}

func TestGormStoreTwoTableReportJSONRoundTrip(t *testing.T) {
	ctx := context.Background()
	db, err := gorm.Open(sqlite.Open(":memory:"))
	require.NoError(t, err)
	pool, err := db.DB()
	require.NoError(t, err)
	pool.SetMaxOpenConns(1)
	t.Cleanup(func() { pool.Close() })

	s, err := NewGormStore(db)
	require.NoError(t, err)

	// Only loadtest_tasks and loadtest_reports should be created.
	require.True(t, db.Migrator().HasTable("loadtest_tasks"))
	require.True(t, db.Migrator().HasTable("loadtest_reports"))
	require.False(t, db.Migrator().HasTable("loadtest_report_buckets"))
	require.False(t, db.Migrator().HasTable("loadtest_report_errors"))

	task := &Task{Status: StatusFinalizing, ReportID: "r-json", CreatedAt: time.Now()}
	require.NoError(t, s.CreateTask(ctx, task))
	task.Status = StatusCompleted
	task.UpdatedAt = time.Now()
	task.HasMeasurement = true
	task.Summary = &ReportSummary{TotalRequests: 15, SuccessCount: 10, FailureCount: 5}

	t1 := time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC)
	t2 := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	report := &Report{
		SchemaVersion:  "v1",
		TaskID:         task.TaskID,
		ReportID:       task.ReportID,
		Task:           BuildReportTaskSnapshot(task),
		GeneratedAt:    t2,
		Summary:        task.Summary,
		HasMeasurement: true,
		// Deliberately unsorted to verify canonical ordering on persistence/load.
		Timeline: []TimelineBucket{
			{BucketIndex: 2, Timestamp: t2, TotalRequests: 8, SuccessCount: 6, FailureCount: 2, ThroughputRPS: 8},
			{BucketIndex: 1, Timestamp: t1, TotalRequests: 7, SuccessCount: 4, FailureCount: 3, ThroughputRPS: 7},
		},
		Errors: []ErrorCategoryStat{
			{Outcome: OutcomeRPCError, ErrorCode: "ERR_B", Count: 2, Ratio: 0.4, SampleMessage: "boom b"},
			{Outcome: OutcomeTimeout, ErrorCode: "ERR_A", Count: 3, Ratio: 0.6, SampleMessage: "timeout a"},
		},
	}

	require.NoError(t, s.FinalizeTask(ctx, task, report))

	saved, err := s.GetReportByID(ctx, task.ReportID)
	require.NoError(t, err)
	require.Len(t, saved.Timeline, 2)
	require.Equal(t, 1, saved.Timeline[0].BucketIndex)
	require.Equal(t, 2, saved.Timeline[1].BucketIndex)
	require.True(t, saved.Timeline[0].Timestamp.Equal(t1))
	require.True(t, saved.Timeline[1].Timestamp.Equal(t2))

	require.Len(t, saved.Errors, 2)
	require.Equal(t, "ERR_A", saved.Errors[0].ErrorCode)
	require.Equal(t, int64(3), saved.Errors[0].Count)
	require.Equal(t, "ERR_B", saved.Errors[1].ErrorCode)
	require.Equal(t, "boom b", saved.Errors[1].SampleMessage)

	// Empty timeline/errors should round-trip as non-nil empty slices.
	emptyTask := &Task{Status: StatusFinalizing, ReportID: "r-empty", CreatedAt: time.Now()}
	require.NoError(t, s.CreateTask(ctx, emptyTask))
	emptyTask.Status = StatusCompleted
	emptyTask.UpdatedAt = time.Now()
	emptyReport := &Report{
		SchemaVersion: "v1",
		TaskID:        emptyTask.TaskID,
		ReportID:      emptyTask.ReportID,
		Task:          BuildReportTaskSnapshot(emptyTask),
		GeneratedAt:   t2,
	}
	require.NoError(t, s.FinalizeTask(ctx, emptyTask, emptyReport))
	savedEmpty, err := s.GetReportByID(ctx, emptyTask.ReportID)
	require.NoError(t, err)
	require.NotNil(t, savedEmpty.Timeline)
	require.Empty(t, savedEmpty.Timeline)
	require.NotNil(t, savedEmpty.Errors)
	require.Empty(t, savedEmpty.Errors)

	// Verify dialect mapping: SQLite/PG -> TEXT.
	require.Equal(t, "TEXT", longText("").GormDBDataType(db, nil))
}

func TestFinalizeTaskRetryReplaceAndCrossTaskConflict(t *testing.T) {
	newStores := []struct {
		name string
		make func(t *testing.T) Store
	}{
		{
			name: "memory",
			make: func(t *testing.T) Store { return NewMemoryStore() },
		},
		{
			name: "gorm",
			make: func(t *testing.T) Store {
				db, err := gorm.Open(sqlite.Open(":memory:"))
				require.NoError(t, err)
				pool, err := db.DB()
				require.NoError(t, err)
				pool.SetMaxOpenConns(1)
				t.Cleanup(func() { pool.Close() })
				s, err := NewGormStore(db)
				require.NoError(t, err)
				return s
			},
		},
	}

	for _, tc := range newStores {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			s := tc.make(t)
			now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

			// Missing task UpdateTask returns ErrTaskNotFound.
			require.ErrorIs(t, s.UpdateTask(ctx, &Task{TaskID: "999", Status: StatusRunning, UpdatedAt: now}), ErrTaskNotFound)

			taskA := &Task{Status: StatusFinalizing, CreatedAt: now, UpdatedAt: now}
			require.NoError(t, s.CreateTask(ctx, taskA))
			// Idempotent UpdateTask with unchanged fields succeeds.
			require.NoError(t, s.UpdateTask(ctx, taskA))

			// First finalize of taskA with rA1.
			taskA.Status = StatusCompleted
			taskA.ReportID = "rA1"
			taskA.HasMeasurement = true
			taskA.Summary = &ReportSummary{TotalRequests: 10, SuccessCount: 10}
			repA1 := &Report{
				SchemaVersion:  ReportSchemaVersion,
				TaskID:         taskA.TaskID,
				ReportID:       "rA1",
				Task:           BuildReportTaskSnapshot(taskA),
				Summary:        taskA.Summary,
				HasMeasurement: true,
				GeneratedAt:    now,
			}
			require.NoError(t, s.FinalizeTask(ctx, taskA, repA1))

			// Idempotent retry with same ReportID updates metrics cleanly.
			taskA.Summary = &ReportSummary{TotalRequests: 12, SuccessCount: 12}
			repA1.Summary = taskA.Summary
			require.NoError(t, s.FinalizeTask(ctx, taskA, repA1))
			gotA, err := s.GetReportByID(ctx, "rA1")
			require.NoError(t, err)
			require.Equal(t, int64(12), gotA.Summary.TotalRequests)

			// Re-finalize taskA with a new ReportID replaces old report cleanly.
			taskA.ReportID = "rA2"
			repA2 := &Report{
				SchemaVersion:  ReportSchemaVersion,
				TaskID:         taskA.TaskID,
				ReportID:       "rA2",
				Task:           BuildReportTaskSnapshot(taskA),
				Summary:        taskA.Summary,
				HasMeasurement: true,
				GeneratedAt:    now,
			}
			require.NoError(t, s.FinalizeTask(ctx, taskA, repA2))
			_, err = s.GetReportByID(ctx, "rA1")
			require.ErrorIs(t, err, ErrReportNotFound)
			gotA2, err := s.GetReportByTaskID(ctx, taskA.TaskID)
			require.NoError(t, err)
			require.Equal(t, "rA2", gotA2.ReportID)

			// Task B attempting to hijack taskA's reportID must fail and leave both intact.
			taskB := &Task{Status: StatusFinalizing, CreatedAt: now, UpdatedAt: now}
			require.NoError(t, s.CreateTask(ctx, taskB))
			taskBFinal := *taskB
			taskBFinal.Status = StatusCompleted
			taskBFinal.ReportID = "rA2"
			repHijack := &Report{
				SchemaVersion: ReportSchemaVersion,
				TaskID:        taskBFinal.TaskID,
				ReportID:      "rA2",
				Task:          BuildReportTaskSnapshot(&taskBFinal),
				GeneratedAt:   now,
			}
			require.Error(t, s.FinalizeTask(ctx, &taskBFinal, repHijack))

			// Task B must remain in StatusFinalizing, and rA2 must still belong to taskA.
			currentB, err := s.GetTask(ctx, taskB.TaskID)
			require.NoError(t, err)
			require.Equal(t, StatusFinalizing, currentB.Status)
			stillA, err := s.GetReportByID(ctx, "rA2")
			require.NoError(t, err)
			require.Equal(t, taskA.TaskID, stillA.TaskID)
		})
	}
}

func TestGormStoreContract(t *testing.T) {
	runStoreContractSuite(t, func(t *testing.T) Store {
		db, err := gorm.Open(sqlite.Open(":memory:"))
		require.NoError(t, err)
		pool, err := db.DB()
		require.NoError(t, err)
		pool.SetMaxOpenConns(1)
		t.Cleanup(func() { pool.Close() })
		s, err := NewGormStore(db)
		require.NoError(t, err)
		return s
	})
}
