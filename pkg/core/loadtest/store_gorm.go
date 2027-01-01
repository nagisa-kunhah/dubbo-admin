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
	"strconv"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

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
	TaskSnapshotJSON   string    `gorm:"type:text;not null"`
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

type reportBucketRecord struct {
	ID            uint      `gorm:"primaryKey;autoIncrement"`
	ReportID      string    `gorm:"size:64;index:idx_loadtest_bucket_report,priority:1;not null"`
	BucketIndex   int       `gorm:"index:idx_loadtest_bucket_report,priority:2;not null"`
	Timestamp     time.Time `gorm:"not null"`
	TotalRequests int64     `gorm:"not null"`
	SuccessCount  int64     `gorm:"not null"`
	FailureCount  int64     `gorm:"not null"`
	TimeoutCount  int64     `gorm:"not null"`
	ThroughputRPS float64   `gorm:"not null"`
	ErrorRate     float64   `gorm:"not null"`
	AvgLatencyMs  float64   `gorm:"not null"`
	P50LatencyMs  float64   `gorm:"not null"`
	P95LatencyMs  float64   `gorm:"not null"`
	P99LatencyMs  float64   `gorm:"not null"`
}

func (reportBucketRecord) TableName() string { return "loadtest_report_buckets" }

type reportErrorRecord struct {
	ID            uint    `gorm:"primaryKey;autoIncrement"`
	ReportID      string  `gorm:"size:64;index;not null"`
	Outcome       string  `gorm:"size:32;not null"`
	ErrorCode     string  `gorm:"size:128;not null"`
	Count         int64   `gorm:"not null"`
	Ratio         float64 `gorm:"not null"`
	SampleMessage string  `gorm:"type:text"`
}

func (reportErrorRecord) TableName() string { return "loadtest_report_errors" }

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
	if err := db.AutoMigrate(&taskRecord{}, &reportRecord{}, &reportBucketRecord{}, &reportErrorRecord{}); err != nil {
		return nil, fmt.Errorf("auto-migrate loadtest tables failed: %w", err)
	}
	return &GormStore{db: db}, nil
}

func (s *GormStore) IsPersistent() bool {
	return true
}

func (s *GormStore) CreateTask(ctx context.Context, task *Task) error {
	rec, err := toTaskRecord(task)
	if err != nil {
		return err
	}
	if task.TaskID != "" {
		return fmt.Errorf("new task must have no ID")
	}
	if err := s.db.WithContext(ctx).Create(rec).Error; err != nil {
		return err
	}
	task.TaskID = strconv.FormatInt(rec.TaskID, 10)
	return nil
}

func (s *GormStore) UpdateTask(ctx context.Context, task *Task) error {
	rec, err := toTaskRecord(task)
	if err != nil {
		return err
	}
	id, ok := parseTaskID(task.TaskID)
	if !ok {
		return ErrTaskNotFound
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
		return ErrTaskNotFound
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

	offset := filter.PageOffset
	if offset < 0 {
		offset = 0
	}
	pageSize := filter.PageSize
	if pageSize <= 0 {
		pageSize = 20
	}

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

func (s *GormStore) SaveReport(ctx context.Context, report *Report) error {
	if report == nil || report.ReportID == "" || report.TaskID == "" {
		return fmt.Errorf("report, reportId, or taskId is empty")
	}

	taskSnapBytes, err := json.Marshal(report.Task)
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
		TaskSnapshotJSON: string(taskSnapBytes),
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
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "report_id"}},
			UpdateAll: true,
		}).Create(&rec).Error; err != nil {
			return err
		}

		if err := tx.Where("report_id = ?", report.ReportID).Delete(&reportBucketRecord{}).Error; err != nil {
			return err
		}
		if len(report.Timeline) > 0 {
			buckets := make([]reportBucketRecord, 0, len(report.Timeline))
			for _, b := range report.Timeline {
				buckets = append(buckets, reportBucketRecord{
					ReportID:      report.ReportID,
					BucketIndex:   b.BucketIndex,
					Timestamp:     b.Timestamp.UTC(),
					TotalRequests: b.TotalRequests,
					SuccessCount:  b.SuccessCount,
					FailureCount:  b.FailureCount,
					TimeoutCount:  b.TimeoutCount,
					ThroughputRPS: b.ThroughputRPS,
					ErrorRate:     b.ErrorRate,
					AvgLatencyMs:  b.AvgLatencyMs,
					P50LatencyMs:  b.P50LatencyMs,
					P95LatencyMs:  b.P95LatencyMs,
					P99LatencyMs:  b.P99LatencyMs,
				})
			}
			if err := tx.CreateInBatches(&buckets, 200).Error; err != nil {
				return err
			}
		}

		if err := tx.Where("report_id = ?", report.ReportID).Delete(&reportErrorRecord{}).Error; err != nil {
			return err
		}
		if len(report.Errors) > 0 {
			errs := make([]reportErrorRecord, 0, len(report.Errors))
			for _, e := range report.Errors {
				errs = append(errs, reportErrorRecord{
					ReportID:      report.ReportID,
					Outcome:       string(e.Outcome),
					ErrorCode:     e.ErrorCode,
					Count:         e.Count,
					Ratio:         e.Ratio,
					SampleMessage: e.SampleMessage,
				})
			}
			if err := tx.CreateInBatches(&errs, 200).Error; err != nil {
				return err
			}
		}

		return nil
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
	return s.hydrateReport(ctx, &rec)
}

