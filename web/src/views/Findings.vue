<script setup>
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { api } from '../api'
import { store } from '../store'
import {
  actionLabel,
  classificationMeta,
  formatUTC,
  shortId
} from '../format'
import Icon from '../components/Icon.vue'
import StatusBadge from '../components/StatusBadge.vue'

const findings = ref([])
const loading = ref(true)
const error = ref('')
const refreshing = ref(false)
const classFilter = ref('all')
const runFilter = ref('')
let refreshTimer = null
let loadSequence = 0

const runs = computed(() => store.runs)
const sorted = computed(() => {
  const order = { missed: 0, noisy: 1 }
  return [...findings.value].sort((a, b) => {
    const classDelta = (order[a.classification] ?? 9) - (order[b.classification] ?? 9)
    if (classDelta !== 0) {
      return classDelta
    }
    if (a.run_id !== b.run_id) {
      return a.run_id < b.run_id ? -1 : 1
    }
    return a.step_id < b.step_id ? -1 : 1
  })
})

const runScoped = computed(() => {
  if (!runFilter.value) {
    return sorted.value
  }
  return sorted.value.filter((item) => item.run_id === runFilter.value)
})

const counts = computed(() => {
  const result = { all: runScoped.value.length, missed: 0, noisy: 0 }
  for (const item of runScoped.value) {
    if (item.classification === 'missed') {
      result.missed += 1
    } else if (item.classification === 'noisy') {
      result.noisy += 1
    }
  }
  return result
})

const filtered = computed(() => {
  if (classFilter.value === 'all') {
    return runScoped.value
  }
  return runScoped.value.filter((item) => item.classification === classFilter.value)
})

const runOptions = computed(() => {
  const known = new Set(runs.value.map((run) => run.run_id))
  for (const item of findings.value) {
    known.add(item.run_id)
  }
  return Array.from(known).sort()
})

const runMeta = computed(() => {
  const map = new Map()
  for (const run of runs.value) {
    map.set(run.run_id, run)
  }
  return map
})

async function load(silent = false) {
  const sequence = ++loadSequence
  if (!silent) {
    loading.value = true
  } else {
    refreshing.value = true
  }
  try {
    const data = await api.findings()
    if (sequence !== loadSequence) {
      return
    }
    findings.value = data.findings || []
    error.value = ''
  } catch (loadError) {
    if (sequence === loadSequence) {
      if (silent) {
        store.pushToast(loadError.message, 'danger')
      } else {
        error.value = loadError.message
      }
    }
  } finally {
    if (sequence === loadSequence) {
      loading.value = false
      refreshing.value = false
    }
  }
}

function scheduleRefresh() {
  window.clearTimeout(refreshTimer)
  refreshTimer = window.setTimeout(() => {
    load(true)
    store.refreshRuns()
  }, 320)
}

function runLabel(runId) {
  const meta = runMeta.value.get(runId)
  if (meta && meta.status === 'stopped') {
    return '已终止'
  }
  if (meta) {
    return '进行中'
  }
  return '未加载'
}

