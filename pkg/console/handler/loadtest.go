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
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-contrib/sessions"
	"github.com/gin-gonic/gin"

	"github.com/apache/dubbo-admin/pkg/console/auth"
	consolectx "github.com/apache/dubbo-admin/pkg/console/context"
	"github.com/apache/dubbo-admin/pkg/console/model"
	"github.com/apache/dubbo-admin/pkg/console/service"
	"github.com/apache/dubbo-admin/pkg/console/util"
)

func GetLoadTestEngines(ctx consolectx.Context) gin.HandlerFunc {
	return func(c *gin.Context) {
		resp, err := service.GetLoadTestEnginesMeta(ctx)
		if err != nil {
			util.HandleServiceError(c, err)
			return
		}
		c.JSON(http.StatusOK, model.NewSuccessResp(resp))
	}
}

func CreateLoadTestTask(ctx consolectx.Context) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req model.CreateLoadTestTaskReq
		// Bound JSON decoding before validating the decoded dataset and other fields.
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8<<20)
		if err := c.ShouldBindJSON(&req); err != nil {
			util.HandleArgumentError(c, err)
			return
		}
		if err := req.Validate(c.Query("mesh")); err != nil {
			util.HandleArgumentError(c, err)
			return
		}

		resp, err := service.CreateLoadTestTask(ctx, req, currentLoadTestUser(c))
		if err != nil {
			util.HandleServiceError(c, err)
			return
		}
		c.JSON(http.StatusOK, model.NewSuccessResp(resp))
	}
}

func ListLoadTestTasks(ctx consolectx.Context) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req model.ListLoadTestTasksReq
		if err := c.ShouldBindQuery(&req); err != nil {
			util.HandleArgumentError(c, err)
			return
		}
		resp, err := service.ListLoadTestTasks(ctx, req)
		if err != nil {
			util.HandleServiceError(c, err)
			return
		}
		c.JSON(http.StatusOK, model.NewSuccessResp(resp))
	}
}

func GetLoadTestTask(ctx consolectx.Context) gin.HandlerFunc {
	return func(c *gin.Context) {
		taskID := strings.TrimSpace(c.Param("taskId"))
		if taskID == "" {
			util.HandleArgumentError(c, fmt.Errorf("taskId is required"))
			return
		}
		resp, err := service.GetLoadTestTask(ctx, taskID)
		if err != nil {
			util.HandleServiceError(c, err)
			return
		}
		c.JSON(http.StatusOK, model.NewSuccessResp(resp))
	}
}

func StopLoadTestTask(ctx consolectx.Context) gin.HandlerFunc {
	return func(c *gin.Context) {
		taskID := strings.TrimSpace(c.Param("taskId"))
		if taskID == "" {
			util.HandleArgumentError(c, fmt.Errorf("taskId is required"))
			return
		}
		resp, err := service.StopLoadTestTask(ctx, taskID)
		if err != nil {
			util.HandleServiceError(c, err)
			return
		}
		c.JSON(http.StatusOK, model.NewSuccessResp(resp))
	}
}

func GetLoadTestTaskReport(ctx consolectx.Context) gin.HandlerFunc {
	return func(c *gin.Context) {
		taskID := strings.TrimSpace(c.Param("taskId"))
		if taskID == "" {
			util.HandleArgumentError(c, fmt.Errorf("taskId is required"))
			return
		}
		resp, err := service.GetLoadTestTaskReport(ctx, taskID)
		if err != nil {
			util.HandleServiceError(c, err)
			return
		}
		c.JSON(http.StatusOK, model.NewSuccessResp(resp))
	}
}

func GetLoadTestReportByID(ctx consolectx.Context) gin.HandlerFunc {
	return func(c *gin.Context) {
		reportID := strings.TrimSpace(c.Param("reportId"))
		if reportID == "" {
			util.HandleArgumentError(c, fmt.Errorf("reportId is required"))
			return
		}
		resp, err := service.GetLoadTestReportByID(ctx, reportID)
		if err != nil {
			util.HandleServiceError(c, err)
			return
		}
		c.JSON(http.StatusOK, model.NewSuccessResp(resp))
	}
}

func currentLoadTestUser(c *gin.Context) string {
	if _, exists := c.Get(sessions.DefaultKey); !exists {
		return "system:unknown"
	}
	principal, err := auth.PrincipalFromSession(sessions.Default(c))
	if err != nil || strings.TrimSpace(principal.Subject) == "" {
		return "system:unknown"
	}
	return strings.TrimSpace(principal.Subject)
}
