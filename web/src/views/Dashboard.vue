<script setup>
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { api } from '../api'
import { store } from '../store'
import {
  actionLabel,
  classificationMeta,
  collectScanFindings,
  eventLabel,
  formatClock,
  formatUTC,
  runStatusMeta,
  shortId
} from '../format'
import CoverageBar from '../components/CoverageBar.vue'
import Icon from '../components/Icon.vue'
import LiveActivity from '../components/LiveActivity.vue'
import NewRunModal from '../components/NewRunModal.vue'
import QuotaMeter from '../components/QuotaMeter.vue'
import StatusBadge from '../components/StatusBadge.vue'

const router = useRouter()
const filter = ref('all')
const loading = ref(!store.runsLoaded)
const projectionError = ref('')
const coverage = ref(null)
const findings = ref([])
const recentFindings = ref([])
const newRunOpen = ref(false)
let refreshTimer = null

const runs = computed(() => store.runs)
const activeRuns = computed(() => runs.value.filter((run) => run.status !== 'stopped').length)
const approvedTotal = computed(() => runs.value.reduce((sum, run) => sum + Number(run.approved_steps || 0), 0))
const rejectedTotal = computed(() => runs.value.reduce((sum, run) => sum + Number(run.rejected_steps || 0), 0))
const detectedTotal = computed(() => runs.value.reduce((sum, run) => sum + Number(run.detected_steps || 0), 0))
const missedTotal = computed(() => runs.value.reduce((sum, run) => sum + Number(run.missed_steps || 0), 0))
const noisyTotal = computed(() => runs.value.reduce((sum, run) => sum + Number(run.noisy_steps || 0), 0))

const overall = computed(() => {
  if (coverage.value && coverage.value.overall) {
    return coverage.value.overall
  }
  return { detected: detectedTotal.value, missed: missedTotal.value, noisy: noisyTotal.value, total: detectedTotal.value + missedTotal.value + noisyTotal.value, background_alerts: 0 }
})

const filteredRuns = computed(() => {
  if (filter.value === 'active') {
    return runs.value.filter((run) => run.status !== 'stopped')
  }
  if (filter.value === 'stopped') {
    return runs.value.filter((run) => run.status === 'stopped')
  }
  return runs.value
})

const activeFilterCount = computed(() => activeRuns.value)
const stoppedFilterCount = computed(() => runs.value.length - activeRuns.value)

const topGaps = computed(() => {
  const order = { missed: 0, noisy: 1 }
  return [...findings.value]
    .sort((a, b) => (order[a.classification] ?? 9) - (order[b.classification] ?? 9))
    .slice(0, 3)
})

const recentEvents = computed(() => store.recentEvents.slice(0, 6))

// 全局实时活动：任意运行中正在执行的步骤
const globalActivity = computed(() => {
  const entries = Object.values(store.executing)
  return entries.length ? entries[0] : null
})

// 全局正在进行的自动安装
const globalProvisioning = computed(() => {
  for (const entry of Object.values(store.toolbox)) {
    const done = new Set((entry.provisions || []).map((item) => item.tool))
    const active = (entry.provisioning || []).filter((item) => !done.has(item.tool))
    if (active.length) {
      return active[0]
    }
  }
  return null
})

async function loadProjections() {
  const errors = []
  try {
    coverage.value = await api.coverage()
  } catch (error) {
    errors.push(error.message)
  }
  try {
    const data = await api.findings()
    findings.value = data.findings || []
  } catch (error) {
    errors.push(error.message)
  }
  // 最近扫描发现：聚合最近 5 个运行的时间线
  try {
    const runs = store.runs || []
    const recent = runs.slice(0, 5).map((run) => run.run_id)
    const timelines = await Promise.all(recent.map((runId) => api.timeline(runId).catch(() => null)))
    const collected = []
    timelines.forEach((timeline, index) => {
      if (!timeline || !timeline.events) {
        return
      }
      for (const item of collectScanFindings(timeline.events)) {
        collected.push({ ...item, run_id: recent[index] })
      }
    })
    recentFindings.value = collected.slice(0, 6)
  } catch (error) {
    errors.push(error.message)
  }
  projectionError.value = errors[0] || ''
}

async function loadAll() {
  if (!store.runsLoaded) {
    loading.value = true
  }
  await Promise.all([store.refreshRuns(), loadProjections()])
  loading.value = false
}

