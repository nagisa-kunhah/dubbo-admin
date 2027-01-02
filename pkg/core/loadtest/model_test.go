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
	"math"
	"sync"
	"testing"
	"time"
)

func TestStateMachineTransitions(t *testing.T) {
	validPairs := [][2]TaskStatus{
		{StatusQueued, StatusPreparing},
		{StatusQueued, StatusStopped},
		{StatusPreparing, StatusRunning},
		{StatusPreparing, StatusStopping},
		{StatusRunning, StatusFinalizing},
		{StatusRunning, StatusStopping},
		{StatusStopping, StatusFinalizing},
		{StatusFinalizing, StatusCompleted},
		{StatusFinalizing, StatusStopped},
		{StatusRunning, StatusFailed},
		{StatusRunning, StatusInterrupted},
	}
	for _, p := range validPairs {
		if !CanTransition(p[0], p[1]) {
			t.Fatalf("expected valid transition %s -> %s", p[0], p[1])
		}
	}

	invalidPairs := [][2]TaskStatus{
		{StatusCompleted, StatusRunning},
		{StatusCompleted, StatusCompleted},
		{StatusStopped, StatusFinalizing},
		{StatusStopped, StatusStopped},
		{StatusFailed, StatusCompleted},
		{StatusFailed, StatusFailed},
		{StatusInterrupted, StatusInterrupted},
		{StatusQueued, StatusCompleted},
		{StatusQueued, StatusRunning},
		{"", ""},
		{"unknown", "unknown"},
	}
	for _, p := range invalidPairs {
		if CanTransition(p[0], p[1]) {
			t.Fatalf("expected invalid transition %s -> %s", p[0], p[1])
		}
	}
}

func TestAggregatorFiltersWarmupAndComputesMetrics(t *testing.T) {
	agg := NewAggregator(1)
	base := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)

	// Non-measurement phases (warmup, preflight, none, finalizing) must be ignored.
	agg.MarkMeasurementStart(base)
	agg.Record(Sample{CompletedAt: base.Add(-2 * time.Second), LatencyMs: 999, Phase: PhaseWarmup, Outcome: OutcomeTimeout, ErrorCode: "TIMEOUT"})
	agg.Record(Sample{CompletedAt: base.Add(-1 * time.Second), LatencyMs: 500, Phase: PhasePreflight, Outcome: OutcomeSuccess})
	agg.Record(Sample{CompletedAt: base, LatencyMs: 300, Phase: PhaseNone, Outcome: OutcomeSuccess})
	agg.Record(Sample{CompletedAt: base, LatencyMs: 400, Phase: PhaseFinalizing, Outcome: OutcomeSuccess})
	if agg.HasMeasurement() {
		t.Fatalf("expected HasMeasurement=false before any measurement sample is recorded")
	}
	if agg.MeasuredStartedAt() == nil || !agg.MeasuredStartedAt().Equal(base) {
		t.Fatalf("expected MeasuredStartedAt=%v, got %v", base, agg.MeasuredStartedAt())
	}

	// Measurement samples across 2 buckets.
	agg.Record(Sample{CompletedAt: base, LatencyMs: 10, Phase: PhaseMeasurement, Outcome: OutcomeSuccess})
	agg.Record(Sample{CompletedAt: base.Add(200 * time.Millisecond), LatencyMs: 20, Phase: PhaseMeasurement, Outcome: OutcomeSuccess})
	agg.Record(Sample{CompletedAt: base.Add(500 * time.Millisecond), LatencyMs: 100, Phase: PhaseMeasurement, Outcome: OutcomeTimeout, ErrorCode: "TIMEOUT"})
	agg.Record(Sample{CompletedAt: base.Add(1500 * time.Millisecond), LatencyMs: 40, Phase: PhaseMeasurement, Outcome: OutcomeBizError, ErrorCode: "BIZ_ERROR"})

	task := &Task{TaskID: "t1", Name: "demo", Engine: EngineNameK6, Status: StatusCompleted, CreatedAt: base, UpdatedAt: base}
	rep := agg.BuildReport(task, "r1", false)

	if !rep.HasMeasurement || rep.Summary == nil {
		t.Fatalf("expected measurement summary")
	}
	if rep.Summary.TotalRequests != 4 {
		t.Fatalf("TotalRequests = %d, want 4", rep.Summary.TotalRequests)
	}
	if rep.Summary.SuccessCount != 2 || rep.Summary.FailureCount != 2 || rep.Summary.TimeoutCount != 1 {
		t.Fatalf("unexpected counts: %+v", rep.Summary)
	}
	if rep.Summary.ErrorRate != 0.5 {
		t.Fatalf("ErrorRate = %v, want 0.5", rep.Summary.ErrorRate)
	}
	if rep.Summary.MinLatencyMs != 10 || rep.Summary.MaxLatencyMs != 100 {
		t.Fatalf("min/max = %v/%v, want 10/100", rep.Summary.MinLatencyMs, rep.Summary.MaxLatencyMs)
	}
	if len(rep.Timeline) != 2 {
		t.Fatalf("expected 2 timeline buckets, got %d", len(rep.Timeline))
	}
	if len(rep.Errors) != 2 {
		t.Fatalf("expected 2 error categories, got %d", len(rep.Errors))
	}
}

