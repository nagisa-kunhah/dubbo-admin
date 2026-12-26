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
  <div class="loadtest-history-panel">
    <a-alert
      v-if="enginesMeta && !enginesMeta.persistent"
      type="info"
      show-icon
      :message="$t('loadtestDomain.memoryStoreWarning')"
      style="margin-bottom: 16px"
    />

    <div class="toolbar">
      <a-space>
        <a-select
          v-model:value="statusFilter"
          style="width: 160px"
          allow-clear
          :placeholder="$t('loadtestDomain.allStatus')"
          :options="statusOptions"
          @change="handleFilterChange"
        />
        <a-button :loading="loading" @click="fetchTasks">
          {{ $t('refresh') }}
        </a-button>
      </a-space>
    </div>

    <a-table
      row-key="taskId"
      :columns="columns"
      :data-source="tasks"
      :loading="loading"
      :pagination="pagination"
      @change="onTableChange"
    >
      <template #bodyCell="{ column, record }">
        <template v-if="column.key === 'name'">
          <a @click="emit('select', record.taskId)">{{ record.name }}</a>
          <div class="sub-text">{{ record.target?.methodName }}</div>
        </template>

        <template v-else-if="column.key === 'target'">
          <div>{{ record.target?.instanceName }}</div>
          <div class="sub-text">{{ record.engine }}</div>
        </template>

        <template v-else-if="column.key === 'status'">
          <a-tag :color="statusColor(record.status)">
            {{ $t(`loadtestDomain.statuses.${record.status}`) }}
          </a-tag>
          <a-tag v-if="record.isPartial" color="orange">
            {{ $t('loadtestDomain.partialResultTag') }}
          </a-tag>
          <div v-if="record.status === 'queued' && record.queuePosition" class="sub-text">
            #{{ record.queuePosition }}
          </div>
        </template>

        <template v-else-if="column.key === 'load'">
          {{ record.load?.concurrency }} VUs / {{ record.load?.durationSec }}s
        </template>

        <template v-else-if="column.key === 'metrics'">
          <template v-if="record.hasMeasurement && record.summary">
            <div>{{ record.summary.throughputRps.toFixed(1) }} RPC/s</div>
            <div class="sub-text">
              Err {{ (record.summary.errorRate * 100).toFixed(2) }}% · P95
              {{ record.summary.p95LatencyMs.toFixed(1) }}ms
            </div>
          </template>
          <span v-else class="sub-text">-</span>
        </template>

        <template v-else-if="column.key === 'createdAt'">
          {{ formatTime(record.createdAt) }}
        </template>

        <template v-else-if="column.key === 'actions'">
          <a-space>
            <a-button type="link" size="small" @click="emit('select', record.taskId)">
              {{ $t('loadtestDomain.viewReport') }}
            </a-button>
            <a-button
              v-if="canStopLoadTest(record.status)"
              type="link"
              danger
              size="small"
              :loading="stoppingId === record.taskId"
              @click="handleStop(record.taskId, record.status)"
            >
              {{
                record.status === 'queued'
                  ? $t('loadtestDomain.cancelQueue')
                  : $t('loadtestDomain.stopTask')
              }}
            </a-button>
          </a-space>
        </template>
      </template>
    </a-table>
  </div>
</template>

<script setup lang="ts">
import { useConfirmation } from './confirmation'
import { computed, ref, watch } from 'vue'
import dayjs from 'dayjs'
import { message } from 'ant-design-vue'
import { useI18n } from 'vue-i18n'
import { useMeshStore } from '@/stores/mesh'
import {
  canStopLoadTest,
  listLoadTestTasksAPI,
  stopLoadTestTaskAPI,
  type LoadTestEnginesMeta,
  type LoadTestStatus,
  type LoadTestTask
} from '@/api/service/loadtest'

const props = defineProps<{
  serviceName: string
  group: string
  version: string
  enginesMeta: LoadTestEnginesMeta | null
  refreshToken: number
}>()

const emit = defineEmits<{
  (e: 'select', taskId: string): void
}>()

const { t } = useI18n()
const confirmAction = useConfirmation()
const meshStore = useMeshStore()

const loading = ref(false)
const stoppingId = ref<string | null>(null)
const tasks = ref<LoadTestTask[]>([])
const total = ref(0)
const currentPage = ref(1)
const pageSize = ref(10)
const statusFilter = ref<string | undefined>(undefined)

const statusOptions = computed(() =>
  (
    [
      'queued',
      'preparing',
      'running',
      'stopping',
      'finalizing',
      'completed',
      'stopped',
      'failed',
      'interrupted'
    ] as LoadTestStatus[]
  ).map((st) => ({
    label: t(`loadtestDomain.statuses.${st}`),
    value: st
  }))
)

const columns = computed(() => [
  { title: t('loadtestDomain.taskName'), key: 'name' },
  { title: t('loadtestDomain.target'), key: 'target' },
  { title: t('loadtestDomain.status'), key: 'status' },
  { title: t('loadtestDomain.loadConfig'), key: 'load' },
  { title: t('loadtestDomain.throughputRps'), key: 'metrics' },
  { title: t('loadtestDomain.createdAt'), key: 'createdAt' },
  { title: t('loadtestDomain.actions'), key: 'actions' }
])

const pagination = computed(() => ({
  current: currentPage.value,
  pageSize: pageSize.value,
  total: total.value,
  showSizeChanger: true
}))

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

const formatTime = (iso?: string): string => {
  if (!iso) return '-'
  return dayjs(iso).format('YYYY-MM-DD HH:mm:ss')
}

const fetchTasks = async () => {
  if (!props.serviceName) return
  loading.value = true
  try {
    const res = await listLoadTestTasksAPI({
      serviceName: props.serviceName,
      group: props.group,
      version: props.version,
      status: statusFilter.value,
      pageOffset: (currentPage.value - 1) * pageSize.value,
      pageSize: pageSize.value
    })
    tasks.value = res?.data?.items || []
    total.value = res?.data?.total || 0
  } finally {
    loading.value = false
  }
}

const handleFilterChange = () => {
  currentPage.value = 1
  fetchTasks()
}

const onTableChange = (pag: any) => {
  currentPage.value = pag.current || 1
  pageSize.value = pag.pageSize || 10
  fetchTasks()
}

const handleStop = async (taskId: string, status: string) => {
  if (
    !(await confirmAction(
      t(status === 'queued' ? 'loadtestDomain.cancelConfirm' : 'loadtestDomain.stopConfirm')
    )) ||
    !tasks.value.some((x) => x.taskId === taskId && x.status === status)
  )
    return
  stoppingId.value = taskId
  try {
    await stopLoadTestTaskAPI(taskId)
    message.success(t('loadtestDomain.stopRequested'))
    await fetchTasks()
  } catch {
    message.error(t('loadtestDomain.failedAction'))
  } finally {
    stoppingId.value = null
  }
}

watch(
  () => [props.serviceName, props.group, props.version, meshStore.mesh, props.refreshToken],
  () => {
    fetchTasks()
  },
  { immediate: true }
)
</script>

<style lang="less" scoped>
.loadtest-history-panel {
  .toolbar {
    display: flex;
    justify-content: space-between;
    margin-bottom: 16px;
  }
  .sub-text {
    font-size: 12px;
    color: rgba(0, 0, 0, 0.45);
  }
}
</style>
