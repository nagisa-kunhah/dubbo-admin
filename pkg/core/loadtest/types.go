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
	"encoding/json"
	"slices"
	"time"
)

const (
	ReportSchemaVersion = "v1"
	EngineNameK6        = "k6"
)

type TaskStatus string

const (
	StatusQueued      TaskStatus = "queued"
	StatusPreparing   TaskStatus = "preparing"
	StatusRunning     TaskStatus = "running"
	StatusStopping    TaskStatus = "stopping"
	StatusFinalizing  TaskStatus = "finalizing"
	StatusCompleted   TaskStatus = "completed"
	StatusStopped     TaskStatus = "stopped"
	StatusFailed      TaskStatus = "failed"
	StatusInterrupted TaskStatus = "interrupted"
)

type RunPhase string

const (
	PhaseNone        RunPhase = "none"
	PhasePreflight   RunPhase = "preflight"
	PhaseWarmup      RunPhase = "warmup"
	PhaseMeasurement RunPhase = "measurement"
	PhaseFinalizing  RunPhase = "finalizing"
)

type SampleOutcome string

const (
	OutcomeSuccess  SampleOutcome = "success"
	OutcomeTimeout  SampleOutcome = "timeout"
	OutcomeBizError SampleOutcome = "biz_error"
	OutcomeRPCError SampleOutcome = "rpc_error"
)

type PayloadMode string

const (
	PayloadModeFixed PayloadMode = "fixed"
	PayloadModeJSONL PayloadMode = "jsonl"
)

type LoadProfile string

const (
	LoadProfileConstantVUs LoadProfile = "constant_vus"
)

// TargetSpec identifies the Dubbo service, method, and target provider instance.
type TargetSpec struct {
	Mesh         string `json:"mesh"`
	ServiceName  string `json:"serviceName"`
	Group        string `json:"group,omitempty"`
	Version      string `json:"version,omitempty"`
	MethodName   string `json:"methodName"`
	Signature    string `json:"signature"`
	InstanceName string `json:"instanceName"`
}

// TargetSnapshot captures resolved invocation metadata frozen when the task is created.
type TargetSnapshot struct {
	TargetSpec
	AppName        string   `json:"appName,omitempty"`
	IP             string   `json:"ip,omitempty"`
	Port           int64    `json:"port,omitempty"`
	Protocol       string   `json:"protocol,omitempty"`
	Serialization  string   `json:"serialization,omitempty"`
	URL            string   `json:"url,omitempty"`
	ParameterTypes []string `json:"parameterTypes,omitempty"`
}

// LoadConfig defines concurrency, duration, warmup, and per-RPC timeout.
type LoadConfig struct {
	Profile       LoadProfile `json:"profile"`
	Concurrency   int         `json:"concurrency"`
	DurationSec   int         `json:"durationSec"`
	WarmupSec     int         `json:"warmupSec"`
	TimeoutMs     int64       `json:"timeoutMs"`
	BucketSeconds int         `json:"bucketSeconds,omitempty"`
}

// PayloadConfig stores either fixed JSON arguments or JSONL dataset lines.
type PayloadConfig struct {
	Mode        PayloadMode       `json:"mode"`
	Args        []json.RawMessage `json:"args,omitempty"`
	DatasetText string            `json:"datasetText,omitempty"`
	Attachments map[string]string `json:"attachments,omitempty"`
}

// PayloadSummary is a lightweight summary preserved in reports without full payloads.
type PayloadSummary struct {
	Mode            PayloadMode `json:"mode"`
	DatasetRows     int         `json:"datasetRows"`
	AttachmentCount int         `json:"attachmentCount"`
}

// TaskSpec holds the complete execution specification for a load test task.
type TaskSpec struct {
	Name    string        `json:"name"`
	Engine  string        `json:"engine"`
	Target  TargetSpec    `json:"target"`
	Load    LoadConfig    `json:"load"`
	Payload PayloadConfig `json:"payload"`
}