function scheduleRefresh() {
  window.clearTimeout(refreshTimer)
  refreshTimer = window.setTimeout(() => {
    store.refreshRuns()
    loadProjections()
  }, 320)
}

function openRun(run) {
  router.push(`/runs/${encodeURIComponent(run.run_id)}`)
}

function runExpired(run) {
  return Boolean(run && run.status !== 'stopped' && run.window_end && new Date(run.window_end).getTime() < Date.now())
}

// 各运行当前正在执行的步骤（实时）
const executingByRun = computed(() => {
  const map = {}
  for (const entry of Object.values(store.executing)) {
    map[entry.run_id] = entry
  }
  return map
})

function openGap(finding) {
  router.push({
    path: `/runs/${encodeURIComponent(finding.run_id)}`,
    query: { step: finding.step_id }
  })
}

function onCreated(run) {
  if (run && run.run_id) {
    router.push(`/runs/${encodeURIComponent(run.run_id)}`)
  }
}

function eventDetail(event) {
  const payload = event.payload || {}
  switch (event.type) {
    case 'run.created':
      return `授权编号 ${payload.engagement_id || '—'}，允许目标 ${(payload.scope && payload.scope.allowlist ? payload.scope.allowlist.length : 0)} 个`
    case 'step.proposed':
      return `${actionLabel(payload.action)} · ${payload.target || '—'}`
    case 'step.approved':
      return `步骤 ${shortId(payload.step_id, 14)} 通过策略闸门`
    case 'step.rejected':
      return `步骤 ${shortId(payload.step_id, 14)}：${payload.reason_zh || payload.reason_code || '已拒绝'}`
    case 'step.completed':
      return `步骤 ${shortId(payload.step_id, 14)} 回执 ${(payload.receipt && payload.receipt.status) || '—'}`
    case 'telemetry.imported':
      return `${payload.alert_id || '—'} · ${payload.source || '遥测'}`
    case 'telemetry.correlated':
      return `${classificationMeta(payload.classification).label} · 步骤 ${shortId(payload.step_id, 14)}`
    case 'run.stopped':
      return `运行终止原因：${payload.reason || '—'}`
    default:
      return event.stream_id || ''
  }
}

function eventRunLabel(event) {
  const stream = String(event.stream_id || '')
  if (stream.startsWith('run:')) {
    return shortId(stream.slice(4), 18)
  }
  return stream
}

