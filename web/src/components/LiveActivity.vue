<script setup>
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { actionLabel, formatClock } from '../format'
import Icon from './Icon.vue'

const props = defineProps({
  // 正在执行的步骤（store.executing 条目）或 null
  activity: { type: Object, default: null },
  // 正在进行的自动安装（store.provisioning 条目）或 null
  provisioning: { type: Object, default: null },
  // 最近一次执行摘要（无正在执行的步骤时展示），或 null
  recent: { type: Object, default: null },
  compact: { type: Boolean, default: false }
})

const outputRef = ref(null)
const now = ref(Date.now())
let timer = null

const elapsedText = computed(() => {
  if (!props.activity || !props.activity.started_at) {
    return ''
  }
  const started = new Date(props.activity.started_at).getTime()
  if (Number.isNaN(started)) {
    return ''
  }
  const seconds = Math.max(0, Math.floor((now.value - started) / 1000))
  const pad = (n) => String(n).padStart(2, '0')
  return `${pad(Math.floor(seconds / 60))}:${pad(seconds % 60)}`
})

const outputText = computed(() => {
  if (!props.activity) {
    return ''
  }
  return (props.activity.outputs || []).map((item) => item.chunk).join('')
})

function scrollToBottom() {
  if (outputRef.value) {
    outputRef.value.scrollTop = outputRef.value.scrollHeight
  }
}

watch(
  () => (props.activity ? props.activity.outputs && props.activity.outputs.length : 0),
  () => {
    scrollToBottom()
  }
)

onMounted(() => {
  timer = window.setInterval(() => {
    now.value = Date.now()
  }, 1000)
})

onBeforeUnmount(() => {
  window.clearInterval(timer)
})
</script>

<template>
  <section class="panel panel--viz live-panel" :class="{ 'live-panel--compact': compact }">
    <div class="panel__head">
      <div class="panel__title-wrap">
        <h2 class="panel__title">
          <span class="live-dot"></span>
          实时执行状态
        </h2>
        <p class="panel__sub">当前正在运行的工具、目标与实时输出。</p>
      </div>
      <span v-if="activity" class="badge badge--active live-badge">
        <span class="live-dot live-dot--badge"></span>
        {{ elapsedText }} · 执行中
      </span>
    </div>

    <div class="panel__body">
      <!-- 自动安装中 -->
      <div v-if="provisioning" class="live-provisioning" role="status">
        <span class="spinner"></span>
        <div class="live-provisioning__body">
          <div class="live-provisioning__title">
            正在自动安装工具 <span class="mono live-provisioning__tool">{{ provisioning.tool }}</span>
          </div>
          <div class="live-provisioning__sub">
            安装方式 <span class="mono">{{ provisioning.method }}</span>
            <span v-if="provisioning.pkg" class="mono">· {{ provisioning.pkg }}</span>
            · 安装完成后自动继续执行，任务结束后删除
          </div>
        </div>
      </div>

      <!-- 执行中 -->
      <div v-if="activity" class="live-run">
        <div class="live-run__meta">
          <span class="badge badge--gold">{{ activity.tool }}</span>
          <span class="live-run__capability">{{ actionLabel(activity.capability) }}</span>
          <span class="mono live-run__capcode">{{ activity.capability }}</span>
          <span class="live-run__target mono">{{ activity.target }}</span>
          <span v-if="activity.step_id" class="small muted mono">步骤 {{ activity.step_id }}</span>
        </div>
        <div class="live-run__argv mono">{{ (activity.argv || []).join(' ') }}</div>
        <div class="live-console mono" ref="outputRef">
          <div v-if="outputText" class="live-console__output">{{ outputText }}</div>
          <div v-else class="live-console__waiting">
            <span class="cursor"></span>等待工具输出…
          </div>
        </div>
      </div>

      <!-- 最近执行（无正在执行时保留可见性） -->
      <div v-else-if="recent" class="live-run">
        <div class="live-run__meta">
          <span class="badge badge--gold">{{ recent.tool }}</span>
          <span class="live-run__capability">{{ actionLabel(recent.capability) }}</span>
          <span class="live-run__target mono">{{ recent.target }}</span>
          <span class="badge" :class="recent.status === 'ok' ? 'badge--jade' : 'badge--danger'">
            {{ recent.status === 'ok' ? '执行成功' : (recent.status === 'unavailable' ? '不可用' : '执行失败') }}
          </span>
        </div>
        <div class="live-run__argv mono">{{ (recent.argv || []).join(' ') }}</div>
        <div v-if="recent.error_zh" class="live-run__error">{{ recent.error_zh }}</div>
        <div class="small muted">
          开始于 {{ formatClock(recent.started_at) }} UTC · 耗时 {{ recent.elapsed_ms }} ms
          <span v-if="recent.step_id">· 步骤 <span class="mono">{{ recent.step_id }}</span>（点击步骤卡片查看完整输出）</span>
        </div>
      </div>

      <!-- 空闲 -->
      <div v-else-if="!provisioning" class="empty live-empty">
        <div class="empty__icon"><Icon name="terminal" :size="22" /></div>
        <div class="empty__title">当前没有正在执行的步骤</div>
        <div class="empty__desc">
          步骤被批准后，这里会实时显示正在运行的工具、参数与输出；缺失工具自动安装时也会显示安装进度。
        </div>
      </div>
    </div>
  </section>
</template>
