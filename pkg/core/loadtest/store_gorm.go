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
	"errors"
	"fmt"
	"sort"
	"strconv"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

// longText stores larger JSON payloads as MEDIUMTEXT on MySQL (avoiding the 64 KiB TEXT cap)
// and TEXT on PostgreSQL/SQLite.
type longText string

func (longText) GormDataType() string {
	return "text"
}

func (longText) GormDBDataType(db *gorm.DB, _ *schema.Field) string {
	switch db.Dialector.Name() {
	case "mysql":
		return "MEDIUMTEXT"
	default:
		return "TEXT"
	}
}

type taskRecord struct {
	TaskID             int64      `gorm:"primaryKey;autoIncrement"`
	ReportID           string     `gorm:"size:64;index"`
	Name               string     `gorm:"size:255;not null"`
	Engine             string     `gorm:"size:64;not null"`
	Mesh               string     `gorm:"size:128;index:idx_loadtest_task_service,priority:1;not null"`
	ServiceName        string     `gorm:"size:255;index:idx_loadtest_task_service,priority:2;not null"`
	ServiceGroup       string     `gorm:"size:128;index:idx_loadtest_task_service,priority:3"`
	ServiceVersion     string     `gorm:"size:128;index:idx_loadtest_task_service,priority:4"`
	MethodName         string     `gorm:"size:255;not null"`
	InstanceName       string     `gorm:"size:255;not null"`
	Status             string     `gorm:"size:32;index;not null"`
	Phase              string     `gorm:"size:32;not null"`
	StopRequested      bool       `gorm:"not null"`
	IsPartial          bool       `gorm:"not null"`
	HasMeasurement     bool       `gorm:"not null"`
	ErrorMessage       string     `gorm:"type:text"`
	CreatedBy          string     `gorm:"size:128"`
	TargetSnapshotJSON string     `gorm:"type:text;not null"`
	LoadConfigJSON     string     `gorm:"type:text;not null"`
	PayloadSummaryJSON string     `gorm:"type:text;not null"`
	SummaryJSON        string     `gorm:"type:text"`
	CreatedAt          time.Time  `gorm:"index;not null"`
	StartedAt          *time.Time `gorm:""`
	MeasuredStartedAt  *time.Time `gorm:""`
	FinishedAt         *time.Time `gorm:""`
	UpdatedAt          time.Time  `gorm:"not null"`
}

func (taskRecord) TableName() string { return "loadtest_tasks" }

type reportRecord struct {
	ReportID           string    `gorm:"primaryKey;size:64"`
	TaskID             int64     `gorm:"uniqueIndex;not null"`
	SchemaVersion      string    `gorm:"size:32;not null"`
	IsPartial          bool      `gorm:"not null"`
	HasMeasurement     bool      `gorm:"not null"`
	TaskSnapshotJSON   longText  `gorm:"not null"`
	TimelineJSON       longText  `gorm:"not null"`
	ErrorsJSON         longText  `gorm:"not null"`
	TotalRequests      int64     `gorm:"not null"`
	SuccessCount       int64     `gorm:"not null"`
	FailureCount       int64     `gorm:"not null"`
	TimeoutCount       int64     `gorm:"not null"`
	ThroughputRPS      float64   `gorm:"not null"`
	ErrorRate          float64   `gorm:"not null"`
	AvgLatencyMs       float64   `gorm:"not null"`
	P50LatencyMs       float64   `gorm:"not null"`
	P95LatencyMs       float64   `gorm:"not null"`
	P99LatencyMs       float64   `gorm:"not null"`
	MinLatencyMs       float64   `gorm:"not null"`
	MaxLatencyMs       float64   `gorm:"not null"`
	MeasuredDurationMs int64     `gorm:"not null"`
	ExportStatus       string    `gorm:"size:32"`
	AIAnalysisStatus   string    `gorm:"size:32"`
	GeneratedAt        time.Time `gorm:"not null"`
}

func (reportRecord) TableName() string { return "loadtest_reports" }

// GormStore persists load test tasks and reports in MySQL or PostgreSQL via GORM.
type GormStore struct {
	db *gorm.DB
}

var _ Store = (*GormStore)(nil)

