<script setup>
const paths = {
  dashboard: ['M4 4h6v6H4z', 'M14 4h6v6h-6z', 'M4 14h6v6H4z', 'M14 14h6v6h-6z'],
  runs: ['M4 6h16', 'M4 12h16', 'M4 18h10', 'M17 18h3'],
  target: ['M12 3v3', 'M12 18v3', 'M3 12h3', 'M18 12h3', 'M12 7a5 5 0 1 0 0 10a5 5 0 1 0 0-10', 'M12 11.5a.5.5 0 1 0 0 1a.5.5 0 1 0 0-1'],
  coverage: ['M4 20V10', 'M10 20V4', 'M16 20v-7', 'M2 20h20', 'M19 8l3-3', 'M22 5v4h-4'],
  shield: ['M12 3l7 3v6c0 4.5-3 7.5-7 9-4-1.5-7-4.5-7-9V6l7-3z'],
  shieldCheck: ['M12 3l7 3v6c0 4.5-3 7.5-7 9-4-1.5-7-4.5-7-9V6l7-3z', 'M8.5 12l2.4 2.4 4.6-4.8'],
  plus: ['M12 5v14', 'M5 12h14'],
  refresh: ['M20 12a8 8 0 0 1-14 5', 'M4 12a8 8 0 0 1 14-5', 'M18 3v4h-4', 'M6 21v-4h4'],
  close: ['M6 6l12 12', 'M18 6L6 18'],
  check: ['M5 12.5l4.5 4.5L19 7.5'],
  alert: ['M12 4l9 16H3L12 4z', 'M12 10v4', 'M12 17.5v.2'],
  flame: ['M12 3c1 3 5 4.5 4.2 9-.5 2.6-2.2 4.6-4.2 5.8-2-1.2-3.7-3.2-4.2-5.8C7 8.2 10 7.5 12 3z'],
  clock: ['M12 3a9 9 0 1 0 0 18a9 9 0 1 0 0-18', 'M12 7v5l3 2'],
  link: ['M10 14a4 4 0 0 0 5.7 0l3-3a4 4 0 0 0-5.7-5.7l-1.2 1.2', 'M14 10a4 4 0 0 0-5.7 0l-3 3a4 4 0 0 0 5.7 5.7l1.2-1.2'],
  arrowRight: ['M5 12h14', 'M13 6l6 6-6 6'],
  arrowLeft: ['M19 12H5', 'M11 6l-6 6 6 6'],
  radio: ['M12 10a2 2 0 1 0 0 4a2 2 0 1 0 0-4', 'M7.8 7.8a6 6 0 0 0 0 8.4', 'M16.2 16.2a6 6 0 0 0 0-8.4', 'M4.9 4.9a10 10 0 0 0 0 14.2', 'M19.1 19.1a10 10 0 0 0 0-14.2'],
  terminal: ['M4 5h16v14H4z', 'M8 9l3 3-3 3', 'M13 15h4'],
  menu: ['M4 7h16', 'M4 12h16', 'M4 17h16'],
  upload: ['M12 16V4', 'M7 9l5-5 5 5', 'M4 20h16'],
  stop: ['M7 5h10l2 2v10l-2 2H7l-2-2V7l2-2z', 'M9 9h6v6H9z'],
  branch: ['M6 4v16', 'M6 8h6a4 4 0 0 1 4 4v8', 'M13 17l3 3 3-3'],
  eye: ['M2 12s4-6 10-6 10 6 10 6-4 6-10 6S2 12 2 12z', 'M12 9a3 3 0 1 0 0 6a3 3 0 0 0 0-6'],
  play: ['M7 5l12 7-12 7V5z'],
  info: ['M12 3a9 9 0 1 0 0 18a9 9 0 1 0 0-18', 'M12 11v5', 'M12 8v.2'],
  xCircle: ['M12 3a9 9 0 1 0 0 18a9 9 0 1 0 0-18', 'M9 9l6 6', 'M15 9l-6 6'],
  pulse: ['M3 12h4l2-6 4 12 2-6h6'],
  search: ['M11 4a7 7 0 1 0 0 14a7 7 0 1 0 0-14', 'M16 16l4.5 4.5'],
  database: ['M4 6c0-1.7 3.6-3 8-3s8 1.3 8 3-3.6 3-8 3-8-1.3-8-3z', 'M4 6v6c0 1.7 3.6 3 8 3s8-1.3 8-3V6', 'M4 12v6c0 1.7 3.6 3 8 3s8-1.3 8-3v-6'],
  copy: ['M9 9h10v10H9z', 'M5 15V5h10'],
  external: ['M14 4h6v6', 'M20 4l-9 9', 'M18 14v5a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V7a1 1 0 0 1 1-1h5'],
  wifi: ['M5 12.5a10 10 0 0 1 14 0', 'M8.5 16a5 5 0 0 1 7 0', 'M12 19.5v.2'],
  tool: ['M14.7 6.3a4.5 4.5 0 0 0-6 6L3 18l3 3 5.7-5.7a4.5 4.5 0 0 0 6-6L14 13l-3-3 3.7-3.7z'],
  trash: ['M4 7h16', 'M9 7V5h6v2', 'M6 7l1 13h10l1-13', 'M10 11v5', 'M14 11v5'],
  download: ['M12 4v12', 'M7 11l5 5 5-5', 'M4 20h16']
}

defineProps({
  name: { type: String, required: true },
  size: { type: [Number, String], default: 18 },
  strokeWidth: { type: [Number, String], default: 1.7 }
})
</script>

<template>
  <svg
    class="icon"
    :width="size"
    :height="size"
    viewBox="0 0 24 24"
    fill="none"
    stroke="currentColor"
    :stroke-width="strokeWidth"
    stroke-linecap="round"
    stroke-linejoin="round"
    aria-hidden="true"
  >
    <path v-for="(d, index) in paths[name] || paths.info" :key="index" :d="d" />
  </svg>
</template>