func TestAggregatorOutOfOrderSamplesStayBucketAligned(t *testing.T) {
	agg := NewAggregator(1)
	base := time.Date(2026, 11, 1, 0, 0, 10, 0, time.UTC)

	// Samples arrive out of order: 10.9s, 12.0s, then earlier 10.0s, then another 12.0s.
	agg.Record(Sample{CompletedAt: base.Add(900 * time.Millisecond), LatencyMs: 10, Phase: PhaseMeasurement, Outcome: OutcomeSuccess})
	agg.Record(Sample{CompletedAt: base.Add(2000 * time.Millisecond), LatencyMs: 20, Phase: PhaseMeasurement, Outcome: OutcomeSuccess})
	agg.Record(Sample{CompletedAt: base, LatencyMs: 30, Phase: PhaseMeasurement, Outcome: OutcomeSuccess})
	agg.Record(Sample{CompletedAt: base.Add(2000 * time.Millisecond), LatencyMs: 40, Phase: PhaseMeasurement, Outcome: OutcomeSuccess})

	task := &Task{TaskID: "t1", Name: "demo", Engine: EngineNameK6, Status: StatusCompleted, CreatedAt: base, UpdatedAt: base}
	rep := agg.BuildReport(task, "r1", false)

	if len(rep.Timeline) != 2 {
		t.Fatalf("expected 2 timeline buckets, got %d: %+v", len(rep.Timeline), rep.Timeline)
	}
	if rep.Timeline[0].BucketIndex != 0 || !rep.Timeline[0].Timestamp.Equal(base) || rep.Timeline[0].TotalRequests != 2 {
		t.Fatalf("unexpected bucket 0: %+v", rep.Timeline[0])
	}
	if rep.Timeline[1].BucketIndex != 2 || !rep.Timeline[1].Timestamp.Equal(base.Add(2*time.Second)) || rep.Timeline[1].TotalRequests != 2 {
		t.Fatalf("unexpected bucket 1: %+v", rep.Timeline[1])
	}
}

func TestAggregatorEmptyOutcomeDefaultsErrorCode(t *testing.T) {
	agg := NewAggregator(1)
	base := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)

	agg.Record(Sample{CompletedAt: base, LatencyMs: 12, Phase: PhaseMeasurement, ErrorMsg: " connection reset "})
	agg.Record(Sample{CompletedAt: base, LatencyMs: 15, Phase: PhaseMeasurement, Outcome: OutcomeRPCError})

	task := &Task{TaskID: "t1", Name: "demo", Engine: EngineNameK6, Status: StatusCompleted, CreatedAt: base, UpdatedAt: base}
	rep := agg.BuildReport(task, "r1", false)

	if len(rep.Errors) != 1 {
		t.Fatalf("expected 1 merged error category, got %d: %+v", len(rep.Errors), rep.Errors)
	}
	got := rep.Errors[0]
	if got.Outcome != OutcomeRPCError || got.ErrorCode != "RPC_ERROR" || got.Count != 2 || got.SampleMessage != "connection reset" {
		t.Fatalf("unexpected error stat: %+v", got)
	}
}

func TestAggregatorBuildReportNilTask(t *testing.T) {
	agg := NewAggregator(1)
	rep := agg.BuildReport(nil, "r-nil", true)
	if rep == nil || rep.ReportID != "r-nil" || rep.TaskID != "" || rep.HasMeasurement {
		t.Fatalf("unexpected nil-task report: %+v", rep)
	}
}

