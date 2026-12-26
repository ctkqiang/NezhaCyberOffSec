<script setup>
import { computed } from 'vue'
import { percent } from '../format'

const props = defineProps({
  used: { type: Number, default: 0 },
  max: { type: Number, default: 0 },
  label: { type: String, default: '步骤额度' },
  big: { type: Boolean, default: false },
  hideLabel: { type: Boolean, default: false }
})

const ratio = computed(() => {
  if (!props.max || props.max <= 0) {
    return 100
  }
  return Math.min(100, Math.round((props.used / props.max) * 100))
})

const fillClass = computed(() => {
  if (!props.max || props.used >= props.max) {
    return 'quota__fill--danger'
  }
  if (ratio.value >= 80) {
    return 'quota__fill--danger'
  }
  return ''
})

const shareText = computed(() => percent(props.used, props.max))
</script>

<template>
  <div class="quota" :class="{ 'quota-big': big }">
    <div v-if="!hideLabel" class="quota__top">
      <span>{{ label }}</span>
      <span class="quota__value">{{ used }} / {{ max || '—' }}（{{ shareText }}%）</span>
    </div>
    <div
      class="quota__track"
      role="progressbar"
      :aria-label="label"
      :aria-valuenow="used"
      :aria-valuemin="0"
      :aria-valuemax="max"
    >
      <div class="quota__fill" :class="fillClass" :style="{ width: `${ratio}%` }"></div>
    </div>
  </div>
</template>