// NewGormStore initializes the GORM store and auto-migrates dedicated load test tables.
func NewGormStore(db *gorm.DB) (*GormStore, error) {
	if db == nil {
		return nil, fmt.Errorf("gorm db is nil")
	}
	if err := db.AutoMigrate(&taskRecord{}, &reportRecord{}); err != nil {
		return nil, fmt.Errorf("auto-migrate loadtest tables failed: %w", err)
	}
	return &GormStore{db: db}, nil
}

func (s *GormStore) IsPersistent() bool {
	return true
}

func (s *GormStore) CreateTask(ctx context.Context, task *Task) error {
	if task == nil || task.TaskID != "" {
		return fmt.Errorf("new task must have no ID")
	}
	rec, err := toTaskRecord(task)
	if err != nil {
		return err
	}
	if err := s.db.WithContext(ctx).Create(rec).Error; err != nil {
		return err
	}
	task.TaskID = strconv.FormatInt(rec.TaskID, 10)
	return nil
}

func (s *GormStore) UpdateTask(ctx context.Context, task *Task) error {
	if task == nil {
		return fmt.Errorf("task is nil")
	}
	id, ok := parseTaskID(task.TaskID)
	if !ok {
		return ErrTaskNotFound
	}
	rec, err := toTaskRecord(task)
	if err != nil {
		return err
	}
	tx := s.db.WithContext(ctx).Model(&taskRecord{}).Where("task_id = ?", id).Updates(map[string]any{
		"report_id":            rec.ReportID,
		"status":               rec.Status,
		"phase":                rec.Phase,
		"stop_requested":       rec.StopRequested,
		"is_partial":           rec.IsPartial,
		"has_measurement":      rec.HasMeasurement,
		"error_message":        rec.ErrorMessage,
		"target_snapshot_json": rec.TargetSnapshotJSON,
		"summary_json":         rec.SummaryJSON,
		"started_at":           rec.StartedAt,
		"measured_started_at":  rec.MeasuredStartedAt,
		"finished_at":          rec.FinishedAt,
		"updated_at":           rec.UpdatedAt,
	})
	if tx.Error != nil {
		return tx.Error
	}
	if tx.RowsAffected == 0 {
		var count int64
		if err := s.db.WithContext(ctx).Model(&taskRecord{}).Where("task_id = ?", id).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			return ErrTaskNotFound
		}
	}
	return nil
}

func (s *GormStore) GetTask(ctx context.Context, taskID string) (*Task, error) {
	id, ok := parseTaskID(taskID)
	if !ok {
		return nil, ErrTaskNotFound
	}
	var rec taskRecord
	err := s.db.WithContext(ctx).Where("task_id = ?", id).First(&rec).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrTaskNotFound
	}
	if err != nil {
		return nil, err
	}
	return fromTaskRecord(&rec)
}

func (s *GormStore) ListTasks(ctx context.Context, filter ListTasksFilter) (*TaskPageResult, error) {
	query := s.db.WithContext(ctx).Model(&taskRecord{})
	if filter.Mesh != "" {
		query = query.Where("mesh = ?", filter.Mesh)
	}
	if filter.ServiceName != "" {
		query = query.Where("service_name = ?", filter.ServiceName)
	}
	if filter.Group != "" {
		query = query.Where("service_group = ?", filter.Group)
	}
	if filter.Version != "" {
		query = query.Where("service_version = ?", filter.Version)
	}
	if filter.Status != "" {
		query = query.Where("status = ?", string(filter.Status))
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, err
	}

	offset, pageSize := normalizeListPagination(filter.PageOffset, filter.PageSize)

	var records []taskRecord
	if err := query.Order("created_at DESC, task_id DESC").Offset(offset).Limit(pageSize).Find(&records).Error; err != nil {
		return nil, err
	}

	items := make([]*Task, 0, len(records))
	for i := range records {
		t, err := fromTaskRecord(&records[i])
		if err != nil {
			return nil, err
		}
		items = append(items, t)
	}
	return &TaskPageResult{Total: total, Items: items}, nil
}

