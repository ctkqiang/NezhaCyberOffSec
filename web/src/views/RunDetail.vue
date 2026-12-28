<script setup>
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { api } from '../api'
import { store } from '../store'
import {
  actionLabel,
  classificationMeta,
  eventLabel,
  firstOutputLine,
  formatClock,
  formatUTC,
  normalizeRun,
  parsePayload,
  reasonLabel,
  shortId,
  stepStatusMeta,
  stopReasonLabel,
  summarizeStepOutput
} from '../format'
import Icon from '../components/Icon.vue'
import KillSwitchModal from '../components/KillSwitchModal.vue'
import LiveActivity from '../components/LiveActivity.vue'
import RestartModal from '../components/RestartModal.vue'
import RetestChain from '../components/RetestChain.vue'
import StatusBadge from '../components/StatusBadge.vue'
import StepDrawer from '../components/StepDrawer.vue'
import TelemetryModal from '../components/TelemetryModal.vue'
import QuotaMeter from '../components/QuotaMeter.vue'

const route = useRoute()
const router = useRouter()

const run = ref(null)
const steps = ref([])
const timelineEvents = ref([])
const loading = ref(true)
const error = ref('')
const actionError = ref('')
const selectedStepId = ref('')
const telemetryOpen = ref(false)
const killOpen = ref(false)
const planBusy = ref(false)
const approveBusy = ref('')
const restartOpen = ref(false)
const refreshing = ref(false)
let refreshTimer = null
let windowTimer = null
let loadSequence = 0

const runId = computed(() => String(route.params.id || ''))
const runStopped = computed(() => Boolean(run.value && run.value.status === 'stopped'))
const selectedStep = computed(() => steps.value.find((step) => step.step_id === selectedStepId.value) || null)
const otherEvents = computed(() => timelineEvents.value.length)

// 当前正在执行的步骤（本运行）
const liveActivity = computed(() => {
  const entries = Object.values(store.executing).filter((item) => item.run_id === runId.value)
  return entries.length ? entries[0] : null
})

// 时间窗是否已过期（每 10 秒刷新一次判断）
const windowNow = ref(Date.now())
const windowExpired = computed(() => {
  if (!run.value || !run.value.window_end || runStopped.value) {
    return false
  }
  return new Date(run.value.window_end).getTime() < windowNow.value
})

// 最近一次执行摘要（无正在执行时展示，让用户看到工具确实跑过）
const lastExecution = computed(() => {
  let lastExec = null
  for (const event of timelineEvents.value) {
    if (event.type === 'step.executing' && event.payload) {
      lastExec = { ...event.payload }
    }
  }
  if (!lastExec) {
    return null
  }
  for (const event of timelineEvents.value) {
    if (!event.payload || event.payload.step_id !== lastExec.step_id) {
      continue
    }
    if (event.type === 'step.completed' && event.payload.receipt) {
      lastExec.status = event.payload.receipt.status
      lastExec.error_zh = event.payload.receipt.error_zh || ''
      lastExec.elapsed_ms = event.payload.receipt.elapsed_ms
      return lastExec
    }
    if (event.type === 'step.rejected') {
      lastExec.status = 'rejected'
      lastExec.error_zh = event.payload.reason_zh || ''
      return lastExec
    }
  }
  return null
})

// 当前正在进行的自动安装（本运行）
const liveProvisioning = computed(() => {
  const entry = store.toolbox[runId.value]
  if (!entry) {
    return null
  }
  const done = new Set((entry.provisions || []).map((item) => item.tool))
  const active = (entry.provisioning || []).filter((item) => !done.has(item.tool))
  return active.length ? active[0] : null
})

// 从 step.completed 事件还原完整真实回执（工具、退出码、产物等）
const receiptDetails = computed(() => {
  const details = {}
  for (const event of timelineEvents.value) {
    if (event.type === 'step.completed' && event.payload && event.payload.receipt) {
      details[event.payload.step_id] = event.payload.receipt
    }
  }
  return details
})