// Task represents a managed load test task and its lifecycle state.
type Task struct {
	TaskID            string         `json:"taskId"`
	ReportID          string         `json:"reportId,omitempty"`
	Name              string         `json:"name"`
	Engine            string         `json:"engine"`
	Status            TaskStatus     `json:"status"`
	Phase             RunPhase       `json:"phase"`
	QueuePosition     int            `json:"queuePosition,omitempty"`
	StopRequested     bool           `json:"stopRequested"`
	IsPartial         bool           `json:"isPartial"`
	HasMeasurement    bool           `json:"hasMeasurement"`
	ErrorMessage      string         `json:"errorMessage,omitempty"`
	CreatedBy         string         `json:"createdBy,omitempty"`
	Target            TargetSnapshot `json:"target"`
	Load              LoadConfig     `json:"load"`
	Payload           PayloadConfig  `json:"-"`
	PayloadSummary    PayloadSummary `json:"payloadSummary"`
	Summary           *ReportSummary `json:"summary,omitempty"`
	CreatedAt         time.Time      `json:"createdAt"`
	StartedAt         *time.Time     `json:"startedAt,omitempty"`
	MeasuredStartedAt *time.Time     `json:"measuredStartedAt,omitempty"`
	FinishedAt        *time.Time     `json:"finishedAt,omitempty"`
	UpdatedAt         time.Time      `json:"updatedAt"`
}

// ReportTaskSnapshot freezes task metadata inside a persisted report.
type ReportTaskSnapshot struct {
	TaskID            string         `json:"taskId"`
	Name              string         `json:"name"`
	Engine            string         `json:"engine"`
	Status            TaskStatus     `json:"status"`
	Phase             RunPhase       `json:"phase"`
	ErrorMessage      string         `json:"errorMessage,omitempty"`
	CreatedBy         string         `json:"createdBy,omitempty"`
	Target            TargetSnapshot `json:"target"`
	Load              LoadConfig     `json:"load"`
	PayloadSummary    PayloadSummary `json:"payloadSummary"`
	CreatedAt         time.Time      `json:"createdAt"`
	StartedAt         *time.Time     `json:"startedAt,omitempty"`
	MeasuredStartedAt *time.Time     `json:"measuredStartedAt,omitempty"`
	FinishedAt        *time.Time     `json:"finishedAt,omitempty"`
	UpdatedAt         time.Time      `json:"updatedAt"`
}

// ReportSummary holds aggregated metrics for the measurement phase.
type ReportSummary struct {
	TotalRequests      int64   `json:"totalRequests"`
	SuccessCount       int64   `json:"successCount"`
	FailureCount       int64   `json:"failureCount"`
	TimeoutCount       int64   `json:"timeoutCount"`
	ThroughputRPS      float64 `json:"throughputRps"`
	ErrorRate          float64 `json:"errorRate"`
	AvgLatencyMs       float64 `json:"avgLatencyMs"`
	P50LatencyMs       float64 `json:"p50LatencyMs"`
	P95LatencyMs       float64 `json:"p95LatencyMs"`
	P99LatencyMs       float64 `json:"p99LatencyMs"`
	MinLatencyMs       float64 `json:"minLatencyMs"`
	MaxLatencyMs       float64 `json:"maxLatencyMs"`
	MeasuredDurationMs int64   `json:"measuredDurationMs"`
}

// TimelineBucket represents aggregated metrics for a single time bucket.
type TimelineBucket struct {
	BucketIndex   int       `json:"bucketIndex"`
	Timestamp     time.Time `json:"timestamp"`
	TotalRequests int64     `json:"totalRequests"`
	SuccessCount  int64     `json:"successCount"`
	FailureCount  int64     `json:"failureCount"`
	TimeoutCount  int64     `json:"timeoutCount"`
	ThroughputRPS float64   `json:"throughputRps"`
	ErrorRate     float64   `json:"errorRate"`
	AvgLatencyMs  float64   `json:"avgLatencyMs"`
	P50LatencyMs  float64   `json:"p50LatencyMs"`
	P95LatencyMs  float64   `json:"p95LatencyMs"`
	P99LatencyMs  float64   `json:"p99LatencyMs"`
}

