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
            :service-name="serviceName"
            :group="group"
            :version="version"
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
import { computed, onMounted, ref } from 'vue'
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
const serviceName = computed(() => (route.params.pathId as string) || '')
const group = computed(() => (route.params.group as string) || '')
const version = computed(() => (route.params.version as string) || '')

const activeSubTab = ref<'config' | 'history' | 'report'>('config')
const selectedTaskId = ref<string | null>(null)
const historyRefreshToken = ref(0)
const enginesMeta = ref<LoadTestEnginesMeta | null>(null)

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
