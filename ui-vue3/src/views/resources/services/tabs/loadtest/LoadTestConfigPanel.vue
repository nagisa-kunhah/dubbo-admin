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
  <div class="loadtest-config-panel">
    <a-alert
      v-if="enginesMeta && !enginesMeta.persistent"
      type="info"
      show-icon
      :message="$t('loadtestDomain.memoryStoreWarning')"
      style="margin-bottom: 16px"
    />
    <a-alert
      v-if="selectedEngineInfo && !selectedEngineInfo.available"
      type="warning"
      show-icon
      :message="$t('loadtestDomain.engineUnavailableWarning')"
      :description="selectedEngineInfo.message"
      style="margin-bottom: 16px"
    />

    <a-form layout="vertical">
      <a-row :gutter="[16, 8]">
        <a-col :xs="24" :md="12">
          <a-form-item :label="$t('loadtestDomain.taskName')">
            <a-input
              v-model:value="form.name"
              :placeholder="$t('loadtestDomain.taskNamePlaceholder')"
            />
          </a-form-item>
        </a-col>
        <a-col :xs="24" :md="12">
          <a-form-item :label="$t('loadtestDomain.engine')">
            <a-select v-model:value="form.engine" :options="engineOptions" />
            <div v-if="selectedEngineInfo?.version" class="field-hint">
              {{ selectedEngineInfo.version }}
            </div>
          </a-form-item>
        </a-col>

        <a-col :xs="24" :md="12">
          <a-form-item :label="$t('loadtestDomain.method')" required>
            <a-select
              v-model:value="selectedMethodKey"
              :options="methodOptions"
              :loading="loadingMethods"
              :placeholder="$t('loadtestDomain.methodPlaceholder')"
              show-search
              option-filter-prop="label"
              @change="onMethodChange"
            />
            <div v-if="currentMethodDetail" class="field-hint">
              ({{ currentMethodDetail.parameterTypes.join(', ') }}) =&gt;
              {{ currentMethodDetail.returnType || 'void' }}
            </div>
          </a-form-item>
        </a-col>

        <a-col :xs="24" :md="12">
          <a-form-item :label="$t('loadtestDomain.instance')" required>
            <a-select
              v-model:value="form.instanceName"
              :options="providerOptions"
              :loading="loadingProviders"
              :placeholder="$t('loadtestDomain.instancePlaceholder')"
              show-search
              option-filter-prop="label"
            />
          </a-form-item>
        </a-col>

        <a-col :xs="12" :md="6">
          <a-form-item :label="$t('loadtestDomain.concurrency')" required>
            <a-input-number
              v-model:value="form.concurrency"
              :min="1"
              :max="enginesMeta?.maxConcurrency || 500"
              style="width: 100%"
            />
          </a-form-item>
        </a-col>
        <a-col :xs="12" :md="6">
          <a-form-item :label="$t('loadtestDomain.durationSec')" required>
            <a-input-number
              v-model:value="form.durationSec"
              :min="1"
              :max="enginesMeta?.maxDurationSeconds || 3600"
              style="width: 100%"
            />
          </a-form-item>
        </a-col>
        <a-col :xs="12" :md="6">
          <a-form-item :label="$t('loadtestDomain.warmupSec')">
            <a-input-number
              v-model:value="form.warmupSec"
              :min="0"
              :max="enginesMeta?.maxWarmupSeconds || 300"
              style="width: 100%"
            />
          </a-form-item>
        </a-col>
        <a-col :xs="12" :md="6">
          <a-form-item :label="$t('loadtestDomain.timeoutMs')">
            <a-input-number
              v-model:value="form.timeoutMs"
              :min="100"
              :max="60000"
              :step="500"
              style="width: 100%"
            />
          </a-form-item>
        </a-col>
      </a-row>

      <a-form-item :label="$t('loadtestDomain.payloadMode')">
        <a-radio-group v-model:value="form.payloadMode">
          <a-radio-button value="fixed">{{ $t('loadtestDomain.payloadFixed') }}</a-radio-button>
          <a-radio-button value="jsonl">{{ $t('loadtestDomain.payloadJsonl') }}</a-radio-button>
        </a-radio-group>
      </a-form-item>

      <a-form-item v-if="form.payloadMode === 'fixed'">
        <a-textarea
          v-model:value="form.fixedArgsText"
          :rows="5"
          :placeholder="$t('loadtestDomain.payloadJsonPlaceholder')"
          class="mono-textarea"
        />
      </a-form-item>
      <a-form-item v-else>
        <a-textarea
          v-model:value="form.datasetText"
          :rows="6"
          :placeholder="$t('loadtestDomain.payloadJsonlPlaceholder')"
          class="mono-textarea"
        />
      </a-form-item>

      <a-form-item :label="$t('loadtestDomain.attachments')">
        <div v-for="(item, idx) in attachmentRows" :key="idx" class="attachment-row">
          <a-input v-model:value="item.key" placeholder="Key" style="width: 220px" />
          <a-input v-model:value="item.value" placeholder="Value" style="width: 260px" />
          <a-button type="text" danger @click="removeAttachment(idx)">
            <template #icon><minus-circle-outlined /></template>
          </a-button>
        </div>
        <a-button type="dashed" size="small" @click="addAttachment">
          <template #icon><plus-outlined /></template>
          + Attachment
        </a-button>
      </a-form-item>

      <a-space size="middle">
        <a-button :loading="preflightLoading" :disabled="!canPreflight" @click="handlePreflight">
          {{ $t('loadtestDomain.preflightBtn') }}
        </a-button>
        <a-button type="primary" :loading="submitting" :disabled="!canSubmit" @click="handleCreate">
          {{ $t('loadtestDomain.startBtn') }}
        </a-button>
      </a-space>

      <a-alert
        v-if="preflightResult"
        :type="preflightResult.ok ? 'success' : 'error'"
        show-icon
        :message="preflightResult.title"
        :description="preflightResult.detail"
        style="margin-top: 16px"
      />
    </a-form>
  </div>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { message } from 'ant-design-vue'
