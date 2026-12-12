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
	"sort"
	"sync"
)

// SampleSink receives normalized RPC samples and phase transitions from a running engine.
type SampleSink interface {
	Emit(sample Sample)
	SetPhase(phase RunPhase)
}

// PreparedRun holds engine-specific prepared artifacts and an optional cleanup hook.
type PreparedRun struct {
	WorkDir string
	Data    any
	Cleanup func()
}

// Engine is the unified load test execution adapter contract implemented by k6 (and future JMeter).
type Engine interface {
	Name() string
	Description() string
	CheckAvailability(ctx context.Context) EngineInfo
	Validate(spec *TaskSpec) error
	Prepare(ctx context.Context, task *Task, datasetLines []string) (*PreparedRun, error)
	Run(ctx context.Context, task *Task, prepared *PreparedRun, sink SampleSink) error
}

// EngineRegistry manages registered load test engines.
type EngineRegistry struct {
	mu      sync.RWMutex
	engines map[string]Engine
}

func NewEngineRegistry() *EngineRegistry {
	return &EngineRegistry{
		engines: make(map[string]Engine),
	}
}

func (r *EngineRegistry) Register(engine Engine) error {
	if engine == nil || engine.Name() == "" {
		return fmt.Errorf("engine name is empty")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.engines[engine.Name()] = engine
	return nil
}

func (r *EngineRegistry) Get(name string) (Engine, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	eng, ok := r.engines[name]
	return eng, ok
}

func (r *EngineRegistry) List(ctx context.Context) []EngineInfo {
	r.mu.RLock()
	names := make([]string, 0, len(r.engines))
	for name := range r.engines {
		names = append(names, name)
	}
	sort.Strings(names)
	engines := make([]Engine, 0, len(names))
	for _, name := range names {
		engines = append(engines, r.engines[name])
	}
	r.mu.RUnlock()

	infos := make([]EngineInfo, 0, len(engines))
	for _, eng := range engines {
		infos = append(infos, eng.CheckAvailability(ctx))
	}
	return infos
}