func TestAggregatorPercentilesLiveAndInvalidLatencies(t *testing.T) {
	agg := NewAggregator(1)
	base := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)

	// Invalid latencies (negative, NaN, +Inf, -Inf) must clamp to 0.
	agg.Record(Sample{CompletedAt: base, LatencyMs: -5, Phase: PhaseMeasurement, Outcome: OutcomeSuccess})
	agg.Record(Sample{CompletedAt: base.Add(500 * time.Millisecond), LatencyMs: math.NaN(), Phase: PhaseMeasurement, Outcome: OutcomeSuccess})
	agg.Record(Sample{CompletedAt: base.Add(1000 * time.Millisecond), LatencyMs: math.Inf(1), Phase: PhaseMeasurement, Outcome: OutcomeSuccess})
	agg.Record(Sample{CompletedAt: base.Add(1500 * time.Millisecond), LatencyMs: math.Inf(-1), Phase: PhaseMeasurement, Outcome: OutcomeSuccess})
	agg.Record(Sample{CompletedAt: base.Add(2000 * time.Millisecond), LatencyMs: 100, Phase: PhaseMeasurement, Outcome: OutcomeSuccess})

	// Sorted latencies: [0, 0, 0, 0, 100] over 2000ms (2s) -> avg=20, p50=0, p95=80, p99=96, rps=2.5
	task := &Task{TaskID: "t1", Name: "metrics", Engine: EngineNameK6, Status: StatusRunning, CreatedAt: base, UpdatedAt: base}
	rep := agg.BuildReport(task, "r-final", false)
	if rep.Summary == nil {
		t.Fatalf("expected non-nil summary")
	}
	if rep.Summary.MeasuredDurationMs != 2000 {
		t.Fatalf("MeasuredDurationMs = %d, want 2000", rep.Summary.MeasuredDurationMs)
	}
	if rep.Summary.ThroughputRPS != 2.5 {
		t.Fatalf("ThroughputRPS = %v, want 2.5", rep.Summary.ThroughputRPS)
	}
	if rep.Summary.AvgLatencyMs != 20 || rep.Summary.MinLatencyMs != 0 || rep.Summary.MaxLatencyMs != 100 {
		t.Fatalf("unexpected avg/min/max: %+v", rep.Summary)
	}
	if rep.Summary.P50LatencyMs != 0 || rep.Summary.P95LatencyMs != 80 || rep.Summary.P99LatencyMs != 96 {
		t.Fatalf("unexpected percentiles: p50=%v p95=%v p99=%v", rep.Summary.P50LatencyMs, rep.Summary.P95LatencyMs, rep.Summary.P99LatencyMs)
	}

	// Live report extends endTime to now (strictly > measureEnd for historical base).
	liveRep := agg.BuildReport(task, "r-live", true)
	if !liveRep.Live || liveRep.Summary == nil || liveRep.Summary.MeasuredDurationMs <= rep.Summary.MeasuredDurationMs {
		t.Fatalf("expected live report duration > %d, got %+v", rep.Summary.MeasuredDurationMs, liveRep.Summary)
	}
}

func TestAggregatorConcurrentRecordAndBuildReport(t *testing.T) {
	agg := NewAggregator(1)
	base := time.Now().UTC().Add(-2 * time.Second)
	task := &Task{TaskID: "t-race", Name: "concurrent", Engine: EngineNameK6, Status: StatusRunning, CreatedAt: base, UpdatedAt: base}

	var wg sync.WaitGroup
	for w := 0; w < 4; w++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				outcome := OutcomeSuccess
				errCode := ""
				if i%10 == 0 {
					outcome = OutcomeTimeout
					errCode = "TIMEOUT"
				}
				agg.Record(Sample{
					CompletedAt: base.Add(time.Duration(i*5) * time.Millisecond),
					LatencyMs:   float64(worker*10 + i%50),
					Phase:       PhaseMeasurement,
					Outcome:     outcome,
					ErrorCode:   errCode,
				})
			}
		}(w)
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 50; i++ {
			_ = agg.BuildReport(task, "r-live", true)
		}
	}()
	wg.Wait()

	final := agg.BuildReport(task, "r-final", false)
	if final.Summary == nil || final.Summary.TotalRequests != 800 {
		t.Fatalf("expected 800 total requests, got %+v", final.Summary)
	}
}
