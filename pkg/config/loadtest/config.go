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
	"os"
	"path/filepath"
	"strings"

	"github.com/apache/dubbo-admin/pkg/common/bizerror"
	"github.com/apache/dubbo-admin/pkg/config"
)

const (
	DefaultMaxQueueSize       = 50
	DefaultBucketSeconds      = 1
	DefaultStopGraceSeconds   = 10
	DefaultMaxConcurrency     = 500
	DefaultMaxDurationSeconds = 3600
	DefaultMaxWarmupSeconds   = 300
	DefaultTimeoutMs          = 3000
)

// Config controls the built-in load testing subsystem.
type Config struct {
	config.BaseConfig
	Enabled            bool   `json:"enabled" yaml:"enabled"`
	K6BinaryPath       string `json:"k6BinaryPath,omitempty" yaml:"k6BinaryPath,omitempty"`
	WorkDir            string `json:"workDir,omitempty" yaml:"workDir,omitempty"`
	MaxQueueSize       int    `json:"maxQueueSize" yaml:"maxQueueSize"`
	BucketSeconds      int    `json:"bucketSeconds" yaml:"bucketSeconds"`
	StopGraceSeconds   int    `json:"stopGraceSeconds" yaml:"stopGraceSeconds"`
	MaxConcurrency     int    `json:"maxConcurrency" yaml:"maxConcurrency"`
	MaxDurationSeconds int    `json:"maxDurationSeconds" yaml:"maxDurationSeconds"`
	MaxWarmupSeconds   int    `json:"maxWarmupSeconds" yaml:"maxWarmupSeconds"`
}

func (c *Config) UnmarshalJSON(data []byte) error {
	type alias Config
	defaults := Default()
	*c = *defaults
	return json.Unmarshal(data, (*alias)(c))
}

func Default() *Config {
	return &Config{
		Enabled:            true,
		K6BinaryPath:       "",
		WorkDir:            filepath.Join(os.TempDir(), "dubbo-admin-loadtest"),
		MaxQueueSize:       DefaultMaxQueueSize,
		BucketSeconds:      DefaultBucketSeconds,
		StopGraceSeconds:   DefaultStopGraceSeconds,
		MaxConcurrency:     DefaultMaxConcurrency,
		MaxDurationSeconds: DefaultMaxDurationSeconds,
		MaxWarmupSeconds:   DefaultMaxWarmupSeconds,
	}
}

func (c *Config) Sanitize() {
	c.K6BinaryPath = strings.TrimSpace(c.K6BinaryPath)
	c.WorkDir = strings.TrimSpace(c.WorkDir)
	if c.WorkDir == "" {
		c.WorkDir = filepath.Join(os.TempDir(), "dubbo-admin-loadtest")
	}
	if c.MaxQueueSize <= 0 {
		c.MaxQueueSize = DefaultMaxQueueSize
	}
	if c.BucketSeconds <= 0 {
		c.BucketSeconds = DefaultBucketSeconds
	}
	if c.StopGraceSeconds <= 0 {
		c.StopGraceSeconds = DefaultStopGraceSeconds
	}
	if c.MaxConcurrency <= 0 {
		c.MaxConcurrency = DefaultMaxConcurrency
	}
	if c.MaxDurationSeconds <= 0 {
		c.MaxDurationSeconds = DefaultMaxDurationSeconds
	}
	if c.MaxWarmupSeconds <= 0 {
		c.MaxWarmupSeconds = DefaultMaxWarmupSeconds
	}
}

func (c *Config) Validate() error {
	if c.MaxQueueSize <= 0 {
		return bizerror.New(bizerror.ConfigError, "loadTest.maxQueueSize must be greater than 0")
	}
	if c.BucketSeconds <= 0 {
		return bizerror.New(bizerror.ConfigError, "loadTest.bucketSeconds must be greater than 0")
	}
	if c.StopGraceSeconds <= 0 {
		return bizerror.New(bizerror.ConfigError, "loadTest.stopGraceSeconds must be greater than 0")
	}
	if c.MaxConcurrency <= 0 {
		return bizerror.New(bizerror.ConfigError, "loadTest.maxConcurrency must be greater than 0")
	}
	if c.MaxDurationSeconds <= 0 {
		return bizerror.New(bizerror.ConfigError, "loadTest.maxDurationSeconds must be greater than 0")
	}
	if c.MaxWarmupSeconds < 0 {
		return bizerror.New(bizerror.ConfigError, "loadTest.maxWarmupSeconds must be greater than or equal to 0")
	}
	return nil
}
