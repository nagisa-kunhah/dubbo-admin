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
  <div class="__container_services_tabs_loadtest">
    <a-card :bordered="false" :body-style="{ padding: '20px 24px' }">
      <a-tabs v-model:activeKey="activeSubTab">
        <a-tab-pane key="config" :tab="$t('loadtestDomain.configTab')">
          <a-form layout="vertical">
            <a-form-item
              :label="[$t('serviceName'), $t('group'), $t('version')].join(' / ')"
              required
            >
              <a-select
                show-search
                :filter-option="false"
                :options="options"
                :loading="searching"
                :value="target ? keyOf(target) : undefined"
                :placeholder="$t('serviceName')"
                @search="search"
                @select="selectService"
                @popupScroll="loadMore"
              />
              <a-button v-if="failed" type="link" @click="search()">{{ $t('refresh') }}</a-button>
            </a-form-item>
          </a-form>
          <LoadTestConfigPanel
            ref="configPanel"
            :service-name="serviceName"
            :group="group"
            :version="version"
            :engines-meta="enginesMeta"
            @created="handleTaskCreated"
          />
        </a-tab-pane>

        <a-tab-pane key="history" :tab="$t('loadtestDomain.historyTab')">
          <LoadTestHistoryPanel
            :key="meshStore.mesh"
            :engines-meta="enginesMeta"
            :refresh-token="historyRefreshToken"
            @select="handleSelectTask"
          />
        </a-tab-pane>

        <a-tab-pane key="report" :tab="$t('loadtestDomain.reportTab')">
          <LoadTestReportPanel
            @reuse="reuse"
            :task-id="selectedTaskId"
            @updated="historyRefreshToken++"
          />
        </a-tab-pane>
      </a-tabs>
    </a-card>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useMeshStore } from '@/stores/mesh'
import { searchService } from '@/api/service/service'
import { useRoute } from 'vue-router'
import {
  getLoadTestEnginesAPI,
  type LoadTestEnginesMeta,
  type LoadTestTask
} from '@/api/service/loadtest'
import LoadTestConfigPanel from './loadtest/LoadTestConfigPanel.vue'
import LoadTestHistoryPanel from './loadtest/LoadTestHistoryPanel.vue'
import LoadTestReportPanel from './loadtest/LoadTestReportPanel.vue'

defineOptions({
  name: 'ServiceLoadTestTab'
})

const configPanel = ref<InstanceType<typeof LoadTestConfigPanel>>()
function reuse(load: LoadTestTask['load']) {
  activeSubTab.value = 'config'
  configPanel.value?.reuse(load)
}
const route = useRoute()
type Service = { serviceName: string; group?: string; version?: string }
const meshStore = useMeshStore()
const target = ref<Service>()
const services = ref<Service[]>([])
const searching = ref(false)
const failed = ref(false)
const serviceName = computed(() => target.value?.serviceName || '')
const group = computed(() => target.value?.group || '')
const version = computed(() => target.value?.version || '')
const keyOf = (item: Service) =>
  JSON.stringify([item.serviceName, item.group || '', item.version || ''])
const choices = computed(() => {
  const items = new Map(services.value.map((item) => [keyOf(item), item]))
  if (target.value) items.set(keyOf(target.value), target.value)
  return items
})
const options = computed(() =>
  Array.from(choices.value, ([value, item]) => ({
    value,
    label: item.serviceName + ' · ' + (item.group || '—') + ' / ' + (item.version || '—')
  }))
)
function selectService(key: string) {
  target.value = choices.value.get(key)
}
let requestId = 0
let lastQuery = ''
let total = 0
function loadMore(event: Event) {
  const el = event.target as HTMLElement
  if (
    !searching.value &&
    services.value.length < total &&
    el.scrollHeight - el.scrollTop <= el.clientHeight + 8
  ) {
    search(lastQuery, services.value.length)
  }
}
async function search(keywords = '', pageOffset = 0) {
  if (!meshStore.mesh) return
  lastQuery = keywords
  const id = ++requestId
  searching.value = true
  failed.value = false
  try {
    const res = await searchService({ keywords, pageOffset, pageSize: 50 })
    if (id !== requestId) return
    const rows = res.data.list || []
    services.value = pageOffset ? [...services.value, ...rows] : rows
    total = rows.length ? res.data.pageInfo?.total || 0 : 0
  } catch {
    if (id === requestId) {
      services.value = []
      failed.value = true
    }
  } finally {
    if (id === requestId) searching.value = false
  }
}

const activeSubTab = ref<'config' | 'history' | 'report'>('config')
const selectedTaskId = ref<string | null>(null)
const historyRefreshToken = ref(0)
const enginesMeta = ref<LoadTestEnginesMeta | null>(null)

watch(
  () => route.query,
  ({ serviceName, group, version }) => {
    if (typeof serviceName === 'string') {
      target.value = {
        serviceName,
        group: typeof group === 'string' ? group : '',
        version: typeof version === 'string' ? version : ''
      }
      activeSubTab.value = 'config'
    }
  },
  { immediate: true }
)
watch(
  () => meshStore.mesh,
  (mesh, previous) => {
    ++requestId
    searching.value = false
    total = 0
    services.value = []
    if (previous) {
      target.value = undefined
      selectedTaskId.value = null
      activeSubTab.value = 'config'
    }
    if (mesh) search()
  },
  { immediate: true }
)

const loadEnginesMeta = async () => {
  try {
    const res = await getLoadTestEnginesAPI()
    enginesMeta.value = res?.data || null
  } catch (err) {
    console.error('failed to load loadtest engines metadata', err)
  }
}

const handleTaskCreated = (task: LoadTestTask) => {
  selectedTaskId.value = task.taskId
  historyRefreshToken.value++
  activeSubTab.value = 'report'
}

const handleSelectTask = (taskId: string) => {
  selectedTaskId.value = taskId
  activeSubTab.value = 'report'
}

onMounted(() => {
  loadEnginesMeta()
})
</script>

<style lang="less" scoped>
.__container_services_tabs_loadtest {
  width: 100%;
}
</style>