// 最近一次未被后续成功提案覆盖的规划失败（供横幅提示）
const latestPlannerFailure = computed(() => {
  let failure = null
  for (const event of timelineEvents.value) {
    if (event.type === 'planner.failed' && event.payload) {
      failure = { error_zh: event.payload.error_zh, at: event.payload.at }
    } else if (event.type === 'step.proposed') {
      failure = null
    }
  }
  return failure
})

const toneByType = {
  'run.created': 'event-gold',
  'step.proposed': 'event-sky',
  'step.approved': 'event-jade',
  'step.rejected': 'event-vermilion',
  'step.executing': 'event-flame',
  'step.output': 'event-slate',
  'step.completed': 'event-teal',
  'telemetry.imported': 'event-violet',
  'telemetry.correlated': 'event-orange',
  'run.stopped': 'event-red',
  'toolbox.inventoried': 'event-gold',
  'toolbox.provisioning': 'event-orange',
  'toolbox.provisioned': 'event-jade',
  'toolbox.cleaned': 'event-teal',
  'planner.failed': 'event-orange'
}

function eventTone(type) {
  return toneByType[type] || 'event-gold'
}

function describeEvent(event) {
  const p = event.payload || {}
  const lines = []
  const push = (key, value) => {
    if (value !== undefined && value !== null && value !== '') {
      lines.push({ key, value: String(value) })
    }
  }
  switch (event.type) {
    case 'run.created': {
      const scope = p.scope || {}
      push('授权编号', p.engagement_id)
      push('允许目标', (scope.allowlist || []).join('、'))
      push('授权时间窗', `${formatUTC(scope.window && scope.window.start)} 至 ${formatUTC(scope.window && scope.window.end)}`)
      push('所有权验证', scope.ownership_verified ? '已确认' : '未确认')
      push('步骤额度', `总上限 ${scope.max_steps} 步，每分钟上限 ${scope.max_steps_per_minute} 步`)
      break
    }
    case 'step.proposed':
      push('步骤', p.step_id)
      push('动作', `${actionLabel(p.action)}（${p.action}）`)
      push('目标', p.target)
      push('提出子代理', p.agent)
      push('提出理由', p.rationale)
      push('预期信号', (p.expected_signals || []).join('；'))
      push('修订自', p.revises_step_id)
      break
    case 'step.approved':
      push('步骤', p.step_id)
      push('闸门判定', '通过（approved）')
      push('批准计数', `${p.gate ? p.gate.approved_count : '—'} / ${p.gate ? p.gate.max_steps : '—'}`)
      push('近一分钟批准', `${p.gate ? p.gate.approvals_last_minute : '—'} / ${p.gate ? p.gate.max_steps_per_minute : '—'}`)
      push('批准时间', formatUTC(p.approved_at))
      break
    case 'step.rejected':
      push('步骤', p.step_id)
      push('拒绝原因', reasonLabel(p.reason_code, p.reason_zh))
      push('原因码', p.reason_code)
      push('拒绝时间', formatUTC(p.rejected_at))
      break
    case 'step.completed':
      push('步骤', p.step_id)
      push('回执状态', p.receipt ? p.receipt.status : '—')
      if (p.receipt && p.receipt.simulated) {
        push('模拟耗时', p.receipt ? `${p.receipt.elapsed_ms} ms` : '—')
        push('安全桩回执', '是（未发起真实网络请求）')
      } else if (p.receipt) {
        push('执行工具', p.receipt.tool)
        push('能力', p.receipt.capability)
        push('耗时', `${p.receipt.elapsed_ms} ms`)
        push('退出码', p.receipt.exit_code)
        push('输出哈希', p.receipt.output_hash ? shortId(p.receipt.output_hash, 16) : '—')
        push('产物路径', p.receipt.artifact_path)
        if (p.receipt.provisioned) {
          push('自动安装', `是（${p.receipt.provision_method || '—'}）`)
        }
        if (p.receipt.error_zh) {
          push('失败原因', p.receipt.error_zh)
        }
      }
      push('完成时间', formatUTC(p.completed_at))
      break
    case 'step.executing':
      push('步骤', p.step_id)
      push('执行工具', p.tool)
      push('能力', `${actionLabel(p.capability)}（${p.capability}）`)
      push('目标', p.target)
      push('参数', (p.argv || []).join(' '))
      push('开始时间', formatUTC(p.started_at))
      break
    case 'step.output':
      push('步骤', p.step_id)
      push('分块序号', p.seq)
      push('输出', p.chunk)
      break
    case 'toolbox.inventoried':
      push('已定位工具', (p.tools || []).length)
      push('缺失工具', (p.missing || []).join('、') || '无')
      push('可用能力', (p.available_capabilities || []).length)
      push('可自动安装能力', (p.provisionable_capabilities || []).length)
      push('盘点时间', formatUTC(p.checked_at))
      break
    case 'toolbox.provisioning':
      push('工具', p.tool)
      push('安装方式', p.method)
      push('安装包', p.pkg)
      push('开始时间', formatUTC(p.started_at))
      break
    case 'toolbox.provisioned':
      push('工具', p.tool)
      push('安装方式', p.method)
      push('安装包', p.pkg)
      push('临时前缀', p.prefix)
      push('安装完成', formatUTC(p.provisioned_at))
      break
    case 'toolbox.cleaned':
      push('临时前缀', p.prefix)
      push('清理时间', formatUTC(p.removed_at))
      break
    case 'planner.failed':
      push('失败原因', p.error_zh)
      push('发生时间', formatUTC(p.at))
      break
    case 'telemetry.imported':
      push('警报 ID', p.alert_id)
      push('关联步骤', p.step_id || '未关联（背景警报）')
      push('观测时间', formatUTC(p.observed_at))
      push('来源', p.source)
      push('规则', p.rule)
      push('警报描述', p.message)
      break
    case 'telemetry.correlated': {
      const meta = classificationMeta(p.classification)
      push('步骤', p.step_id)
      push('分类', `${meta.label}（${p.classification}）`)
      push('关联警报', p.alert_ids && p.alert_ids.length ? p.alert_ids.join('、') : '无')
      push('关联窗口', `${formatUTC(p.window && p.window.start)} 至 ${formatUTC(p.window && p.window.end)}`)
      push('关联时间', formatUTC(p.correlated_at))
      break
    }
    case 'run.stopped':
      push('终止原因', `${stopReasonLabel(p.reason) || '已停止'}（${p.reason || '—'}）`)
      push('终止时间', formatUTC(p.stopped_at))
      break
    default:
      break
  }
  return lines
}

