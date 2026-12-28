<script setup>
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { api } from '../api'
import { store } from '../store'
import {
  actionLabel,
  collectScanFindings,
  formatUTC,
  shortId
} from '../format'
import Icon from '../components/Icon.vue'
import StatusBadge from '../components/StatusBadge.vue'

const router = useRouter()

const findings = ref([])
const gaps = ref([])
const loading = ref(true)
const error = ref('')
const runFilter = ref('all')
const kindFilter = ref('all')
const gapOpen = ref(false)
let refreshTimer = null
let loadSequence = 0

const runs = computed(() => store.runs)

// 真实扫描发现：聚合所有运行时间线里的执行结果
async function load(silent = false) {
  const sequence = ++loadSequence
  if (!silent) {
    loading.value = !findings.value.length
  }
  try {
    const [runsData, gapsData] = await Promise.all([
      api.listRuns(),
      api.findings()
    ])
    const allRuns = (runsData.runs || []).map((item) => item.run_id)
    const timelines = await Promise.all(
      allRuns.map((runId) => api.timeline(runId).catch(() => null))
    )
    if (sequence !== loadSequence) {
      return
    }
    const collected = []
    timelines.forEach((timeline, index) => {
      if (!timeline || !timeline.events) {
        return
      }
      for (const item of collectScanFindings(timeline.events)) {
        collected.push({ ...item, run_id: allRuns[index] })
      }
    })
    findings.value = collected
    gaps.value = gapsData.findings || []
    error.value = ''
  } catch (loadError) {
    if (sequence === loadSequence) {
      error.value = loadError.message
    }
  } finally {
    if (sequence === loadSequence) {
      loading.value = false
    }
  }
}

const warnCount = computed(() => findings.value.filter((item) => item.kind === 'warn').length)
const okCount = computed(() => findings.value.filter((item) => item.kind === 'ok').length)
const infoCount = computed(() => findings.value.filter((item) => item.kind === 'info').length)

const filtered = computed(() => {
  return findings.value.filter((item) => {
    if (runFilter.value !== 'all' && item.run_id !== runFilter.value) {
      return false
    }
    if (kindFilter.value !== 'all' && item.kind !== kindFilter.value) {
      return false
    }
    return true
  })
})

const runMeta = computed(() => {
  const map = new Map()
  for (const run of runs.value) {
    map.set(run.run_id, run)
  }
  return map
})

function openFinding(item) {
  router.push({
    path: `/runs/${encodeURIComponent(item.run_id)}`,
    query: { step: item.step_id }
  })
}

function kindTag(kind) {
  if (kind === 'warn') {
    return { label: '风险', tone: 'danger' }
  }
  if (kind === 'ok') {
    return { label: '发现', tone: 'done' }
  }
  return { label: '结论', tone: 'neutral' }
}

function scheduleRefresh() {
  window.clearTimeout(refreshTimer)
  refreshTimer = window.setTimeout(() => load(true), 400)
}

watch(
  () => store.eventTick,
  () => {
    scheduleRefresh()
  }
)

onMounted(() => {
  load()
})

onBeforeUnmount(() => {
  window.clearTimeout(refreshTimer)
})
</script>

