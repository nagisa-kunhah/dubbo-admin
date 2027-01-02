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
	"strings"
	"sync"
	"testing"
	"time"

	loadtestcfg "github.com/apache/dubbo-admin/pkg/config/loadtest"
)

type fakeResolver struct {
	snapshot *TargetSnapshot
	err      error
}

func (r *fakeResolver) Resolve(_ context.Context, target TargetSpec) (*TargetSnapshot, error) {
	if r.err != nil {
		return nil, r.err
	}
	snap := *r.snapshot
	snap.TargetSpec = target
	return &snap, nil
}

type fakeEngine struct {
	name      string
	available bool
	runFn     func(ctx context.Context, task *Task, prepared *PreparedRun, sink SampleSink) error
}

func (e *fakeEngine) Name() string        { return e.name }
func (e *fakeEngine) Description() string { return "test fake engine" }
func (e *fakeEngine) CheckAvailability(_ context.Context) EngineInfo {
	return EngineInfo{Name: e.name, Available: e.available, Version: "fake-1.0"}
}
func (e *fakeEngine) Validate(_ *TaskSpec) error { return nil }
func (e *fakeEngine) Prepare(_ context.Context, _ *Task, datasetLines []string) (*PreparedRun, error) {
	return &PreparedRun{Data: datasetLines}, nil
}
func (e *fakeEngine) Run(ctx context.Context, task *Task, prepared *PreparedRun, sink SampleSink) error {
	if e.runFn != nil {
		return e.runFn(ctx, task, prepared, sink)
	}
	return nil
}

func TestParseK6MetricLine(t *testing.T) {
	// Non-dubbo metric ignored.
	if _, ok := parseK6MetricLine([]byte(`{"type":"Metric","metric":"vus","data":{}}`)); ok {
		t.Fatalf("expected non-Point line ignored")
	}
	if _, ok := parseK6MetricLine([]byte(`{"type":"Point","metric":"vus","data":{"time":"2026-10-31T00:00:01Z","value":5}}`)); ok {
		t.Fatalf("expected non-dubbo metric ignored")
	}

	line := `{"type":"Point","metric":"dubbo_rpc_duration","data":{"time":"2026-10-31T00:00:01.000Z","value":100.5,"tags":{"phase":"measurement","outcome":"timeout","error_code":"TIMEOUT","error_msg":"context deadline exceeded"}}}`
	s, ok := parseK6MetricLine([]byte(line))
	if !ok {
		t.Fatalf("expected valid dubbo_rpc_duration sample")
	}
	if s.Phase != PhaseMeasurement || s.Outcome != OutcomeTimeout || s.ErrorCode != "TIMEOUT" || s.ErrorMsg != "context deadline exceeded" || s.LatencyMs != 100.5 {
		t.Fatalf("unexpected sample: %+v", s)
	}
}

func TestPrepareDatasetLines(t *testing.T) {
	lines, summary, err := PrepareDatasetLines([]string{"java.lang.String", "int"}, PayloadConfig{
		Mode: PayloadModeFixed,
		Args: []json.RawMessage{json.RawMessage(`"alice"`), json.RawMessage(`42`)},
	})
	if err != nil {
		t.Fatalf("fixed payload failed: %v", err)
	}
	if len(lines) != 1 || summary.DatasetRows != 1 {
		t.Fatalf("unexpected fixed lines: %v", lines)
	}

	lines, summary, err = PrepareDatasetLines([]string{"java.lang.String"}, PayloadConfig{
		Mode:        PayloadModeJSONL,
		DatasetText: "[\"a\"]\n\n[\"b\"]\n",
	})
	if err != nil {
		t.Fatalf("jsonl payload failed: %v", err)
	}
	if len(lines) != 2 || summary.DatasetRows != 2 {
		t.Fatalf("unexpected jsonl lines: %v", lines)
	}

	if _, _, err := PrepareDatasetLines([]string{"int"}, PayloadConfig{
		Mode:        PayloadModeJSONL,
		DatasetText: `["too", "many"]`,
	}); err == nil {
		t.Fatalf("expected parameter count mismatch error")
	}
}

