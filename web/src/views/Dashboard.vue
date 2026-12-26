<script setup>
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { api } from '../api'
import { store } from '../store'
import {
  actionLabel,
  classificationMeta,
  eventLabel,
  formatClock,
  formatUTC,
  runStatusMeta,
  shortId
} from '../format'
import BrandMark from '../components/BrandMark.vue'
import CoverageBar from '../components/CoverageBar.vue'
import Icon from '../components/Icon.vue'
import NewRunModal from '../components/NewRunModal.vue'
import QuotaMeter from '../components/QuotaMeter.vue'
import StatusBadge from '../components/StatusBadge.vue'

const router = useRouter()
const filter = ref('all')
const loading = ref(!store.runsLoaded)
const projectionError = ref('')
const coverage = ref(null)
const findings = ref([])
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
    <section class="hero">
      <BrandMark class="hero__watermark" :size="178" />
      <div class="hero__content">
        <div>
          <div class="hero__kicker">哪吒 · 授权红队指挥台</div>
          <h1 class="hero__title">授权之内，步步留痕</h1>
          <p class="hero__desc">
            事件溯源驱动的限时红队基线验证控制台：规划子代理只提出声明式基线提案，失效关闭策略闸门逐条裁决，
            安全桩执行器返回确定性回执，遥测关联器量化检出、漏检与告警噪声。
          </p>
        </div>
        <div class="hero__actions">
          <button
            class="btn btn--primary btn--lg"
            type="button"
            :disabled="Boolean(store.status && store.status.kill_switch_active)"
            :title="store.status && store.status.kill_switch_active ? 'Kill switch 已触发，禁止创建新运行' : '新建授权运行'"
            @click="newRunOpen = true"
          >
            <Icon name="plus" :size="18" />
            新建授权运行
          </button>
          <RouterLink class="btn btn--ghost btn--lg" to="/control">
            <Icon name="shield" :size="17" />
            终止控制
          </RouterLink>
        </div>
      </div>
      <div class="hero__meta">
        <div class="hero__meta-item">
          <Icon name="shield" :size="15" />
          核心服务
          <strong>{{ store.status ? store.status.status_zh : '状态同步中' }}</strong>
        </div>
        <div class="hero__meta-item">
          <Icon name="pulse" :size="15" />
          活跃运行 <strong>{{ activeRuns }} 个</strong>
        </div>
        <div class="hero__meta-item">
          <Icon name="database" :size="15" />
          审计模式 <strong>事件溯源 · 全量留痕</strong>
        </div>
        <div class="hero__meta-item">
          <Icon name="target" :size="15" />
          执行边界 <strong>仅声明式基线 · 安全桩</strong>
        </div>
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
            <div class="empty__desc">
              {{ runs.length === 0 ? '创建一次授权运行，规划子代理会基于授权范围的脱敏摘要生成基线提案。' : '切换其他状态筛选，或新建一次授权运行。' }}
            </div>
            <div class="mt-4">
              <button v-if="runs.length === 0" class="btn btn--primary btn--sm" type="button" @click="newRunOpen = true">
                <Icon name="plus" :size="14" /> 新建授权运行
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
                    <StatusBadge :label="runStatusMeta(run).label" :tone="runStatusMeta(run).tone" />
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

      <div class="section-stack">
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
              <h2 class="panel__title">最新检测缺口</h2>
              <p class="panel__sub">仅展示漏检与告警噪声步骤。</p>
            </div>
            <RouterLink v-if="findings.length > 0" class="btn btn--quiet btn--sm" to="/findings">
              全部 {{ findings.length }} 条 <Icon name="arrowRight" :size="13" />
            </RouterLink>
          </div>
          <div class="panel__body">
            <div v-if="topGaps.length === 0" class="empty" style="padding: 18px 8px">
              <div class="empty__icon"><Icon name="shieldCheck" :size="20" /></div>
              <div class="empty__title">暂无检测缺口</div>
              <div class="empty__desc">当已完成步骤落入漏检或告警噪声分类时，会在这里汇总呈现。</div>
            </div>
            <div v-else class="gap-list">
              <RouterLink
                v-for="finding in topGaps"
                :key="`${finding.run_id}:${finding.step_id}`"
                class="gap-item"
                :to="{ path: `/runs/${encodeURIComponent(finding.run_id)}`, query: { step: finding.step_id } }"
              >
                <div class="gap-item__top">
                  <span class="gap-item__target">{{ finding.target }}</span>
                  <StatusBadge
                    :label="classificationMeta(finding.classification).label"
                    :tone="classificationMeta(finding.classification).tone"
                  />
                </div>
                <div class="gap-item__note">{{ finding.note_zh }}</div>
                <div class="small muted" style="margin-top: 5px">
                  {{ actionLabel(finding.action) }} · 警报 {{ finding.alert_ids ? finding.alert_ids.length : 0 }} 条
                </div>
              </RouterLink>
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
    </div>

    <NewRunModal :open="newRunOpen" @close="newRunOpen = false" @created="onCreated" />
  </main>
</template>
