<!--
  ~ Licensed to the Apache Software Foundation (ASF) under one or more
  ~ contributor license agreements.  See the NOTICE file distributed with
  ~ this work for additional information regarding copyright ownership.
  ~ The ASF licenses this file to You under the Apache License, Version 2.0
  ~ (the "License"); you may not use this file except in compliance with
  ~ the License.  You may obtain a copy of the License at
  ~
  ~     http://www.apache.org/licenses/LICENSE-2.0
  ~
  ~ Unless required by applicable law or agreed to in writing, software
  ~ distributed under the License is distributed on an "AS IS" BASIS,
  ~ WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
  ~ See the License for the specific language governing permissions and
  ~ limitations under the License.
-->
<template>
  <div class="loadtest-report-panel">
    <a-empty v-if="!taskId" :description="$t('loadtestDomain.noTaskSelected')" />

    <a-spin v-else :spinning="initialLoading">
      <template v-if="report">
        <!-- Header overview -->
        <div class="report-header">
          <div class="header-left">
            <h3 class="report-title">{{ report.task.name }}</h3>
            <a-space wrap>
              <a-tag :color="statusColor(report.task.status)">
                {{ statusPhaseLabel }}
              </a-tag>
              <a-tag v-if="report.isPartial" color="orange">
                {{ $t('loadtestDomain.partialResultTag') }}
              </a-tag>
              <span class="meta-item">
                {{ $t('loadtestDomain.engine') }}: <strong>{{ report.task.engine }}</strong>
              </span>
              <span class="meta-item">
                {{ $t('loadtestDomain.target') }}:
                <strong>{{ report.task.target.instanceName }}</strong>
              </span>
              <span class="meta-item">
                {{ $t('loadtestDomain.elapsedPlanned') }}: {{ elapsedLabel }} /
                {{ report.task.load.durationSec }}s
              </span>
              <span v-if="lastUpdatedText" class="meta-item">
                {{ $t('loadtestDomain.lastUpdated') }}: {{ lastUpdatedText }}
              </span>
            </a-space>
          </div>
          <div class="header-actions">
            <a-space>
              <a-button
                v-if="canStopLoadTest(report.task.status)"
                danger
                :loading="stopping"
                @click="handleStop"
              >
                {{
                  report.task.status === 'queued'
                    ? $t('loadtestDomain.cancelQueue')
                    : $t('loadtestDomain.stopTask')
                }}
              </a-button>
              <a-button @click="emit('reuse', report.task.load)">{{
                $t('loadtestDomain.reuse')
              }}</a-button>
              <a-button @click="printReport">
                {{ $t('loadtestDomain.printReport') }}
              </a-button>
            </a-space>
          </div>
        </div>

        <a-alert
          v-if="report.task.errorMessage"
          type="error"
          show-icon
          :message="report.task.errorMessage"
          style="margin-bottom: 16px"
        />

        <!-- Before formal measurement starts: never show fake zero metrics -->
        <a-alert
          v-if="!report.hasMeasurement || !report.summary"
          type="info"
          show-icon
          :message="
            $t(
              isLoadTestTerminal(report.task.status)
                ? 'loadtestDomain.noSamples'
                : 'loadtestDomain.waitingMeasurement'
            )
          "
          style="margin-bottom: 16px"
        />

        <template v-else>
          <!-- Summary metric cards -->
          <a-row :gutter="[12, 12]" class="summary-grid">
            <a-col :xs="12" :sm="6">
              <a-card size="small">
                <a-statistic
                  :title="$t('loadtestDomain.totalRequests')"
                  :value="report.summary.totalRequests"
                />
              </a-card>
            </a-col>
            <a-col :xs="12" :sm="6">
              <a-card size="small">
                <a-statistic
                  :title="$t('loadtestDomain.throughputRps')"
                  :value="report.summary.throughputRps"
                  :precision="2"
                  suffix="RPC/s"
                />
              </a-card>
            </a-col>
            <a-col :xs="12" :sm="6">
              <a-card size="small">
                <a-statistic
                  :title="$t('loadtestDomain.errorRate')"
                  :value="report.summary.errorRate * 100"
                  :precision="2"
                  suffix="%"
                />
              </a-card>
            </a-col>
            <a-col :xs="12" :sm="6">
              <a-card size="small">
                <a-statistic
                  :title="$t('loadtestDomain.timeoutCount')"
                  :value="report.summary.timeoutCount"
                />
              </a-card>
            </a-col>
            <a-col :xs="12" :sm="6">
              <a-card size="small">
                <a-statistic
                  :title="$t('loadtestDomain.avgLatency')"
                  :value="report.summary.avgLatencyMs"
                  :precision="2"
                  suffix="ms"
                />
              </a-card>
            </a-col>
            <a-col :xs="12" :sm="6">
              <a-card size="small">
                <a-statistic
                  title="P50"
                  :value="report.summary.p50LatencyMs"
                  :precision="2"
                  suffix="ms"
                />
              </a-card>
            </a-col>
            <a-col :xs="12" :sm="6">
              <a-card size="small">
                <a-statistic
                  title="P95"
                  :value="report.summary.p95LatencyMs"
                  :precision="2"
                  suffix="ms"
                />
              </a-card>
            </a-col>
            <a-col :xs="12" :sm="6">
              <a-card size="small">
                <a-statistic
                  title="P99"
                  :value="report.summary.p99LatencyMs"
                  :precision="2"
                  suffix="ms"
                />
              </a-card>
            </a-col>
          </a-row>

          <!-- Trend Charts -->
          <a-row :gutter="[16, 16]" style="margin-top: 16px">
            <a-col :xs="24" :lg="8">
              <a-card size="small" :title="$t('loadtestDomain.throughputTrend')">
                <div ref="throughputChartEl" class="chart-box" />
              </a-card>
            </a-col>
            <a-col :xs="24" :lg="8">
              <a-card size="small" :title="$t('loadtestDomain.latencyTrend')">
                <div ref="latencyChartEl" class="chart-box" />
              </a-card>
            </a-col>
            <a-col :xs="24" :lg="8">
              <a-card size="small" :title="$t('loadtestDomain.errorRateTrend')">
                <div ref="errorRateChartEl" class="chart-box" />
              </a-card>
            </a-col>
          </a-row>

          <!-- Error breakdown table -->
          <a-card
            size="small"
            :title="$t('loadtestDomain.errorBreakdown')"
            style="margin-top: 16px"
          >
            <a-table
              v-if="report.errors && report.errors.length > 0"
              size="small"
              :pagination="false"
              :columns="errorColumns"
              :data-source="report.errors"
              :row-key="(r: any) => `${r.outcome}-${r.errorCode}`"
            >
              <template #bodyCell="{ column, record }">
                <template v-if="column.key === 'ratio'">
                  {{ (record.ratio * 100).toFixed(2) }}%
                </template>
              </template>
            </a-table>
            <a-typography-text v-else type="secondary">
              {{ $t('loadtestDomain.noErrors') }}
            </a-typography-text>
          </a-card>
        </template>

        <!-- Collapsible configuration snapshot -->
        <a-collapse style="margin-top: 16px">
          <a-collapse-panel key="config" :header="$t('loadtestDomain.configSnapshot')">
            <a-descriptions bordered size="small" :column="2">
              <a-descriptions-item label="Service">
                {{ report.task.target.serviceName }}
              </a-descriptions-item>
              <a-descriptions-item label="Method">
                {{ report.task.target.methodName }} ({{ report.task.target.signature }})
              </a-descriptions-item>
              <a-descriptions-item label="Instance">
                {{ report.task.target.instanceName }} ({{ report.task.target.url || '-' }})
              </a-descriptions-item>
              <a-descriptions-item label="Protocol / Serialization">
                {{ report.task.target.protocol || '-' }} /
                {{ report.task.target.serialization || '-' }}
              </a-descriptions-item>
              <a-descriptions-item label="Load">
                {{ report.task.load.concurrency }} VUs · {{ report.task.load.durationSec }}s (warmup
                {{ report.task.load.warmupSec }}s · timeout {{ report.task.load.timeoutMs }}ms)
              </a-descriptions-item>
              <a-descriptions-item label="Payload">
                {{ report.task.payloadSummary.mode }} ({{
                  report.task.payloadSummary.datasetRows
                }}
                row(s), {{ report.task.payloadSummary.attachmentCount }} attachment(s))
              </a-descriptions-item>
            </a-descriptions>
          </a-collapse-panel>
        </a-collapse>
      </template>
    </a-spin>
  </div>
