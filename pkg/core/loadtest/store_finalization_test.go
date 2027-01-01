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
	for _, model := range []any{&reportRecord{}, &reportBucketRecord{}, &reportErrorRecord{}} {
		var count int64
		require.NoError(t, db.Model(model).Count(&count).Error)
		require.Zero(t, count)
	}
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
