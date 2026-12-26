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
        <a-upload accept=".jsonl" :show-upload-list="false" :before-upload="selectFile"
          ><a-button>{{ $t('loadtestDomain.payloadJsonl') }} ↑</a-button></a-upload
        >
        <a-textarea
          v-model:value="form.datasetText"
          :rows="6"
          :placeholder="$t('loadtestDomain.payloadJsonlPlaceholder')"
          class="mono-textarea"
        />
      </a-form-item>

      <a-collapse style="margin-bottom: 16px"
        ><a-collapse-panel key="advanced" :header="$t('loadtestDomain.advanced')">
          <a-row :gutter="16">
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
        </a-collapse-panel></a-collapse
      >
      <a-alert v-if="disabledReason" type="warning" show-icon :message="disabledReason" />
      <a-alert type="info" :message="plan" style="margin-bottom: 16px" />
      <a-space wrap size="middle">
        <a-button :disabled="!selectedMethod" @click="validate">{{
          $t('loadtestDomain.validate')
        }}</a-button>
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
import { useConfirmation } from './confirmation'
import { computed, reactive, ref, watch } from 'vue'
import { parsePayload, takeDraft } from './payload'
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
const confirmAction = useConfirmation()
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

const plan = computed(() =>
  t('loadtestDomain.plan', {
    n: form.concurrency,
    w: form.warmupSec,
    d: form.durationSec,
    timeout: form.timeoutMs
  })
)
const validNumber = (n: number, min: number, max: number) =>
  Number.isInteger(n) && n >= min && n <= max
const canPreflight = computed(
  () =>
    !!meshStore.mesh &&
    !loadingMethods.value &&
    !!selectedMethod.value &&
    providerInstances.value.some((x) => x.name === form.instanceName) &&
    validNumber(form.timeoutMs, 100, 60000)
)
const canSubmit = computed(
  () =>
    canPreflight.value &&
    selectedEngineInfo.value?.available &&
    validNumber(form.concurrency, 1, props.enginesMeta?.maxConcurrency ?? 500) &&
    validNumber(form.durationSec, 1, props.enginesMeta?.maxDurationSeconds ?? 3600) &&
    validNumber(form.warmupSec, 0, props.enginesMeta?.maxWarmupSeconds ?? 300)
)
const disabledReason = computed(() => {
  if (loadingMethods.value) return ''
  if (!validNumber(form.timeoutMs, 100, 60000)) return t('loadtestDomain.timeoutHint')
  if (!canPreflight.value) return t('loadtestDomain.missing')
  if (!selectedEngineInfo.value) return t('loadtestDomain.noEngine')
  return selectedEngineInfo.value.available && !canSubmit.value ? t('loadtestDomain.checkLoad') : ''
})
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

let generation = 0
const loadMetadata = async () => {
  const id = ++generation
  methodList.value = []
  providerInstances.value = []
  form.instanceName = undefined
  currentMethodDetail.value = null
  selectedMethodKey.value = undefined
  attachmentRows.value = []
  loadingMethods.value = loadingProviders.value = false
  if (!props.serviceName || !meshStore.mesh) return
  const draft = takeDraft(
    JSON.stringify([meshStore.mesh, props.serviceName, props.group, props.version])
  )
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
    if (id !== generation) return
    methodList.value = Array.isArray(methodsRes?.data) ? methodsRes.data : []
    providerInstances.value = Array.isArray(providersRes?.data) ? providersRes.data : []

    const idx = draft
      ? methodList.value.findIndex(
          (x) => x.methodName === draft.method && (x.signature || '') === (draft.signature || '')
        )
      : 0
    if (draft && (idx < 0 || !providerInstances.value.some((x) => x.name === draft.instance))) {
      message.warning(t('loadtestDomain.missing'))
      return
    }
    form.instanceName = draft?.instance ?? providerInstances.value[0]?.name
    selectedMethodKey.value = methodOptions.value[idx]?.value
    const key = selectedMethodKey.value
    await onMethodChange()
    if (draft && id === generation && key === selectedMethodKey.value) {
      form.payloadMode = 'fixed'
      form.fixedArgsText = draft.args
      if (validNumber(draft.timeout, 100, 60000)) form.timeoutMs = draft.timeout
      else {
        form.timeoutMs = 3000
        message.warning(t('loadtestDomain.resetTimeout'))
      }
      attachmentRows.value = draft.attachments
    }
  } catch (err) {
    console.error('load service metadata failed', err)
  } finally {
    if (id === generation) loadingMethods.value = loadingProviders.value = false
  }
}

const onMethodChange = async () => {
  preflightResult.value = null
  const m = selectedMethod.value
  currentMethodDetail.value = null
  form.fixedArgsText = form.datasetText = ''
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
    if (m !== selectedMethod.value) return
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

let revision = 0
watch(
  [form, attachmentRows, selectedMethodKey],
  () => {
    revision++
    preflightResult.value = null
  },
  { deep: true, flush: 'sync' }
)
function parseFirstArgsRow(show = false) {
  const jsonl = form.payloadMode === 'jsonl'
  const count = (
    currentMethodDetail.value?.parameterTypes ??
    selectedMethod.value?.parameterTypes ??
    []
  ).length
  const result = parsePayload(jsonl ? form.datasetText : form.fixedArgsText, jsonl, count)
  if (!result.first) throw Error(t('loadtestDomain.invalid', { line: result.errorLine, count }))
  if (show) message.success(t('loadtestDomain.valid', { rows: result.rows }))
  return result.first
}
function validate() {
  try {
    parseFirstArgsRow(true)
  } catch (e) {
    message.error((e as Error).message)
  }
}
function selectFile(file: File) {
  void readFile(file)
  return false
}
async function readFile(file: File) {
  const id = ++revision
  try {
    const text = await file.text()
    if (id === revision) {
      form.datasetText = text
      validate()
    }
  } catch {
    message.error(t('loadtestDomain.badFile'))
  }
}
const handlePreflight = async () => {
  const m = selectedMethod.value
  if (!m || !form.instanceName) return
  if (!canPreflight.value) return
  const id = revision
  preflightLoading.value = true
  preflightResult.value = null
  try {
    const args = parseFirstArgsRow()
    if (!(await confirmAction(t('loadtestDomain.once'))) || id !== revision || !canPreflight.value)
      return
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
    if (id !== revision) return
    preflightResult.value = {
      ok: true,
      title: `${t('loadtestDomain.preflightSuccess')} (${res?.data?.elapsedMs ?? 0}ms)`,
      detail: JSON.stringify(res?.data?.rawResult ?? null)
    }
  } catch (err: any) {
    if (id !== revision) return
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

  if (!canSubmit.value || submitting.value) return
  let fixedArgs
  try {
    fixedArgs = parseFirstArgsRow()
  } catch (e) {
    message.error((e as Error).message)
    return
  }
  const id = revision
  if (
    !(await confirmAction(
      t('loadtestDomain.risk'),
      [
        props.serviceName,
        m.methodName + '(' + m.parameterTypes.join(', ') + ')',
        form.instanceName,
        form.engine,
        plan.value
      ].join(' · ')
    )) ||
    id !== revision ||
    !canSubmit.value
  )
    return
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
  } catch {
    message.error(t('loadtestDomain.failedAction'))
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
defineExpose({
  reuse({ concurrency, durationSec, warmupSec, timeoutMs }: LoadTestTask['load']) {
    Object.assign(form, { concurrency, durationSec, warmupSec, timeoutMs })
    message.success(t('loadtestDomain.reused'))
  }
})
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