import { MinusCircleOutlined, PlusOutlined } from '@ant-design/icons-vue'
import { useI18n } from 'vue-i18n'
import { useMeshStore } from '@/stores/mesh'
import {
  getServiceMethodDetailAPI,
  getServiceMethodsAPI,
  getServiceProviderInstancesAPI,
  serviceGenericInvokeAPI
} from '@/api/service/service'
import {
  createLoadTestTaskAPI,
  type LoadTestEnginesMeta,
  type LoadTestPayloadMode,
  type LoadTestTask
} from '@/api/service/loadtest'

interface MethodSummary {
  methodName: string
  parameterTypes: string[]
  signature?: string
}

interface MethodDetail {
  methodName: string
  signature?: string
  parameterTypes: string[]
  returnType: string
}

interface ProviderInstance {
  name: string
  appName: string
  ip: string
}

const props = defineProps<{
  serviceName: string
  group: string
  version: string
  enginesMeta: LoadTestEnginesMeta | null
}>()

const emit = defineEmits<{
  (e: 'created', task: LoadTestTask): void
}>()

const { t } = useI18n()
const meshStore = useMeshStore()

const loadingMethods = ref(false)
const loadingProviders = ref(false)
const preflightLoading = ref(false)
const submitting = ref(false)

const methodList = ref<MethodSummary[]>([])
const providerInstances = ref<ProviderInstance[]>([])
const selectedMethodKey = ref<string | undefined>(undefined)
const currentMethodDetail = ref<MethodDetail | null>(null)
const attachmentRows = ref<{ key: string; value: string }[]>([])
const preflightResult = ref<{ ok: boolean; title: string; detail: string } | null>(null)

const form = reactive({
  name: '',
  engine: 'k6',
  instanceName: undefined as string | undefined,
  concurrency: 5,
  durationSec: 30,
  warmupSec: 5,
  timeoutMs: 3000,
  payloadMode: 'fixed' as LoadTestPayloadMode,
  fixedArgsText: '[]',
  datasetText: ''
})

const engineOptions = computed(() => {
  const list = props.enginesMeta?.engines || []
  if (list.length === 0) {
    return [{ label: 'k6', value: 'k6' }]
  }
  return list.map((eng) => ({
    label: `${eng.name}${eng.available ? '' : ' (unavailable)'}`,
    value: eng.name
  }))
})

