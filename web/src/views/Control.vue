<script setup>
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { store } from '../store'
import {
  actionLabel,
  classificationMeta,
  eventLabel,
  formatClock,
  formatUTC,
  reasonLabel,
  runStatusMeta,
  shortId,
  stopReasonLabel
} from '../format'
import Icon from '../components/Icon.vue'
import KillSwitchModal from '../components/KillSwitchModal.vue'
import StatusBadge from '../components/StatusBadge.vue'

const modalOpen = ref(false)
const modalMode = ref('global')
const modalRun = ref(null)
const refreshing = ref(false)
let refreshTimer = null

const status = computed(() => store.status)
const statusError = computed(() => store.statusError)
const triggered = computed(() => Boolean(store.status && store.status.kill_switch_active))
const activeRuns = computed(() => store.runs.filter((run) => run.status !== 'stopped'))
const stoppedRuns = computed(() => store.runs.filter((run) => run.status === 'stopped'))
const loading = computed(() => !store.status && !store.statusError && !store.runsLoaded)
const recentEvents = computed(() => store.recentEvents.slice(0, 10))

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

function eventDetail(event) {
  const p = event.payload || {}
  switch (event.type) {
    case 'run.created': {
      const scope = p.scope || {}
      const targets = (scope.allowlist || []).join('、') || '—'
      return `授权编号 ${p.engagement_id || '—'} · 允许目标 ${targets}`
    }
    case 'step.proposed':
      return `步骤 ${shortId(p.step_id, 14)} · ${actionLabel(p.action)} → ${p.target || '—'}`
    case 'step.approved':
      return `步骤 ${shortId(p.step_id, 14)} 通过策略闸门（计数 ${p.gate ? p.gate.approved_count : '—'}/${p.gate ? p.gate.max_steps : '—'}）`
    case 'step.rejected':
      return `步骤 ${shortId(p.step_id, 14)} 被拒绝：${reasonLabel(p.reason_code, p.reason_zh)}`
    case 'step.completed':
      return `步骤 ${shortId(p.step_id, 14)} 安全桩回执 ${p.receipt ? p.receipt.status : '—'} · ${p.receipt ? p.receipt.elapsed_ms : '—'} ms`
    case 'telemetry.imported':
      return p.step_id
        ? `警报 ${p.alert_id || '—'} → 步骤 ${shortId(p.step_id, 14)}`
        : `警报 ${p.alert_id || '—'}（背景警报，未关联步骤）`
    case 'telemetry.correlated':
      return `步骤 ${shortId(p.step_id, 14)} 关联分类：${classificationMeta(p.classification).label}（${p.classification || '—'}）`
    case 'run.stopped':
      return `运行 ${shortId(p.run_id, 14)} 已终止：${stopReasonLabel(p.reason) || '已停止'}（${p.reason || '—'}）`
    default:
      return `事件类型 ${event.type || '未知'}`
  }
}

function isActiveRun(run) {
  return run.status !== 'stopped'
}

async function refreshAll(silent = false) {
  if (silent) {
    refreshing.value = true
  }
  try {
    await Promise.all([store.refreshStatus(), store.refreshRuns()])
  } finally {
    if (silent) {
      refreshing.value = false
    }
  }
}

function openGlobal() {
  modalMode.value = 'global'
  modalRun.value = null
  modalOpen.value = true
}

function openRun(run) {
  modalMode.value = 'run'
  modalRun.value = run
  modalOpen.value = true
}

function closeModal() {
  modalOpen.value = false
}

async function onKillDone() {
  await refreshAll()
}

function scheduleRefresh() {
  window.clearTimeout(refreshTimer)
  refreshTimer = window.setTimeout(() => {
    store.refreshStatus()
    store.refreshRuns()
  }, 320)
}

onMounted(() => {
  store.refreshStatus()
  store.refreshRuns()
})

onBeforeUnmount(() => {
  window.clearTimeout(refreshTimer)
})

watch(
  () => store.eventTick,
  () => {
    scheduleRefresh()
  }
)
</script>