func (s *GormStore) GetReportByID(ctx context.Context, reportID string) (*Report, error) {
	var rec reportRecord
	err := s.db.WithContext(ctx).Where("report_id = ?", reportID).First(&rec).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrReportNotFound
	}
	if err != nil {
		return nil, err
	}
	return s.hydrateReport(ctx, &rec)
}

func (s *GormStore) hydrateReport(ctx context.Context, rec *reportRecord) (*Report, error) {
	var taskSnap ReportTaskSnapshot
	if err := json.Unmarshal([]byte(rec.TaskSnapshotJSON), &taskSnap); err != nil {
		return nil, err
	}

	var bucketRecs []reportBucketRecord
	if err := s.db.WithContext(ctx).Where("report_id = ?", rec.ReportID).Order("bucket_index ASC").Find(&bucketRecs).Error; err != nil {
		return nil, err
	}
	timeline := make([]TimelineBucket, 0, len(bucketRecs))
	for _, b := range bucketRecs {
		timeline = append(timeline, TimelineBucket{
			BucketIndex:   b.BucketIndex,
			Timestamp:     b.Timestamp.UTC(),
			TotalRequests: b.TotalRequests,
			SuccessCount:  b.SuccessCount,
			FailureCount:  b.FailureCount,
			TimeoutCount:  b.TimeoutCount,
			ThroughputRPS: b.ThroughputRPS,
			ErrorRate:     b.ErrorRate,
			AvgLatencyMs:  b.AvgLatencyMs,
			P50LatencyMs:  b.P50LatencyMs,
			P95LatencyMs:  b.P95LatencyMs,
			P99LatencyMs:  b.P99LatencyMs,
		})
	}

	var errRecs []reportErrorRecord
	if err := s.db.WithContext(ctx).Where("report_id = ?", rec.ReportID).Order("count DESC, outcome ASC, error_code ASC").Find(&errRecs).Error; err != nil {
		return nil, err
	}
	errStats := make([]ErrorCategoryStat, 0, len(errRecs))
	for _, e := range errRecs {
		errStats = append(errStats, ErrorCategoryStat{
			Outcome:       SampleOutcome(e.Outcome),
			ErrorCode:     e.ErrorCode,
			Count:         e.Count,
			Ratio:         e.Ratio,
			SampleMessage: e.SampleMessage,
		})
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
	statuses := make([]string, 0, len(NonTerminalStatuses()))
	for _, st := range NonTerminalStatuses() {
		statuses = append(statuses, string(st))
	}
	now := time.Now().UTC()
	tx := s.db.WithContext(ctx).Model(&taskRecord{}).
		Where("status IN ?", statuses).
		Updates(map[string]any{
			"status":        string(StatusInterrupted),
			"is_partial":    true,
			"error_message": reason,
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
