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

import request from '@/base/http/request'

export type LoadTestStatus =
  | 'queued'
  | 'preparing'
  | 'running'
  | 'stopping'
  | 'finalizing'
  | 'completed'
  | 'stopped'
  | 'failed'
  | 'interrupted'

export type LoadTestPhase = 'none' | 'preflight' | 'warmup' | 'measurement' | 'finalizing'

export type LoadTestPayloadMode = 'fixed' | 'jsonl'

export interface LoadTestEngineInfo {
  name: string
  description: string
  available: boolean
  version?: string
  message?: string
}

export interface LoadTestEnginesMeta {
  persistent: boolean
  maxQueueSize: number
  maxConcurrency: number
  maxDurationSeconds: number
  maxWarmupSeconds: number
  engines: LoadTestEngineInfo[]
}

export interface LoadTestTargetSnapshot {
  mesh: string
  serviceName: string
  group?: string
  version?: string
  methodName: string
  signature: string
  instanceName: string
  appName?: string
  ip?: string
  port?: number
  protocol?: string
  serialization?: string
  url?: string
  parameterTypes?: string[]
}

export interface LoadTestLoadConfig {
  profile: string
  concurrency: number
  durationSec: number
  warmupSec: number
  timeoutMs: number
  bucketSeconds?: number
}

export interface LoadTestPayloadSummary {
  mode: LoadTestPayloadMode
  datasetRows: number
  attachmentCount: number
}

export interface LoadTestReportSummary {
  totalRequests: number
  successCount: number
  failureCount: number
  timeoutCount: number
  throughputRps: number
  errorRate: number
  avgLatencyMs: number
  p50LatencyMs: number
  p95LatencyMs: number
  p99LatencyMs: number
  minLatencyMs: number
  maxLatencyMs: number
  measuredDurationMs: number
}

export interface LoadTestTimelineBucket {
  bucketIndex: number
  timestamp: string
  totalRequests: number
  successCount: number
  failureCount: number
  timeoutCount: number
  throughputRps: number
  errorRate: number
  avgLatencyMs: number
  p50LatencyMs: number
  p95LatencyMs: number
  p99LatencyMs: number
}

export interface LoadTestErrorCategory {
  outcome: string
  errorCode: string
  count: number
  ratio: number
  sampleMessage?: string
}

export interface LoadTestTask {
  taskId: string
  reportId?: string
  name: string
  engine: string
  status: LoadTestStatus
  phase: LoadTestPhase
  queuePosition?: number
  stopRequested: boolean
  isPartial: boolean
  hasMeasurement: boolean
  errorMessage?: string
  createdBy?: string
  target: LoadTestTargetSnapshot
  load: LoadTestLoadConfig
  payloadSummary: LoadTestPayloadSummary
  summary?: LoadTestReportSummary
  createdAt: string
  startedAt?: string
  measuredStartedAt?: string
  finishedAt?: string
  updatedAt: string
}

export interface LoadTestReport {
  schemaVersion: string
  reportId: string
  taskId: string
  isPartial: boolean
  hasMeasurement: boolean
  live: boolean
  task: Omit<
    LoadTestTask,
    'queuePosition' | 'stopRequested' | 'isPartial' | 'hasMeasurement' | 'summary' | 'reportId'
  >
  summary?: LoadTestReportSummary
  timeline: LoadTestTimelineBucket[]
  errors: LoadTestErrorCategory[]
  exportStatus?: string
  aiAnalysisStatus?: string
  generatedAt: string
}

export interface CreateLoadTestTaskPayload {
  name?: string
  engine: string
  mesh: string
  serviceName: string
  group?: string
  version?: string
  methodName: string
  signature: string
  instanceName: string
  profile?: string
  concurrency: number
  durationSec: number
  warmupSec: number
  timeoutMs: number
  payloadMode: LoadTestPayloadMode
  args?: any[]
  datasetText?: string
  attachments?: Record<string, string>
}

export interface ListLoadTestTasksParams {
  serviceName?: string
  group?: string
  version?: string
  status?: string
  pageOffset?: number
  pageSize?: number
}

export const isLoadTestTerminal = (status?: LoadTestStatus): boolean => {
  return (
    status === 'completed' ||
    status === 'stopped' ||
    status === 'failed' ||
    status === 'interrupted'
  )
}

export const canStopLoadTest = (status?: LoadTestStatus): boolean => {
  return status === 'queued' || status === 'preparing' || status === 'running'
}

export const getLoadTestEnginesAPI = (): Promise<{ data: LoadTestEnginesMeta }> => {
  return request({
    url: '/loadtest/engines',
    method: 'get'
  })
}

export const createLoadTestTaskAPI = (
  data: CreateLoadTestTaskPayload
): Promise<{ data: LoadTestTask }> => {
  return request({
    url: '/loadtest/tasks',
    method: 'post',
    data
  })
}

export const listLoadTestTasksAPI = (
  params: ListLoadTestTasksParams
): Promise<{ data: { total: number; items: LoadTestTask[] } }> => {
  return request({
    url: '/loadtest/tasks',
    method: 'get',
    params
  })
}

export const getLoadTestTaskAPI = (taskId: string): Promise<{ data: LoadTestTask }> => {
  return request({
    url: `/loadtest/tasks/${encodeURIComponent(taskId)}`,
    method: 'get'
  })
}

export const stopLoadTestTaskAPI = (taskId: string): Promise<{ data: LoadTestTask }> => {
  return request({
    url: `/loadtest/tasks/${encodeURIComponent(taskId)}/stop`,
    method: 'post'
  })
}

export const getLoadTestTaskReportAPI = (taskId: string): Promise<{ data: LoadTestReport }> => {
  return request({
    url: `/loadtest/tasks/${encodeURIComponent(taskId)}/report`,
    method: 'get'
  })
}