</template>

<script setup lang="ts">
import { useConfirmation } from './confirmation'
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import dayjs from 'dayjs'
import { Chart } from '@antv/g2'
import { message } from 'ant-design-vue'
import { useI18n } from 'vue-i18n'
import {
  canStopLoadTest,
  getLoadTestTaskReportAPI,
  isLoadTestTerminal,
  stopLoadTestTaskAPI,
  type LoadTestReport,
  type LoadTestStatus
} from '@/api/service/loadtest'

const props = defineProps<{
  taskId: string | null
}>()

const emit = defineEmits<{
  (e: 'updated'): void
  (e: 'reuse', load: LoadTestReport['task']['load']): void
}>()

const { t } = useI18n()
const confirmAction = useConfirmation()

const printReport = () => window.print()
const initialLoading = ref(false)
const stopping = ref(false)
const report = ref<LoadTestReport | null>(null)
const lastUpdatedAt = ref<Date | null>(null)

const throughputChartEl = ref<HTMLElement | null>(null)
const latencyChartEl = ref<HTMLElement | null>(null)
const errorRateChartEl = ref<HTMLElement | null>(null)

let throughputChart: Chart | null = null
let latencyChart: Chart | null = null
let errorRateChart: Chart | null = null
let pollTimer: ReturnType<typeof setInterval> | null = null

