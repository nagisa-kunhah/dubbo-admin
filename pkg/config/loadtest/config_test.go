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
	"testing"
)

func TestDefaultAndValidate(t *testing.T) {
	cfg := Default()
	if !cfg.Enabled {
		t.Fatalf("expected loadtest enabled by default")
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("expected default config valid, got %v", err)
	}
}

func TestUnmarshalPreservesDefaults(t *testing.T) {
	var cfg Config
	if err := json.Unmarshal([]byte(`{"maxConcurrency": 100}`), &cfg); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if !cfg.Enabled {
		t.Fatalf("expected enabled default preserved")
	}
	if cfg.MaxConcurrency != 100 {
		t.Fatalf("expected maxConcurrency=100, got %d", cfg.MaxConcurrency)
	}
	if cfg.MaxQueueSize != DefaultMaxQueueSize {
		t.Fatalf("expected default maxQueueSize=%d, got %d", DefaultMaxQueueSize, cfg.MaxQueueSize)
	}
}

func TestValidateRejectsInvalidValues(t *testing.T) {
	cfg := Default()
	cfg.MaxQueueSize = 0
	if err := cfg.Validate(); err == nil {
		t.Fatalf("expected validation error for maxQueueSize=0")
	}
}
