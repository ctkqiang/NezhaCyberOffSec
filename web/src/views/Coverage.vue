<script setup>
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { api } from '../api'
import { store } from '../store'
import { formatUTC, percent, shortId } from '../format'
import CoverageBar from '../components/CoverageBar.vue'
import Icon from '../components/Icon.vue'

const coverage = ref(null)
const loading = ref(true)
const error = ref('')
const refreshing = ref(false)
const runFilter = ref('')
let refreshTimer = null
let loadSequence = 0

const overall = computed(() => {
  if (coverage.value && coverage.value.overall) {
    return coverage.value.overall
  }
  return { detected: 0, missed: 0, noisy: 0, total: 0, background_alerts: 0 }
})

const rows = computed(() => (coverage.value && coverage.value.runs) || [])

const runOptions = computed(() => {
  const known = new Set(rows.value.map((row) => row.run_id))
  for (const run of store.runs) {
    known.add(run.run_id)
  }
  return Array.from(known).sort()
})

const scopedRow = computed(() => rows.value.find((row) => row.run_id === runFilter.value) || null)

const scoped = computed(() => {
  if (!runFilter.value) {
    return overall.value
  }
  if (scopedRow.value) {
    return scopedRow.value
  }
  return { detected: 0, missed: 0, noisy: 0, total: 0, background_alerts: 0 }
})

const scopedLabel = computed(() => (runFilter.value ? `运行 ${shortId(runFilter.value, 20)}` : '全部运行'))

const scopedCounts = computed(() => ({
  detected: scoped.value.detected || 0,
  missed: scoped.value.missed || 0,
  noisy: scoped.value.noisy || 0
}))

const detectionRate = computed(() => `${percent(scoped.value.detected || 0, scoped.value.total || 0)}%`)

