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
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"time"

	loadtestcfg "github.com/apache/dubbo-admin/pkg/config/loadtest"
	"github.com/apache/dubbo-admin/pkg/core/logger"
)

//go:embed scripts/dubbo_loadtest.js
var k6DubboScript string

const k6DubboMetricName = "dubbo_rpc_duration"

type k6RunConfig struct {
	URL            string            `json:"url"`
	Protocol       string            `json:"protocol"`
	Serialization  string            `json:"serialization"`
	ServiceName    string            `json:"serviceName"`
	Group          string            `json:"group,omitempty"`
	Version        string            `json:"version,omitempty"`
	MethodName     string            `json:"methodName"`
	ParameterTypes []string          `json:"parameterTypes"`
	Concurrency    int               `json:"concurrency"`
	DurationSec    int               `json:"durationSec"`
	WarmupSec      int               `json:"warmupSec"`
	TimeoutMs      int64             `json:"timeoutMs"`
	Attachments    map[string]string `json:"attachments,omitempty"`
}

type k6PreparedData struct {
	binaryPath  string
	configFile  string
	datasetFile string
	scriptFile  string
	metricsFile string
}

type k6MetricLine struct {
	Type   string `json:"type"`
	Metric string `json:"metric"`
	Data   struct {
		Time  string            `json:"time"`
		Value float64           `json:"value"`
		Tags  map[string]string `json:"tags"`
	} `json:"data"`
}

// K6Engine runs Dubbo load tests via a local k6 binary built with the xk6-dubbo extension.
type K6Engine struct {
	cfg *loadtestcfg.Config
}

var _ Engine = (*K6Engine)(nil)

func NewK6Engine(cfg *loadtestcfg.Config) *K6Engine {
	if cfg == nil {
		cfg = loadtestcfg.Default()
	}
	return &K6Engine{cfg: cfg}
}

func (e *K6Engine) Name() string {
	return EngineNameK6
}

func (e *K6Engine) Description() string {
	return "k6 with xk6-dubbo extension (real Dubbo/Triple RPC load generator)"
}

func (e *K6Engine) CheckAvailability(ctx context.Context) EngineInfo {
	info := EngineInfo{
		Name:        e.Name(),
		Description: e.Description(),
	}

	binPath, err := e.resolveBinaryPath()
	if err != nil {
		info.Available = false
		info.Message = err.Error()
		return info
	}

	checkCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	out, err := exec.CommandContext(checkCtx, binPath, "version").CombinedOutput()
	if err != nil {
		info.Available = false
		info.Message = fmt.Sprintf("failed to run %s version: %v", binPath, err)
		return info
	}

	versionText := strings.TrimSpace(string(out))
	firstLine := versionText
	if idx := strings.IndexByte(versionText, '\n'); idx >= 0 {
		firstLine = strings.TrimSpace(versionText[:idx])
	}
	info.Version = firstLine

	if !strings.Contains(versionText, "k6/x/dubbo") {
		info.Available = false
		info.Message = fmt.Sprintf("k6 binary %s is missing k6/x/dubbo extension; run 'make build-k6' to build bin/k6-dubbo", binPath)
		return info
	}

	info.Available = true
	info.Message = fmt.Sprintf("ready (%s)", binPath)
	return info
}

func (e *K6Engine) Validate(spec *TaskSpec) error {
	if spec == nil {
		return fmt.Errorf("task spec is nil")
	}
	if spec.Load.Concurrency <= 0 {
		return fmt.Errorf("concurrency must be > 0")
	}
	if spec.Load.DurationSec <= 0 {
		return fmt.Errorf("durationSec must be > 0")
	}
	return nil
}

