<script setup>
import { computed } from 'vue'
import { percent } from '../format'

const props = defineProps({
  counts: { type: Object, default: () => ({ detected: 0, missed: 0, noisy: 0 }) },
  compact: { type: Boolean, default: false },
  showLegend: { type: Boolean, default: true }
})

const total = computed(() => {
  const data = props.counts || {}
  return Number(data.detected || 0) + Number(data.missed || 0) + Number(data.noisy || 0)
})

const items = computed(() => {
  const data = props.counts || {}
  const list = [
    { key: 'detected', label: '已检出', count: Number(data.detected || 0), note: '恰好 1 条关联警报' },
    { key: 'missed', label: '漏检', count: Number(data.missed || 0), note: '0 条关联警报 · 检测缺口' },
    { key: 'noisy', label: '告警噪声', count: Number(data.noisy || 0), note: '至少 2 条关联警报 · 噪声' }
  ]
  return list.map((item) => ({
    ...item,
    share: percent(item.count, total.value),
    width: total.value > 0 ? `${(item.count / total.value) * 100}%` : '0%'
  }))
})

const ariaLabel = computed(() => {
  const parts = items.value.map((item) => `${item.label} ${item.count} 条`)
  return `覆盖分类统计：${parts.join('，')}，合计 ${total.value} 条`
})
</script>

<template>
  <div class="cov">
    <div v-if="total === 0" class="cov-empty">
      {{ compact ? '暂无关联数据' : '暂无已关联的步骤，完成基线步骤并导入遥测后将在此展示覆盖分布。' }}
    </div>
    <template v-else>
      <div class="cov-bar" :class="{ 'cov-bar--compact': compact }" role="img" :aria-label="ariaLabel">
        <template v-for="item in items" :key="item.key">
          <span
            v-if="item.count > 0"
            class="cov-seg"
            :class="`cov-seg--${item.key}`"
            :style="{ width: item.width }"
            :title="`${item.label}：${item.count} 条（${item.share}%）`"
          ></span>
        </template>
      </div>
      <div v-if="showLegend && !compact" class="cov-legend">
        <div v-for="item in items" :key="item.key" class="cov-legend__item">
          <div class="cov-legend__head">
            <span class="cov-legend__swatch" :class="`dot-${item.key}`"></span>
            <span>{{ item.label }}</span>
          </div>
          <div class="cov-legend__value">
            {{ item.count }}
            <span class="cov-legend__pct">{{ item.share }}%</span>
          </div>
          <div class="cov-legend__note">{{ item.note }}</div>
        </div>
      </div>
    </template>
  </div>
</template>
