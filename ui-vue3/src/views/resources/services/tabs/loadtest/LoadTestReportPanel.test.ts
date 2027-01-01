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

import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import Antd from 'ant-design-vue'
import en from '@/base/i18n/en'
import LoadTestPage from '../loadtest.vue'
import { Select } from 'ant-design-vue'
vi.mock('vue-router', async () => ({
  ...(await vi.importActual<typeof import('vue-router')>('vue-router')),
  useRoute: () => ({ query: {} })
}))
import LoadTestReportPanel from './LoadTestReportPanel.vue'
import LoadTestConfigPanel from './LoadTestConfigPanel.vue'
import LoadTestHistoryPanel from './LoadTestHistoryPanel.vue'
const confirmAction = vi.hoisted(() => vi.fn())
vi.mock('./confirmation', () => ({ useConfirmation: () => confirmAction }))
vi.mock('@/stores/mesh', () => ({ useMeshStore: () => ({ mesh: 'default' }) }))
vi.mock('@/api/service/service', () => ({
  searchService: async () => ({
    data: { list: [{ serviceName: 'Echo', group: 'blue', version: '2' }] }
  }),
  getServiceMethodsAPI: async () => ({ data: [{ methodName: 'test', parameterTypes: [] }] }),
  getServiceMethodDetailAPI: async () => ({ data: { parameterTypes: [] } }),
  getServiceProviderInstancesAPI: async () => ({ data: [{ name: 'provider' }] })
}))
import * as loadtestApi from '@/api/service/loadtest'

vi.mock('@antv/g2', () => ({
  Chart: class MockChart {
    line() {
      return this
    }
    encode() {
      return this
    }
    data() {
      return this
    }
    render() {}
    destroy() {}
  }
}))

const i18n = createI18n({
  legacy: false,
  locale: 'en',
  messages: { en }
})

const baseTask = {
  taskId: 't-1',
  name: 'UserService.getUser',
  engine: 'k6',
  status: 'running' as loadtestApi.LoadTestStatus,
  phase: 'warmup' as loadtestApi.LoadTestPhase,
  target: {
    mesh: 'default',
    serviceName: 'com.example.UserService',
    methodName: 'getUser',
    signature: 'java.lang.String->com.example.User',
    instanceName: 'provider-01'
  },
  load: {
    profile: 'constant_vus',
    concurrency: 5,
    durationSec: 30,
    warmupSec: 5,
    timeoutMs: 3000
  },
  payloadSummary: {
    mode: 'fixed' as const,
    datasetRows: 1,
    attachmentCount: 0
  },
  createdAt: '2026-11-01T00:00:00Z',
  startedAt: '2026-11-01T00:00:01Z',
  updatedAt: '2026-11-01T00:00:02Z'
}