func (e *K6Engine) Prepare(_ context.Context, task *Task, datasetLines []string) (*PreparedRun, error) {
	binPath, err := e.resolveBinaryPath()
	if err != nil {
		return nil, err
	}

	baseWorkDir := e.cfg.WorkDir
	if baseWorkDir == "" {
		baseWorkDir = filepath.Join(os.TempDir(), "dubbo-admin-loadtest")
	}
	taskDir := filepath.Join(baseWorkDir, task.TaskID)
	if err := os.MkdirAll(taskDir, 0o750); err != nil {
		return nil, fmt.Errorf("create loadtest task dir failed: %w", err)
	}

	cleanup := func() {
		if err := os.RemoveAll(taskDir); err != nil {
			logger.Warnf("loadtest: cleanup workdir %s failed: %v", taskDir, err)
		}
	}

	runCfg := k6RunConfig{
		URL:            task.Target.URL,
		Protocol:       task.Target.Protocol,
		Serialization:  task.Target.Serialization,
		ServiceName:    task.Target.ServiceName,
		Group:          task.Target.Group,
		Version:        task.Target.Version,
		MethodName:     task.Target.MethodName,
		ParameterTypes: task.Target.ParameterTypes,
		Concurrency:    task.Load.Concurrency,
		DurationSec:    task.Load.DurationSec,
		WarmupSec:      task.Load.WarmupSec,
		TimeoutMs:      task.Load.TimeoutMs,
		Attachments:    task.Payload.Attachments,
	}
	cfgBytes, err := json.MarshalIndent(runCfg, "", "  ")
	if err != nil {
		cleanup()
		return nil, fmt.Errorf("marshal k6 config failed: %w", err)
	}

	configFile := filepath.Join(taskDir, "config.json")
	datasetFile := filepath.Join(taskDir, "dataset.jsonl")
	scriptFile := filepath.Join(taskDir, "script.js")
	metricsFile := filepath.Join(taskDir, "metrics.json")

	if err := os.WriteFile(configFile, cfgBytes, 0o600); err != nil {
		cleanup()
		return nil, fmt.Errorf("write k6 config file failed: %w", err)
	}
	datasetContent := strings.Join(datasetLines, "\n") + "\n"
	if err := os.WriteFile(datasetFile, []byte(datasetContent), 0o600); err != nil {
		cleanup()
		return nil, fmt.Errorf("write k6 dataset file failed: %w", err)
	}
	if err := os.WriteFile(scriptFile, []byte(k6DubboScript), 0o600); err != nil {
		cleanup()
		return nil, fmt.Errorf("write k6 script file failed: %w", err)
	}
	// Pre-create metrics file so the real-time tailer can open it immediately.
	if err := os.WriteFile(metricsFile, nil, 0o600); err != nil {
		cleanup()
		return nil, fmt.Errorf("create k6 metrics file failed: %w", err)
	}

	return &PreparedRun{
		WorkDir: taskDir,
		Data: &k6PreparedData{
			binaryPath:  binPath,
			configFile:  configFile,
			datasetFile: datasetFile,
			scriptFile:  scriptFile,
			metricsFile: metricsFile,
		},
		Cleanup: cleanup,
	}, nil
}

func (e *K6Engine) Run(ctx context.Context, task *Task, prepared *PreparedRun, sink SampleSink) error {
	if prepared == nil {
		return fmt.Errorf("prepared run is nil")
	}
	data, ok := prepared.Data.(*k6PreparedData)
	if !ok || data == nil {
		return fmt.Errorf("invalid prepared data for k6 engine")
	}

	cmd := exec.Command(
		data.binaryPath,
		"run",
		"--out", "json="+data.metricsFile,
		"--no-usage-report",
		"--no-summary",
		data.scriptFile,
	)
	cmd.Dir = prepared.WorkDir
	cmd.Env = append(
		os.Environ(),
		"LOADTEST_CONFIG_FILE="+data.configFile,
		"LOADTEST_DATASET_FILE="+data.datasetFile,
	)
	// Place k6 in its own process group for reliable signal delivery and cleanup.
	configureK6(cmd)

	var stderrBuf stderrTail
	cmd.Stderr = &stderrBuf

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start k6 process failed: %w", err)
	}

	tailStop := make(chan struct{})
	tailDone := make(chan struct{})
	go func() {
		defer close(tailDone)
		tailK6MetricsFile(data.metricsFile, sink, tailStop)
	}()

	waitCh := make(chan error, 1)
	go func() {
		waitCh <- cmd.Wait()
	}()

	var waitErr error
	select {
	case waitErr = <-waitCh:
	case <-ctx.Done():
		// Graceful stop: send SIGINT to the process group so k6 flushes metrics.
		grace := time.Duration(e.cfg.StopGraceSeconds) * time.Second
		if grace <= 0 {
			grace = 10 * time.Second
		}
		if cmd.Process != nil {
			stopK6(cmd, false)
		}
		select {
		case waitErr = <-waitCh:
		case <-time.After(grace):
			if cmd.Process != nil {
				stopK6(cmd, true)
			}
			waitErr = <-waitCh
		}
	}

	close(tailStop)
	<-tailDone

	if ctx.Err() != nil {
		// Intentional stop/cancel is handled by Manager's StopRequested flow.
		return nil
	}
	if waitErr != nil {
		errOut := strings.TrimSpace(string(stderrBuf.data[:stderrBuf.used]))
		if errOut != "" {
			return fmt.Errorf("k6 exited with error (%v): %s", waitErr, errOut)
		}
		return fmt.Errorf("k6 exited with error: %w", waitErr)
	}
	return nil
}

