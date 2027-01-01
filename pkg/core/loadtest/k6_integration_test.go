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
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	dubbo "dubbo.apache.org/dubbo-go/v3"
	_ "dubbo.apache.org/dubbo-go/v3/imports"
	"dubbo.apache.org/dubbo-go/v3/protocol"
	"dubbo.apache.org/dubbo-go/v3/server"

	loadtestcfg "github.com/apache/dubbo-admin/pkg/config/loadtest"
)

type EchoProvider struct {
	calls atomic.Int64
}

func (p *EchoProvider) Echo(_ context.Context, name string) (string, error) {
	p.calls.Add(1)
	return "hello " + name, nil
}

func findBuiltK6Binary(t *testing.T) string {
	t.Helper()
	candidates := []string{
		filepath.Join("..", "..", "..", "bin", "k6-dubbo"),
		filepath.Join("bin", "k6-dubbo"),
	}
	for _, c := range candidates {
		abs, err := filepath.Abs(c)
		if err != nil {
			continue
		}
		if st, err := os.Stat(abs); err == nil && !st.IsDir() {
			return abs
		}
	}
	return ""
}

func reserveFreePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen free port: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func startLocalDubboProvider(t *testing.T, serviceName string) (int, *EchoProvider) {
	t.Helper()
	port := reserveFreePort(t)
	provider := &EchoProvider{}

	ins, err := dubbo.NewInstance(
		dubbo.WithName("loadtest-echo-provider"),
		dubbo.WithProtocol(
			protocol.WithDubbo(),
			protocol.WithPort(port),
		),
	)
	if err != nil {
		t.Fatalf("create dubbo instance: %v", err)
	}
	srv, err := ins.NewServer()
	if err != nil {
		t.Fatalf("create dubbo server: %v", err)
	}
	if err := srv.Register(provider, nil, server.WithInterface(serviceName)); err != nil {
		t.Fatalf("register echo provider: %v", err)
	}

	go func() {
		_ = srv.Serve()
	}()

	// Wait until TCP port is accepting connections.
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 100*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return port, provider
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("local dubbo provider did not listen on port %d in time", port)
	return 0, nil
}