func TestManagerQueueExecutionAndCancel(t *testing.T) {
	store := NewMemoryStore()
	reg := NewEngineRegistry()
	startedCh := make(chan string, 2)
	releaseFirst := make(chan struct{})

	eng := &fakeEngine{
		name:      EngineNameK6,
		available: true,
		runFn: func(ctx context.Context, task *Task, _ *PreparedRun, sink SampleSink) error {
			startedCh <- task.TaskID
			now := time.Now().UTC()
			sink.Emit(Sample{CompletedAt: now, LatencyMs: 12, Phase: PhaseMeasurement, Outcome: OutcomeSuccess})
			if task.Name == "task-1" {
				<-releaseFirst
			}
			sink.Emit(Sample{CompletedAt: now.Add(time.Second), LatencyMs: 18, Phase: PhaseMeasurement, Outcome: OutcomeSuccess})
			return nil
		},
	}
	_ = reg.Register(eng)

	resolver := &fakeResolver{
		snapshot: &TargetSnapshot{
			Protocol:       "dubbo",
			Serialization:  "hessian2",
			URL:            "dubbo://127.0.0.1:20000",
			ParameterTypes: []string{"java.lang.String"},
		},
	}

	mgr := NewManager(loadtestcfg.Default(), store, reg, resolver)
	stopCh := make(chan struct{})
	go mgr.RunLoop(stopCh)
	defer func() {
		close(stopCh)
		mgr.WaitForDone()
	}()

	makeSpec := func(name string) TaskSpec {
		return TaskSpec{
			Name:   name,
			Engine: EngineNameK6,
			Target: TargetSpec{
				Mesh:         "default",
				ServiceName:  "com.example.UserService",
				MethodName:   "getUser",
				Signature:    "java.lang.String->com.example.User",
				InstanceName: "user-provider-1",
			},
			Load: LoadConfig{
				Profile:     LoadProfileConstantVUs,
				Concurrency: 2,
				DurationSec: 5,
				TimeoutMs:   1000,
			},
			Payload: PayloadConfig{
				Mode: PayloadModeFixed,
				Args: []json.RawMessage{json.RawMessage(`"u1"`)},
			},
		}
	}

	t1, err := mgr.CreateTask(context.Background(), makeSpec("task-1"), "admin")
	if err != nil {
		t.Fatalf("create task-1: %v", err)
	}
	// Wait for task-1 to start running.
	if got := <-startedCh; got != t1.TaskID {
		t.Fatalf("expected task-1 to start first")
	}

	t2, err := mgr.CreateTask(context.Background(), makeSpec("task-2"), "admin")
	if err != nil {
		t.Fatalf("create task-2: %v", err)
	}
	t3, err := mgr.CreateTask(context.Background(), makeSpec("task-3"), "admin")
	if err != nil {
		t.Fatalf("create task-3: %v", err)
	}

	if t1.TaskID != "1" || t2.TaskID != "2" || t3.TaskID != "3" {
		t.Fatalf("unexpected generated task IDs: %q, %q, %q", t1.TaskID, t2.TaskID, t3.TaskID)
	}

	// Live report for running task-1 should already show measurement.
	liveRep, err := mgr.GetTaskReport(context.Background(), t1.TaskID)
	if err != nil {
		t.Fatalf("get live report: %v", err)
	}
	if !liveRep.Live || !liveRep.HasMeasurement || liveRep.Summary.TotalRequests < 1 {
		t.Fatalf("expected live report with measurement, got %+v", liveRep)
	}

	// Cancel queued task-2 immediately.
	stopped2, err := mgr.StopTask(context.Background(), t2.TaskID)
	if err != nil {
		t.Fatalf("cancel queued task-2: %v", err)
	}
	if stopped2.Status != StatusStopped {
		t.Fatalf("task-2 status = %s, want stopped", stopped2.Status)
	}

	// Release task-1; task-3 should run next and complete.
	close(releaseFirst)
	if got := <-startedCh; got != t3.TaskID {
		t.Fatalf("expected task-3 to run after task-2 was canceled, got %s", got)
	}

	waitForTerminal(t, mgr, t1.TaskID, StatusCompleted)
	waitForTerminal(t, mgr, t3.TaskID, StatusCompleted)

	finalRep, err := mgr.GetTaskReport(context.Background(), t1.TaskID)
	if err != nil {
		t.Fatalf("get final report: %v", err)
	}
	if finalRep.Live || finalRep.IsPartial || finalRep.Summary.TotalRequests != 2 {
		t.Fatalf("unexpected final report: %+v", finalRep)
	}
}