func (s *GormStore) FinalizeTask(ctx context.Context, task *Task, report *Report) error {
	if err := validateFinalization(task, report); err != nil {
		return err
	}

	taskSnapBytes, err := json.Marshal(report.Task)
	if err != nil {
		return err
	}
	timelineBytes, err := json.Marshal(normalizeTimeline(report.Timeline))
	if err != nil {
		return err
	}
	errorsBytes, err := json.Marshal(normalizeErrorStats(report.Errors))
	if err != nil {
		return err
	}

	id, ok := parseTaskID(report.TaskID)
	if !ok {
		return ErrTaskNotFound
	}
	rec := reportRecord{
		ReportID:         report.ReportID,
		TaskID:           id,
		SchemaVersion:    report.SchemaVersion,
		IsPartial:        report.IsPartial,
		HasMeasurement:   report.HasMeasurement,
		TaskSnapshotJSON: longText(taskSnapBytes),
		TimelineJSON:     longText(timelineBytes),
		ErrorsJSON:       longText(errorsBytes),
		ExportStatus:     report.ExportStatus,
		AIAnalysisStatus: report.AIAnalysisStatus,
		GeneratedAt:      report.GeneratedAt.UTC(),
	}
	if report.Summary != nil {
		rec.TotalRequests = report.Summary.TotalRequests
		rec.SuccessCount = report.Summary.SuccessCount
		rec.FailureCount = report.Summary.FailureCount
		rec.TimeoutCount = report.Summary.TimeoutCount
		rec.ThroughputRPS = report.Summary.ThroughputRPS
		rec.ErrorRate = report.Summary.ErrorRate
		rec.AvgLatencyMs = report.Summary.AvgLatencyMs
		rec.P50LatencyMs = report.Summary.P50LatencyMs
		rec.P95LatencyMs = report.Summary.P95LatencyMs
		rec.P99LatencyMs = report.Summary.P99LatencyMs
		rec.MinLatencyMs = report.Summary.MinLatencyMs
		rec.MaxLatencyMs = report.Summary.MaxLatencyMs
		rec.MeasuredDurationMs = report.Summary.MeasuredDurationMs
	}

	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := (&GormStore{db: tx}).UpdateTask(ctx, task); err != nil {
			return err
		}

		var existing []reportRecord
		if err := tx.Select("report_id", "task_id").
			Where("report_id = ? OR task_id = ?", rec.ReportID, rec.TaskID).
			Find(&existing).Error; err != nil {
			return err
		}
		var byTask *reportRecord
		for i := range existing {
			if existing[i].ReportID == rec.ReportID && existing[i].TaskID != rec.TaskID {
				return fmt.Errorf("loadtest: report %q already belongs to task %d", rec.ReportID, existing[i].TaskID)
			}
			if existing[i].TaskID == rec.TaskID {
				byTask = &existing[i]
			}
		}
		if byTask == nil {
			return tx.Create(&rec).Error
		}
		if byTask.ReportID == rec.ReportID {
			return tx.Model(&reportRecord{}).
				Where("report_id = ? AND task_id = ?", rec.ReportID, rec.TaskID).
				Updates(map[string]any{
					"schema_version":       rec.SchemaVersion,
					"is_partial":           rec.IsPartial,
					"has_measurement":      rec.HasMeasurement,
					"task_snapshot_json":   rec.TaskSnapshotJSON,
					"timeline_json":        rec.TimelineJSON,
					"errors_json":          rec.ErrorsJSON,
					"total_requests":       rec.TotalRequests,
					"success_count":        rec.SuccessCount,
					"failure_count":        rec.FailureCount,
					"timeout_count":        rec.TimeoutCount,
					"throughput_rps":       rec.ThroughputRPS,
					"error_rate":           rec.ErrorRate,
					"avg_latency_ms":       rec.AvgLatencyMs,
					"p50_latency_ms":       rec.P50LatencyMs,
					"p95_latency_ms":       rec.P95LatencyMs,
					"p99_latency_ms":       rec.P99LatencyMs,
					"min_latency_ms":       rec.MinLatencyMs,
					"max_latency_ms":       rec.MaxLatencyMs,
					"measured_duration_ms": rec.MeasuredDurationMs,
					"export_status":        rec.ExportStatus,
					"ai_analysis_status":   rec.AIAnalysisStatus,
					"generated_at":         rec.GeneratedAt,
				}).Error
		}
		if err := tx.Where("report_id = ? AND task_id = ?", byTask.ReportID, rec.TaskID).Delete(&reportRecord{}).Error; err != nil {
			return err
		}
		return tx.Create(&rec).Error
	})
}