async function load(silent = false) {
  const sequence = ++loadSequence
  if (!silent) {
    loading.value = true
  } else {
    refreshing.value = true
  }
  try {
    const data = await api.coverage()
    if (sequence !== loadSequence) {
      return
    }
    coverage.value = data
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

function rateText(counts) {
  return `${percent(counts.detected || 0, counts.total || 0)}%`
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
        <div class="page-head__kicker">遥测覆盖</div>
        <h1 class="page-head__title">检测覆盖与关联质量</h1>
        <p class="page-head__desc">
          每个已完成步骤按“完成时刻到完成时刻加关联窗口”的闭区间匹配遥测警报：恰好 1 条为已检出，0 条为漏检，2 条及以上为告警噪声。
          步骤的最新分类计入统计；未绑定步骤的背景警报单独计数，不进入三类分类。
        </p>
      </div>
      <div class="page-head__actions">
        <RouterLink class="btn btn--ghost btn--sm" to="/findings">
          <Icon name="target" :size="14" /> 查看检测缺口
        </RouterLink>
        <button class="btn btn--ghost btn--sm" type="button" :disabled="refreshing" @click="load(true)">
          <span v-if="refreshing" class="spinner"></span>
          <Icon v-else name="refresh" :size="14" />
          刷新
        </button>
      </div>
    </div>

    <div v-if="loading" class="section-stack">
      <div class="skeleton" style="height: 290px"></div>
      <div class="skeleton" style="height: 220px"></div>
    </div>

    <section v-else-if="error" class="panel">
      <div class="empty">
        <div class="empty__icon"><Icon name="alert" :size="22" /></div>
        <div class="empty__title">无法加载遥测覆盖</div>
        <div class="empty__desc">{{ error }}</div>
        <div class="mt-4">
          <button class="btn btn--primary btn--sm" type="button" @click="load()">重新加载</button>
        </div>
      </div>
    </section>

    <template v-else>
      <section class="panel panel--viz" style="margin-bottom: 18px">
        <div class="panel__head">
          <div class="panel__title-wrap">
            <h2 class="panel__title">覆盖分布 · {{ scopedLabel }}</h2>
            <p class="panel__sub">色块长度表示各分类在已关联步骤中的占比；图例同时标注计数。</p>
          </div>
          <div class="toolbar__group">
            <label class="sr-only" for="coverage-run-filter">按运行查看覆盖</label>
            <select id="coverage-run-filter" v-model="runFilter" class="select" style="min-width: 230px">
              <option value="">全部运行</option>
              <option v-for="id in runOptions" :key="id" :value="id">{{ shortId(id, 24) }}</option>
            </select>
          </div>
        </div>
        <div class="panel__body">
          <CoverageBar :counts="scopedCounts" />
          <div class="grid grid--stats" style="margin-top: 18px">
            <div class="stat-card stat-card--detected">
              <div class="stat-card__top">
                <span class="stat-card__label">已检出 detected</span>
                <span class="stat-card__icon"><Icon name="shieldCheck" :size="17" /></span>
              </div>
              <div class="stat-card__value-row">
                <span class="stat-card__value">{{ scoped.detected || 0 }}</span>
                <span class="stat-card__unit">步</span>
              </div>
              <div class="stat-card__hint">恰好 1 条关联警报</div>
            </div>
            <div class="stat-card stat-card--missed">
              <div class="stat-card__top">
                <span class="stat-card__label">漏检 missed</span>
                <span class="stat-card__icon"><Icon name="target" :size="17" /></span>
              </div>
              <div class="stat-card__value-row">
                <span class="stat-card__value">{{ scoped.missed || 0 }}</span>
                <span class="stat-card__unit">步</span>
              </div>
              <div class="stat-card__hint">0 条关联警报 · 检测缺口</div>
            </div>
            <div class="stat-card stat-card--noisy">
              <div class="stat-card__top">
                <span class="stat-card__label">告警噪声 noisy</span>
                <span class="stat-card__icon"><Icon name="alert" :size="17" /></span>
              </div>
              <div class="stat-card__value-row">
                <span class="stat-card__value">{{ scoped.noisy || 0 }}</span>
                <span class="stat-card__unit">步</span>
              </div>
              <div class="stat-card__hint">2 条及以上关联警报</div>
            </div>
            <div class="stat-card stat-card--active">
              <div class="stat-card__top">
                <span class="stat-card__label">已关联步骤总数</span>
                <span class="stat-card__icon"><Icon name="pulse" :size="17" /></span>
              </div>
              <div class="stat-card__value-row">
                <span class="stat-card__value">{{ scoped.total || 0 }}</span>
                <span class="stat-card__unit">步</span>
              </div>
              <div class="stat-card__hint">检出率 {{ detectionRate }} · 背景警报 {{ scoped.background_alerts || 0 }} 条</div>
            </div>
          </div>
          <div class="legend-note" style="margin-top: 16px; justify-content: space-between">
            <div class="legend-note__group">
              <span class="legend-note__item">
                <span class="legend-note__dot" style="background: var(--cls-detected)"></span> 已检出：恰好 1 条关联警报
              </span>
              <span class="legend-note__item">
                <span class="legend-note__dot" style="background: var(--cls-missed)"></span> 漏检：0 条关联警报
              </span>
              <span class="legend-note__item">
                <span class="legend-note__dot" style="background: var(--cls-noisy)"></span> 告警噪声：2 条及以上关联警报
              </span>
            </div>
            <div class="legend-note__item">
              <Icon name="info" :size="13" /> 统计口径：每个步骤以最新一次关联分类为准
            </div>
          </div>
        </div>
      </section>

      <section class="panel panel--viz">
        <div class="panel__head">
          <div class="panel__title-wrap">
            <h2 class="panel__title">各运行覆盖明细</h2>
            <p class="panel__sub">表格提供与覆盖条一致的可读数值，便于逐运行核对与审计。</p>
          </div>
          <span class="badge badge--gold"><Icon name="database" :size="12" /> {{ rows.length }} 个运行有遥测关联记录</span>
        </div>
        <div v-if="rows.length === 0" class="panel__body">
          <div class="empty">
            <div class="empty__icon"><Icon name="coverage" :size="22" /></div>
            <div class="empty__title">暂无遥测关联记录</div>
            <div class="empty__desc">当步骤完成并导入遥测警报后，关联器会生成 detected、missed 或 noisy 分类并显示在这里。</div>
            <div class="mt-4">
              <RouterLink class="btn btn--ghost btn--sm" to="/">前往运行总览</RouterLink>
            </div>
          </div>
        </div>
        <div v-else class="table-wrap">
          <table class="data-table">
            <thead>
              <tr>
                <th>运行</th>
                <th>覆盖分布</th>
                <th>已检出</th>
                <th>漏检</th>
                <th>告警噪声</th>
                <th>已关联步骤</th>
                <th>背景警报</th>
                <th>检出率</th>
                <th>操作</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="row in rows" :key="row.run_id" :class="{ 'row-selected': runFilter === row.run_id }">
                <td>
                  <RouterLink class="table-primary__id mono" :to="`/runs/${row.run_id}`">{{ shortId(row.run_id, 20) }}</RouterLink>
                </td>
                <td style="min-width: 190px">
                  <CoverageBar
                    :counts="{ detected: row.detected, missed: row.missed, noisy: row.noisy }"
                    compact
                    :show-legend="false"
                  />
                </td>
                <td><span class="count-chip"><span class="count-chip__dot dot-detected"></span><span class="count-chip__num">{{ row.detected }}</span></span></td>
                <td><span class="count-chip"><span class="count-chip__dot dot-missed"></span><span class="count-chip__num">{{ row.missed }}</span></span></td>
                <td><span class="count-chip"><span class="count-chip__dot dot-noisy"></span><span class="count-chip__num">{{ row.noisy }}</span></span></td>
                <td class="mono">{{ row.total }}</td>
                <td class="mono">{{ row.background_alerts }}</td>
                <td class="mono">{{ rateText(row) }}</td>
                <td>
                  <RouterLink class="btn btn--ghost btn--sm" :to="`/runs/${row.run_id}`">
                    <Icon name="eye" :size="13" /> 查看运行
                  </RouterLink>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <div class="panel__foot">
          <div class="legend-note">
            <span class="legend-note__item"><Icon name="clock" :size="13" /> 关联窗口为闭区间 [completed_at, completed_at + window]</span>
            <span class="legend-note__item"><Icon name="info" :size="13" /> 即使覆盖为 0，指定运行视图仍可单独查询</span>
          </div>
        </div>
      </section>
    </template>
  </main>
</template>
