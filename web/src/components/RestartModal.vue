<script setup>
import { nextTick, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { api } from '../api'
import { store } from '../store'
import { formatUTC } from '../format'
import Icon from './Icon.vue'

const props = defineProps({
  open: { type: Boolean, default: false },
  run: { type: Object, default: null }
})

const emit = defineEmits(['close', 'done'])

const form = reactive({ window_start: '', window_end: '' })
const error = ref('')
const submitting = ref(false)

function toLocalInput(date) {
  const pad = (n) => String(n).padStart(2, '0')
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(date.getMinutes())}`
}

function toLocalInputFromUTC(value) {
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) {
    return ''
  }
  return toLocalInput(date)
}

// 原时间窗时长（毫秒），用于默认预填同等长度的新窗口
function originalDuration() {
  if (!props.run) {
    return 2 * 3600 * 1000
  }
  const start = new Date(props.run.window_start).getTime()
  const end = new Date(props.run.window_end).getTime()
  if (Number.isNaN(start) || Number.isNaN(end) || end <= start) {
    return 2 * 3600 * 1000
  }
  return Math.min(end - start, 24 * 3600 * 1000)
}

function resetForm() {
  const now = new Date()
  form.window_start = toLocalInput(now)
  form.window_end = toLocalInput(new Date(now.getTime() + originalDuration()))
  error.value = ''
  submitting.value = false
}

function useOriginalWindow() {
  if (!props.run) {
    return
  }
  form.window_start = toLocalInputFromUTC(props.run.window_start)
  form.window_end = toLocalInputFromUTC(props.run.window_end)
}

function applyPreset(hours) {
  const now = new Date()
  form.window_start = toLocalInput(now)
  form.window_end = toLocalInput(new Date(now.getTime() + hours * 3600 * 1000))
}

async function submit() {
  if (submitting.value) {
    return
  }
  error.value = ''
  const start = new Date(form.window_start)
  const end = new Date(form.window_end)
  if (!form.window_start || !form.window_end || Number.isNaN(start.getTime()) || Number.isNaN(end.getTime())) {
    error.value = '请选择授权时间窗的开始与结束时间。'
    return
  }
  if (end.getTime() <= start.getTime()) {
    error.value = '结束时间必须晚于开始时间。'
    return
  }
  submitting.value = true
  try {
    const data = await api.restartRun(props.run.run_id, {
      window_start: start.toISOString().replace(/\.\d{3}Z$/, 'Z'),
      window_end: end.toISOString().replace(/\.\d{3}Z$/, 'Z')
    })
    store.pushToast(data.message_zh || '已按原授权范围创建新运行', 'success')
    emit('done', data.run)
    emit('close')
  } catch (submitError) {
    error.value = submitError.message
  } finally {
    submitting.value = false
  }
}

function onKeydown(event) {
  if (event.key === 'Escape' && !submitting.value) {
    emit('close')
  }
}

watch(
  () => props.open,
  (open) => {
    if (open) {
      resetForm()
      window.addEventListener('keydown', onKeydown)
    } else {
      window.removeEventListener('keydown', onKeydown)
    }
  }
)

onBeforeUnmount(() => {
  window.removeEventListener('keydown', onKeydown)
})
</script>

<template>
  <Teleport to="body">
    <div v-if="open" class="modal-backdrop" @click.self="!submitting && emit('close')">
      <section class="modal" role="dialog" aria-modal="true" aria-labelledby="restart-run-title">
        <header class="modal__head">
          <div>
            <div class="modal__kicker">重新运行</div>
            <h2 id="restart-run-title" class="modal__title">按原授权范围创建新运行</h2>
            <p class="modal__sub">沿用原运行的授权编号、目标允许列表、所有权验证与步骤额度，只需确认新的授权时间窗。</p>
          </div>
          <button class="icon-btn" type="button" aria-label="关闭重新运行对话框" :disabled="submitting" @click="emit('close')">
            <Icon name="close" :size="18" />
          </button>
        </header>
        <form @submit.prevent="submit">
          <div class="modal__body">
            <div v-if="error" class="form-error" role="alert">
              <Icon name="alert" :size="16" />
              <span>{{ error }}</span>
            </div>
            <div class="kv" style="margin-bottom: 16px">
              <div class="kv__k">原运行</div>
              <div class="kv__v mono">{{ run ? run.run_id : '—' }}</div>
              <div class="kv__k">授权编号</div>
              <div class="kv__v mono">{{ run ? run.engagement_id : '—' }}</div>
              <div class="kv__k">允许目标</div>
              <div class="kv__v">{{ run && run.allowlist ? run.allowlist.join('、') : '—' }}</div>
              <div class="kv__k">原时间窗</div>
              <div class="kv__v">{{ run ? `${formatUTC(run.window_start)} 至 ${formatUTC(run.window_end)}` : '—' }}</div>
              <div class="kv__k">步骤额度</div>
              <div class="kv__v">{{ run ? `总上限 ${run.max_steps}，每分钟 ${run.max_steps_per_minute}` : '—' }}</div>
            </div>
            <div class="form-row--2">
              <div class="field">
                <label class="field__label" for="restart-window-start">新时间窗开始（本地时间）</label>
                <input
                  id="restart-window-start"
                  v-model="form.window_start"
                  class="input input--mono"
                  type="datetime-local"
                  :disabled="submitting"
                />
              </div>
              <div class="field">
                <label class="field__label" for="restart-window-end">新时间窗结束（本地时间）</label>
                <input
                  id="restart-window-end"
                  v-model="form.window_end"
                  class="input input--mono"
                  type="datetime-local"
                  :disabled="submitting"
                />
              </div>
            </div>
            <div class="quick-row">
              <span class="small muted">快捷设置：</span>
              <button class="quick-chip" type="button" :disabled="submitting" @click="applyPreset(1)">1 小时</button>
              <button class="quick-chip" type="button" :disabled="submitting" @click="applyPreset(2)">2 小时</button>
              <button class="quick-chip" type="button" :disabled="submitting" @click="applyPreset(8)">8 小时</button>
              <button class="quick-chip" type="button" :disabled="submitting" @click="useOriginalWindow">沿用原时间窗</button>
              <span class="small muted">沿用原时间窗仅在其仍然有效时可用。</span>
            </div>
          </div>
          <footer class="modal__foot">
            <span class="modal__foot-note">新运行会保留原运行的全部审计记录，互不覆盖。</span>
            <button class="btn btn--ghost" type="button" :disabled="submitting" @click="emit('close')">取消</button>
            <button class="btn btn--primary" type="submit" :disabled="submitting">
              <span v-if="submitting" class="spinner"></span>
              <Icon v-else name="refresh" :size="16" />
              {{ submitting ? '正在创建…' : '创建新运行' }}
            </button>
          </footer>
        </form>
      </section>
    </div>
  </Teleport>
</template>