const statusPhaseLabel = computed(() => {
  if (!report.value) return ''
  const st = t(`loadtestDomain.statuses.${report.value.task.status}`)
  if (report.value.task.status === 'running' && report.value.task.phase) {
    return `${st} · ${t(`loadtestDomain.phases.${report.value.task.phase}`)}`
  }
  return st
})

const elapsedLabel = computed(() => {
  const task = report.value?.task
  if (!task?.startedAt) return '0s'
  const start = dayjs(task.startedAt)
  const end = task.finishedAt ? dayjs(task.finishedAt) : dayjs()
  const sec = Math.max(0, end.diff(start, 'second'))
  return `${sec}s`
})

const lastUpdatedText = computed(() => {
  if (!lastUpdatedAt.value) return ''
  return dayjs(lastUpdatedAt.value).format('HH:mm:ss')
})

const errorColumns = computed(() => [
  { title: t('loadtestDomain.errorOutcome'), dataIndex: 'outcome', key: 'outcome' },
  { title: t('loadtestDomain.errorCode'), dataIndex: 'errorCode', key: 'errorCode' },
  { title: t('loadtestDomain.errorCount'), dataIndex: 'count', key: 'count' },
  { title: t('loadtestDomain.errorRatio'), dataIndex: 'ratio', key: 'ratio' },
  { title: t('loadtestDomain.errorSample'), dataIndex: 'sampleMessage', key: 'sampleMessage' }
])

const statusColor = (status: LoadTestStatus): string => {
  switch (status) {
    case 'completed':
      return 'green'
    case 'running':
      return 'blue'
    case 'queued':
    case 'preparing':
      return 'geekblue'
    case 'stopping':
    case 'finalizing':
      return 'gold'
    case 'stopped':
    case 'interrupted':
      return 'orange'
    case 'failed':
      return 'red'
    default:
      return 'default'
  }
}

const destroyCharts = () => {
  throughputChart?.destroy()
  latencyChart?.destroy()
  errorRateChart?.destroy()
  throughputChart = null
  latencyChart = null
  errorRateChart = null
}