describe('LoadTestReportPanel', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    Object.defineProperty(window, 'matchMedia', {
      writable: true,
      value: vi.fn().mockImplementation((query: string) => ({
        matches: false,
        media: query,
        onchange: null,
        addListener: vi.fn(),
        removeListener: vi.fn(),
        addEventListener: vi.fn(),
        removeEventListener: vi.fn(),
        dispatchEvent: vi.fn()
      }))
    })
  })

  afterEach(() => {
    vi.useRealTimers()
    vi.restoreAllMocks()
  })

  it('hides summary cards before formal measurement starts and allows stopping while running', async () => {
    const getReportSpy = vi.spyOn(loadtestApi, 'getLoadTestTaskReportAPI').mockResolvedValue({
      data: {
        schemaVersion: 'v1',
        reportId: 'r-1',
        taskId: 't-1',
        isPartial: false,
        hasMeasurement: false,
        live: true,
        task: baseTask,
        timeline: [],
        errors: [],
        generatedAt: '2026-11-01T00:00:02Z'
      }
    })
    const stopSpy = vi
      .spyOn(loadtestApi, 'stopLoadTestTaskAPI')
      .mockResolvedValue({ data: {} as any })

    const wrapper = mount(LoadTestReportPanel, {
      props: { taskId: 't-1' },
      global: { plugins: [Antd, i18n] }
    })

    await flushPromises()

    expect(getReportSpy).toHaveBeenCalledWith('t-1')
    expect(wrapper.text()).toContain('Measurement has not started yet')
    expect(wrapper.find('.summary-grid').exists()).toBe(false)

    const stopBtn = wrapper.findAll('button').find((b) => b.text().includes('Stop Task'))
    expect(stopBtn).toBeDefined()
    vi.mocked(confirmAction).mockResolvedValueOnce(false).mockResolvedValueOnce(true)
    await stopBtn!.trigger('click')
    expect(stopSpy).not.toHaveBeenCalled()
    await stopBtn!.trigger('click')
    await flushPromises()
    expect(stopSpy).toHaveBeenCalledWith('t-1')

    wrapper.unmount()
  })

  it('renders summary metrics and hides Stop button when task is completed', async () => {
    vi.spyOn(loadtestApi, 'getLoadTestTaskReportAPI').mockResolvedValue({
      data: {
        schemaVersion: 'v1',
        reportId: 'r-2',
        taskId: 't-2',
        isPartial: false,
        hasMeasurement: true,
        live: false,
        task: {
          ...baseTask,
          taskId: 't-2',
          status: 'completed',
          phase: 'finalizing',
          finishedAt: '2026-11-01T00:00:31Z'
        },
        summary: {
          totalRequests: 1500,
          successCount: 1485,
          failureCount: 15,
          timeoutCount: 5,
          throughputRps: 50,
          errorRate: 0.01,
          avgLatencyMs: 20,
          p50LatencyMs: 18,
          p95LatencyMs: 45,
          p99LatencyMs: 80,
          minLatencyMs: 5,
          maxLatencyMs: 120,
          measuredDurationMs: 30000
        },
        timeline: [
          {
            bucketIndex: 0,
            timestamp: '2026-11-01T00:00:06Z',
            totalRequests: 50,
            successCount: 49,
            failureCount: 1,
            timeoutCount: 0,
            throughputRps: 50,
            errorRate: 0.02,
            avgLatencyMs: 20,
            p50LatencyMs: 18,
            p95LatencyMs: 40,
            p99LatencyMs: 70
          }
        ],
        errors: [
          {
            outcome: 'timeout',
            errorCode: 'TIMEOUT',
            count: 5,
            ratio: 0.003333
          }
        ],
        generatedAt: '2026-11-01T00:00:31Z'
      }
    })

    const wrapper = mount(LoadTestReportPanel, {
      props: { taskId: 't-2' },
      global: { plugins: [Antd, i18n] }
    })

    await flushPromises()

    expect(wrapper.find('.summary-grid').exists()).toBe(true)
    expect(wrapper.text()).toContain('1,500')
    expect(wrapper.text()).toContain('TIMEOUT')
    const stopBtn = wrapper.findAll('button').find((b) => b.text().includes('Stop Task'))
    expect(stopBtn).toBeUndefined()

    wrapper.unmount()
  })
  const common = { serviceName: 'test', group: '', version: '', enginesMeta: null }
  const global = { plugins: [Antd, i18n] }
  it('reports terminal tasks without samples', async () => {
    vi.spyOn(loadtestApi, 'getLoadTestTaskReportAPI').mockResolvedValue({
      data: { task: { ...baseTask, status: 'stopped' }, hasMeasurement: false }
    } as any)
    const w = mount(LoadTestReportPanel, { props: { taskId: 't-1' }, global })
    await flushPromises()
    expect(w.text()).toContain('Task ended without measurement samples')
    w.unmount()
  })
  it('selects a scoped service without exposing the single engine', async () => {
    vi.spyOn(loadtestApi, 'getLoadTestEnginesAPI').mockResolvedValue({
      data: { engines: [{ name: 'k6', version: 'k6-test', available: true }] }
    } as any)
    const w = mount(LoadTestPage, { global })
    await flushPromises()
    const picker = w.findComponent(Select)
    const fields = w.findComponent(LoadTestConfigPanel).findAllComponents(Select)
    expect(fields.map((field) => field.props('disabled'))).toEqual([true, true])
    const key = JSON.stringify(['Echo', 'blue', '2'])
    expect(picker.props('options')).toEqual([{ value: key, label: 'Echo · blue / 2' }])
    picker.vm.$emit('select', key)
    await flushPromises()
    expect(w.findComponent(LoadTestConfigPanel).props()).toMatchObject({
      serviceName: 'Echo',
      group: 'blue',
      version: '2'
    })
    expect(w.text()).not.toContain('k6')
    w.unmount()
  })
  it('explains missing engines', async () => {
    const w = mount(LoadTestConfigPanel, { props: common, global })
    await flushPromises()
    expect(w.text()).toContain('Engine information unavailable')
    w.unmount()
  })
  it('asks before cancelling a queued task in history', async () => {
    vi.spyOn(loadtestApi, 'listLoadTestTasksAPI').mockResolvedValue({
      data: { items: [{ ...baseTask, status: 'queued' }], total: 1 }
    } as any)
    const stop = vi.spyOn(loadtestApi, 'stopLoadTestTaskAPI')
    confirmAction.mockResolvedValueOnce(false)
    const w = mount(LoadTestHistoryPanel, { props: { enginesMeta: null, refreshToken: 0 }, global })
    await flushPromises()
    expect(w.text()).toContain(baseTask.target.serviceName)
    expect(w.text()).not.toContain('k6')
    expect(vi.mocked(loadtestApi.listLoadTestTasksAPI).mock.calls[0][0]).not.toHaveProperty(
      'serviceName'
    )
    await w
      .findAll('button')
      .find((b) => b.text().includes('Cancel'))!
      .trigger('click')
    expect(confirmAction).toHaveBeenCalledWith('Cancel this queued task?')
    expect(stop).not.toHaveBeenCalled()
    w.unmount()
  })
})