func TestK6EngineEndToEndWithDubboProvider(t *testing.T) {
	k6Bin := findBuiltK6Binary(t)
	if k6Bin == "" {
		t.Skip("bin/k6-dubbo not built; run 'make build-k6' to enable k6 end-to-end test")
	}

	const svcName = "org.apache.dubbo.samples.LoadTestEchoService"
	port, provider := startLocalDubboProvider(t, svcName)

	cfg := loadtestcfg.Default()
	cfg.K6BinaryPath = k6Bin
	cfg.WorkDir = t.TempDir()

	k6Eng := NewK6Engine(cfg)
	avail := k6Eng.CheckAvailability(context.Background())
	if !avail.Available {
		t.Fatalf("expected k6 engine available, got: %+v", avail)
	}

	reg := NewEngineRegistry()
	if err := reg.Register(k6Eng); err != nil {
		t.Fatalf("register k6: %v", err)
	}

	resolver := &fakeResolver{
		snapshot: &TargetSnapshot{
			AppName:        "loadtest-echo-provider",
			IP:             "127.0.0.1",
			Port:           int64(port),
			Protocol:       "dubbo",
			Serialization:  "hessian2",
			URL:            fmt.Sprintf("dubbo://127.0.0.1:%d", port),
			ParameterTypes: []string{"java.lang.String"},
		},
	}

	mgr := NewManager(cfg, NewMemoryStore(), reg, resolver)
	stopCh := make(chan struct{})
	go mgr.RunLoop(stopCh)
	defer func() {
		close(stopCh)
		mgr.WaitForDone()
	}()

	// 1) Normal run with 1s warmup + 2s measurement + 2-row JSONL dataset.
	task, err := mgr.CreateTask(context.Background(), TaskSpec{
		Name:   "real-k6-echo-test",
		Engine: EngineNameK6,
		Target: TargetSpec{
			Mesh:         "default",
			ServiceName:  svcName,
			MethodName:   "Echo",
			Signature:    "java.lang.String->java.lang.String",
			InstanceName: "echo-provider-1",
		},
		Load: LoadConfig{
			Profile:     LoadProfileConstantVUs,
			Concurrency: 2,
			WarmupSec:   1,
			DurationSec: 2,
			TimeoutMs:   2000,
		},
		Payload: PayloadConfig{
			Mode:        PayloadModeJSONL,
			DatasetText: "[\"alice\"]\n[\"bob\"]\n",
		},
	}, "admin")
	if err != nil {
		t.Fatalf("CreateTask failed: %v", err)
	}

	doneTask := waitForTerminalTimeout(t, mgr, task.TaskID, StatusCompleted, 20*time.Second)
	if !doneTask.HasMeasurement || doneTask.Summary == nil {
		t.Fatalf("expected measurement summary, got %+v", doneTask)
	}
	if doneTask.Summary.SuccessCount == 0 {
		t.Fatalf("expected real successful RPCs, got summary: %+v", doneTask.Summary)
	}
	if provider.calls.Load() <= doneTask.Summary.TotalRequests {
		// Provider received both warmup + measurement calls, while report only counted measurement.
		t.Logf("provider calls=%d, measured requests=%d", provider.calls.Load(), doneTask.Summary.TotalRequests)
	}
	rep, err := mgr.GetTaskReport(context.Background(), task.TaskID)
	if err != nil {
		t.Fatalf("GetTaskReport failed: %v", err)
	}
	if len(rep.Timeline) == 0 {
		t.Fatalf("expected non-empty timeline buckets")
	}
	t.Logf("Real k6 e2e summary: total=%d success=%d fail=%d rps=%.2f avg=%.2fms p95=%.2fms p99=%.2fms buckets=%d",
		rep.Summary.TotalRequests, rep.Summary.SuccessCount, rep.Summary.FailureCount,
		rep.Summary.ThroughputRPS, rep.Summary.AvgLatencyMs, rep.Summary.P95LatencyMs, rep.Summary.P99LatencyMs, len(rep.Timeline))

	// 2) Graceful stop via SIGINT on a longer task.
	longTask, err := mgr.CreateTask(context.Background(), TaskSpec{
		Name:   "real-k6-stop-test",
		Engine: EngineNameK6,
		Target: TargetSpec{
			Mesh:         "default",
			ServiceName:  svcName,
			MethodName:   "Echo",
			Signature:    "java.lang.String->java.lang.String",
			InstanceName: "echo-provider-1",
		},
		Load: LoadConfig{
			Profile:     LoadProfileConstantVUs,
			Concurrency: 2,
			WarmupSec:   0,
			DurationSec: 20,
			TimeoutMs:   2000,
		},
		Payload: PayloadConfig{
			Mode:        PayloadModeJSONL,
			DatasetText: "[\"charlie\"]\n",
		},
	}, "admin")
	if err != nil {
		t.Fatalf("CreateTask longTask failed: %v", err)
	}

	// Wait briefly for k6 to start emitting samples, then stop.
	time.Sleep(1500 * time.Millisecond)
	if _, err := mgr.StopTask(context.Background(), longTask.TaskID); err != nil {
		t.Fatalf("StopTask failed: %v", err)
	}
	stopped := waitForTerminalTimeout(t, mgr, longTask.TaskID, StatusStopped, 15*time.Second)
	if !stopped.IsPartial {
		t.Fatalf("expected stopped task IsPartial=true")
	}
}

func waitForTerminalTimeout(t *testing.T, mgr *Manager, taskID string, want TaskStatus, timeout time.Duration) *Task {
	t.Helper()
	deadline := time.Now().Add(timeout)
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
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for task %s to reach %s", taskID, want)
	return nil
}
