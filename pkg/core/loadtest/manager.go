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
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/apache/dubbo-admin/pkg/common/bizerror"
	loadtestcfg "github.com/apache/dubbo-admin/pkg/config/loadtest"
	"github.com/apache/dubbo-admin/pkg/core/logger"
)

const (
	maxTaskNameLength = 255
	maxTimeoutMs      = 60000
	maxBucketSeconds  = 3600
	maxPageSize       = 100
)

type queuedItem struct {
	taskID       string
	datasetLines []string
}

type activeExecution struct {
	task       *Task
	reportID   string
	aggregator *Aggregator
	cancel     context.CancelFunc
}

// Manager orchestrates single-active FIFO queuing, state transitions, graceful stop,
// live report snapshots, and crash recovery for load test tasks.
type Manager struct {
	cfg      *loadtestcfg.Config
	store    Store
	registry *EngineRegistry
	resolver TargetResolver

	mu           sync.Mutex
	queue        []*queuedItem
	active       *activeExecution
	notifyCh     chan struct{}
	stopCh       <-chan struct{}
	shuttingDown bool

	startOnce sync.Once
	doneCh    chan struct{}
}

func NewManager(cfg *loadtestcfg.Config, store Store, registry *EngineRegistry, resolver TargetResolver) *Manager {
	if cfg == nil {
		cfg = loadtestcfg.Default()
	}
	if store == nil {
		store = NewMemoryStore()
	}
	if registry == nil {
		registry = NewEngineRegistry()
	}
	return &Manager{
		cfg:      cfg,
		store:    store,
		registry: registry,
		resolver: resolver,
		notifyCh: make(chan struct{}, 1),
		doneCh:   make(chan struct{}),
	}
}

// EnginesMeta returns available engines, limits, and persistence mode.
func (m *Manager) EnginesMeta(ctx context.Context) *EnginesMetaResponse {
	return &EnginesMetaResponse{
		Persistent:         m.store.IsPersistent(),
		MaxQueueSize:       m.cfg.MaxQueueSize,
		MaxConcurrency:     m.cfg.MaxConcurrency,
		MaxDurationSeconds: m.cfg.MaxDurationSeconds,
		MaxWarmupSeconds:   m.cfg.MaxWarmupSeconds,
		Engines:            m.registry.List(ctx),
	}
}

// RecoverInterrupted marks any non-terminal tasks left over from a previous Admin process as interrupted.
func (m *Manager) RecoverInterrupted(ctx context.Context) (int64, error) {
	return m.store.MarkIncompleteTasksInterrupted(ctx, "admin restarted before task completed")
}

