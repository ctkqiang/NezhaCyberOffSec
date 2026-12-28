<script setup>
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import BrandMark from './components/BrandMark.vue'
import Icon from './components/Icon.vue'
import { parsePayload } from './format'
import { store } from './store'

const route = useRoute()
const sidebarOpen = ref(false)
let eventSource = null
let clockTimer = null
let pollTimer = null
let statusThrottle = 0
let disposed = false

const pageKicker = computed(() => (route.meta && route.meta.kicker) || '指挥台')
const pageTitle = computed(() => (route.meta && route.meta.title) || '总览')

const gapCount = computed(() => {
  return store.runs.reduce((sum, run) => sum + Number(run.missed_steps || 0) + Number(run.noisy_steps || 0), 0)
})

const liveStateText = computed(() => {
  if (store.liveState === 'connected') {
    return '事件流已连接'
  }
  if (store.liveState === 'reconnecting') {
    return '事件流重连中'
  }
  return '正在连接事件流'
})

const serviceHealthy = computed(() => Boolean(store.status) && !store.statusError)

function connectEvents() {
  if (disposed) {
    return
  }
  if (eventSource) {
    eventSource.close()
  }
  eventSource = new EventSource('/api/v1/events')
  eventSource.addEventListener('ready', () => {
    store.liveState = 'connected'
  })
  eventSource.addEventListener('engine-event', (event) => {
    store.liveState = 'connected'
    try {
      const raw = JSON.parse(event.data)
      const payload = parsePayload(raw)
      store.recordEvent({ ...raw, payload })
      const now = Date.now()
      if (now - statusThrottle > 1500) {
        statusThrottle = now
        store.refreshStatus()
      }
    } catch {
      store.liveState = 'connected'
    }
  })
  eventSource.onerror = () => {
    if (!disposed) {
      store.liveState = 'reconnecting'
    }
  }
}

function closeEvents() {
  if (eventSource) {
    eventSource.close()
    eventSource = null
  }
}

onMounted(() => {
  store.refreshStatus()
  store.refreshRuns()
  connectEvents()
  clockTimer = window.setInterval(() => {
    store.clock = new Date().toISOString()
  }, 1000)
  pollTimer = window.setInterval(() => {
    if (document.visibilityState === 'visible') {
      store.refreshStatus()
      store.refreshRuns()
    }
  }, 12000)
  window.addEventListener('beforeunload', closeEvents)
})

onBeforeUnmount(() => {
  disposed = true
  closeEvents()
  window.clearInterval(clockTimer)
  window.clearInterval(pollTimer)
  window.removeEventListener('beforeunload', closeEvents)
})

watch(
  () => route.fullPath,
  () => {
    sidebarOpen.value = false
  }
)

function toastIcon(tone) {
  if (tone === 'danger') {
    return 'alert'
  }
  if (tone === 'success') {
    return 'check'
  }
  return 'info'
}
</script>

