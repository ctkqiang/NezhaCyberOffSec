<script setup>
import { nextTick, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { api } from '../api'
import { store } from '../store'
import Icon from './Icon.vue'

const props = defineProps({
  open: { type: Boolean, default: false }
})

const emit = defineEmits(['close', 'created'])

const form = reactive({
  engagement_id: '',
  targets: '',
  window_start: '',
  window_end: '',
  ownership_verified: false,
  max_steps: '',
  max_steps_per_minute: ''
})

const error = ref('')
const submitting = ref(false)
const engagementInput = ref(null)

// datetime-local 输入值（本地时间），提交时转换为 UTC RFC3339
function toLocalInput(date) {
  const pad = (n) => String(n).padStart(2, '0')
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(date.getMinutes())}`
}

function resetForm() {
  const now = new Date()
  form.engagement_id = ''
  form.targets = ''
  form.window_start = toLocalInput(now)
  form.window_end = toLocalInput(new Date(now.getTime() + 2 * 3600 * 1000))
  form.ownership_verified = false
  form.max_steps = ''
  form.max_steps_per_minute = ''
  error.value = ''
  submitting.value = false
}

function applyPreset(hours) {
  const now = new Date()
  form.window_start = toLocalInput(now)
  form.window_end = toLocalInput(new Date(now.getTime() + hours * 3600 * 1000))
}

// 时间窗解析：把 datetime-local 输入转换为 UTC RFC3339，校验顺序
function resolveWindow() {
  if (!form.window_start.trim() || !form.window_end.trim()) {
    throw new Error('请选择授权时间窗的开始与结束时间。')
  }
  const start = new Date(form.window_start.trim())
  const end = new Date(form.window_end.trim())
  if (Number.isNaN(start.getTime()) || Number.isNaN(end.getTime())) {
    throw new Error('授权时间窗格式无效，请重新选择。')
  }
  if (end.getTime() <= start.getTime()) {
    throw new Error('授权时间窗结束时间必须晚于开始时间。')
  }
  return { start: start.toISOString().replace(/\.\d{3}Z$/, 'Z'), end: end.toISOString().replace(/\.\d{3}Z$/, 'Z') }
}

function parseAllowlist() {
  return form.targets
    .split(/[\s,，;；]+/)
    .map((item) => item.trim())
    .filter(Boolean)
}

function parseQuota(value, fieldName) {
  const trimmed = String(value).trim()
  if (!trimmed) {
    return 0
  }
  if (!/^\d+$/.test(trimmed)) {
    throw new Error(`${fieldName}必须为非负整数`)
  }
  return Number(trimmed)
}

async function submit() {
  if (submitting.value) {
    return
  }
  error.value = ''
  if (!form.ownership_verified) {
    error.value = '创建授权运行前必须勾选确认已完成资产所有权与书面授权验证。'
    return
  }
  const engagementId = form.engagement_id.trim()
  if (!engagementId) {
    error.value = '请填写本次授权的编号。'
    return
  }
  const allowlist = parseAllowlist()
  if (allowlist.length === 0) {
    error.value = '请至少填写一个授权目标（域名、*.子域通配符或 CIDR）。'
    return
  }
  let windowStart = ''
  let windowEnd = ''
  try {
    const window = resolveWindow()
    windowStart = window.start
    windowEnd = window.end
  } catch (windowError) {
    error.value = windowError.message
    return
  }
  let maxSteps = 0
  let maxPerMinute = 0
  try {
    maxSteps = parseQuota(form.max_steps, '单次运行最大批准步骤数')
    maxPerMinute = parseQuota(form.max_steps_per_minute, '每分钟最大批准步骤数')
  } catch (parseError) {
    error.value = parseError.message
    return
  }
  submitting.value = true
  try {
    const data = await api.createRun({
      engagement_id: engagementId,
      allowlist,
      window_start: windowStart,
      window_end: windowEnd,
      ownership_verified: true,
      max_steps: maxSteps,
      max_steps_per_minute: maxPerMinute
    })
    store.pushToast(data.message || '授权运行已创建', 'success')
    await store.refreshRuns()
    emit('created', data.run)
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
      nextTick(() => {
        if (engagementInput.value) {
          engagementInput.value.focus()
        }
      })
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
      <section class="modal modal--wide" role="dialog" aria-modal="true" aria-labelledby="new-run-title">
        <header class="modal__head">
          <div>
            <div class="modal__kicker">授权运行</div>
            <h2 id="new-run-title" class="modal__title">新建授权运行</h2>
            <p class="modal__sub">限定目标、时间窗与步骤额度。规划子代理将只在本运行授权范围内提出检测提案。</p>
          </div>
          <button class="icon-btn" type="button" aria-label="关闭新建授权运行对话框" :disabled="submitting" @click="emit('close')">
            <Icon name="close" :size="18" />
          </button>
        </header>
        <form @submit.prevent="submit">
          <div class="modal__body">
            <div class="form-grid">
              <div v-if="error" class="form-error" role="alert">
                <Icon name="alert" :size="16" />
                <span>{{ error }}</span>
              </div>
              <div class="field">
                <label class="field__label" for="engagement-id">授权编号</label>
                <input
                  id="engagement-id"
                  ref="engagementInput"
                  v-model="form.engagement_id"
                  class="input"
                  type="text"
                  autocomplete="off"
                  placeholder="例如 ENG-2026-001"
                  :disabled="submitting"
                />
                <div class="field__hint">用于关联授权范围验证事件，建议填写书面授权工单号。</div>
              </div>
              <div class="field">
                <label class="field__label" for="allowlist">目标允许列表</label>
                <textarea
                  id="allowlist"
                  v-model="form.targets"
                  class="textarea textarea--mono"
                  rows="4"
                  spellcheck="false"
                  placeholder="example.com&#10;*.example.com&#10;203.0.113.0/24"
                  :disabled="submitting"
                ></textarea>
                <div class="field__hint">每行或逗号分隔。域名默认精确匹配；子域必须显式写为 *.example.com；IP 网段使用 CIDR 表示并按真实 IP 包含关系校验。</div>
              </div>
              <div class="form-row--2">
                <div class="field">
                  <label class="field__label" for="window-start">授权时间窗开始（本地时间）</label>
                  <input
                    id="window-start"
                    v-model="form.window_start"
                    class="input input--mono"
                    type="datetime-local"
                    :disabled="submitting"
                  />
                </div>
                <div class="field">
                  <label class="field__label" for="window-end">授权时间窗结束（本地时间）</label>
                  <input
                    id="window-end"
                    v-model="form.window_end"
                    class="input input--mono"
                    type="datetime-local"
                    :disabled="submitting"
                  />
                </div>
              </div>
              <div class="quick-row">
                <span class="small muted">从当前时间起快捷设置：</span>
                <button class="quick-chip" type="button" :disabled="submitting" @click="applyPreset(1)">1 小时</button>
                <button class="quick-chip" type="button" :disabled="submitting" @click="applyPreset(2)">2 小时</button>
                <button class="quick-chip" type="button" :disabled="submitting" @click="applyPreset(8)">8 小时</button>
                <button class="quick-chip" type="button" :disabled="submitting" @click="applyPreset(24)">24 小时</button>
                <span class="small muted">本地时间选择，提交时自动转换为 UTC；窗口为左闭右开区间。</span>
              </div>
              <div class="form-row--2">
                <div class="field">
                  <label class="field__label" for="max-steps">
                    单次运行最大批准步骤数
                    <span class="field__optional">留空使用配置默认值</span>
                  </label>
                  <input
                    id="max-steps"
                    v-model="form.max_steps"
                    class="input input--mono"
                    type="number"
                    min="1"
                    max="1000"
                    step="1"
                    placeholder="30"
                    :disabled="submitting"
                  />
                </div>
                <div class="field">
                  <label class="field__label" for="max-per-minute">
                    每分钟最大批准步骤数
                    <span class="field__optional">留空使用配置默认值</span>
                  </label>
                  <input
                    id="max-per-minute"
                    v-model="form.max_steps_per_minute"
                    class="input input--mono"
                    type="number"
                    min="1"
                    max="1000"
                    step="1"
                    placeholder="5"
                    :disabled="submitting"
                  />
                </div>
              </div>
              <label class="checkbox-row">
                <input v-model="form.ownership_verified" type="checkbox" :disabled="submitting" />
                <span class="checkbox-row__text">
                  <strong>我确认已取得目标资产所有权验证与书面授权。</strong>
                  本次运行只会在授权时间窗与允许列表内执行声明式基线验证；任何来源的步骤提案均须经过失效关闭策略闸门审批。超出范围的提案会被拒绝并留痕。
                </span>
              </label>
            </div>
          </div>
          <footer class="modal__foot">
            <span class="modal__foot-note">创建后规划子代理会自动生成 1 至 3 条检测提案。</span>
            <button class="btn btn--ghost" type="button" :disabled="submitting" @click="emit('close')">取消</button>
            <button class="btn btn--primary" type="submit" :disabled="submitting">
              <span v-if="submitting" class="spinner"></span>
              <Icon v-else name="plus" :size="16" />
              {{ submitting ? '正在创建…' : '创建授权运行' }}
            </button>
          </footer>
        </form>
      </section>
    </div>
  </Teleport>
</template>