func (s *GormStore) GetReportByTaskID(ctx context.Context, taskID string) (*Report, error) {
	id, ok := parseTaskID(taskID)
	if !ok {
		return nil, ErrReportNotFound
	}
	var rec reportRecord
	err := s.db.WithContext(ctx).Where("task_id = ?", id).First(&rec).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrReportNotFound
	}
	if err != nil {
		return nil, err
	}
	return s.hydrateReport(&rec)
}

func (s *GormStore) GetReportByID(ctx context.Context, reportID string) (*Report, error) {
	if reportID == "" {
		return nil, ErrReportNotFound
	}
	var rec reportRecord
	err := s.db.WithContext(ctx).Where("report_id = ?", reportID).First(&rec).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrReportNotFound
	}
	if err != nil {
		return nil, err
	}
	return s.hydrateReport(&rec)
}

func (s *GormStore) hydrateReport(rec *reportRecord) (*Report, error) {
	var taskSnap ReportTaskSnapshot
	if err := json.Unmarshal([]byte(rec.TaskSnapshotJSON), &taskSnap); err != nil {
		return nil, err
	}

	timeline := make([]TimelineBucket, 0)
	if rec.TimelineJSON != "" {
		if err := json.Unmarshal([]byte(rec.TimelineJSON), &timeline); err != nil {
			return nil, err
		}
		timeline = normalizeTimeline(timeline)
	}

	errStats := make([]ErrorCategoryStat, 0)
	if rec.ErrorsJSON != "" {
		if err := json.Unmarshal([]byte(rec.ErrorsJSON), &errStats); err != nil {
			return nil, err
		}
		errStats = normalizeErrorStats(errStats)
	}

	report := &Report{
		SchemaVersion:    rec.SchemaVersion,
		ReportID:         rec.ReportID,
		TaskID:           strconv.FormatInt(rec.TaskID, 10),
		IsPartial:        rec.IsPartial,
		HasMeasurement:   rec.HasMeasurement,
		Live:             false,
		Task:             taskSnap,
		Timeline:         timeline,
		Errors:           errStats,
		ExportStatus:     rec.ExportStatus,
		AIAnalysisStatus: rec.AIAnalysisStatus,
		GeneratedAt:      rec.GeneratedAt.UTC(),
	}
	if rec.HasMeasurement {
		report.Summary = &ReportSummary{
			TotalRequests:      rec.TotalRequests,
			SuccessCount:       rec.SuccessCount,
			FailureCount:       rec.FailureCount,
			TimeoutCount:       rec.TimeoutCount,
			ThroughputRPS:      rec.ThroughputRPS,
			ErrorRate:          rec.ErrorRate,
			AvgLatencyMs:       rec.AvgLatencyMs,
			P50LatencyMs:       rec.P50LatencyMs,
			P95LatencyMs:       rec.P95LatencyMs,
			P99LatencyMs:       rec.P99LatencyMs,
			MinLatencyMs:       rec.MinLatencyMs,
			MaxLatencyMs:       rec.MaxLatencyMs,
			MeasuredDurationMs: rec.MeasuredDurationMs,
		}
	}
	return report, nil
}

func (s *GormStore) MarkIncompleteTasksInterrupted(ctx context.Context, reason string) (int64, error) {
	nonTerminal := NonTerminalStatuses()
	statuses := make([]string, 0, len(nonTerminal))
	for _, st := range nonTerminal {
		statuses = append(statuses, string(st))
	}
	now := time.Now().UTC()
	tx := s.db.WithContext(ctx).Model(&taskRecord{}).
		Where("status IN ?", statuses).
		Updates(map[string]any{
			"status":        string(StatusInterrupted),
			"is_partial":    true,
			"error_message": gorm.Expr("CASE WHEN error_message = '' OR error_message IS NULL THEN ? ELSE error_message END", reason),
			"finished_at":   &now,
			"updated_at":    now,
		})
	return tx.RowsAffected, tx.Error
}

// Accept only canonical positive decimal IDs, matching the in-memory store's keys.
func parseTaskID(s string) (int64, bool) {
	id, err := strconv.ParseInt(s, 10, 64)
	return id, err == nil && id > 0 && strconv.FormatInt(id, 10) == s
}

func normalizeTimeline(src []TimelineBucket) []TimelineBucket {
	out := make([]TimelineBucket, len(src))
	for i, b := range src {
		b.Timestamp = b.Timestamp.UTC()
		out[i] = b
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].BucketIndex < out[j].BucketIndex
	})
	return out
}