watch(
  () => store.eventTick,
  () => {
    scheduleRefresh()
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
    <section class="action-bar">
      <div class="action-bar__intro">
        <h1 class="action-bar__title">授权运行</h1>
        <p class="action-bar__sub">
          创建授权运行后，规划子代理自动提出检测步骤（端口扫描、指纹、CVE 检测），实时面板展示工具执行过程。
        </p>
      </div>
      <div class="action-bar__side">
        <span class="action-bar__stat">进行中 <strong>{{ activeRuns }}</strong> · 已终止 <strong>{{ stoppedFilterCount }}</strong></span>
        <button
          class="btn btn--primary"
          type="button"
          :disabled="Boolean(store.status && store.status.kill_switch_active)"
          :title="store.status && store.status.kill_switch_active ? 'Kill switch 已触发，禁止创建新运行' : '新建授权运行'"
          @click="newRunOpen = true"
        >
          <Icon name="plus" :size="16" />
          新建授权运行
        </button>
      </div>
    </section>

    <div v-if="store.status && store.status.kill_switch_active" class="banner banner--danger" style="margin-bottom: 18px" role="alert">
      <Icon class="banner__icon" name="alert" :size="17" />
      <div>
        <strong>全局 Kill switch 已触发。</strong>
        所有活跃运行已终止，在途执行已取消，新的运行创建与步骤批准已被阻止。请前往
        <RouterLink class="inline-link" to="/control">终止控制</RouterLink> 查看详情。
      </div>
    </div>

    <LiveActivity
      style="margin-bottom: 18px"
      compact
      :activity="globalActivity"
      :provisioning="globalProvisioning"
    />

    <div class="grid grid--stats" style="margin-bottom: 18px">
      <div class="stat-card stat-card--active">
        <div class="stat-card__top">
          <span class="stat-card__label">进行中运行</span>
          <span class="stat-card__icon"><Icon name="pulse" :size="17" /></span>
        </div>
        <div class="stat-card__value-row">
          <span class="stat-card__value">{{ activeRuns }}</span>
          <span class="stat-card__unit">个</span>
        </div>
        <div class="stat-card__hint">共 {{ runs.length }} 次授权运行，已终止 {{ stoppedFilterCount }} 个</div>
      </div>
      <div class="stat-card">
        <div class="stat-card__top">
          <span class="stat-card__label">已批准步骤</span>
          <span class="stat-card__icon"><Icon name="shieldCheck" :size="17" /></span>
        </div>
        <div class="stat-card__value-row">
          <span class="stat-card__value">{{ approvedTotal }}</span>
          <span class="stat-card__unit">步</span>
        </div>
        <div class="stat-card__hint">闸门累计拒绝 {{ rejectedTotal }} 步，全部判定均留痕</div>
      </div>
      <div class="stat-card stat-card--missed">
        <div class="stat-card__top">
          <span class="stat-card__label">检测缺口</span>
          <span class="stat-card__icon"><Icon name="target" :size="17" /></span>
        </div>
        <div class="stat-card__value-row">
          <span class="stat-card__value">{{ missedTotal }}</span>
          <span class="stat-card__unit">条漏检</span>
        </div>
        <div class="stat-card__hint">关联窗口内无匹配警报，需补齐检测覆盖</div>
      </div>
      <div class="stat-card stat-card--noisy">
        <div class="stat-card__top">
          <span class="stat-card__label">告警噪声</span>
          <span class="stat-card__icon"><Icon name="radio" :size="17" /></span>
        </div>
        <div class="stat-card__value-row">
          <span class="stat-card__value">{{ noisyTotal }}</span>
          <span class="stat-card__unit">条噪声</span>
        </div>
        <div class="stat-card__hint">单个步骤命中至少 2 条警报，需收敛规则</div>
      </div>
    </div>

    <div class="grid grid--dash">
      <section class="panel">
        <div class="panel__head">
          <div class="panel__title-wrap">
            <h2 class="panel__title">授权运行</h2>
            <p class="panel__sub">每次运行绑定独立授权范围、时间窗与步骤额度，点击任意行查看时间线与步骤台账。</p>
          </div>
          <div class="panel__actions">
            <div class="filter-tabs" role="tablist" aria-label="按状态筛选运行">
              <button class="filter-tab" :class="{ 'filter-tab--active': filter === 'all' }" type="button" role="tab" :aria-selected="filter === 'all'" @click="filter = 'all'">
                全部 {{ runs.length }}
              </button>
              <button class="filter-tab" :class="{ 'filter-tab--active': filter === 'active' }" type="button" role="tab" :aria-selected="filter === 'active'" @click="filter = 'active'">
                进行中 {{ activeFilterCount }}
              </button>
              <button class="filter-tab" :class="{ 'filter-tab--active': filter === 'stopped' }" type="button" role="tab" :aria-selected="filter === 'stopped'" @click="filter = 'stopped'">
                已终止 {{ stoppedFilterCount }}
              </button>
            </div>
            <button class="icon-btn" type="button" aria-label="刷新运行列表" title="刷新运行列表" @click="loadAll">
              <Icon name="refresh" :size="17" />
            </button>
          </div>
        </div>
        <div class="panel__body panel__body--flush">
          <div v-if="loading" class="panel__body" style="padding-top: 18px">
            <div class="skeleton" style="height: 44px; margin-bottom: 10px"></div>
            <div class="skeleton" style="height: 44px; margin-bottom: 10px"></div>
            <div class="skeleton" style="height: 44px"></div>
          </div>
          <div v-else-if="store.runsError" class="panel__body" style="padding-top: 18px">
            <div class="form-error" role="alert">
              <Icon name="alert" :size="16" />
              <span>{{ store.runsError }}</span>
            </div>
          </div>
          <div v-else-if="filteredRuns.length === 0" class="empty">
            <div class="empty__icon"><Icon name="runs" :size="22" /></div>
            <div class="empty__title">{{ runs.length === 0 ? '还没有授权运行' : '当前筛选条件下没有运行记录' }}</div>
            <div v-if="runs.length === 0" class="onboard">
              <div class="onboard__step">
                <span class="onboard__num">1</span>
                <div>
                  <strong>新建授权运行</strong>
                  <div class="small muted">填写授权编号与目标（域名 / *.子域 / CIDR），选择授权时间窗，勾选所有权验证。</div>
                </div>
              </div>
              <div class="onboard__step">
                <span class="onboard__num">2</span>
                <div>
                  <strong>观察实时执行</strong>
                  <div class="small muted">规划子代理自动提出端口扫描、指纹识别、CVE 检测等提案，实时面板展示正在运行的工具与输出。</div>
                </div>
              </div>
              <div class="onboard__step">
                <span class="onboard__num">3</span>
                <div>
                  <strong>查看发现与覆盖</strong>
                  <div class="small muted">导入遥测警报后，在「发现」与「覆盖」页面查看检出、漏检与告警噪声。</div>
                </div>
              </div>
            </div>
            <div v-else class="empty__desc">切换其他状态筛选，或新建一次授权运行。</div>
            <div class="mt-4">
              <button v-if="runs.length === 0" class="btn btn--primary btn--sm" type="button" @click="newRunOpen = true">
                <Icon name="plus" :size="14" /> 开始第一次授权运行
              </button>
              <button v-else class="btn btn--ghost btn--sm" type="button" @click="filter = 'all'">查看全部运行</button>
            </div>
          </div>
          <div v-else class="table-wrap">
            <table class="data-table">
              <thead>
                <tr>
                  <th>运行与授权</th>
                  <th>状态</th>
                  <th>步骤额度</th>
                  <th>关联分类</th>
                  <th></th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="run in filteredRuns" :key="run.run_id" class="row-link" @click="openRun(run)">
                  <td>
                    <div class="table-primary">
                      <RouterLink class="inline-link table-primary__id" :to="`/runs/${encodeURIComponent(run.run_id)}`" @click.stop>
                        {{ shortId(run.run_id, 18) }}
                      </RouterLink>
                      <span class="table-primary__sub">授权编号 {{ run.engagement_id }} · 目标 {{ run.allowlist ? run.allowlist.length : 0 }} 个</span>
                      <span class="table-primary__sub">{{ formatUTC(run.created_at) }}</span>
                    </div>
                  </td>
                  <td>
                    <div v-if="executingByRun[run.run_id]" class="run-live">
                      <span class="live-dot"></span>
                      正在执行 {{ executingByRun[run.run_id].tool }}（{{ actionLabel(executingByRun[run.run_id].capability) }}）
                    </div>
                    <div v-else>
                      <StatusBadge :label="runStatusMeta(run).label" :tone="runStatusMeta(run).tone" />
                    </div>
                    <div v-if="runExpired(run)" style="margin-top: 6px">
                      <span class="badge badge--danger badge--sm">时间窗已过期</span>
                    </div>
                  </td>
                  <td>
                    <QuotaMeter :used="run.approved_steps" :max="run.max_steps" label="已批准" />
                    <div class="small muted" style="margin-top: 5px">提案 {{ run.proposed_steps }} · 拒绝 {{ run.rejected_steps }} · 完成 {{ run.completed_steps }}</div>
                  </td>
                  <td>
                    <div class="count-chips count-chips--stack">
                      <span class="count-chip"><span class="count-chip__dot dot-detected"></span>检出 <span class="count-chip__num">{{ run.detected_steps }}</span></span>
                      <span class="count-chip"><span class="count-chip__dot dot-missed"></span>漏检 <span class="count-chip__num">{{ run.missed_steps }}</span></span>
                      <span class="count-chip"><span class="count-chip__dot dot-noisy"></span>噪声 <span class="count-chip__num">{{ run.noisy_steps }}</span></span>
                    </div>
                  </td>
                  <td class="nowrap">
                    <button class="icon-btn" type="button" :aria-label="`查看运行 ${run.engagement_id} 详情`" title="查看运行详情" @click.stop="openRun(run)">
                      <Icon name="arrowRight" :size="15" />
                    </button>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>
      </section>
    </div>

        <section class="panel panel--viz">
          <div class="panel__head">
            <div class="panel__title-wrap">
              <h2 class="panel__title">最近扫描发现</h2>
              <p class="panel__sub">最近运行中工具解析出的风险与发现。</p>
            </div>
            <RouterLink class="btn btn--quiet btn--sm" to="/findings">
              全部发现 <Icon name="arrowRight" :size="13" />
            </RouterLink>
          </div>
          <div class="panel__body">
            <div v-if="recentFindings.length === 0" class="empty" style="padding: 18px 8px">
              <div class="empty__icon"><Icon name="shieldCheck" :size="20" /></div>
              <div class="empty__title">暂无扫描发现</div>
              <div class="empty__desc">完成扫描后，这里会显示开放端口、注入点、CVE 命中等结论。</div>
            </div>
            <div v-else class="gap-list">
              <RouterLink
                v-for="(item, index) in recentFindings"
                :key="`${item.run_id}-${item.step_id}-${index}`"
                class="gap-item"
                :to="{ path: `/runs/${encodeURIComponent(item.run_id)}`, query: { step: item.step_id } }"
              >
                <div class="gap-item__top">
                  <span class="gap-item__target">{{ item.target }}</span>
                  <StatusBadge
                    :label="item.kind === 'warn' ? '风险' : item.kind === 'ok' ? '发现' : '结论'"
                    :tone="item.kind === 'warn' ? 'danger' : item.kind === 'ok' ? 'done' : 'neutral'"
                  />
                </div>
                <div class="gap-item__note">{{ item.text }}</div>
                <div class="small muted" style="margin-top: 5px">
                  {{ actionLabel(item.action) }}<span v-if="item.tool"> · {{ item.tool }}</span>
                </div>
              </RouterLink>
            </div>
          </div>
        </section>
      <details class="section-details">
        <summary>
          <Icon name="database" :size="15" />
          检测结果与事件台账
          <span class="section-details__hint">遥测覆盖 · 检测缺口 · 实时事件流（详情页亦可查看）</span>
        </summary>
        <div class="section-stack" style="margin-top: 14px">
        <section class="panel panel--viz">
          <div class="panel__head">
            <div class="panel__title-wrap">
              <h2 class="panel__title">遥测覆盖总览</h2>
              <p class="panel__sub">全部运行的关联分类分布，按每个步骤的最新关联结果统计。</p>
            </div>
            <RouterLink class="btn btn--quiet btn--sm" to="/coverage">
              覆盖详情 <Icon name="arrowRight" :size="13" />
            </RouterLink>
          </div>
          <div class="panel__body">
            <div v-if="projectionError" class="form-error" role="alert">
              <Icon name="alert" :size="16" />
              <span>{{ projectionError }}</span>
            </div>
            <CoverageBar v-else :counts="overall" />
            <div v-if="!projectionError" class="cov-summary-line">
              <span>已关联步骤 <strong>{{ overall.total }}</strong> 条</span>
              <span>背景警报 <strong>{{ overall.background_alerts || 0 }}</strong> 条</span>
            </div>
          </div>
        </section>


        <section class="panel panel--viz">
          <div class="panel__head">
            <div class="panel__title-wrap">
              <h2 class="panel__title">实时脉搏</h2>
              <p class="panel__sub">通过 SSE 推送的领域事件。</p>
            </div>
            <span class="live-pill" :class="`live-pill--${store.liveState}`">
              <span class="live-pill__dot"></span>
              <span>{{ store.liveState === 'connected' ? '实时' : '重连中' }}</span>
            </span>
          </div>
          <div class="panel__body">
            <div v-if="recentEvents.length === 0" class="empty" style="padding: 16px 8px">
              <div class="empty__icon"><Icon name="radio" :size="20" /></div>
              <div class="empty__title">等待领域事件</div>
              <div class="empty__desc">新建运行、批准步骤或导入遥测后，事件会实时出现在这里。</div>
            </div>
            <div v-else class="pulse-feed">
              <div v-for="event in recentEvents" :key="event.id" class="pulse-item">
                <span class="pulse-item__dot"></span>
                <div class="pulse-item__body">
                  <div class="pulse-item__title">{{ eventLabel(event.type) }}</div>
                  <div class="pulse-item__meta">{{ eventDetail(event) }} · {{ eventRunLabel(event) }} · {{ formatClock(event.recorded_at) }} UTC</div>
                </div>
              </div>
            </div>
          </div>
        </section>
        </div>
      </details>

    <NewRunModal :open="newRunOpen" @close="newRunOpen = false" @created="onCreated" />
  </main>
</template>