function prettyPayload(payload) {
  try {
    return JSON.stringify(payload || {}, null, 2)
  } catch {
    return '{}'
  }
}

// 从时间线推导当前正在执行的步骤（已写入 step.executing 且尚无完成/拒绝事件）
const executingSteps = computed(() => {
  const map = {}
  for (const event of timelineEvents.value) {
    if (!event.payload) {
      continue
    }
    if (event.type === 'step.executing') {
      map[event.payload.step_id] = event.payload
    } else if (event.type === 'step.completed' || event.type === 'step.rejected') {
      delete map[event.payload.step_id]
    }
  }
  return map
})

function stepNote(step) {
  const executing = executingSteps.value[step.step_id]
  if (executing) {
    return `正在执行 ${executing.tool}（${actionLabel(executing.capability)}）…`
  }
  if (step.status === 'rejected') {
    return `拒绝原因：${reasonLabel(step.reason_code, step.reason_zh)}（${step.reason_code || '—'}）`
  }
  if (step.status === 'completed') {
    const receipt = receiptDetails.value[step.step_id]
    if (receipt && !receipt.simulated) {
      const parts = [receipt.tool || '—', `${receipt.elapsed_ms} ms`, receipt.exit_code === 0 ? '退出码 0' : `退出码 ${receipt.exit_code}`]
      if (receipt.provisioned) {
        parts.push('已自动安装')
      }
      return `真实执行回执 ${parts.join(' · ')}${step.classification ? ` · 关联分类 ${classificationMeta(step.classification).label}` : ' · 等待遥测关联'}`
    }
    const stub = [step.receipt_status || '—', `${step.receipt_elapsed_ms} ms`, step.receipt_simulated ? '安全桩模拟' : '未标记模拟'].join(' · ')
    if (step.classification) {
      return `安全桩回执 ${stub} · 关联分类 ${classificationMeta(step.classification).label}`
    }
    return `安全桩回执 ${stub} · 等待遥测关联`
  }
  if (step.status === 'approved') {
    return '已通过策略闸门，等待执行器执行'
  }
  return step.rationale || ''
}