func normalizeErrorStats(src []ErrorCategoryStat) []ErrorCategoryStat {
	out := make([]ErrorCategoryStat, len(src))
	copy(out, src)
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		if out[i].Outcome != out[j].Outcome {
			return out[i].Outcome < out[j].Outcome
		}
		return out[i].ErrorCode < out[j].ErrorCode
	})
	return out
}

func toTaskRecord(task *Task) (*taskRecord, error) {
	if task == nil {
		return nil, fmt.Errorf("task is nil")
	}
	targetJSON, err := json.Marshal(task.Target)
	if err != nil {
		return nil, err
	}
	loadJSON, err := json.Marshal(task.Load)
	if err != nil {
		return nil, err
	}
	payloadSummaryJSON, err := json.Marshal(task.PayloadSummary)
	if err != nil {
		return nil, err
	}
	var summaryJSON string
	if task.Summary != nil {
		b, err := json.Marshal(task.Summary)
		if err != nil {
			return nil, err
		}
		summaryJSON = string(b)
	}
	return &taskRecord{
		ReportID:           task.ReportID,
		Name:               task.Name,
		Engine:             task.Engine,
		Mesh:               task.Target.Mesh,
		ServiceName:        task.Target.ServiceName,
		ServiceGroup:       task.Target.Group,
		ServiceVersion:     task.Target.Version,
		MethodName:         task.Target.MethodName,
		InstanceName:       task.Target.InstanceName,
		Status:             string(task.Status),
		Phase:              string(task.Phase),
		StopRequested:      task.StopRequested,
		IsPartial:          task.IsPartial,
		HasMeasurement:     task.HasMeasurement,
		ErrorMessage:       task.ErrorMessage,
		CreatedBy:          task.CreatedBy,
		TargetSnapshotJSON: string(targetJSON),
		LoadConfigJSON:     string(loadJSON),
		PayloadSummaryJSON: string(payloadSummaryJSON),
		SummaryJSON:        summaryJSON,
		CreatedAt:          task.CreatedAt.UTC(),
		StartedAt:          cloneTimePtr(task.StartedAt),
		MeasuredStartedAt:  cloneTimePtr(task.MeasuredStartedAt),
		FinishedAt:         cloneTimePtr(task.FinishedAt),
		UpdatedAt:          task.UpdatedAt.UTC(),
	}, nil
}

func fromTaskRecord(rec *taskRecord) (*Task, error) {
	var target TargetSnapshot
	if err := json.Unmarshal([]byte(rec.TargetSnapshotJSON), &target); err != nil {
		return nil, err
	}
	var loadCfg LoadConfig
	if err := json.Unmarshal([]byte(rec.LoadConfigJSON), &loadCfg); err != nil {
		return nil, err
	}
	var payloadSummary PayloadSummary
	if err := json.Unmarshal([]byte(rec.PayloadSummaryJSON), &payloadSummary); err != nil {
		return nil, err
	}
	var summary *ReportSummary
	if rec.SummaryJSON != "" {
		var s ReportSummary
		if err := json.Unmarshal([]byte(rec.SummaryJSON), &s); err != nil {
			return nil, err
		}
		summary = &s
	}
	return &Task{
		TaskID:            strconv.FormatInt(rec.TaskID, 10),
		ReportID:          rec.ReportID,
		Name:              rec.Name,
		Engine:            rec.Engine,
		Status:            TaskStatus(rec.Status),
		Phase:             RunPhase(rec.Phase),
		StopRequested:     rec.StopRequested,
		IsPartial:         rec.IsPartial,
		HasMeasurement:    rec.HasMeasurement,
		ErrorMessage:      rec.ErrorMessage,
		CreatedBy:         rec.CreatedBy,
		Target:            target,
		Load:              loadCfg,
		PayloadSummary:    payloadSummary,
		Summary:           summary,
		CreatedAt:         rec.CreatedAt.UTC(),
		StartedAt:         cloneTimePtr(rec.StartedAt),
		MeasuredStartedAt: cloneTimePtr(rec.MeasuredStartedAt),
		FinishedAt:        cloneTimePtr(rec.FinishedAt),
		UpdatedAt:         rec.UpdatedAt.UTC(),
	}, nil
}