func (e *K6Engine) resolveBinaryPath() (string, error) {
	if configured := strings.TrimSpace(e.cfg.K6BinaryPath); configured != "" {
		if _, err := os.Stat(configured); err != nil {
			return "", fmt.Errorf("configured loadTest.k6BinaryPath %q not accessible: %w", configured, err)
		}
		return configured, nil
	}

	candidates := []string{
		filepath.Join("bin", "k6-dubbo"),
	}
	if exePath, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Join(filepath.Dir(exePath), "k6-dubbo"))
	}
	for _, candidate := range candidates {
		if st, err := os.Stat(candidate); err == nil && !st.IsDir() {
			abs, absErr := filepath.Abs(candidate)
			if absErr == nil {
				return abs, nil
			}
			return candidate, nil
		}
	}

	for _, name := range []string{"k6-dubbo", "k6"} {
		if found, err := exec.LookPath(name); err == nil {
			return found, nil
		}
	}

	return "", fmt.Errorf("k6 binary not found; run 'make build-k6' to build bin/k6-dubbo or configure loadTest.k6BinaryPath")
}

// tailK6MetricsFile incrementally reads k6 JSON output lines while the process runs
// and performs one final drain after stop is closed.
func tailK6MetricsFile(path string, sink SampleSink, stop <-chan struct{}) {
	f, err := os.Open(path)
	if err != nil {
		logger.Warnf("loadtest: open k6 metrics file %s failed: %v", path, err)
		return
	}
	defer f.Close()

	reader := bufio.NewReaderSize(f, 64*1024)
	var partial []byte

	drain := func() {
		for {
			chunk, err := reader.ReadBytes('\n')
			if len(chunk) > 0 {
				if err == nil {
					line := append(partial, chunk...)
					partial = nil
					if sample, ok := parseK6MetricLine(line); ok && sink != nil {
						sink.Emit(sample)
					}
				} else {
					partial = append(partial, chunk...)
				}
			}
			if err != nil {
				if !errors.Is(err, io.EOF) {
					logger.Warnf("loadtest: read k6 metrics file %s failed: %v", path, err)
				}
				return
			}
		}
	}

	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-stop:
			drain()
			if len(partial) > 0 {
				if sample, ok := parseK6MetricLine(partial); ok && sink != nil {
					sink.Emit(sample)
				}
			}
			return
		case <-ticker.C:
			drain()
		}
	}
}

// parseK6MetricLine converts one k6 JSON line into a normalized Sample if it is a dubbo_rpc_duration Point.
func parseK6MetricLine(line []byte) (Sample, bool) {
	trimmed := bytes.TrimSpace(line)
	if len(trimmed) == 0 {
		return Sample{}, false
	}

	var parsed k6MetricLine
	if err := json.Unmarshal(trimmed, &parsed); err != nil {
		return Sample{}, false
	}
	if parsed.Type != "Point" || parsed.Metric != k6DubboMetricName {
		return Sample{}, false
	}

	completedAt, err := time.Parse(time.RFC3339Nano, parsed.Data.Time)
	if err != nil {
		completedAt = time.Now().UTC()
	} else {
		completedAt = completedAt.UTC()
	}

	phaseTag := strings.ToLower(strings.TrimSpace(parsed.Data.Tags["phase"]))
	phase := PhaseMeasurement
	if phaseTag == string(PhaseWarmup) {
		phase = PhaseWarmup
	} else if phaseTag == string(PhasePreflight) {
		phase = PhasePreflight
	}

	outcomeTag := strings.ToLower(strings.TrimSpace(parsed.Data.Tags["outcome"]))
	var outcome SampleOutcome
	switch outcomeTag {
	case string(OutcomeSuccess), "":
		outcome = OutcomeSuccess
	case string(OutcomeTimeout):
		outcome = OutcomeTimeout
	case string(OutcomeBizError):
		outcome = OutcomeBizError
	default:
		outcome = OutcomeRPCError
	}

	return Sample{
		CompletedAt: completedAt,
		LatencyMs:   parsed.Data.Value,
		Phase:       phase,
		Outcome:     outcome,
		ErrorCode:   strings.TrimSpace(parsed.Data.Tags["error_code"]),
		ErrorMsg:    strings.TrimSpace(parsed.Data.Tags["error_msg"]),
	}, true
}

// stderrTail retains only the last diagnostic bytes while draining the entire pipe.
type stderrTail struct {
	data [1000]byte
	used int
}

func (b *stderrTail) Write(p []byte) (int, error) {
	n := len(p)
	if n >= len(b.data) {
		b.used = copy(b.data[:], p[n-len(b.data):])
		return n, nil
	}
	if overflow := b.used + n - len(b.data); overflow > 0 {
		b.used = copy(b.data[:], b.data[overflow:b.used])
	}
	b.used += copy(b.data[b.used:], p)
	return n, nil
}