function stepSubBadges(step) {
  const badges = []
  if (step.gate_result === 'approved') {
    badges.push({ label: '闸门通过', tone: 'gold' })
  }
  if (step.status === 'completed' && !step.classification) {
    badges.push({ label: '等待关联', tone: 'neutral' })
  }
  return badges
}

async function loadAll(silent = false) {
  const sequence = ++loadSequence
  const targetId = runId.value
  if (!silent) {
    loading.value = !run.value || run.value.run_id !== targetId
  } else {
    refreshing.value = true
  }
  try {
    const [runData, stepsData, timelineData, findingsData] = await Promise.all([
      api.getRun(targetId),
      api.listSteps(targetId),
      api.timeline(targetId),
      api.findings(targetId)
    ])
    if (sequence !== loadSequence) {
      return
    }
    run.value = normalizeRun(runData.run)
    steps.value = stepsData.steps || []
    timelineEvents.value = (timelineData && timelineData.events) || []
    error.value = ''
    syncSelectedFromQuery()
  } catch (loadError) {
    if (sequence === loadSequence) {
      if (!silent) {
        error.value = loadError.message
      } else {
        store.pushToast(loadError.message, 'danger')
      }
    }
  } finally {
    if (sequence === loadSequence) {
      loading.value = false
      refreshing.value = false
    }
  }
}

function syncSelectedFromQuery() {
  const queryStep = route.query.step ? String(route.query.step) : ''
  if (queryStep) {
    if (steps.value.some((step) => step.step_id === queryStep)) {
      selectedStepId.value = queryStep
    }
  } else if (selectedStepId.value && !steps.value.some((step) => step.step_id === selectedStepId.value)) {
    selectedStepId.value = ''
  }
}

function openStep(stepId) {
  selectedStepId.value = stepId
  if (route.query.step !== stepId) {
    router.replace({ query: { ...route.query, step: stepId } })
  }
}

function closeStepDrawer() {
  selectedStepId.value = ''
  if (route.query.step) {
    router.replace({ query: { ...route.query, step: undefined } })
  }
}

function scheduleRefresh() {
  window.clearTimeout(refreshTimer)
  refreshTimer = window.setTimeout(() => {
    loadAll(true)
  }, 280)
}

async function planNow() {
  if (planBusy.value) {
    return
  }
  actionError.value = ''
  planBusy.value = true
  try {
    const data = await api.planRun(runId.value)
    store.pushToast(data.message_zh || '已触发规划子代理', 'success')
    window.setTimeout(() => loadAll(true), 600)
  } catch (planError) {
    actionError.value = planError.message
  } finally {
    planBusy.value = false
  }
}

async function restartNow() {
  actionError.value = ''
  restartOpen.value = true
}

function onRestartDone(newRun) {
  if (newRun && newRun.run_id) {
    router.push(`/runs/${encodeURIComponent(newRun.run_id)}`)
  } else {
    loadAll(true)
  }
}

// 各步骤的执行输出（step.output 分块按序号拼接）
const outputsByStep = computed(() => {
  const map = {}
  const chunks = {}
  for (const event of timelineEvents.value) {
    if (event.type === 'step.output' && event.payload && event.payload.step_id) {
      const stepId = event.payload.step_id
      if (!chunks[stepId]) {
        chunks[stepId] = []
      }
      chunks[stepId].push({ seq: event.payload.seq || 0, chunk: event.payload.chunk || '' })
    }
  }
  for (const stepId of Object.keys(chunks)) {
    chunks[stepId].sort((a, b) => a.seq - b.seq)
    map[stepId] = chunks[stepId].map((item) => item.chunk).join('')
  }
  return map
})

// 选中步骤的执行输出
const stepOutputText = computed(() => outputsByStep.value[selectedStepId.value] || '')

// 各步骤的「发现了什么」结论
const stepSummaries = computed(() => {
  const map = {}
  for (const step of steps.value) {
    const text = outputsByStep.value[step.step_id] || ''
    let lines = summarizeStepOutput(step.action, text)
    if (lines.length === 0) {
      const first = firstOutputLine(text)
      if (first) {
        lines = [{ kind: 'info', text: first }]
      }
    }
    map[step.step_id] = lines
  }
  return map
})