onMounted(() => {
  load()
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
    <div class="page-head">
      <div>
        <div class="page-head__kicker">检测缺口</div>
        <h1 class="page-head__title">漏检与告警噪声</h1>
        <p class="page-head__desc">
          这里只展示未被“恰好一条关联警报”覆盖的步骤：0 条警报为漏检（missed），2 条及以上为告警噪声（noisy）。
          已检出（detected）步骤不在此列，请前往遥测覆盖页查看完整统计。关联窗口为步骤完成时间起的闭区间。
        </p>
      </div>
      <div class="page-head__actions">
        <RouterLink class="btn btn--ghost btn--sm" to="/">
          <Icon name="arrowLeft" :size="14" /> 返回总览
        </RouterLink>
        <RouterLink class="btn btn--ghost btn--sm" to="/coverage">
          <Icon name="coverage" :size="14" /> 遥测覆盖
        </RouterLink>
      </div>
    </div>

    <div class="toolbar">
      <div class="toolbar__group">
        <div class="filter-tabs" role="tablist" aria-label="按分类筛选">
          <button
            class="filter-tab"
            :class="{ 'filter-tab--active': classFilter === 'all' }"
            type="button"
            role="tab"
            :aria-selected="classFilter === 'all'"
            @click="classFilter = 'all'"
          >
            全部缺口 <span class="filter-tab__count">{{ counts.all }}</span>
          </button>
          <button
            class="filter-tab"
            :class="{ 'filter-tab--active': classFilter === 'missed' }"
            type="button"
            role="tab"
            :aria-selected="classFilter === 'missed'"
            @click="classFilter = 'missed'"
          >
            <span class="count-chip__dot dot-missed"></span> 漏检 missed <span class="filter-tab__count">{{ counts.missed }}</span>
          </button>
          <button
            class="filter-tab"
            :class="{ 'filter-tab--active': classFilter === 'noisy' }"
            type="button"
            role="tab"
            :aria-selected="classFilter === 'noisy'"
            @click="classFilter = 'noisy'"
          >
            <span class="count-chip__dot dot-noisy"></span> 告警噪声 noisy <span class="filter-tab__count">{{ counts.noisy }}</span>
          </button>
        </div>
      </div>
      <div class="toolbar__group">
        <label class="sr-only" for="findings-run-filter">按运行筛选</label>
        <select id="findings-run-filter" v-model="runFilter" class="select" style="min-width: 220px">
          <option value="">全部运行</option>
          <option v-for="id in runOptions" :key="id" :value="id">
            {{ shortId(id, 22) }}（{{ runLabel(id) }}）
          </option>
        </select>
        <button class="btn btn--ghost btn--sm" type="button" :disabled="refreshing" @click="load(true)">
          <span v-if="refreshing" class="spinner"></span>
          <Icon v-else name="refresh" :size="14" />
          刷新
        </button>
      </div>
    </div>

    <div v-if="loading" class="findings-grid">
      <div v-for="index in 4" :key="index" class="skeleton" style="height: 188px"></div>
    </div>

    <section v-else-if="error" class="panel">
      <div class="empty">
        <div class="empty__icon"><Icon name="alert" :size="22" /></div>
        <div class="empty__title">无法加载检测缺口</div>
        <div class="empty__desc">{{ error }}</div>
        <div class="mt-4">
          <button class="btn btn--primary btn--sm" type="button" @click="load()">重新加载</button>
        </div>
      </div>
    </section>

    <section v-else-if="filtered.length === 0" class="panel">
      <div class="empty">
        <div class="empty__icon"><Icon name="shieldCheck" :size="22" /></div>
        <div class="empty__title">{{ counts.all === 0 ? '当前没有检测缺口' : '当前筛选条件下没有缺口' }}</div>
        <div class="empty__desc">
          {{
            counts.all === 0
              ? '完成步骤并导入遥测警报后，0 条关联警报（漏检）或 2 条及以上关联警报（告警噪声）的步骤会出现在这里。'
              : '可以切换分类标签或清空运行筛选以查看其他缺口。'
          }}
        </div>
        <div class="mt-4">
          <RouterLink class="btn btn--ghost btn--sm" to="/">
            返回总览并导入遥测
          </RouterLink>
        </div>
      </div>
    </section>

    <div v-else class="findings-grid">
      <article
        v-for="finding in filtered"
        :key="`${finding.run_id}:${finding.step_id}`"
        class="finding-card"
        :class="`finding-card--${finding.classification}`"
      >
        <div class="finding-card__head">
          <div class="finding-card__title">
            <StatusBadge
              :label="classificationMeta(finding.classification).label"
              :tone="classificationMeta(finding.classification).tone"
            />
            <span>{{ actionLabel(finding.action) }}</span>
            <span class="step-card__action-code">{{ finding.action }}</span>
          </div>
          <RouterLink class="inline-link mono small" :to="`/runs/${finding.run_id}?step=${finding.step_id}`">
            步骤 {{ shortId(finding.step_id, 16) }}
          </RouterLink>
        </div>

        <div class="finding-card__target">{{ finding.target }}</div>

        <div class="finding-card__note">
          <strong>{{ finding.note_zh || classificationMeta(finding.classification).label }}</strong>
          <div style="margin-top: 5px">
            <template v-if="finding.alert_ids && finding.alert_ids.length">
              关联警报（{{ finding.alert_ids.length }} 条）：
              <span
                v-for="alertId in finding.alert_ids"
                :key="alertId"
                class="chip"
                :class="finding.classification === 'noisy' ? 'chip--noisy' : 'chip--missed'"
                style="margin: 3px 4px 0 0"
              >{{ alertId }}</span>
            </template>
            <template v-else>
              无关联警报：步骤完成后的关联窗口内没有匹配到任何遥测警报。
            </template>
          </div>
        </div>

        <div v-if="finding.rationale" class="finding-card__rationale">
          <span class="muted">提案理由：</span>{{ finding.rationale }}
        </div>

        <div class="finding-card__foot">
          <div>
            <div>关联窗口（闭区间）：{{ formatUTC(finding.window && finding.window.start) }} 至 {{ formatUTC(finding.window && finding.window.end) }}</div>
            <div style="margin-top: 3px">
              运行 <RouterLink class="inline-link mono" :to="`/runs/${finding.run_id}`">{{ shortId(finding.run_id, 22) }}</RouterLink>
              · {{ runLabel(finding.run_id) }} · 关联于 {{ formatUTC(finding.correlated_at) }}
            </div>
          </div>
          <div class="finding-card__links">
            <RouterLink class="btn btn--ghost btn--sm" :to="`/runs/${finding.run_id}?step=${finding.step_id}`">
              <Icon name="eye" :size="13" /> 查看步骤
            </RouterLink>
          </div>
        </div>
      </article>
    </div>
  </main>
</template>