<template>
  <main class="page">
    <div v-if="loading" class="section-stack">
      <div class="skeleton" style="height: 280px"></div>
      <div class="skeleton" style="height: 260px"></div>
    </div>

    <template v-else>
      <section class="control-hero" :class="{ 'control-hero--triggered': triggered }">
        <div class="control-hero__top">
          <div>
            <span class="badge" :class="triggered ? 'badge--danger' : 'badge--gold'">
              <span class="badge__dot"></span>
              {{ triggered ? 'Kill switch 已触发 · 控制台冻结' : 'Kill switch 待命 · 失效关闭保护中' }}
            </span>
            <h1 class="control-hero__title">
              {{ triggered ? '全局熔断已生效，所有运行已终止' : 'Kill switch 全局终止控制' }}
            </h1>
            <p class="control-hero__desc">
              {{
                triggered
                  ? '全部活跃运行已写入 run.stopped(kill_switch)，在途执行已取消，策略闸门已失效关闭。当前禁止批准新步骤与创建新运行；全局 Kill switch 状态保存在核心引擎内存中，重启核心引擎后复位。'
                  : 'Kill switch 是最终安全熔断：触发后立即终止全部活跃运行、取消在途执行，并让策略闸门失效关闭，不再批准任何新步骤。此操作不可撤销，请在确认现场情况后执行。'
              }}
            </p>
          </div>
          <div class="control-hero__seal" aria-hidden="true">
            <Icon :name="triggered ? 'flame' : 'shieldCheck'" :size="42" :stroke-width="1.5" />
          </div>
        </div>

        <div class="control-hero__actions">
          <button class="btn btn--danger btn--lg" type="button" :disabled="triggered" @click="openGlobal">
            <Icon name="stop" :size="18" />
            {{ triggered ? '全局 Kill switch 已触发' : '触发全局 Kill switch' }}
          </button>
          <button class="btn btn--ghost" type="button" :disabled="refreshing" @click="refreshAll(true)">
            <span v-if="refreshing" class="spinner"></span>
            <Icon v-else name="refresh" :size="15" />
            刷新运行与控制状态
          </button>
          <RouterLink class="btn btn--ghost" to="/">
            <Icon name="dashboard" :size="15" /> 返回总览
          </RouterLink>
        </div>

        <div class="control-facts">
          <div>
            <div class="control-fact__label">核心引擎</div>
            <div class="control-fact__value">
              <StatusBadge
                :label="status ? '运行正常' : '状态未知'"
                :tone="status ? 'done' : 'danger'"
              />
            </div>
          </div>
          <div>
            <div class="control-fact__label">全局 Kill switch 状态</div>
            <div class="control-fact__value">{{ triggered ? '已触发（全局冻结）' : status ? '待命' : '未知' }}</div>
          </div>
          <div>
            <div class="control-fact__label">活跃运行</div>
            <div class="control-fact__value">{{ status ? (status.active_runs || 0) : activeRuns.length }} 个</div>
          </div>
          <div>
            <div class="control-fact__label">引擎版本</div>
            <div class="control-fact__value mono">{{ status ? status.version : '—' }}</div>
          </div>
        </div>
      </section>

      <div v-if="triggered" class="banner banner--danger" role="alert" style="margin-bottom: 16px">
        <Icon class="banner__icon" name="alert" :size="18" />
        <div>
          <strong>全局 Kill switch 当前处于已触发状态。</strong>
          不再批准新步骤，在途执行已取消，新的授权运行创建请求会被拒绝。请停止后续操作并核查现场；如需恢复控制台，请重启核心引擎（状态复位后将回到待命）。
        </div>
      </div>

      <div v-if="statusError" class="banner banner--danger" role="alert" style="margin-bottom: 16px">
        <Icon class="banner__icon" name="alert" :size="18" />
        <div>
          <strong>无法同步核心引擎状态。</strong>
          {{ statusError }}。在连接恢复前，请勿假设 Kill switch 仍处于待命状态。
        </div>
      </div>

      <div class="grid grid--dash">
        <section class="panel panel--viz">
          <div class="panel__head">
            <div class="panel__title-wrap">
              <h2 class="panel__title">运行状态与单独终止</h2>
              <p class="panel__sub">共 {{ store.runs.length }} 个运行，其中活跃 {{ activeRuns.length }} 个、已终止 {{ stoppedRuns.length }} 个。可在单个运行维度执行终止。</p>
            </div>
            <span class="badge badge--gold"><Icon name="runs" :size="12" /> {{ store.runs.length }} 个运行</span>
          </div>
          <div v-if="store.runsError && store.runs.length === 0" class="panel__body">
            <div class="banner banner--danger">
              <Icon class="banner__icon" name="alert" :size="17" />
              <div>{{ store.runsError }}</div>
            </div>
          </div>
          <div v-else-if="store.runs.length === 0" class="panel__body">
            <div class="empty">
              <div class="empty__icon"><Icon name="shieldCheck" :size="22" /></div>
              <div class="empty__title">当前没有授权运行</div>
              <div class="empty__desc">创建授权运行后，可在此查看运行状态并针对单个运行触发终止。</div>
              <div class="mt-4">
                <RouterLink class="btn btn--primary btn--sm" to="/">
                  <Icon name="plus" :size="14" /> 返回总览创建运行
                </RouterLink>
              </div>
            </div>
          </div>
          <div v-else class="table-wrap">
            <table class="data-table">
              <thead>
                <tr>
                  <th>运行与授权</th>
                  <th>状态</th>
                  <th>终止信息</th>
                  <th>操作</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="run in store.runs" :key="run.run_id">
                  <td>
                    <div class="table-primary">
                      <RouterLink class="table-primary__id" :to="`/runs/${run.run_id}`">{{ shortId(run.run_id, 20) }}</RouterLink>
                      <span class="table-primary__sub">授权编号 {{ run.engagement_id }}</span>
                    </div>
                  </td>
                  <td>
                    <StatusBadge :label="runStatusMeta(run).label" :tone="runStatusMeta(run).tone" />
                  </td>
                  <td>
                    <template v-if="run.status === 'stopped'">
                      <span class="small">{{ stopReasonLabel(run.stop_reason) || '运行已停止' }}</span>
                      <div class="small muted mono">{{ run.stop_reason || '—' }}</div>
                      <div class="small muted mono">{{ formatUTC(run.stopped_at) }}</div>
                    </template>
                    <span v-else class="muted small">—</span>
                  </td>
                  <td>
                    <button
                      v-if="isActiveRun(run)"
                      class="btn btn--danger btn--sm"
                      type="button"
                      :disabled="triggered"
                      @click="openRun(run)"
                    >
                      <Icon name="stop" :size="13" /> 终止此运行
                    </button>
                    <span v-else class="small muted nowrap">已终止</span>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
          <div class="panel__foot">
            <div class="legend-note">
              <span class="legend-note__item"><Icon name="branch" :size="13" /> 已批准步骤与关联分类保存在事件流中，终止不会删除历史数据</span>
            </div>
          </div>
        </section>

        <div class="section-stack">
          <section class="panel panel--viz">
            <div class="panel__head">
              <div class="panel__title-wrap">
                <h2 class="panel__title">实时事件脉搏</h2>
                <p class="panel__sub">当前控制台会话最近收到的领域事件（最多 10 条）。</p>
              </div>
            </div>
            <div class="panel__body">
              <div v-if="recentEvents.length === 0" class="empty">
                <div class="empty__icon"><Icon name="radio" :size="20" /></div>
                <div class="empty__title">尚未收到实时事件</div>
                <div class="empty__desc">
                  {{ store.liveState === 'connected' ? '事件流已连接，产生新事件后会立即出现在这里。' : '正在连接事件流，连接成功后新事件会实时出现。' }}
                </div>
              </div>
              <div v-else class="pulse-feed">
                <div v-for="event in recentEvents" :key="event.id" class="recent-event-row" :class="eventTone(event.type)">
                  <span class="recent-event-row__dot"></span>
                  <div style="min-width: 0; flex: 1">
                    <div style="display: flex; justify-content: space-between; gap: 8px; flex-wrap: wrap">
                      <strong style="color: var(--ink-0)">{{ eventLabel(event.type) }}</strong>
                      <span class="mono small muted">{{ formatClock(event.recorded_at || event.occurred_at) }} UTC</span>
                    </div>
                    <div style="margin-top: 3px; color: var(--ink-1); line-height: 1.55">{{ eventDetail(event) }}</div>
                    <div v-if="event.run_id || (event.payload && event.payload.run_id)" class="mono small muted" style="margin-top: 3px">
                      运行 {{ shortId(event.run_id || event.payload.run_id, 22) }}
                    </div>
                  </div>
                </div>
              </div>
            </div>
          </section>

          <section class="panel">
            <div class="panel__head">
              <div class="panel__title-wrap">
                <h2 class="panel__title">失效关闭语义</h2>
                <p class="panel__sub">Kill switch 触发后的确定性行为。</p>
              </div>
            </div>
            <div class="panel__body">
              <div class="section-stack" style="--stack-gap: 12px; display: flex; flex-direction: column; gap: 12px">
                <div>
                  <div class="small" style="color: var(--ink-0); font-weight: 600">1. 立即终止并留痕</div>
                  <div class="small muted" style="line-height: 1.65; margin-top: 2px">
                    为每个活跃运行追加 <span class="mono">run.stopped(kill_switch)</span> 事件，保留完整事件历史。
                  </div>
                </div>
                <div>
                  <div class="small" style="color: var(--ink-0); font-weight: 600">2. 取消在途执行</div>
                  <div class="small muted" style="line-height: 1.65; margin-top: 2px">
                    在途步骤的执行上下文被取消，不会再写入 <span class="mono">step.completed</span>。
                  </div>
                </div>
                <div>
                  <div class="small" style="color: var(--ink-0); font-weight: 600">3. 闸门失效关闭</div>
                  <div class="small muted" style="line-height: 1.65; margin-top: 2px">
                    不再追加 <span class="mono">step.approved</span>；后续审批只记录 <span class="mono">step.rejected</span>（原因 kill_switch）。全局触发后禁止创建新运行。
                  </div>
                </div>
                <div>
                  <div class="small" style="color: var(--ink-0); font-weight: 600">4. 恢复方式</div>
                  <div class="small muted" style="line-height: 1.65; margin-top: 2px">
                    全局状态仅存于核心引擎内存，重启核心引擎后复位为待命；已终止运行不可恢复，需重新创建授权运行。
                  </div>
                </div>
              </div>
            </div>
          </section>
        </div>
      </div>

      <KillSwitchModal
        :open="modalOpen"
        :mode="modalMode"
        :run="modalRun"
        @close="closeModal"
        @done="onKillDone"
      />
    </template>
  </main>
</template>
