<script setup>
defineProps({
  label: { type: String, required: true },
  tone: { type: String, default: 'neutral' },
  pulse: { type: Boolean, default: false },
  icon: { type: String, default: '' }
})
</script>

<template>
  <span class="badge" :class="[`badge--${tone}`, { 'badge--pulse': pulse }]">
    <span v-if="!icon" class="badge__dot"></span>
    <Icon v-if="icon" :name="icon" :size="13" :stroke-width="2" />
    <span class="badge__label">{{ label }}</span>
    <span v-if="pulse" class="badge__pulse" aria-hidden="true"></span>
  </span>
</template>