const selectedEngineInfo = computed(() => {
  const list = props.enginesMeta?.engines || []
  return list.find((e) => e.name === form.engine) || null
})

const methodOptions = computed(() =>
  methodList.value.map((m, idx) => {
    const sig = m.signature || `${(m.parameterTypes || []).join(',')}->`
    return {
      label: `${m.methodName}(${(m.parameterTypes || []).join(', ')})`,
      value: `${idx}::${m.methodName}::${sig}`
    }
  })
)

const selectedMethod = computed<MethodSummary | null>(() => {
  if (!selectedMethodKey.value) return null
  const idx = Number(selectedMethodKey.value.split('::')[0])
  return Number.isNaN(idx) ? null : methodList.value[idx] || null
})

const providerOptions = computed(() =>
  providerInstances.value.map((ins) => ({
    label: `${ins.name} (${ins.appName} / ${ins.ip})`,
    value: ins.name
  }))
)

const canPreflight = computed(() => Boolean(selectedMethod.value && form.instanceName))
const canSubmit = computed(
  () =>
    Boolean(selectedMethod.value && form.instanceName) &&
    Boolean(selectedEngineInfo.value?.available)
)

const buildDefaultArgsTemplate = (parameterTypes: string[]): any[] => {
  return parameterTypes.map((typeName) => {
    const tName = (typeName || '').trim()
    if (tName.endsWith('[]')) return []
    switch (tName) {
      case 'java.lang.String':
      case 'string':
        return ''
      case 'int':
      case 'java.lang.Integer':
      case 'long':
      case 'java.lang.Long':
      case 'short':
      case 'java.lang.Short':
      case 'byte':
      case 'java.lang.Byte':
      case 'float':
      case 'java.lang.Float':
      case 'double':
      case 'java.lang.Double':
        return 0
      case 'boolean':
      case 'java.lang.Boolean':
        return false
      default:
        return {}
    }
  })
}

const buildAttachmentsMap = (): Record<string, string> => {
  const result: Record<string, string> = {}
  for (const row of attachmentRows.value) {
    const k = row.key.trim()
    if (k) {
      result[k] = row.value
    }
  }
  return result
}

const addAttachment = () => {
  attachmentRows.value.push({ key: '', value: '' })
}

const removeAttachment = (idx: number) => {
  attachmentRows.value.splice(idx, 1)
}

const loadMetadata = async () => {
  if (!props.serviceName) return
  loadingMethods.value = true
  loadingProviders.value = true
  try {
    const [methodsRes, providersRes] = await Promise.all([
      getServiceMethodsAPI({
        serviceName: props.serviceName,
        group: props.group,
        version: props.version
      }),
      getServiceProviderInstancesAPI({
        serviceName: props.serviceName,
        group: props.group,
        version: props.version
      })
    ])
    methodList.value = Array.isArray(methodsRes?.data) ? methodsRes.data : []
    providerInstances.value = Array.isArray(providersRes?.data) ? providersRes.data : []

    if (methodList.value.length > 0) {
      selectedMethodKey.value = methodOptions.value[0].value
      await onMethodChange()
    } else {
      selectedMethodKey.value = undefined
      currentMethodDetail.value = null
    }
    if (providerInstances.value.length > 0 && !form.instanceName) {
      form.instanceName = providerInstances.value[0].name
    }
  } catch (err) {
    console.error('load service metadata failed', err)
  } finally {
    loadingMethods.value = false
    loadingProviders.value = false
  }
}

const onMethodChange = async () => {
  preflightResult.value = null
  const m = selectedMethod.value
  if (!m) {
    currentMethodDetail.value = null
    return
  }
  try {
    const res = await getServiceMethodDetailAPI({
      serviceName: props.serviceName,
      group: props.group,
      version: props.version,
      methodName: m.methodName,
      signature: m.signature
    })
    currentMethodDetail.value = res?.data || null
    const template = buildDefaultArgsTemplate(
      currentMethodDetail.value?.parameterTypes || m.parameterTypes || []
    )
    const formatted = JSON.stringify(template, null, 2)
    form.fixedArgsText = formatted
    if (!form.datasetText.trim()) {
      form.datasetText = JSON.stringify(template)
    }
  } catch (err) {
    console.error('load method detail failed', err)
  }
}

