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
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

type bucketAccum struct {
	timestamp    time.Time
	total        int64
	success      int64
	failure      int64
	timeout      int64
	latencySumMs float64
	latencies    []float64
}

type errorAccum struct {
	outcome       SampleOutcome
	errorCode     string
	count         int64
	sampleMessage string
}

// Aggregator collects normalized RPC samples for a single task and computes unified reports.
// Only measurement-phase samples are counted; warmup samples are ignored.
type Aggregator struct {
	mu            sync.RWMutex
	bucketSeconds int
	measureStart  time.Time
	measureEnd    time.Time

	total        int64
	success      int64
	failure      int64
	timeout      int64
	latencySumMs float64
	minLatencyMs float64
	maxLatencyMs float64
	latencies    []float64

	buckets map[int64]*bucketAccum
	errors  map[string]*errorAccum
}

func NewAggregator(bucketSeconds int) *Aggregator {
	if bucketSeconds <= 0 {
		bucketSeconds = 1
	}
	return &Aggregator{
		bucketSeconds: bucketSeconds,
		buckets:       make(map[int64]*bucketAccum),
		errors:        make(map[string]*errorAccum),
	}
}

// MarkMeasurementStart records the start of the formal measurement phase if not already set.
func (a *Aggregator) MarkMeasurementStart(at time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if at.IsZero() {
		at = time.Now().UTC()
	} else {
		at = at.UTC()
	}
	if a.measureStart.IsZero() {
		a.measureStart = at
	}
}

