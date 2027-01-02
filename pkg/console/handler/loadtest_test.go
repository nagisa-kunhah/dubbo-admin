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

package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"

	appcfg "github.com/apache/dubbo-admin/pkg/config/app"
	loadtestcfg "github.com/apache/dubbo-admin/pkg/config/loadtest"
	"github.com/apache/dubbo-admin/pkg/console/auth"
	"github.com/apache/dubbo-admin/pkg/console/counter"
	"github.com/apache/dubbo-admin/pkg/core/loadtest"
	"github.com/apache/dubbo-admin/pkg/core/lock"
	"github.com/apache/dubbo-admin/pkg/core/manager"
	"github.com/apache/dubbo-admin/pkg/core/versioning"
)

type loadTestHandlerTestContext struct {
	mgr *loadtest.Manager
}

func (loadTestHandlerTestContext) ResourceManager() manager.ResourceManager { return nil }
func (loadTestHandlerTestContext) CounterManager() counter.CounterManager   { return nil }
func (loadTestHandlerTestContext) Config() appcfg.AdminConfig               { return appcfg.AdminConfig{} }
func (loadTestHandlerTestContext) AppContext() context.Context              { return context.Background() }
func (loadTestHandlerTestContext) LockManager() lock.Lock                   { return nil }
func (loadTestHandlerTestContext) RuleVersioning() *versioning.Service      { return nil }
func (c loadTestHandlerTestContext) LoadTestManager() *loadtest.Manager     { return c.mgr }

type stubLoadTestResolver struct{}

func (stubLoadTestResolver) Resolve(_ context.Context, target loadtest.TargetSpec) (*loadtest.TargetSnapshot, error) {
	return &loadtest.TargetSnapshot{
		TargetSpec:     target,
		AppName:        "demo-provider",
		IP:             "127.0.0.1",
		Port:           20000,
		Protocol:       "dubbo",
		Serialization:  "hessian2",
		URL:            "dubbo://127.0.0.1:20000",
		ParameterTypes: []string{"java.lang.String"},
	}, nil
}

type stubLoadTestEngine struct{}

func (stubLoadTestEngine) Name() string        { return loadtest.EngineNameK6 }
func (stubLoadTestEngine) Description() string { return "stub k6" }
func (stubLoadTestEngine) CheckAvailability(_ context.Context) loadtest.EngineInfo {
	return loadtest.EngineInfo{Name: loadtest.EngineNameK6, Available: true, Version: "k6-test"}
}
func (stubLoadTestEngine) Validate(_ *loadtest.TaskSpec) error { return nil }
func (stubLoadTestEngine) Prepare(_ context.Context, _ *loadtest.Task, _ []string) (*loadtest.PreparedRun, error) {
	return &loadtest.PreparedRun{}, nil
}
func (stubLoadTestEngine) Run(_ context.Context, _ *loadtest.Task, _ *loadtest.PreparedRun, sink loadtest.SampleSink) error {
	now := time.Now().UTC()
	sink.Emit(loadtest.Sample{CompletedAt: now, LatencyMs: 12.5, Phase: loadtest.PhaseMeasurement, Outcome: loadtest.OutcomeSuccess})
	sink.Emit(loadtest.Sample{CompletedAt: now.Add(time.Second), LatencyMs: 25.0, Phase: loadtest.PhaseMeasurement, Outcome: loadtest.OutcomeTimeout, ErrorCode: "TIMEOUT"})
	return nil
}