// CreateTask validates the spec, resolves target metadata, persists the task, and enqueues it.
func (m *Manager) CreateTask(ctx context.Context, spec TaskSpec, createdBy string) (*Task, error) {
	if !m.cfg.Enabled {
		return nil, bizerror.New(bizerror.InvalidArgument, "load testing is disabled")
	}

	m.mu.Lock()
	if m.isShuttingDownLocked() {
		m.mu.Unlock()
		return nil, bizerror.New(bizerror.InternalError, "admin is shutting down; cannot create new load test task")
	}
	m.mu.Unlock()

	normalized, err := m.normalizeAndValidateSpec(spec)
	if err != nil {
		return nil, err
	}

	eng, ok := m.registry.Get(normalized.Engine)
	if !ok {
		return nil, bizerror.New(bizerror.InvalidArgument, fmt.Sprintf("unsupported load test engine %q", normalized.Engine))
	}
	avail := eng.CheckAvailability(ctx)
	if !avail.Available {
		msg := avail.Message
		if msg == "" {
			msg = fmt.Sprintf("engine %s is not available", normalized.Engine)
		}
		return nil, bizerror.New(bizerror.InvalidArgument, msg)
	}
	if err := eng.Validate(&normalized); err != nil {
		return nil, bizerror.New(bizerror.InvalidArgument, err.Error())
	}

	if m.resolver == nil {
		return nil, bizerror.New(bizerror.InternalError, "target resolver is not configured")
	}
	targetSnapshot, err := m.resolver.Resolve(ctx, normalized.Target)
	if err != nil {
		return nil, err
	}

	datasetLines, payloadSummary, err := PrepareDatasetLines(targetSnapshot.ParameterTypes, normalized.Payload)
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	taskName := strings.TrimSpace(normalized.Name)
	if taskName == "" {
		taskName = fmt.Sprintf("%s.%s", targetSnapshot.ServiceName, targetSnapshot.MethodName)
	}

	if utf8.RuneCountInString(taskName) > maxTaskNameLength {
		return nil, bizerror.New(bizerror.InvalidArgument, "generated task name exceeds 255 characters, specify a shorter name")
	}
	task := &Task{
		Name:           taskName,
		Engine:         normalized.Engine,
		Status:         StatusQueued,
		Phase:          PhaseNone,
		CreatedBy:      strings.TrimSpace(createdBy),
		Target:         *targetSnapshot,
		Load:           normalized.Load,
		Payload:        normalized.Payload,
		PayloadSummary: payloadSummary,
		CreatedAt:      now,
		UpdatedAt:      now,
	}

	m.mu.Lock()
	if m.isShuttingDownLocked() {
		m.mu.Unlock()
		return nil, bizerror.New(bizerror.InternalError, "admin is shutting down; cannot create new load test task")
	}
	if len(m.queue) >= m.cfg.MaxQueueSize {
		m.mu.Unlock()
		return nil, bizerror.New(
			bizerror.InvalidArgument,
			fmt.Sprintf("load test queue is full (max %d)", m.cfg.MaxQueueSize),
		)
	}
	if err := m.store.CreateTask(ctx, task); err != nil {
		m.mu.Unlock()
		return nil, err
	}
	m.queue = append(m.queue, &queuedItem{
		taskID:       task.TaskID,
		datasetLines: datasetLines,
	})
	queuePos := len(m.queue)
	m.mu.Unlock()

	m.signalWorker()

	out, err := cloneTask(task)
	if err != nil {
		return task, nil
	}
	out.QueuePosition = queuePos
	return out, nil
}

func (m *Manager) normalizeAndValidateSpec(spec TaskSpec) (TaskSpec, error) {
	if utf8.RuneCountInString(spec.Name) > maxTaskNameLength {
		return spec, bizerror.New(bizerror.InvalidArgument, "name exceeds 255 characters")
	}
	if spec.Load.TimeoutMs < 0 || spec.Load.TimeoutMs > maxTimeoutMs {
		return spec, bizerror.New(bizerror.InvalidArgument, "timeoutMs must be between 0 and 60000")
	}
	if spec.Load.BucketSeconds < 0 || spec.Load.BucketSeconds > maxBucketSeconds {
		return spec, bizerror.New(bizerror.InvalidArgument, "bucketSeconds must be between 0 and 3600")
	}
	spec.Engine = strings.TrimSpace(spec.Engine)
	if spec.Engine == "" {
		spec.Engine = EngineNameK6
	}
	if spec.Load.Profile == "" {
		spec.Load.Profile = LoadProfileConstantVUs
	}
	if spec.Load.Profile != LoadProfileConstantVUs {
		return spec, bizerror.New(bizerror.InvalidArgument, fmt.Sprintf("unsupported load profile %q in phase 1", spec.Load.Profile))
	}
	if spec.Load.Concurrency <= 0 || spec.Load.Concurrency > m.cfg.MaxConcurrency {
		return spec, bizerror.New(
			bizerror.InvalidArgument,
			fmt.Sprintf("concurrency must be between 1 and %d", m.cfg.MaxConcurrency),
		)
	}
	if spec.Load.DurationSec <= 0 || spec.Load.DurationSec > m.cfg.MaxDurationSeconds {
		return spec, bizerror.New(
			bizerror.InvalidArgument,
			fmt.Sprintf("durationSec must be between 1 and %d", m.cfg.MaxDurationSeconds),
		)
	}
	if spec.Load.WarmupSec < 0 || spec.Load.WarmupSec > m.cfg.MaxWarmupSeconds {
		return spec, bizerror.New(
			bizerror.InvalidArgument,
			fmt.Sprintf("warmupSec must be between 0 and %d", m.cfg.MaxWarmupSeconds),
		)
	}
	if spec.Load.TimeoutMs <= 0 {
		spec.Load.TimeoutMs = loadtestcfg.DefaultTimeoutMs
	}
	if spec.Load.BucketSeconds <= 0 {
		spec.Load.BucketSeconds = m.cfg.BucketSeconds
	}
	if spec.Payload.Mode == "" {
		spec.Payload.Mode = PayloadModeFixed
	}
	return spec, nil
}