const renderCharts = async () => {
  await nextTick()
  const timeline = report.value?.timeline || []
  if (!report.value?.hasMeasurement || timeline.length === 0) {
    destroyCharts()
    return
  }

  // Skip canvas rendering in headless unit tests (jsdom has no real canvas context).
  if (typeof window === 'undefined' || !throughputChartEl.value) {
    return
  }

  try {
    const tData = timeline.map((b) => ({
      time: dayjs(b.timestamp).format('HH:mm:ss'),
      rps: b.throughputRps
    }))
    if (!throughputChart) {
      throughputChart = new Chart({
        container: throughputChartEl.value,
        autoFit: true,
        height: 220
      })
      throughputChart.line().encode('x', 'time').encode('y', 'rps')
    }
    throughputChart.data(tData)
    throughputChart.render()

    const lData = timeline.flatMap((b) => {
      const time = dayjs(b.timestamp).format('HH:mm:ss')
      return [
        { time, metric: 'Avg', value: b.avgLatencyMs },
        { time, metric: 'P95', value: b.p95LatencyMs },
        { time, metric: 'P99', value: b.p99LatencyMs }
      ]
    })
    if (latencyChartEl.value) {
      if (!latencyChart) {
        latencyChart = new Chart({
          container: latencyChartEl.value,
          autoFit: true,
          height: 220
        })
        latencyChart.line().encode('x', 'time').encode('y', 'value').encode('color', 'metric')
      }
      latencyChart.data(lData)
      latencyChart.render()
    }

    const eData = timeline.map((b) => ({
      time: dayjs(b.timestamp).format('HH:mm:ss'),
      errorPct: Number((b.errorRate * 100).toFixed(2))
    }))
    if (errorRateChartEl.value) {
      if (!errorRateChart) {
        errorRateChart = new Chart({
          container: errorRateChartEl.value,
          autoFit: true,
          height: 220
        })
        errorRateChart.line().encode('x', 'time').encode('y', 'errorPct')
      }
      errorRateChart.data(eData)
      errorRateChart.render()
    }
  } catch {
    // Ignore chart rendering issues in non-browser environments.
  }
}

const stopPolling = () => {
  if (pollTimer !== null) {
    clearInterval(pollTimer)
    pollTimer = null
  }
}

const fetchReport = async (isInitial = false): Promise<LoadTestReport | null> => {
  if (!props.taskId) return null
  if (isInitial) {
    initialLoading.value = true
  }
  try {
    const res = await getLoadTestTaskReportAPI(props.taskId)
    report.value = res?.data || null
    lastUpdatedAt.value = new Date()
    await renderCharts()

    if (report.value && isLoadTestTerminal(report.value.task.status)) {
      stopPolling()
      emit('updated')
    }
    return report.value
  } finally {
    if (isInitial) {
      initialLoading.value = false
    }
  }
}

const startPolling = () => {
  stopPolling()
  if (!props.taskId) return
  pollTimer = setInterval(() => {
    fetchReport(false)
  }, 2000)
}

const handleStop = async () => {
  if (!props.taskId) return
  const taskId = props.taskId
  const status = report.value?.task.status
  if (
    !(await confirmAction(
      t(status === 'queued' ? 'loadtestDomain.cancelConfirm' : 'loadtestDomain.stopConfirm')
    )) ||
    props.taskId !== taskId ||
    report.value?.task.status !== status
  )
    return
  stopping.value = true
  try {
    await stopLoadTestTaskAPI(props.taskId)
    message.success(t('loadtestDomain.stopRequested'))
    await fetchReport(false)
    emit('updated')
  } catch {
    message.error(t('loadtestDomain.failedAction'))
  } finally {
    stopping.value = false
  }
}

watch(
  () => props.taskId,
  async (newId) => {
    stopPolling()
    destroyCharts()
    report.value = null
    if (!newId) return
    const loaded = await fetchReport(true)
    if (loaded && !isLoadTestTerminal(loaded.task.status)) {
      startPolling()
    }
  },
  { immediate: true }
)

onBeforeUnmount(() => {
  stopPolling()
  destroyCharts()
})
</script>

<style lang="less" scoped>
.loadtest-report-panel {
  .report-header {
    display: flex;
    justify-content: space-between;
    align-items: flex-start;
    flex-wrap: wrap;
    gap: 12px;
    margin-bottom: 16px;
  }
  .report-title {
    margin: 0 0 8px;
    font-size: 16px;
    font-weight: 600;
  }
  .meta-item {
    font-size: 13px;
    color: rgba(0, 0, 0, 0.65);
  }
  .chart-box {
    width: 100%;
    height: 220px;
  }
}
</style>