func TestManagerActiveStopProducesPartialReport(t *testing.T) {
	store := NewMemoryStore()
	reg := NewEngineRegistry()
	runningCh := make(chan struct{})

	var once sync.Once
	_ = reg.Register(&fakeEngine{
		name:      EngineNameK6,
		available: true,
		runFn: func(ctx context.Context, _ *Task, _ *PreparedRun, sink SampleSink) error {
			sink.Emit(Sample{CompletedAt: time.Now().UTC(), LatencyMs: 15, Phase: PhaseMeasurement, Outcome: OutcomeSuccess})
			once.Do(func() { close(runningCh) })
			<-ctx.Done()
			return nil
		},
	})

	resolver := &fakeResolver{snapshot: &TargetSnapshot{Protocol: "dubbo", URL: "dubbo://127.0.0.1:20000"}}
	mgr := NewManager(loadtestcfg.Default(), store, reg, resolver)
	stopCh := make(chan struct{})
	go mgr.RunLoop(stopCh)
	defer func() {
		close(stopCh)
		mgr.WaitForDone()
	}()

	task, err := mgr.CreateTask(context.Background(), TaskSpec{
		Name:   "stop-me",
		Engine: EngineNameK6,
		Target: TargetSpec{Mesh: "default", ServiceName: "svc", MethodName: "m", Signature: "->void", InstanceName: "ins"},
		Load:   LoadConfig{Concurrency: 1, DurationSec: 30, TimeoutMs: 1000},
		Payload: PayloadConfig{
			Mode: PayloadModeFixed,
		},
	}, "admin")
	if err != nil {
		t.Fatalf("create task: %v", err)
	}

	<-runningCh
	stopping, err := mgr.StopTask(context.Background(), task.TaskID)
	if err != nil {
		t.Fatalf("stop task: %v", err)
	}
	if stopping.Status != StatusStopping && stopping.Status != StatusFinalizing && stopping.Status != StatusStopped {
		t.Fatalf("unexpected status after stop: %s", stopping.Status)
	}

	finalTask := waitForTerminal(t, mgr, task.TaskID, StatusStopped)
	if !finalTask.IsPartial {
		t.Fatalf("expected IsPartial=true for stopped task")
	}

	rep, err := mgr.GetTaskReport(context.Background(), task.TaskID)
	if err != nil {
		t.Fatalf("get report: %v", err)
	}
	if !rep.IsPartial || !rep.HasMeasurement || rep.Summary.TotalRequests != 1 {
		t.Fatalf("expected partial report with 1 sample, got %+v", rep)
	}
}