func TestLoadTestHandlersLifecycle(t *testing.T) {
	gin.SetMode(gin.TestMode)
	reg := loadtest.NewEngineRegistry()
	_ = reg.Register(stubLoadTestEngine{})
	mgr := loadtest.NewManager(loadtestcfg.Default(), loadtest.NewMemoryStore(), reg, stubLoadTestResolver{})

	stopCh := make(chan struct{})
	go mgr.RunLoop(stopCh)
	defer func() {
		close(stopCh)
		mgr.WaitForDone()
	}()

	cs := loadTestHandlerTestContext{mgr: mgr}
	r := gin.New()
	r.Use(sessions.Sessions("test", cookie.NewStore([]byte("test-key"))), func(c *gin.Context) {
		if err := auth.PutPrincipal(sessions.Default(c), auth.Principal{Subject: "github:123", Username: "octocat"}); err != nil {
			t.Fatal(err)
		}
	})
	g := r.Group("/api/v1/loadtest")
	g.GET("/engines", GetLoadTestEngines(cs))
	g.POST("/tasks", CreateLoadTestTask(cs))
	g.GET("/tasks", ListLoadTestTasks(cs))
	g.GET("/tasks/:taskId", GetLoadTestTask(cs))
	g.POST("/tasks/:taskId/stop", StopLoadTestTask(cs))
	g.GET("/tasks/:taskId/report", GetLoadTestTaskReport(cs))
	g.GET("/reports/:reportId", GetLoadTestReportByID(cs))

	// 1. GET /engines
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/loadtest/engines", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /engines HTTP %d", rec.Code)
	}
	var enginesResp struct {
		Code string                       `json:"code"`
		Data loadtest.EnginesMetaResponse `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &enginesResp); err != nil {
		t.Fatalf("decode engines resp: %v", err)
	}
	if enginesResp.Code != "Success" || len(enginesResp.Data.Engines) != 1 || !enginesResp.Data.Engines[0].Available {
		t.Fatalf("unexpected engines resp: %+v", enginesResp)
	}

	// 2. POST /tasks
	body := `{"name":"api-smoke","engine":"k6","mesh":"default","serviceName":"com.example.UserService","methodName":"getUser","signature":"java.lang.String->java.lang.String","instanceName":"demo-1","concurrency":2,"durationSec":5,"timeoutMs":1000,"payloadMode":"fixed","args":["alice"]}`
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/loadtest/tasks", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /tasks HTTP %d", rec.Code)
	}
	var createResp struct {
		Code string        `json:"code"`
		Data loadtest.Task `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &createResp); err != nil {
		t.Fatalf("decode create resp: %v", err)
	}
	if createResp.Code != "Success" || createResp.Data.TaskID == "" {
		t.Fatalf("unexpected create resp: %+v", createResp)
	}
	if got := createResp.Data.CreatedBy; got != "github:123" {
		t.Fatalf("createdBy = %q, want github:123", got)
	}
	taskID := createResp.Data.TaskID

	// Wait until completed.
	deadline := time.Now().Add(3 * time.Second)
	var finalTask loadtest.Task
	for time.Now().Before(deadline) {
		rec = httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/loadtest/tasks/"+taskID, nil))
		var getResp struct {
			Code string        `json:"code"`
			Data loadtest.Task `json:"data"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &getResp)
		if getResp.Data.Status.IsTerminal() {
			finalTask = getResp.Data
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if finalTask.Status != loadtest.StatusCompleted {
		t.Fatalf("expected completed task, got %+v", finalTask)
	}

	// 3. GET /tasks/:taskId/report and GET /reports/:reportId
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/loadtest/tasks/"+taskID+"/report", nil))
	var repResp struct {
		Code string          `json:"code"`
		Data loadtest.Report `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &repResp); err != nil {
		t.Fatalf("decode report resp: %v", err)
	}
	if repResp.Code != "Success" || !repResp.Data.HasMeasurement || repResp.Data.Summary.TotalRequests != 2 {
		t.Fatalf("unexpected report resp: %+v", repResp)
	}

	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/loadtest/reports/"+repResp.Data.ReportID, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /reports/:id HTTP %d", rec.Code)
	}

	// 4. GET /tasks list
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/loadtest/tasks?mesh=default&serviceName=com.example.UserService", nil))
	var listResp struct {
		Code string                  `json:"code"`
		Data loadtest.TaskPageResult `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("decode list resp: %v", err)
	}
	if listResp.Code != "Success" || listResp.Data.Total != 1 || len(listResp.Data.Items) != 1 {
		t.Fatalf("unexpected list resp: %+v", listResp)
	}
}

func TestCurrentLoadTestUser(t *testing.T) {
	r := gin.New()
	r.GET("/no-session", func(c *gin.Context) {
		if got := currentLoadTestUser(c); got != "system:unknown" {
			t.Errorf("without middleware: got %q", got)
		}
	})
	r.Use(sessions.Sessions("test", cookie.NewStore([]byte("test-key"))))
	r.GET("/session", func(c *gin.Context) {
		s := sessions.Default(c)
		if got := currentLoadTestUser(c); got != "system:unknown" {
			t.Errorf("empty session: got %q", got)
		}
		s.Set(auth.LegacyUserSessionKey, "admin")
		if got := currentLoadTestUser(c); got != "local:admin" {
			t.Errorf("legacy session: got %q, want local:admin", got)
		}
		s.Set(auth.PrincipalSessionKey, "{")
		if got := currentLoadTestUser(c); got != "system:unknown" {
			t.Errorf("malformed principal with stale user: got %q", got)
		}
	})
	for _, path := range []string{"/no-session", "/session"} {
		r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, path, nil))
	}
}
