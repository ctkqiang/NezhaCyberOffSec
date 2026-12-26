<script setup>
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { api } from '../api'
import { store } from '../store'
import {
  actionLabel,
  classificationMeta,
  eventLabel,
  formatClock,
  formatUTC,
  normalizeRun,
  parsePayload,
  reasonLabel,
  shortId,
  stepStatusMeta,
  stopReasonLabel
} from '../format'
import Icon from '../components/Icon.vue'
import KillSwitchModal from '../components/KillSwitchModal.vue'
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
const refreshing = ref(false)
let refreshTimer = null
let loadSequence = 0

const runId = computed(() => String(route.params.id || ''))
const runStopped = computed(() => Boolean(run.value && run.value.status === 'stopped'))
const selectedStep = computed(() => steps.value.find((step) => step.step_id === selectedStepId.value) || null)
const otherEvents = computed(() => timelineEvents.value.length)

const toneByType = {
  'run.created': 'event-gold',
  'step.proposed': 'event-sky',
  'step.approved': 'event-jade',
  'step.rejected': 'event-vermilion',
  'step.completed': 'event-teal',
  'telemetry.imported': 'event-violet',
  'telemetry.correlated': 'event-orange',
  'run.stopped': 'event-red'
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
      push('模拟耗时', p.receipt ? `${p.receipt.elapsed_ms} ms` : '—')
      push('安全桩回执', p.receipt && p.receipt.simulated ? '是（未发起真实网络请求）' : '否')
      push('完成时间', formatUTC(p.completed_at))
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

function stepNote(step) {
  if (step.status === 'rejected') {
    return `拒绝原因：${reasonLabel(step.reason_code, step.reason_zh)}（${step.reason_code || '—'}）`
  }
  if (step.status === 'completed') {
    const receipt = [step.receipt_status || '—', `${step.receipt_elapsed_ms} ms`, step.receipt_simulated ? '安全桩模拟' : '未标记模拟'].join(' · ')
    if (step.classification) {
      return `安全桩回执 ${receipt} · 关联分类 ${classificationMeta(step.classification).label}`
    }
    return `安全桩回执 ${receipt} · 等待遥测关联`
  }
  if (step.status === 'approved') {
    return '已通过策略闸门，等待安全桩执行回执'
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
})

onBeforeUnmount(() => {
  window.clearTimeout(refreshTimer)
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
          <button class="btn btn--ghost btn--sm" type="button" :disabled="refreshing" title="刷新运行数据" @click="loadAll(true)">
            <Icon name="refresh" :size="14" /> 刷新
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

      <div v-if="runStopped" class="banner banner--danger" role="alert" style="margin-bottom: 16px">
        <Icon class="banner__icon" name="alert" :size="17" />
        <div>
          <strong>该运行已终止（{{ stopReasonLabel(run.stop_reason) || '运行已停止' }}）。</strong>
          终止于 {{ formatUTC(run.stopped_at) }}。策略闸门已失效关闭：不再批准新步骤，在途执行已取消；仍可导入遥测警报以补全已完成步骤的关联结果。
        </div>
      </div>

      <div class="meta-grid">
        <div class="meta-cell">
          <div class="meta-cell__label">运行状态</div>
          <div class="meta-cell__value">
            <StatusBadge
              :label="runStopped ? '已终止' : '进行中'"
              :tone="runStopped ? 'danger' : 'active'"
            />
          </div>
          <div class="meta-cell__sub">{{ runStopped ? (stopReasonLabel(run.stop_reason) || '运行已停止') : '策略闸门正常运行' }}</div>
        </div>
        <div class="meta-cell">
          <div class="meta-cell__label">授权编号</div>
          <div class="meta-cell__value mono">{{ run.engagement_id }}</div>
          <div class="meta-cell__sub">运行 ID {{ shortId(run.run_id, 20) }}</div>
        </div>
        <div class="meta-cell">
          <div class="meta-cell__label">所有权验证</div>
          <div class="meta-cell__value">
            <StatusBadge
              :label="run.ownership_verified ? '已确认授权' : '未确认所有权'"
              :tone="run.ownership_verified ? 'done' : 'danger'"
            />
          </div>
          <div class="meta-cell__sub">{{ run.ownership_verified ? '允许进入策略闸门校验' : '闸门将拒绝全部步骤提案' }}</div>
        </div>
        <div class="meta-cell">
          <div class="meta-cell__label">授权时间窗（UTC）</div>
          <div class="meta-cell__value small" style="font-size: 12px; line-height: 1.65">
            {{ formatUTC(run.window_start) }}<br />至 {{ formatUTC(run.window_end) }}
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
        <div class="meta-cell" style="grid-column: 1 / -1">
          <div class="meta-cell__label">目标允许列表</div>
          <div class="chips">
            <span v-for="entry in run.allowlist" :key="entry" class="chip chip--gold">{{ entry }}</span>
            <span v-if="!run.allowlist || run.allowlist.length === 0" class="muted small">未配置允许目标</span>
          </div>
        </div>
      </div>

      <RetestChain :steps="steps" :selected-step-id="selectedStepId" @select="openStep" />

      <div class="grid grid--detail" style="margin-top: 18px">
        <section class="panel panel--viz">
          <div class="panel__head">
            <div class="panel__title-wrap">
              <h2 class="panel__title">运行时间线</h2>
              <p class="panel__sub">按流版本顺序投影的事件日志，完整记录提案、闸门、回执与关联。</p>
            </div>
            <span class="badge badge--gold"><Icon name="database" :size="12" /> {{ timelineEvents.length }} 条事件</span>
          </div>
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

        <section class="panel panel--viz">
          <div class="panel__head">
            <div class="panel__title-wrap">
              <h2 class="panel__title">步骤台账</h2>
              <p class="panel__sub">共 {{ steps.length }} 步，点击任意步骤查看提案字段、闸门判定、拒绝原因与安全桩回执。</p>
            </div>
            <button class="btn btn--ghost btn--sm" type="button" @click="telemetryOpen = true">
              <Icon name="upload" :size="13" /> 导入遥测
            </button>
          </div>
          <div class="panel__body">
            <div v-if="steps.length === 0" class="empty">
              <div class="empty__icon"><Icon name="branch" :size="22" /></div>
              <div class="empty__title">{{ runStopped ? '运行已终止，没有步骤提案' : '规划子代理正在生成提案' }}</div>
              <div class="empty__desc">
                {{ runStopped ? '该运行在生成任何步骤之前已停止。' : '首次规划会生成 1 至 3 条声明式基线提案；如长时间无提案，可点击“立即规划”重新触发。' }}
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
              </button>
            </div>
          </div>
        </section>
      </div>

      <StepDrawer
        :step="selectedStep"
        :run="run"
        :steps="steps"
        :approving="Boolean(approveBusy) && approveBusy === selectedStepId"
        @close="closeStepDrawer"
        @approve="approveStep"
        @select-step="openStep"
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