func TestManagerFailureAndRecovery(t *testing.T) {
	store := NewMemoryStore()
	reg := NewEngineRegistry()
	_ = reg.Register(&fakeEngine{
		name:      EngineNameK6,
		available: true,
		runFn: func(_ context.Context, _ *Task, _ *PreparedRun, _ SampleSink) error {
			return errors.New("k6 process crashed")
		},
	})
	resolver := &fakeResolver{snapshot: &TargetSnapshot{Protocol: "dubbo", URL: "dubbo://127.0.0.1:20000"}}

	// Seed a leftover running task from a simulated previous process.
	seed := &Task{
		Name:      "leftover",
		Engine:    EngineNameK6,
		Status:    StatusRunning,
		Phase:     PhaseMeasurement,
		CreatedAt: time.Now().UTC(),
		UpdatedAt: time.Now().UTC(),
	}
	if err := store.CreateTask(context.Background(), seed); err != nil {
		t.Fatal(err)
	}

	mgr := NewManager(loadtestcfg.Default(), store, reg, resolver)
	recovered, err := mgr.RecoverInterrupted(context.Background())
	if err != nil || recovered != 1 {
		t.Fatalf("RecoverInterrupted() = (%d, %v), want (1, nil)", recovered, err)
	}
	leftover, err := mgr.GetTask(context.Background(), seed.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	if leftover.Status != StatusInterrupted || !leftover.IsPartial {
		t.Fatalf("expected leftover task interrupted+partial, got %+v", leftover)
	}

	stopCh := make(chan struct{})
	go mgr.RunLoop(stopCh)
	defer func() {
		close(stopCh)
		mgr.WaitForDone()
	}()

	task, err := mgr.CreateTask(context.Background(), TaskSpec{
		Name:    "fail-me",
		Engine:  EngineNameK6,
		Target:  TargetSpec{Mesh: "default", ServiceName: "svc", MethodName: "m", Signature: "->void", InstanceName: "ins"},
		Load:    LoadConfig{Concurrency: 1, DurationSec: 2, TimeoutMs: 1000},
		Payload: PayloadConfig{Mode: PayloadModeFixed},
	}, "admin")
	if err != nil {
		t.Fatalf("create task: %v", err)
	}
	failed := waitForTerminal(t, mgr, task.TaskID, StatusFailed)
	if failed.ErrorMessage == "" {
		t.Fatalf("expected failure error message")
	}
}

func TestManagerShutdownRejectsCreateAndSkipsQueuedStart(t *testing.T) {
	store := NewMemoryStore()
	reg := NewEngineRegistry()
	runCalls := 0
	_ = reg.Register(&fakeEngine{
		name:      EngineNameK6,
		available: true,
		runFn: func(ctx context.Context, task *Task, _ *PreparedRun, sink SampleSink) error {
			runCalls++
			return nil
		},
	})
	resolver := &fakeResolver{
		snapshot: &TargetSnapshot{
			Protocol:      "dubbo",
			Serialization: "hessian2",
			URL:           "dubbo://127.0.0.1:20000",
		},
	}

	mgr := NewManager(loadtestcfg.Default(), store, reg, resolver)
	spec := TaskSpec{
		Name:    "queued-before-shutdown",
		Engine:  EngineNameK6,
		Target:  TargetSpec{Mesh: "default", ServiceName: "svc", MethodName: "m", Signature: "->void", InstanceName: "ins"},
		Load:    LoadConfig{Concurrency: 1, DurationSec: 2, TimeoutMs: 1000},
		Payload: PayloadConfig{Mode: PayloadModeFixed},
	}

	// Enqueue one task before RunLoop starts, then start RunLoop with an already-closed stop channel.
	queued, err := mgr.CreateTask(context.Background(), spec, "admin")
	if err != nil {
		t.Fatalf("create task before shutdown: %v", err)
	}

	stopCh := make(chan struct{})
	close(stopCh)
	mgr.RunLoop(stopCh)
	mgr.WaitForDone()

	if runCalls != 0 {
		t.Fatalf("expected 0 engine runs when stop is already closed, got %d", runCalls)
	}
	gotQueued, err := mgr.GetTask(context.Background(), queued.TaskID)
	if err != nil {
		t.Fatalf("GetTask(%s): %v", queued.TaskID, err)
	}
	if gotQueued.Status != StatusInterrupted {
		t.Fatalf("expected queued task to be marked interrupted on shutdown, got %s", gotQueued.Status)
	}

	// Any CreateTask call during/after shutdown must be rejected and not persisted.
	if _, err := mgr.CreateTask(context.Background(), spec, "admin"); err == nil {
		t.Fatalf("expected CreateTask to be rejected after shutdown")
	}
	page, err := mgr.ListTasks(context.Background(), ListTasksFilter{Mesh: "default"})
	if err != nil {
		t.Fatalf("ListTasks: %v", err)
	}
	if page.Total != 1 {
		t.Fatalf("expected rejected CreateTask not to persist, got total=%d", page.Total)
	}
}

func waitForTerminal(t *testing.T, mgr *Manager, taskID string, want TaskStatus) *Task {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		task, err := mgr.GetTask(context.Background(), taskID)
		if err != nil {
			t.Fatalf("GetTask(%s): %v", taskID, err)
		}
		if task.Status.IsTerminal() {
			if task.Status != want {
				t.Fatalf("task %s final status = %s, want %s (err=%s)", taskID, task.Status, want, task.ErrorMessage)
			}
			return task
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for task %s to reach %s", taskID, want)
	return nil
}

type retryFinalizationStore struct {
	*MemoryStore
	attempts int
}

func (s *retryFinalizationStore) FinalizeTask(ctx context.Context, task *Task, report *Report) error {
	s.attempts++
	if s.attempts == 1 {
		return errors.New("temporary write failure")
	}
	return s.MemoryStore.FinalizeTask(ctx, task, report)
}

func TestManagerRetriesAtomicFinalization(t *testing.T) {
	ctx := context.Background()
	store := &retryFinalizationStore{MemoryStore: NewMemoryStore()}
	task := &Task{Status: StatusRunning, ReportID: "retry"}
	if err := store.CreateTask(ctx, task); err != nil {
		t.Fatal(err)
	}
	mgr := NewManager(nil, store, nil, nil)
	mgr.active = &activeExecution{task: task, reportID: task.ReportID, aggregator: NewAggregator(1)}
	mgr.finalizeActive(ctx, nil, nil)
	if store.attempts != 2 {
		t.Fatalf("expected two attempts, got %d", store.attempts)
	}
	saved, err := store.GetTask(ctx, task.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	report, err := store.GetReportByTaskID(ctx, task.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Status != StatusCompleted || report.Task.Status != saved.Status || report.ReportID != saved.ReportID {
		t.Fatalf("inconsistent final task and report: %+v / %+v", saved, report)
	}
}

func TestWarmupEndsAtMeasurementStart(t *testing.T) {
	_, warmup, ok := strings.Cut(k6DubboScript, "scenarios.warmup =")
	warmup, measurement, found := strings.Cut(warmup, "scenarios.measurement =")
	if !ok || !found || !strings.Contains(warmup, "gracefulStop: '0s'") || !strings.Contains(measurement, "startTime: `${config.warmupSec}s`") {
		t.Fatal("warmup must release VUs at the measurement boundary")
	}
}

func TestRequestLimits(t *testing.T) {
	m := NewManager(nil, nil, nil, nil)
	spec := TaskSpec{Name: strings.Repeat("测", 255), Load: LoadConfig{Concurrency: 1, DurationSec: 1, TimeoutMs: 60000, BucketSeconds: 3600}}
	if _, err := m.normalizeAndValidateSpec(spec); err != nil {
		t.Fatal(err)
	}
	for field, change := range map[string]func(*TaskSpec){
		"name":          func(s *TaskSpec) { s.Name += "试" },
		"timeoutMs":     func(s *TaskSpec) { s.Load.TimeoutMs++ },
		"bucketSeconds": func(s *TaskSpec) { s.Load.BucketSeconds++ },
	} {
		bad := spec
		change(&bad)
		if _, err := m.normalizeAndValidateSpec(bad); err == nil {
			t.Errorf("accepted oversized %s", field)
		}
	}
	if _, err := m.ListTasks(context.Background(), ListTasksFilter{PageSize: 101}); err == nil {
		t.Error("accepted oversized page")
	}
	for _, data := range []string{strings.Repeat(" ", 1<<20) + "[]", strings.Repeat("[]\n", 10001)} {
		if _, _, err := PrepareDatasetLines(nil, PayloadConfig{Mode: PayloadModeJSONL, DatasetText: data}); err == nil {
			t.Error("accepted oversized dataset")
		}
	}
}

func TestStderrTail(t *testing.T) {
	var b stderrTail
	var all string
	for _, chunk := range []string{"first", strings.Repeat("a", 998), strings.Repeat("b", 40000), "last"} {
		n, err := b.Write([]byte(chunk))
		if err != nil || n != len(chunk) {
			t.Fatal(n, err)
		}
		all += chunk
		if len(all) > 1000 {
			all = all[len(all)-1000:]
		}
		if string(b.data[:b.used]) != all {
			t.Fatal("incorrect stderr tail")
		}
	}
}

type failingCancelStore struct {
	Store
	err error
}

func (s *failingCancelStore) UpdateTask(ctx context.Context, task *Task) error {
	if s.err != nil {
		return s.err
	}
	return s.Store.UpdateTask(ctx, task)
}

func TestQueuedCancellationPreservesPositionOnWriteFailure(t *testing.T) {
	ctx := context.Background()
	store := &failingCancelStore{Store: NewMemoryStore(), err: errors.New("write failed")}
	m := NewManager(nil, store, nil, nil)
	task := &Task{Status: StatusQueued}
	if err := store.CreateTask(ctx, task); err != nil {
		t.Fatal(err)
	}
	m.queue = []*queuedItem{{taskID: "before"}, {taskID: task.TaskID}, {taskID: "after"}}
	if _, err := m.StopTask(ctx, task.TaskID); !errors.Is(err, store.err) {
		t.Fatal(err)
	}
	current, err := m.GetTask(ctx, task.TaskID)
	if err != nil || current.Status != StatusQueued || current.QueuePosition != 2 {
		t.Fatalf("lost queued task: %+v %v", current, err)
	}
	store.err = nil
	if _, err := m.StopTask(ctx, task.TaskID); err != nil {
		t.Fatal(err)
	}
	current, err = m.GetTask(ctx, task.TaskID)
	if err != nil || current.Status != StatusStopped || len(m.queue) != 2 || m.queue[1].taskID != "after" {
		t.Fatalf("retry failed: %+v %v", current, err)
	}
}