const parseFirstArgsRow = (): any[] => {
  if (form.payloadMode === 'fixed') {
    const parsed = JSON.parse(form.fixedArgsText || '[]')
    if (!Array.isArray(parsed)) {
      throw new Error('Arguments must be a JSON array')
    }
    return parsed
  }
  const firstLine = form.datasetText
    .split('\n')
    .map((line) => line.trim())
    .find((line) => line.length > 0)
  if (!firstLine) {
    throw new Error('Dataset must contain at least one non-empty line')
  }
  const parsed = JSON.parse(firstLine)
  if (!Array.isArray(parsed)) {
    throw new Error('Each JSONL line must be a JSON array')
  }
  return parsed
}

const handlePreflight = async () => {
  const m = selectedMethod.value
  if (!m || !form.instanceName) return
  preflightLoading.value = true
  preflightResult.value = null
  try {
    const args = parseFirstArgsRow()
    const res = await serviceGenericInvokeAPI({
      mesh: meshStore.mesh,
      instanceName: form.instanceName,
      serviceName: props.serviceName,
      group: props.group,
      version: props.version,
      methodName: m.methodName,
      signature: currentMethodDetail.value?.signature || m.signature,
      args,
      timeoutMs: form.timeoutMs,
      attachments: buildAttachmentsMap()
    })
    preflightResult.value = {
      ok: true,
      title: `${t('loadtestDomain.preflightSuccess')} (${res?.data?.elapsedMs ?? 0}ms)`,
      detail: JSON.stringify(res?.data?.rawResult ?? null)
    }
  } catch (err: any) {
    preflightResult.value = {
      ok: false,
      title: 'Preflight failed',
      detail: err?.message || String(err)
    }
  } finally {
    preflightLoading.value = false
  }
}

const handleCreate = async () => {
  const m = selectedMethod.value
  if (!m || !form.instanceName) return

  let fixedArgs: any[] | undefined
  if (form.payloadMode === 'fixed') {
    try {
      fixedArgs = parseFirstArgsRow()
    } catch (err: any) {
      message.error(err?.message || 'Invalid JSON arguments')
      return
    }
  } else {
    try {
      parseFirstArgsRow()
    } catch (err: any) {
      message.error(err?.message || 'Invalid JSONL dataset')
      return
    }
  }

  submitting.value = true
  try {
    const res = await createLoadTestTaskAPI({
      name: form.name.trim() || undefined,
      engine: form.engine,
      mesh: meshStore.mesh,
      serviceName: props.serviceName,
      group: props.group,
      version: props.version,
      methodName: m.methodName,
      signature: currentMethodDetail.value?.signature || m.signature || '',
      instanceName: form.instanceName,
      profile: 'constant_vus',
      concurrency: form.concurrency,
      durationSec: form.durationSec,
      warmupSec: form.warmupSec,
      timeoutMs: form.timeoutMs,
      payloadMode: form.payloadMode,
      args: form.payloadMode === 'fixed' ? fixedArgs : undefined,
      datasetText: form.payloadMode === 'jsonl' ? form.datasetText : undefined,
      attachments: buildAttachmentsMap()
    })
    message.success(t('loadtestDomain.taskCreated'))
    if (res?.data) {
      emit('created', res.data)
    }
  } finally {
    submitting.value = false
  }
}

watch(
  () => [props.serviceName, props.group, props.version, meshStore.mesh],
  () => {
    loadMetadata()
  },
  { immediate: true }
)
</script>

<style lang="less" scoped>
.loadtest-config-panel {
  .field-hint {
    margin-top: 4px;
    font-size: 12px;
    color: rgba(0, 0, 0, 0.45);
    word-break: break-all;
  }
  .mono-textarea {
    font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  }
  .attachment-row {
    display: flex;
    gap: 8px;
    align-items: center;
    margin-bottom: 8px;
  }
}
</style>