// GetTask fetches a task by ID and enriches live phase/queue position if queued or active.
func (m *Manager) GetTask(ctx context.Context, taskID string) (*Task, error) {
	m.mu.Lock()
	if m.active != nil && m.active.task.TaskID == taskID {
		t, err := m.snapshotActiveTaskLocked()
		m.mu.Unlock()
		return t, err
	}
	queuePos := m.queuePositionLocked(taskID)
	m.mu.Unlock()

	task, err := m.store.GetTask(ctx, taskID)
	if err != nil {
		if errors.Is(err, ErrTaskNotFound) {
			return nil, bizerror.New(bizerror.NotFoundError, fmt.Sprintf("load test task %s not found", taskID))
		}
		return nil, err
	}
	if task.Status == StatusQueued && queuePos > 0 {
		task.QueuePosition = queuePos
	}
	return task, nil
}

// ListTasks queries persisted tasks with optional filtering and enriches active/queued state.
func (m *Manager) ListTasks(ctx context.Context, filter ListTasksFilter) (*TaskPageResult, error) {
	if filter.PageSize > maxPageSize {
		return nil, bizerror.New(bizerror.InvalidArgument, "pageSize exceeds 100")
	}
	res, err := m.store.ListTasks(ctx, filter)
	if err != nil {
		return nil, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	for i, task := range res.Items {
		if m.active != nil && m.active.task.TaskID == task.TaskID {
			if snap, snapErr := m.snapshotActiveTaskLocked(); snapErr == nil {
				res.Items[i] = snap
			}
			continue
		}
		if task.Status == StatusQueued {
			if pos := m.queuePositionLocked(task.TaskID); pos > 0 {
				task.QueuePosition = pos
			}
		}
	}
	return res, nil
}

// StopTask cancels a queued task immediately or requests graceful stop of a running/preparing task.
func (m *Manager) StopTask(ctx context.Context, taskID string) (*Task, error) {
	m.mu.Lock()

	// Case 1: Keep the queue locked until cancellation is persisted so the worker cannot dequeue it.
	for i, item := range m.queue {
		if item.taskID == taskID {
			defer m.mu.Unlock()

			task, err := m.store.GetTask(ctx, taskID)
			if err != nil {
				if !errors.Is(err, ErrTaskNotFound) {
					return nil, err
				}
				return nil, bizerror.New(bizerror.NotFoundError, fmt.Sprintf("load test task %s not found", taskID))
			}
			if err := Transition(task, StatusStopped); err != nil {
				return nil, bizerror.New(bizerror.InvalidArgument, err.Error())
			}
			now := time.Now().UTC()
			task.StopRequested = true
			task.Phase = PhaseNone
			task.FinishedAt = &now
			task.UpdatedAt = now
			if err := m.store.UpdateTask(ctx, task); err != nil {
				return nil, err
			}
			copy(m.queue[i:], m.queue[i+1:])
			m.queue[len(m.queue)-1] = nil
			m.queue = m.queue[:len(m.queue)-1]
			return task, nil
		}
	}

	// Case 2: active task.
	if m.active != nil && m.active.task.TaskID == taskID {
		act := m.active
		if act.task.Status == StatusStopping || act.task.Status == StatusFinalizing {
			snap, err := m.snapshotActiveTaskLocked()
			m.mu.Unlock()
			return snap, err
		}
		if !act.task.Status.CanStop() {
			status := act.task.Status
			m.mu.Unlock()
			return nil, bizerror.New(bizerror.InvalidArgument, fmt.Sprintf("task in status %s cannot be stopped", status))
		}
		act.task.StopRequested = true
		if err := Transition(act.task, StatusStopping); err != nil {
			m.mu.Unlock()
			return nil, bizerror.New(bizerror.InvalidArgument, err.Error())
		}
		act.task.UpdatedAt = time.Now().UTC()
		_ = m.store.UpdateTask(ctx, act.task)
		cancel := act.cancel
		snap, err := m.snapshotActiveTaskLocked()
		m.mu.Unlock()

		if cancel != nil {
			cancel()
		}
		return snap, err
	}
	m.mu.Unlock()

	task, err := m.store.GetTask(ctx, taskID)
	if err != nil {
		if errors.Is(err, ErrTaskNotFound) {
			return nil, bizerror.New(bizerror.NotFoundError, fmt.Sprintf("load test task %s not found", taskID))
		}
		return nil, err
	}
	return nil, bizerror.New(bizerror.InvalidArgument, fmt.Sprintf("task in status %s cannot be stopped", task.Status))
}

// GetTaskReport returns a live aggregated report if the task is running, or the persisted report otherwise.
func (m *Manager) GetTaskReport(ctx context.Context, taskID string) (*Report, error) {
	m.mu.Lock()
	if m.active != nil && m.active.task.TaskID == taskID {
		snapTask, err := m.snapshotActiveTaskLocked()
		agg := m.active.aggregator
		reportID := m.active.reportID
		m.mu.Unlock()
		if err != nil {
			return nil, err
		}
		return agg.BuildReport(snapTask, reportID, true), nil
	}
	queuePos := m.queuePositionLocked(taskID)
	m.mu.Unlock()

	report, err := m.store.GetReportByTaskID(ctx, taskID)
	if err == nil {
		return report, nil
	}
	if !errors.Is(err, ErrReportNotFound) {
		return nil, err
	}

	task, err := m.store.GetTask(ctx, taskID)
	if err != nil {
		if errors.Is(err, ErrTaskNotFound) {
			return nil, bizerror.New(bizerror.NotFoundError, fmt.Sprintf("load test task %s not found", taskID))
		}
		return nil, err
	}
	if task.Status == StatusQueued && queuePos > 0 {
		task.QueuePosition = queuePos
	}
	return &Report{
		SchemaVersion:  ReportSchemaVersion,
		ReportID:       task.ReportID,
		TaskID:         task.TaskID,
		IsPartial:      task.IsPartial,
		HasMeasurement: false,
		Live:           !task.Status.IsTerminal(),
		Task:           BuildReportTaskSnapshot(task),
		Timeline:       []TimelineBucket{},
		Errors:         []ErrorCategoryStat{},
		GeneratedAt:    time.Now().UTC(),
	}, nil
}

// GetReportByID returns a persisted report by its stable reportId (also supports active task's reserved reportId).
func (m *Manager) GetReportByID(ctx context.Context, reportID string) (*Report, error) {
	m.mu.Lock()
	if m.active != nil && m.active.reportID == reportID {
		snapTask, err := m.snapshotActiveTaskLocked()
		agg := m.active.aggregator
		m.mu.Unlock()
		if err != nil {
			return nil, err
		}
		return agg.BuildReport(snapTask, reportID, true), nil
	}
	m.mu.Unlock()

	report, err := m.store.GetReportByID(ctx, reportID)
	if err != nil {
		if errors.Is(err, ErrReportNotFound) {
			return nil, bizerror.New(bizerror.NotFoundError, fmt.Sprintf("load test report %s not found", reportID))
		}
		return nil, err
	}
	return report, nil
}

// RunLoop executes queued tasks sequentially until stop is closed.
func (m *Manager) RunLoop(stop <-chan struct{}) {
	m.startOnce.Do(func() {
		defer close(m.doneCh)
		m.mu.Lock()
		m.stopCh = stop
		m.mu.Unlock()

		for {
			select {
			case <-stop:
				m.markQueuedTasksInterrupted()
				return
			default:
			}

			item := m.dequeueNext()
			if item != nil {
				m.executeItem(item, stop)
				continue
			}

			select {
			case <-stop:
				m.markQueuedTasksInterrupted()
				return
			case <-m.notifyCh:
			}
		}
	})
}

// WaitForDone blocks until RunLoop finishes active task cleanup.
func (m *Manager) WaitForDone() {
	<-m.doneCh
}

func (m *Manager) executeItem(item *queuedItem, stop <-chan struct{}) {
	baseCtx := context.Background()
	task, err := m.store.GetTask(baseCtx, item.taskID)
	if err != nil {
		logger.Errorf("loadtest: failed to load queued task %s: %v", item.taskID, err)
		return
	}
	if task.Status != StatusQueued {
		return
	}

	eng, ok := m.registry.Get(task.Engine)
	if !ok {
		m.failTaskBeforeActive(baseCtx, task, fmt.Sprintf("engine %s not registered", task.Engine))
		return
	}

	now := time.Now().UTC()
	reportID := uuid.NewString()
	task.ReportID = reportID
	task.StartedAt = &now
	task.Phase = PhasePreflight
	task.UpdatedAt = now
	if err := Transition(task, StatusPreparing); err != nil {
		m.failTaskBeforeActive(baseCtx, task, err.Error())
		return
	}
	if err := m.store.UpdateTask(baseCtx, task); err != nil {
		logger.Errorf("loadtest: failed to update task %s to preparing: %v", task.TaskID, err)
	}

	runCtx, cancel := context.WithCancel(baseCtx)
	agg := NewAggregator(task.Load.BucketSeconds)
	execTaskSnapshot, err := cloneTask(task)
	if err != nil {
		execTaskSnapshot = task
	}

	m.mu.Lock()
	m.active = &activeExecution{
		task:       task,
		reportID:   reportID,
		aggregator: agg,
		cancel:     cancel,
	}
	m.mu.Unlock()

	// Forward Admin shutdown signal into active task cancellation.
	stopForwardDone := make(chan struct{})
	go func() {
		select {
		case <-stop:
			m.requestShutdownStop(task.TaskID)
		case <-stopForwardDone:
		}
	}()

	var (
		prepared *PreparedRun
		runErr   error
	)

	defer func() {
		close(stopForwardDone)
		cancel()
		if prepared != nil && prepared.Cleanup != nil {
			prepared.Cleanup()
		}
		m.finalizeActive(baseCtx, runErr, stop)
	}()

	prepared, err = eng.Prepare(runCtx, execTaskSnapshot, item.datasetLines)
	if err != nil {
		runErr = err
		return
	}

	// Check if stop was requested during preparation.
	m.mu.Lock()
	stopRequested := m.active != nil && m.active.task.StopRequested
	var runningSnapshot *Task
	if !stopRequested && m.active != nil {
		if err := Transition(m.active.task, StatusRunning); err != nil {
			m.mu.Unlock()
			runErr = err
			return
		}
		if m.active.task.Load.WarmupSec > 0 {
			m.active.task.Phase = PhaseWarmup
		} else {
			m.active.task.Phase = PhaseMeasurement
			ts := time.Now().UTC()
			m.active.task.MeasuredStartedAt = &ts
			m.active.aggregator.MarkMeasurementStart(ts)
		}
		m.active.task.UpdatedAt = time.Now().UTC()
		runningSnapshot, _ = cloneTask(m.active.task)
	}
	m.mu.Unlock()

	if runningSnapshot != nil {
		_ = m.store.UpdateTask(baseCtx, runningSnapshot)
	}

	if stopRequested {
		return
	}

	sink := &managerSampleSink{
		manager: m,
		taskID:  task.TaskID,
		agg:     agg,
	}
	runErr = eng.Run(runCtx, execTaskSnapshot, prepared, sink)
}

func (m *Manager) finalizeActive(ctx context.Context, runErr error, stop <-chan struct{}) {
	m.mu.Lock()
	act := m.active
	if act == nil {
		m.mu.Unlock()
		return
	}
	if act.task.Status == StatusRunning || act.task.Status == StatusStopping || act.task.Status == StatusPreparing {
		if act.task.Status == StatusPreparing && act.task.StopRequested {
			_ = Transition(act.task, StatusStopping)
		}
		if CanTransition(act.task.Status, StatusFinalizing) {
			_ = Transition(act.task, StatusFinalizing)
			act.task.Phase = PhaseFinalizing
			act.task.UpdatedAt = time.Now().UTC()
		}
	}
	finalizingCopy, err := cloneTask(act.task)
	if err != nil {
		finalizingCopy = act.task
	}
	agg := act.aggregator
	reportID := act.reportID
	stopRequested := act.task.StopRequested
	m.mu.Unlock()

	_ = m.store.UpdateTask(ctx, finalizingCopy)

	shuttingDown := false
	select {
	case <-stop:
		shuttingDown = true
	default:
	}

	finalTask, err := cloneTask(finalizingCopy)
	if err != nil {
		finalTask = finalizingCopy
	}

	finalStatus := StatusCompleted
	switch {
	case shuttingDown && stopRequested:
		finalStatus = StatusInterrupted
		finalTask.IsPartial = true
		if finalTask.ErrorMessage == "" {
			finalTask.ErrorMessage = "admin shutting down during task execution"
		}
	case stopRequested:
		finalStatus = StatusStopped
		finalTask.IsPartial = true
	case runErr != nil:
		finalStatus = StatusFailed
		finalTask.IsPartial = agg.HasMeasurement()
		finalTask.ErrorMessage = runErr.Error()
	default:
		finalStatus = StatusCompleted
		finalTask.IsPartial = false
	}

	now := time.Now().UTC()
	finalTask.HasMeasurement = agg.HasMeasurement()
	if finalTask.MeasuredStartedAt == nil {
		finalTask.MeasuredStartedAt = agg.MeasuredStartedAt()
	}
	finalTask.FinishedAt = &now
	finalTask.UpdatedAt = now
	if err := Transition(finalTask, finalStatus); err != nil {
		finalTask.Status = finalStatus
	}

	report := agg.BuildReport(finalTask, reportID, false)
	finalTask.Summary = report.Summary
	finalTask.HasMeasurement = report.HasMeasurement

	// Retry the entire transaction once. Never publish a terminal state on its own.
	if err := m.store.FinalizeTask(ctx, finalTask, report); err != nil {
		logger.Errorf("loadtest: finalizing task %s failed, retrying: %v", finalTask.TaskID, err)
		if err := m.store.FinalizeTask(ctx, finalTask, report); err != nil {
			logger.Errorf("loadtest: finalizing task %s failed after retry: %v", finalTask.TaskID, err)
		}
	}

	m.mu.Lock()
	if m.active != nil && m.active.task.TaskID == finalTask.TaskID {
		m.active = nil
	}
	m.mu.Unlock()
}

func (m *Manager) requestShutdownStop(taskID string) {
	m.mu.Lock()
	if m.active == nil || m.active.task.TaskID != taskID {
		m.mu.Unlock()
		return
	}
	m.active.task.StopRequested = true
	if m.active.task.Status.CanStop() {
		_ = Transition(m.active.task, StatusStopping)
		m.active.task.UpdatedAt = time.Now().UTC()
	}
	cancel := m.active.cancel
	m.mu.Unlock()

	if cancel != nil {
		cancel()
	}
}

func (m *Manager) isShuttingDownLocked() bool {
	if m.shuttingDown {
		return true
	}
	if m.stopCh != nil {
		select {
		case <-m.stopCh:
			m.shuttingDown = true
			return true
		default:
		}
	}
	return false
}

func (m *Manager) markQueuedTasksInterrupted() {
	m.mu.Lock()
	m.shuttingDown = true
	remaining := m.queue
	m.queue = nil
	m.mu.Unlock()

	ctx := context.Background()
	now := time.Now().UTC()
	for _, item := range remaining {
		task, err := m.store.GetTask(ctx, item.taskID)
		if err != nil || task.Status.IsTerminal() {
			continue
		}
		task.Status = StatusInterrupted
		task.IsPartial = true
		task.ErrorMessage = "admin shutting down while task was queued"
		task.FinishedAt = &now
		task.UpdatedAt = now
		_ = m.store.UpdateTask(ctx, task)
	}
}

func (m *Manager) failTaskBeforeActive(ctx context.Context, task *Task, reason string) {
	now := time.Now().UTC()
	task.Status = StatusFailed
	task.ErrorMessage = reason
	task.FinishedAt = &now
	task.UpdatedAt = now
	_ = m.store.UpdateTask(ctx, task)
}

func (m *Manager) dequeueNext() *queuedItem {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.queue) == 0 {
		return nil
	}
	item := m.queue[0]
	m.queue = m.queue[1:]
	return item
}