<template>
  <div class="app-shell">
    <aside class="sidebar" :class="{ 'sidebar--open': sidebarOpen }" aria-label="主导航">
      <div class="sidebar__glow"></div>
      <RouterLink class="brand" to="/" aria-label="返回指挥台总览">
        <BrandMark class="brand__mark" :size="46" />
        <div>
          <div class="brand__name">哪吒网络安全红队</div>
          <div class="brand__sub">授权红队指挥控制台</div>
        </div>
      </RouterLink>

      <nav class="nav">
        <div class="nav__section-title">指挥台</div>
        <RouterLink class="nav__item" to="/" active-class="nav__item--prefix" exact-active-class="router-link-active">
          <span class="nav__icon"><Icon name="dashboard" :size="18" /></span>
          <span class="nav__label">总览</span>
          <span v-if="store.runs.length" class="nav__count">{{ store.runs.length }}</span>
        </RouterLink>
        <RouterLink class="nav__item" to="/findings">
          <span class="nav__icon"><Icon name="target" :size="18" /></span>
          <span class="nav__label">发现</span>
          <span v-if="gapCount" class="nav__count">{{ gapCount }}</span>
        </RouterLink>
        <RouterLink class="nav__item" to="/coverage">
          <span class="nav__icon"><Icon name="coverage" :size="18" /></span>
          <span class="nav__label">覆盖统计</span>
        </RouterLink>
        <div class="nav__section-title" style="margin-top: 20px">安全控制</div>
        <RouterLink class="nav__item nav__item--danger" to="/control">
          <span class="nav__icon"><Icon name="shield" :size="18" /></span>
          <span class="nav__label">终止控制</span>
          <span v-if="store.status && store.status.kill_switch_active" class="nav__count" style="background: rgba(255, 91, 73, 0.22); color: #ffb3a7">已触发</span>
        </RouterLink>
      </nav>

      <div class="sidebar__foot">
        <div class="sidebar__foot-row">
          <span>核心引擎</span>
          <span class="sidebar__foot-strong" :style="serviceHealthy ? 'color: var(--jade-ink)' : 'color: var(--danger-ink)'">
            {{ serviceHealthy ? '运行正常' : '状态未知' }}
          </span>
        </div>
        <div class="sidebar__foot-row">
          <span>活跃运行</span>
          <span class="sidebar__foot-strong mono">{{ store.status ? (store.status.active_runs || 0) : '—' }}</span>
        </div>
        <div class="sidebar__foot-row">
          <span>引擎版本</span>
          <span class="sidebar__foot-strong mono">{{ store.status ? store.status.version : '—' }}</span>
        </div>
        <div class="sidebar__seal">
          仅限授权、限时安全验证。检测类工具按授权范围执行，利用类动作默认拒绝；全程留痕，失效关闭。
        </div>
      </div>
    </aside>

    <div v-if="sidebarOpen" class="sidebar-scrim" @click="sidebarOpen = false"></div>

    <div class="main">
      <header class="topbar">
        <button class="topbar__menu" type="button" aria-label="打开导航菜单" @click="sidebarOpen = true">
          <Icon name="menu" :size="20" />
        </button>
        <div class="topbar__title-group">
          <span class="topbar__kicker">{{ pageKicker }}</span>
          <span class="topbar__title">{{ pageTitle }}</span>
        </div>
        <div class="topbar__right">
          <span class="live-pill" :class="`live-pill--${store.liveState}`" :title="liveStateText">
            <span class="live-pill__dot"></span>
            <span>{{ liveStateText }}</span>
          </span>
          <RouterLink
            class="kill-pill"
            :class="{
              'kill-pill--armed': store.status && !store.status.kill_switch_active,
              'kill-pill--active': store.status && store.status.kill_switch_active
            }"
            to="/control"
            :title="store.status && store.status.kill_switch_active ? 'Kill switch 已触发，点击查看控制页' : 'Kill switch 待命，点击进入终止控制'"
          >
            <Icon :name="store.status && store.status.kill_switch_active ? 'alert' : 'shieldCheck'" :size="14" />
            <span>{{ store.status ? (store.status.kill_switch_active ? 'Kill switch 已触发' : 'Kill switch 待命') : 'Kill switch 同步中' }}</span>
          </RouterLink>
          <span class="topbar__clock">{{ store.clock.replace('T', ' ').slice(0, 19) }} UTC</span>
        </div>
      </header>

      <RouterView />
    </div>

    <div class="toast-stack" aria-live="polite">
      <div v-for="toast in store.toasts" :key="toast.id" class="toast" :class="`toast--${toast.tone}`">
        <span class="toast__icon"><Icon :name="toastIcon(toast.tone)" :size="16" /></span>
        <span>{{ toast.message }}</span>
        <button class="toast__close" type="button" aria-label="关闭提示" @click="store.removeToast(toast.id)">
          <Icon name="close" :size="14" />
        </button>
      </div>
    </div>
  </div>
</template>