// ErrorCategoryStat aggregates failed RPCs by outcome and error code.
type ErrorCategoryStat struct {
	Outcome       SampleOutcome `json:"outcome"`
	ErrorCode     string        `json:"errorCode"`
	Count         int64         `json:"count"`
	Ratio         float64       `json:"ratio"`
	SampleMessage string        `json:"sampleMessage,omitempty"`
}

// Report is the unified structured load test report consumed by UI, exports, and future AI analysis.
type Report struct {
	SchemaVersion    string              `json:"schemaVersion"`
	ReportID         string              `json:"reportId"`
	TaskID           string              `json:"taskId"`
	IsPartial        bool                `json:"isPartial"`
	HasMeasurement   bool                `json:"hasMeasurement"`
	Live             bool                `json:"live"`
	Task             ReportTaskSnapshot  `json:"task"`
	Summary          *ReportSummary      `json:"summary,omitempty"`
	Timeline         []TimelineBucket    `json:"timeline"`
	Errors           []ErrorCategoryStat `json:"errors"`
	ExportStatus     string              `json:"exportStatus,omitempty"`
	AIAnalysisStatus string              `json:"aiAnalysisStatus,omitempty"`
	GeneratedAt      time.Time           `json:"generatedAt"`
}

// Sample is a normalized RPC completion observation emitted by any load test engine.
type Sample struct {
	CompletedAt time.Time
	LatencyMs   float64
	Phase       RunPhase
	Outcome     SampleOutcome
	ErrorCode   string
	ErrorMsg    string
}

// EngineInfo describes a registered engine and its readiness.
type EngineInfo struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Available   bool   `json:"available"`
	Version     string `json:"version,omitempty"`
	Message     string `json:"message,omitempty"`
}

// EnginesMetaResponse reports registered engines, limits, and storage persistence.
type EnginesMetaResponse struct {
	Persistent         bool         `json:"persistent"`
	MaxQueueSize       int          `json:"maxQueueSize"`
	MaxConcurrency     int          `json:"maxConcurrency"`
	MaxDurationSeconds int          `json:"maxDurationSeconds"`
	MaxWarmupSeconds   int          `json:"maxWarmupSeconds"`
	Engines            []EngineInfo `json:"engines"`
}

// ListTasksFilter filters task history queries.
type ListTasksFilter struct {
	Mesh        string
	ServiceName string
	Group       string
	Version     string
	Status      TaskStatus
	PageOffset  int
	PageSize    int
}

// TaskPageResult is a paginated list of tasks.
type TaskPageResult struct {
	Total int64   `json:"total"`
	Items []*Task `json:"items"`
}

func BuildReportTaskSnapshot(task *Task) ReportTaskSnapshot {
	if task == nil {
		return ReportTaskSnapshot{}
	}
	target := task.Target
	target.ParameterTypes = slices.Clone(task.Target.ParameterTypes)
	return ReportTaskSnapshot{
		TaskID:            task.TaskID,
		Name:              task.Name,
		Engine:            task.Engine,
		Status:            task.Status,
		Phase:             task.Phase,
		ErrorMessage:      task.ErrorMessage,
		CreatedBy:         task.CreatedBy,
		Target:            target,
		Load:              task.Load,
		PayloadSummary:    task.PayloadSummary,
		CreatedAt:         task.CreatedAt.UTC(),
		StartedAt:         cloneTimePtr(task.StartedAt),
		MeasuredStartedAt: cloneTimePtr(task.MeasuredStartedAt),
		FinishedAt:        cloneTimePtr(task.FinishedAt),
		UpdatedAt:         task.UpdatedAt.UTC(),
	}
}

func cloneTimePtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	utc := t.UTC()
	return &utc
}