func (m *Manager) queuePositionLocked(taskID string) int {
	for i, item := range m.queue {
		if item.taskID == taskID {
			return i + 1
		}
	}
	return 0
}

func (m *Manager) snapshotActiveTaskLocked() (*Task, error) {
	if m.active == nil {
		return nil, ErrTaskNotFound
	}
	t, err := cloneTask(m.active.task)
	if err != nil {
		return nil, err
	}
	if m.active.aggregator != nil {
		rep := m.active.aggregator.BuildReport(t, m.active.reportID, true)
		t.HasMeasurement = rep.HasMeasurement
		t.Summary = rep.Summary
		if t.MeasuredStartedAt == nil {
			t.MeasuredStartedAt = m.active.aggregator.MeasuredStartedAt()
		}
	}
	return t, nil
}

func (m *Manager) signalWorker() {
	select {
	case m.notifyCh <- struct{}{}:
	default:
	}
}

type managerSampleSink struct {
	manager *Manager
	taskID  string
	agg     *Aggregator
}

func (s *managerSampleSink) Emit(sample Sample) {
	if sample.Phase == PhaseMeasurement {
		s.SetPhase(PhaseMeasurement)
	} else if sample.Phase == PhaseWarmup {
		s.SetPhase(PhaseWarmup)
	}
	s.agg.Record(sample)
}

func (s *managerSampleSink) SetPhase(phase RunPhase) {
	s.manager.mu.Lock()
	defer s.manager.mu.Unlock()
	if s.manager.active == nil || s.manager.active.task.TaskID != s.taskID {
		return
	}
	if s.manager.active.task.Phase != phase {
		s.manager.active.task.Phase = phase
		if phase == PhaseMeasurement && s.manager.active.task.MeasuredStartedAt == nil {
			now := time.Now().UTC()
			s.manager.active.task.MeasuredStartedAt = &now
			s.agg.MarkMeasurementStart(now)
		}
		s.manager.active.task.UpdatedAt = time.Now().UTC()
	}
}
