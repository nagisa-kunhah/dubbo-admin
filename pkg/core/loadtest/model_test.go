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
		{StatusStopped, StatusFinalizing},
		{StatusFailed, StatusCompleted},
		{StatusQueued, StatusCompleted},
		{StatusQueued, StatusRunning},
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

	// Warmup samples must be ignored.
	agg.Record(Sample{CompletedAt: base.Add(-2 * time.Second), LatencyMs: 999, Phase: PhaseWarmup, Outcome: OutcomeTimeout, ErrorCode: "TIMEOUT"})
	agg.Record(Sample{CompletedAt: base.Add(-1 * time.Second), LatencyMs: 500, Phase: PhaseWarmup, Outcome: OutcomeSuccess})
	if agg.HasMeasurement() {
		t.Fatalf("expected HasMeasurement=false when only warmup samples recorded")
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