// 本运行的结果高亮（非 info 类结论聚合，页面顶部一眼看懂）
const runHighlights = computed(() => {
  const highlights = []
  for (const step of steps.value) {
    for (const line of stepSummaries.value[step.step_id] || []) {
      if (line.kind !== 'info') {
        highlights.push({ ...line, step_id: step.step_id, action: step.action })
      }
    }
  }
  return highlights
})

async function approveStep(stepId) {
  if (approveBusy.value) {
    return
  }
  actionError.value = ''
  approveBusy.value = stepId
  try {
    const data = await api.approveStep(runId.value, stepId)
    const tone = data.step && data.step.status === 'rejected' ? 'info' : 'success'
    store.pushToast(data.message_zh || '审批请求已处理', tone)
    await loadAll(true)
  } catch (approveError) {
    actionError.value = approveError.message
    store.pushToast(approveError.message, 'danger')
  } finally {
    approveBusy.value = ''
  }
}

function onTelemetryDone() {
  loadAll(true)
}

function onKillDone() {
  closeStepDrawer()
  loadAll(true)
}

watch(
  () => route.params.id,
  () => {
    run.value = null
    steps.value = []
    timelineEvents.value = []
    selectedStepId.value = ''
    actionError.value = ''
    loadAll()
  }
)

watch(
  () => route.query.step,
  () => {
    syncSelectedFromQuery()
  }
)

watch(
  () => store.eventTick,
  () => {
    if (runId.value) {
      scheduleRefresh()
    }
  }
)

onMounted(() => {
  loadAll()
  windowTimer = window.setInterval(() => {
    windowNow.value = Date.now()
  }, 10000)
})

onBeforeUnmount(() => {
  window.clearTimeout(refreshTimer)
  window.clearInterval(windowTimer)
})
</script>

