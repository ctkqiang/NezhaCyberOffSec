<script setup>
import { useId } from 'vue'

defineProps({
  size: { type: [Number, String], default: 46 }
})

const uid = useId()
const flameId = `flame-${uid}`
const ringId = `ring-${uid}`
const coreId = `core-${uid}`
</script>

<template>
  <svg
    :width="size"
    :height="size"
    viewBox="0 0 64 64"
    fill="none"
    role="img"
    aria-label="哪吒红队徽记"
  >
    <defs>
      <linearGradient :id="flameId" x1="20" y1="10" x2="44" y2="54" gradientUnits="userSpaceOnUse">
        <stop offset="0" stop-color="#ffb24d" />
        <stop offset="0.5" stop-color="#ff6a4d" />
        <stop offset="1" stop-color="#c9371e" />
      </linearGradient>
      <linearGradient :id="ringId" x1="6" y1="6" x2="58" y2="58" gradientUnits="userSpaceOnUse">
        <stop offset="0" stop-color="#f0d39c" />
        <stop offset="0.55" stop-color="#e2b25c" />
        <stop offset="1" stop-color="#b8321c" />
      </linearGradient>
      <radialGradient :id="coreId" cx="0.5" cy="0.45" r="0.6">
        <stop offset="0" stop-color="#fff3d6" />
        <stop offset="1" stop-color="#e2b25c" />
      </radialGradient>
    </defs>
    <circle
      cx="32"
      cy="32"
      r="28"
      stroke="currentColor"
      stroke-opacity="0.16"
      stroke-width="1.5"
    />
    <circle
      cx="32"
      cy="32"
      r="27"
      :stroke="`url(#${ringId})`"
      stroke-width="2.2"
      stroke-linecap="round"
      stroke-dasharray="128 42"
      transform="rotate(-48 32 32)"
    />
    <path
      d="M32 9C36.5 17 46 23 44.5 34C43.6 41.5 38.8 47 32 52.5C25.2 47 20.4 41.5 19.5 34C18 23 27.5 17 32 9Z"
      :fill="`url(#${flameId})`"
    />
    <path
      d="M32 25.5C34.8 30 38.2 32.4 37.5 38C37 42 34.8 45 32 47.6C29.2 45 27 42 26.5 38C25.8 32.4 29.2 30 32 25.5Z"
      fill="#17131d"
      fill-opacity="0.88"
    />
    <circle cx="32" cy="37.5" r="3.2" :fill="`url(#${coreId})`" />
    <path
      d="M13.5 43.5C18 47.6 24.4 50.4 32 50.4C39.6 50.4 46 47.6 50.5 43.5"
      stroke="#f0d39c"
      stroke-opacity="0.5"
      stroke-width="1.6"
      stroke-linecap="round"
    />
  </svg>
</template>
