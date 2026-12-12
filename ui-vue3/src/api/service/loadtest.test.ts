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

import { describe, expect, it, vi } from 'vitest'

vi.mock('@/base/http/request', () => ({
  default: vi.fn(() => Promise.resolve({ data: {} }))
}))

import request from '@/base/http/request'
import {
  canStopLoadTest,
  createLoadTestTaskAPI,
  getLoadTestEnginesAPI,
  getLoadTestTaskReportAPI,
  isLoadTestTerminal,
  listLoadTestTasksAPI,
  stopLoadTestTaskAPI
} from './loadtest'

describe('loadtest API helpers', () => {
  it('classifies stoppable and terminal states accurately', () => {
    expect(canStopLoadTest('queued')).toBe(true)
    expect(canStopLoadTest('preparing')).toBe(true)
    expect(canStopLoadTest('running')).toBe(true)
    expect(canStopLoadTest('stopping')).toBe(false)
    expect(canStopLoadTest('finalizing')).toBe(false)
    expect(canStopLoadTest('completed')).toBe(false)

    expect(isLoadTestTerminal('completed')).toBe(true)
    expect(isLoadTestTerminal('stopped')).toBe(true)
    expect(isLoadTestTerminal('failed')).toBe(true)
    expect(isLoadTestTerminal('interrupted')).toBe(true)
    expect(isLoadTestTerminal('running')).toBe(false)
    expect(isLoadTestTerminal('queued')).toBe(false)
  })

  it('invokes expected endpoints', async () => {
    await getLoadTestEnginesAPI()
    expect(request).toHaveBeenCalledWith({ url: '/loadtest/engines', method: 'get' })

    await listLoadTestTasksAPI({ serviceName: 'demo.Svc', pageOffset: 0, pageSize: 10 })
    expect(request).toHaveBeenCalledWith({
      url: '/loadtest/tasks',
      method: 'get',
      params: { serviceName: 'demo.Svc', pageOffset: 0, pageSize: 10 }
    })

    await createLoadTestTaskAPI({
      engine: 'k6',
      mesh: 'default',
      serviceName: 'demo.Svc',
      methodName: 'echo',
      signature: 'java.lang.String->java.lang.String',
      instanceName: 'ins-1',
      concurrency: 2,
      durationSec: 10,
      warmupSec: 2,
      timeoutMs: 3000,
      payloadMode: 'fixed',
      args: ['hi']
    })
    expect(request).toHaveBeenCalledWith(
      expect.objectContaining({
        url: '/loadtest/tasks',
        method: 'post'
      })
    )

    await stopLoadTestTaskAPI('task-1')
    expect(request).toHaveBeenCalledWith({ url: '/loadtest/tasks/task-1/stop', method: 'post' })

    await getLoadTestTaskReportAPI('task-1')
    expect(request).toHaveBeenCalledWith({ url: '/loadtest/tasks/task-1/report', method: 'get' })
  })
})