<template>
  <main class="page">
    <div v-if="loading" class="section-stack">
      <div class="skeleton" style="height: 86px"></div>
      <div class="skeleton" style="height: 118px"></div>
      <div class="skeleton" style="height: 170px"></div>
      <div class="grid grid--detail">
        <div class="skeleton" style="height: 320px"></div>
        <div class="skeleton" style="height: 320px"></div>
      </div>
    </div>

    <section v-else-if="error && !run" class="panel" style="max-width: 620px; margin: 40px auto">
      <div class="empty">
        <div class="empty__icon"><Icon name="alert" :size="22" /></div>
        <div class="empty__title">无法加载运行详情</div>
        <div class="empty__desc">{{ error }}</div>
        <div class="flex gap-2 mt-4">
          <RouterLink class="btn btn--ghost btn--sm" to="/">
            <Icon name="arrowLeft" :size="14" /> 返回总览
          </RouterLink>
          <button class="btn btn--primary btn--sm" type="button" @click="loadAll()">重新加载</button>
        </div>
      </div>
    </section>

    <template v-else-if="run">
      <div class="detail-head">
        <div>
          <RouterLink class="detail-head__back" to="/">
            <Icon name="arrowLeft" :size="14" /> 返回运行总览
          </RouterLink>
          <div class="detail-head__title-row">
            <h1 class="detail-head__title">运行 <span class="mono">{{ run.run_id }}</span></h1>
            <StatusBadge
              :label="runStopped ? `已终止 · ${stopReasonLabel(run.stop_reason) || '运行已停止'}` : '进行中'"
              :tone="runStopped ? (run.stop_reason === 'kill_switch' || run.stop_reason === 'budget_exhausted' ? 'danger' : 'stopped') : 'active'"
            />
          </div>
          <div class="detail-head__sub">
            <span>授权编号 <span class="mono">{{ run.engagement_id }}</span></span>
            <span>·</span>
            <span>创建于 {{ formatUTC(run.created_at) }}</span>
            <span>·</span>
            <span>时间线 {{ otherEvents }} 条事件</span>
            <span v-if="refreshing">· 正在同步…</span>
          </div>
        </div>
        <div class="detail-head__actions">
          <button
            v-if="runStopped"
            class="btn btn--primary btn--sm"
            type="button"
            title="按原授权范围创建新运行"
            @click="restartNow"
          >
            <Icon name="refresh" :size="14" /> 重新运行
          </button>
          <button class="btn btn--ghost btn--sm" type="button" :disabled="runStopped || planBusy" @click="planNow">
            <span v-if="planBusy" class="spinner"></span>
            <Icon v-else name="play" :size="14" />
            {{ planBusy ? '正在触发…' : '立即规划' }}
          </button>
          <button class="btn btn--ghost btn--sm" type="button" @click="telemetryOpen = true">
            <Icon name="upload" :size="14" /> 导入遥测
          </button>
          <button class="btn btn--danger btn--sm" type="button" :disabled="runStopped" @click="killOpen = true">
            <Icon name="stop" :size="14" /> 终止此运行
          </button>
        </div>
      </div>

      <div v-if="actionError" class="form-error" role="alert" style="margin-bottom: 16px">
        <Icon name="alert" :size="16" />
        <span>{{ actionError }}</span>
      </div>

      <div v-if="latestPlannerFailure && !runStopped" class="banner banner--warning" style="margin-bottom: 16px" role="alert">
        <Icon class="banner__icon" name="alert" :size="17" />
        <div>
          <strong>规划子代理调用失败，当前不会生成任何检测步骤。</strong>
          {{ latestPlannerFailure.error_zh }}。请检查 <span class="mono">DEEPSEEK_API_KEY</span> 与模型服务连通性，修复后点击「立即规划」重试。
          <div class="mt-2">
            <button class="btn btn--ghost btn--sm" type="button" :disabled="planBusy" @click="planNow">
              <Icon name="play" :size="13" /> 立即规划
            </button>
          </div>
        </div>
      </div>

      <div v-if="windowExpired" class="banner banner--danger" style="margin-bottom: 16px" role="alert">
        <Icon class="banner__icon" name="clock" :size="17" />
        <div>
          <strong>该运行的授权时间窗已过期（{{ formatUTC(run.window_end) }}）。</strong>
          策略闸门将以「当前 UTC 时间不在授权时间窗内」拒绝全部新步骤，任何工具都不会执行。请重新运行并选择新的时间窗。
          <div class="mt-2">
            <button class="btn btn--danger btn--sm" type="button" @click="restartNow">
              <Icon name="refresh" :size="13" /> 重新运行并选择新时间窗
            </button>
          </div>
        </div>
      </div>

      <div v-if="runStopped" class="banner banner--danger" role="alert" style="margin-bottom: 16px">
        <Icon class="banner__icon" name="alert" :size="17" />
        <div>
          <strong>该运行已终止（{{ stopReasonLabel(run.stop_reason) || '运行已停止' }}）。</strong>
          终止于 {{ formatUTC(run.stopped_at) }}。策略闸门已失效关闭：不再批准新步骤，在途执行已取消；仍可导入遥测警报以补全已完成步骤的关联结果。
          <span v-if="run.window_end && new Date(run.window_end).getTime() < Date.now()">
            原授权时间窗已于 {{ formatUTC(run.window_end) }} 过期，点击右上角「重新运行」时请选择新的时间窗。
          </span>
        </div>
      </div>

      <div v-if="!run.ownership_verified && !runStopped" class="banner banner--danger" style="margin-bottom: 16px" role="alert">
        <Icon class="banner__icon" name="alert" :size="17" />
        <div>
          <strong>该运行未完成目标所有权验证。</strong>
          策略闸门将以「未完成目标所有权验证」拒绝全部步骤，任何工具都不会执行。请重新创建运行并勾选所有权确认。
        </div>
      </div>

      <div class="meta-grid">
        <div class="meta-cell">
          <div class="meta-cell__label">授权时间窗（UTC）</div>
          <div class="meta-cell__value small" style="font-size: 12px; line-height: 1.65">
            {{ formatUTC(run.window_start) }}<br />至 {{ formatUTC(run.window_end) }}
          </div>
        </div>
        <div class="meta-cell">
          <div class="meta-cell__label">目标允许列表</div>
          <div class="chips">
            <span v-for="entry in run.allowlist" :key="entry" class="chip chip--gold">{{ entry }}</span>
            <span v-if="!run.allowlist || run.allowlist.length === 0" class="muted small">未配置允许目标</span>
          </div>
        </div>
        <div class="meta-cell">
          <div class="meta-cell__label">步骤额度</div>
          <div class="meta-cell__value" style="font-weight: 500">
            <QuotaMeter :used="run.approved_steps" :max="run.max_steps" label="已批准" />
          </div>
          <div class="meta-cell__sub">每分钟上限 {{ run.max_steps_per_minute }} 步 · 已拒绝 {{ run.rejected_steps }} 步</div>
        </div>
        <div class="meta-cell">
          <div class="meta-cell__label">关联分类</div>
          <div class="count-chips" style="margin-top: 4px">
            <span class="count-chip"><span class="count-chip__dot dot-detected"></span>检出 <span class="count-chip__num">{{ run.detected_steps }}</span></span>
            <span class="count-chip"><span class="count-chip__dot dot-missed"></span>漏检 <span class="count-chip__num">{{ run.missed_steps }}</span></span>
            <span class="count-chip"><span class="count-chip__dot dot-noisy"></span>噪声 <span class="count-chip__num">{{ run.noisy_steps }}</span></span>
          </div>
          <div class="meta-cell__sub">提案 {{ run.proposed_steps }} 步 · 已完成 {{ run.completed_steps }} 步</div>
        </div>
      </div>

      <LiveActivity
        style="margin-top: 18px"
        :activity="liveActivity"
        :provisioning="liveProvisioning"
        :recent="lastExecution"
      />

      <section class="panel panel--viz" style="margin-top: 18px">
        <div class="panel__head">
          <div class="panel__title-wrap">
            <h2 class="panel__title">执行步骤</h2>
            <p class="panel__sub">共 {{ steps.length }} 步，点击任意步骤查看提案字段、闸门判定、执行回执与完整输出。</p>
          </div>
          <button class="btn btn--ghost btn--sm" type="button" @click="telemetryOpen = true">
            <Icon name="upload" :size="13" /> 导入遥测
          </button>
        </div>
        <div class="panel__body">
          <div v-if="runHighlights.length" class="result-strip">
            <span class="result-strip__title"><Icon name="search" :size="14" /> 本次扫描发现</span>
            <span
              v-for="(line, index) in runHighlights"
              :key="`${line.step_id}-${index}`"
              class="result-chip"
              :class="line.kind === 'warn' ? 'result-chip--warn' : 'result-chip--ok'"
              @click="openStep(line.step_id)"
            >
              {{ line.text }}
            </span>
          </div>
          <RetestChain :steps="steps" :selected-step-id="selectedStepId" @select="openStep" />
          <div v-if="steps.length === 0" class="empty">
            <div class="empty__icon"><Icon name="branch" :size="22" /></div>
            <div class="empty__title">{{ runStopped ? '运行已终止，没有步骤提案' : '规划子代理正在生成提案' }}</div>
            <div class="empty__desc">
              {{ runStopped ? '该运行在生成任何步骤之前已停止。' : '首次规划会生成 1 至 3 条检测提案（端口扫描、指纹识别、CVE 检测等）；如长时间无提案，可点击“立即规划”重新触发。' }}
            </div>
            <div v-if="!runStopped" class="mt-4">
              <button class="btn btn--primary btn--sm" type="button" :disabled="planBusy" @click="planNow">
                <span v-if="planBusy" class="spinner"></span>
                <Icon v-else name="play" :size="14" />
                {{ planBusy ? '正在触发…' : '立即规划' }}
              </button>
            </div>
          </div>
          <div v-else class="step-list">
            <button
              v-for="(step, index) in steps"
              :key="step.step_id"
              class="step-card"
              :class="{ 'step-card--selected': step.step_id === selectedStepId }"
              type="button"
              @click="openStep(step.step_id)"
            >
              <div class="step-card__head">
                <div class="step-card__identity">
                  <div class="step-card__action">
                    <span class="step-index">#{{ index + 1 }}</span>
                    <span>{{ actionLabel(step.action) }}</span>
                    <span class="step-card__action-code">{{ step.action }}</span>
                  </div>
                  <div class="step-card__target">{{ step.target }}</div>
                </div>
                <StatusBadge :label="stepStatusMeta(step.status).label" :tone="stepStatusMeta(step.status).tone" />
              </div>
              <div class="step-card__meta">
                <span v-if="step.revises_step_id" class="revises-pill">
                  <Icon name="branch" :size="12" /> 修订自 {{ shortId(step.revises_step_id, 14) }}
                </span>
                <span v-for="badge in stepSubBadges(step)" :key="badge.label" class="badge badge--sm" :class="`badge--${badge.tone}`">
                  <span class="badge__dot"></span>{{ badge.label }}
                </span>
                <StatusBadge
                  v-if="step.classification"
                  :label="classificationMeta(step.classification).label"
                  :tone="classificationMeta(step.classification).tone"
                  class="badge--sm"
                />
                <span class="small muted mono">{{ shortId(step.step_id, 16) }}</span>
              </div>
              <div v-if="stepNote(step)" class="step-card__note">{{ stepNote(step) }}</div>
              <div v-if="stepSummaries[step.step_id] && stepSummaries[step.step_id].length" class="step-card__results">
                <div
                  v-for="(line, index) in stepSummaries[step.step_id]"
                  :key="index"
                  class="step-card__result"
                  :class="`step-card__result--${line.kind}`"
                >
                  <span class="step-card__result-tag">{{ line.kind === 'warn' ? '风险' : line.kind === 'ok' ? '发现' : '结论' }}</span>
                  {{ line.text }}
                </div>
              </div>
            </button>
          </div>
        </div>
      </section>

      <details class="section-details" style="margin-top: 18px">
        <summary>
          <Icon name="database" :size="15" />
          审计日志
          <span class="section-details__hint">{{ timelineEvents.length }} 条审计事件（全量留痕，供复核与回溯）</span>
        </summary>
        <section class="panel panel--viz" style="margin-top: 14px">
          <div class="panel__body">
            <div v-if="timelineEvents.length === 0" class="empty">
              <div class="empty__icon"><Icon name="clock" :size="22" /></div>
              <div class="empty__title">暂无时间线事件</div>
              <div class="empty__desc">事件写入后会实时出现在时间线中。</div>
            </div>
            <div v-else class="timeline">
              <article
                v-for="event in timelineEvents"
                :key="event.id"
                class="tl-item"
                :class="eventTone(event.type)"
              >
                <span class="tl-item__dot"></span>
                <div class="tl-item__head">
                  <span class="tl-item__title">{{ eventLabel(event.type) }}</span>
                  <span class="tl-item__time">{{ formatClock(event.occurred_at) }} UTC</span>
                  <span class="tl-item__tag">#{{ event.version }} · {{ event.type }}</span>
                </div>
                <div v-if="describeEvent(event).length" class="tl-item__lines">
                  <div v-for="line in describeEvent(event)" :key="line.key" class="tl-item__line">
                    <span class="tl-item__line-key">{{ line.key }}</span>{{ line.value }}
                  </div>
                </div>
                <details class="tl-item__raw">
                  <summary>查看事件载荷</summary>
                  <pre>{{ prettyPayload(event.payload) }}</pre>
                </details>
              </article>
            </div>
          </div>
        </section>
      </details>

      <StepDrawer
        :step="selectedStep"
        :run="run"
        :steps="steps"
        :receipt-detail="receiptDetails[selectedStepId] || null"
        :output-text="stepOutputText"
        :approving="Boolean(approveBusy) && approveBusy === selectedStepId"
        @close="closeStepDrawer"
        @approve="approveStep"
        @select-step="openStep"
      />
      <RestartModal
        :open="restartOpen"
        :run="run"
        @close="restartOpen = false"
        @done="onRestartDone"
      />
      <TelemetryModal
        :open="telemetryOpen"
        :run="run"
        :steps="steps"
        @close="telemetryOpen = false"
        @done="onTelemetryDone"
      />
      <KillSwitchModal
        :open="killOpen"
        mode="run"
        :run="run"
        @close="killOpen = false"
        @done="onKillDone"
      />
    </template>
  </main>
</template>