<template>
  <main class="page">
    <div class="action-bar">
      <div class="action-bar__intro">
        <h1 class="action-bar__title">发现</h1>
        <p class="action-bar__sub">所有授权运行的真实扫描结论汇总：风险（红）与发现（绿）来自工具输出解析，点击任意一条直达对应步骤。</p>
      </div>
      <div class="action-bar__side">
        <span class="action-bar__stat">风险 <strong class="danger-text">{{ warnCount }}</strong> · 发现 <strong>{{ okCount }}</strong> · 结论 <strong>{{ infoCount }}</strong></span>
      </div>
    </div>

    <div v-if="error" class="form-error" role="alert" style="margin-bottom: 16px">
      <Icon name="alert" :size="16" />
      <span>{{ error }}</span>
    </div>

    <div class="filter-row" style="margin-bottom: 16px">
      <div class="filter-tabs" role="tablist" aria-label="按严重程度筛选">
        <button class="filter-tab" :class="{ 'filter-tab--active': kindFilter === 'all' }" type="button" @click="kindFilter = 'all'">全部 {{ findings.length }}</button>
        <button class="filter-tab" :class="{ 'filter-tab--active': kindFilter === 'warn' }" type="button" @click="kindFilter = 'warn'">风险 {{ warnCount }}</button>
        <button class="filter-tab" :class="{ 'filter-tab--active': kindFilter === 'ok' }" type="button" @click="kindFilter = 'ok'">发现 {{ okCount }}</button>
        <button class="filter-tab" :class="{ 'filter-tab--active': kindFilter === 'info' }" type="button" @click="kindFilter = 'info'">结论 {{ infoCount }}</button>
      </div>
      <select v-model="runFilter" class="input input--mono" style="width: auto; min-width: 200px" aria-label="按运行筛选">
        <option value="all">全部运行</option>
        <option v-for="run in runs" :key="run.run_id" :value="run.run_id">{{ run.engagement_id }} · {{ shortId(run.run_id, 14) }}</option>
      </select>
    </div>

    <div v-if="loading" class="section-stack">
      <div class="skeleton" style="height: 72px"></div>
      <div class="skeleton" style="height: 72px"></div>
      <div class="skeleton" style="height: 72px"></div>
    </div>

    <div v-else-if="filtered.length === 0" class="panel">
      <div class="empty">
        <div class="empty__icon"><Icon name="shieldCheck" :size="22" /></div>
        <div class="empty__title">{{ findings.length === 0 ? '还没有扫描发现' : '当前筛选条件下没有发现' }}</div>
        <div class="empty__desc">
          {{ findings.length === 0 ? '创建授权运行并完成扫描后，这里会汇总所有风险与发现（如开放端口、SQL 注入点、CVE 命中）。' : '切换筛选条件，或查看全部发现。' }}
        </div>
      </div>
    </div>

    <div v-else class="finding-list">
      <button
        v-for="(item, index) in filtered"
        :key="`${item.run_id}-${item.step_id}-${index}`"
        class="finding-card"
        type="button"
        @click="openFinding(item)"
      >
        <div class="finding-card__tag" :class="`finding-card__tag--${item.kind}`">{{ kindTag(item.kind).label }}</div>
        <div class="finding-card__body">
          <div class="finding-card__text">{{ item.text }}</div>
          <div class="finding-card__meta">
            <span class="mono finding-card__target">{{ item.target }}</span>
            <span>{{ actionLabel(item.action) }}</span>
            <span v-if="item.tool" class="mono">{{ item.tool }}</span>
            <span class="small muted">运行 {{ shortId(item.run_id, 14) }} · {{ formatUTC(item.at) }}</span>
          </div>
        </div>
        <Icon name="arrowRight" :size="15" class="finding-card__arrow" />
      </button>
    </div>

    <details class="section-details" style="margin-top: 22px" :open="gapOpen" @toggle="gapOpen = $event.target.open">
      <summary>
        <Icon name="target" :size="15" />
        检测覆盖缺口
        <span class="section-details__hint">漏检与告警噪声（遥测关联分析，与扫描发现互补）</span>
      </summary>
      <div class="panel panel--viz" style="margin-top: 14px">
        <div class="panel__body">
          <div v-if="gaps.length === 0" class="empty" style="padding: 14px 6px">
            <div class="empty__desc">暂无检测覆盖缺口。</div>
          </div>
          <div v-else class="gap-list">
            <div v-for="gap in gaps" :key="`${gap.run_id}:${gap.step_id}`" class="gap-item" style="cursor: pointer" @click="router.push({ path: `/runs/${encodeURIComponent(gap.run_id)}`, query: { step: gap.step_id } })">
              <div class="gap-item__top">
                <span class="gap-item__target">{{ gap.target }}</span>
                <StatusBadge :label="gap.classification === 'missed' ? '漏检' : '告警噪声'" :tone="gap.classification === 'missed' ? 'missed' : 'noisy'" />
              </div>
              <div class="gap-item__note">{{ gap.note_zh }}</div>
            </div>
          </div>
        </div>
      </div>
    </details>
  </main>
</template>