// Record ingests one completed RPC sample. Only measurement-phase samples (or samples with
// an unset phase) are included in report statistics.
func (a *Aggregator) Record(sample Sample) {
	if sample.Phase != "" && sample.Phase != PhaseMeasurement {
		return
	}

	completedAt := sample.CompletedAt.UTC()
	if completedAt.IsZero() {
		completedAt = time.Now().UTC()
	}
	latency := sample.LatencyMs
	if latency < 0 || math.IsNaN(latency) || math.IsInf(latency, 0) {
		latency = 0
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	if a.measureStart.IsZero() || completedAt.Before(a.measureStart) {
		a.measureStart = completedAt
	}
	if completedAt.After(a.measureEnd) {
		a.measureEnd = completedAt
	}

	a.total++
	a.latencySumMs += latency
	if a.total == 1 || latency < a.minLatencyMs {
		a.minLatencyMs = latency
	}
	if a.total == 1 || latency > a.maxLatencyMs {
		a.maxLatencyMs = latency
	}
	a.latencies = append(a.latencies, latency)

	isSuccess := sample.Outcome == OutcomeSuccess
	if isSuccess {
		a.success++
	} else {
		a.failure++
		if sample.Outcome == OutcomeTimeout {
			a.timeout++
		}
		outcome := sample.Outcome
		if outcome == "" {
			outcome = OutcomeRPCError
		}
		code := strings.TrimSpace(sample.ErrorCode)
		if code == "" {
			code = strings.ToUpper(string(outcome))
		}
		errMsg := strings.TrimSpace(sample.ErrorMsg)
		errKey := string(outcome) + ":" + code
		ea, ok := a.errors[errKey]
		if !ok {
			ea = &errorAccum{
				outcome:       outcome,
				errorCode:     code,
				sampleMessage: errMsg,
			}
			a.errors[errKey] = ea
		}
		ea.count++
		if ea.sampleMessage == "" && errMsg != "" {
			ea.sampleMessage = errMsg
		}
	}

	bucketStartUnix := alignBucketUnix(completedAt, a.bucketSeconds)
	b, ok := a.buckets[bucketStartUnix]
	if !ok {
		b = &bucketAccum{
			timestamp: time.Unix(bucketStartUnix, 0).UTC(),
		}
		a.buckets[bucketStartUnix] = b
	}
	b.total++
	b.latencySumMs += latency
	b.latencies = append(b.latencies, latency)
	if isSuccess {
		b.success++
	} else {
		b.failure++
		if sample.Outcome == OutcomeTimeout {
			b.timeout++
		}
	}
}

// HasMeasurement reports whether at least one measurement sample has been collected.
func (a *Aggregator) HasMeasurement() bool {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.total > 0
}

// MeasuredStartedAt returns the UTC timestamp when measurement started, if any.
func (a *Aggregator) MeasuredStartedAt() *time.Time {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.measureStart.IsZero() {
		return nil
	}
	t := a.measureStart.UTC()
	return &t
}

// BuildReport constructs a unified Report snapshot for either live polling or final persistence.
func (a *Aggregator) BuildReport(task *Task, reportID string, live bool) *Report {
	a.mu.RLock()
	defer a.mu.RUnlock()

	var taskID string
	var isPartial bool
	if task != nil {
		taskID = task.TaskID
		isPartial = task.IsPartial
	}

	now := time.Now().UTC()
	report := &Report{
		SchemaVersion:  ReportSchemaVersion,
		ReportID:       reportID,
		TaskID:         taskID,
		IsPartial:      isPartial,
		HasMeasurement: a.total > 0,
		Live:           live,
		Task:           BuildReportTaskSnapshot(task),
		Timeline:       []TimelineBucket{},
		Errors:         []ErrorCategoryStat{},
		GeneratedAt:    now,
	}

	if a.total == 0 {
		return report
	}

	endTime := a.measureEnd
	if live && now.After(endTime) {
		endTime = now
	}
	measuredDur := endTime.Sub(a.measureStart)
	if measuredDur < time.Millisecond {
		measuredDur = time.Second
	}
	measuredSec := measuredDur.Seconds()
	if measuredSec <= 0 {
		measuredSec = 1
	}

	sortedLat := make([]float64, len(a.latencies))
	copy(sortedLat, a.latencies)
	sort.Float64s(sortedLat)

	report.Summary = &ReportSummary{
		TotalRequests:      a.total,
		SuccessCount:       a.success,
		FailureCount:       a.failure,
		TimeoutCount:       a.timeout,
		ThroughputRPS:      roundFloat(float64(a.total)/measuredSec, 2),
		ErrorRate:          roundFloat(float64(a.failure)/float64(a.total), 6),
		AvgLatencyMs:       roundFloat(a.latencySumMs/float64(a.total), 2),
		P50LatencyMs:       roundFloat(percentileSorted(sortedLat, 0.50), 2),
		P95LatencyMs:       roundFloat(percentileSorted(sortedLat, 0.95), 2),
		P99LatencyMs:       roundFloat(percentileSorted(sortedLat, 0.99), 2),
		MinLatencyMs:       roundFloat(a.minLatencyMs, 2),
		MaxLatencyMs:       roundFloat(a.maxLatencyMs, 2),
		MeasuredDurationMs: measuredDur.Milliseconds(),
	}

	// Build sorted timeline buckets aligned to fixed wall-clock boundaries.
	bucketKeys := make([]int64, 0, len(a.buckets))
	for ts := range a.buckets {
		bucketKeys = append(bucketKeys, ts)
	}
	slices.Sort(bucketKeys)
	stepSec := int64(a.bucketSeconds)
	originUnix := alignBucketUnix(a.measureStart, a.bucketSeconds)
	bucketSec := float64(a.bucketSeconds)
	timeline := make([]TimelineBucket, 0, len(bucketKeys))
	for _, ts := range bucketKeys {
		b := a.buckets[ts]
		bLat := make([]float64, len(b.latencies))
		copy(bLat, b.latencies)
		sort.Float64s(bLat)

		var avg, errRate float64
		if b.total > 0 {
			avg = b.latencySumMs / float64(b.total)
			errRate = float64(b.failure) / float64(b.total)
		}
		timeline = append(timeline, TimelineBucket{
			BucketIndex:   int((ts - originUnix) / stepSec),
			Timestamp:     b.timestamp.UTC(),
			TotalRequests: b.total,
			SuccessCount:  b.success,
			FailureCount:  b.failure,
			TimeoutCount:  b.timeout,
			ThroughputRPS: roundFloat(float64(b.total)/bucketSec, 2),
			ErrorRate:     roundFloat(errRate, 6),
			AvgLatencyMs:  roundFloat(avg, 2),
			P50LatencyMs:  roundFloat(percentileSorted(bLat, 0.50), 2),
			P95LatencyMs:  roundFloat(percentileSorted(bLat, 0.95), 2),
			P99LatencyMs:  roundFloat(percentileSorted(bLat, 0.99), 2),
		})
	}
	report.Timeline = timeline

	// Build error breakdown sorted by count descending.
	errs := make([]ErrorCategoryStat, 0, len(a.errors))
	for _, ea := range a.errors {
		errs = append(errs, ErrorCategoryStat{
			Outcome:       ea.outcome,
			ErrorCode:     ea.errorCode,
			Count:         ea.count,
			Ratio:         roundFloat(float64(ea.count)/float64(a.total), 6),
			SampleMessage: ea.sampleMessage,
		})
	}
	sort.Slice(errs, func(i, j int) bool {
		if errs[i].Count != errs[j].Count {
			return errs[i].Count > errs[j].Count
		}
		if errs[i].Outcome != errs[j].Outcome {
			return errs[i].Outcome < errs[j].Outcome
		}
		return errs[i].ErrorCode < errs[j].ErrorCode
	})
	report.Errors = errs

	return report
}

func alignBucketUnix(t time.Time, bucketSeconds int) int64 {
	step := int64(bucketSeconds)
	sec := t.UTC().Unix()
	rem := sec % step
	if rem < 0 {
		rem += step
	}
	return sec - rem
}

func percentileSorted(sorted []float64, p float64) float64 {
	n := len(sorted)
	if n == 0 {
		return 0
	}
	if p <= 0 {
		return sorted[0]
	}
	if p >= 1 {
		return sorted[n-1]
	}
	rank := p * float64(n-1)
	lower := int(math.Floor(rank))
	upper := int(math.Ceil(rank))
	if lower == upper {
		return sorted[lower]
	}
	weight := rank - float64(lower)
	return sorted[lower]*(1-weight) + sorted[upper]*weight
}

func roundFloat(v float64, decimals int) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	pow := math.Pow(10, float64(decimals))
	return math.Round(v*pow) / pow
}
