<script setup>
import { computed, nextTick, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { api } from '../api'
import { store } from '../store'
import { actionLabel, shortId, stepStatusMeta } from '../format'
import Icon from './Icon.vue'

const props = defineProps({
  open: { type: Boolean, default: false },
  run: { type: Object, default: null },
  steps: { type: Array, default: () => [] }
})

const emit = defineEmits(['close', 'done'])

const form = reactive({
  alert_id: '',
  step_id: '',
  observed_at: '',
  source: '',
  rule: '',
  message: ''
})

const error = ref('')
const submitting = ref(false)
const alertInput = ref(null)

const selectedStep = computed(() => props.steps.find((step) => step.step_id === form.step_id) || null)

function toIso(date) {
  return date.toISOString().replace(/\.\d{3}Z$/, 'Z')
}

function setNow() {
  form.observed_at = toIso(new Date())
}

function setAfterStep(seconds) {
  if (!selectedStep.value || !selectedStep.value.completed_at) {
    return
  }
  const base = new Date(selectedStep.value.completed_at)
  if (Number.isNaN(base.getTime())) {
    return
  }
  form.observed_at = toIso(new Date(base.getTime() + seconds * 1000))
}

function reset() {
  form.alert_id = ''
  form.step_id = ''
  form.observed_at = toIso(new Date())
  form.source = ''
  form.rule = ''
  form.message = ''
  error.value = ''
  submitting.value = false
}

async function submit() {
  if (submitting.value) {
    return
  }
  error.value = ''
  if (!form.alert_id.trim()) {
    error.value = '请填写警报 ID。'
    return
  }
  if (!form.observed_at.trim()) {
    error.value = '请填写观测时间。'
    return
  }
  if (!form.source.trim() || !form.rule.trim()) {
    error.value = '请填写警报来源与触发规则。'
    return
  }
  submitting.value = true
  try {
    const data = await api.importTelemetry({
      run_id: props.run ? props.run.run_id : '',
      alert_id: form.alert_id.trim(),
      step_id: form.step_id,
      observed_at: form.observed_at.trim(),
      source: form.source.trim(),
      rule: form.rule.trim(),
      message: form.message.trim()
    })
    store.pushToast(data.message || '遥测警报已导入', 'success')
    await store.refreshRuns()
    emit('done', data)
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
      reset()
      window.addEventListener('keydown', onKeydown)
      nextTick(() => {
        if (alertInput.value) {
          alertInput.value.focus()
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
      <section class="modal modal--wide" role="dialog" aria-modal="true" aria-labelledby="telemetry-title">
        <header class="modal__head">
          <div>
            <div class="modal__kicker">遥测回灌</div>
            <h2 id="telemetry-title" class="modal__title">导入遥测警报</h2>
            <p class="modal__sub">导入运行 <span class="mono">{{ run ? run.run_id : '' }}</span> 的检测侧观测记录，用于计算检出、漏检与噪声分类。</p>
          </div>
          <button class="icon-btn" type="button" aria-label="关闭导入遥测对话框" :disabled="submitting" @click="emit('close')">
            <Icon name="close" :size="18" />
          </button>
        </header>
        <div class="modal__body">
          <div class="form-grid">
            <div v-if="error" class="form-error" role="alert">
              <Icon name="alert" :size="16" />
              <span>{{ error }}</span>
            </div>
            <div class="banner banner--info">
              <Icon class="banner__icon" name="info" :size="16" />
              <div>
                对每个已完成步骤，在闭区间 [完成时间, 完成时间 + 关联窗口] 内按 <span class="mono">step_id</span> 匹配警报：0 条为漏检、
                恰好 1 条为已检出、至少 2 条为告警噪声。<span class="mono">step_id</span> 留空的警报作为背景警报，不参与步骤分类。
              </div>
            </div>
            <div class="form-row--2">
              <div class="field">
                <label class="field__label" for="alert-id">警报 ID</label>
                <input
                  id="alert-id"
                  ref="alertInput"
                  v-model="form.alert_id"
                  class="input input--mono"
                  type="text"
                  autocomplete="off"
                  placeholder="例如 alert-2026-001"
                  :disabled="submitting"
                />
                <div class="field__hint">全局唯一，重复导入同一 ID 将被幂等忽略。</div>
              </div>
              <div class="field">
                <label class="field__label" for="alert-step">关联步骤</label>
                <select id="alert-step" v-model="form.step_id" class="select" :disabled="submitting">
                  <option value="">不关联步骤（背景警报）</option>
                  <option v-for="step in steps" :key="step.step_id" :value="step.step_id">
                    {{ shortId(step.step_id, 16) }} · {{ actionLabel(step.action) }} · {{ step.target }}（{{ stepStatusMeta(step.status).label }}）
                  </option>
                </select>
                <div class="field__hint">仅当步骤已完成且观测时间落在关联窗口内时才计入分类。</div>
              </div>
            </div>
            <div class="field">
              <label class="field__label" for="observed-at">
                观测时间
                <span class="field__optional">RFC3339 UTC</span>
              </label>
              <input
                id="observed-at"
                v-model="form.observed_at"
                class="input input--mono"
                type="text"
                autocomplete="off"
                placeholder="2026-12-26T10:05:30Z"
                :disabled="submitting"
              />
              <div class="quick-row">
                <button class="quick-chip" type="button" :disabled="submitting" @click="setNow">填入当前 UTC 时间</button>
                <button
                  class="quick-chip"
                  type="button"
                  :disabled="submitting || !selectedStep || !selectedStep.completed_at"
                  @click="setAfterStep(30)"
                >
                  设为所选步骤完成后 30 秒
                </button>
                <span v-if="selectedStep && selectedStep.completed_at" class="small muted">
                  步骤完成于 {{ selectedStep.completed_at }}
                </span>
              </div>
            </div>
            <div class="form-row--2">
              <div class="field">
                <label class="field__label" for="alert-source">警报来源</label>
                <input
                  id="alert-source"
                  v-model="form.source"
                  class="input"
                  type="text"
                  autocomplete="off"
                  placeholder="例如 WAF、IDS、SIEM"
                  :disabled="submitting"
                />
              </div>
              <div class="field">
                <label class="field__label" for="alert-rule">触发规则</label>
                <input
                  id="alert-rule"
                  v-model="form.rule"
                  class="input"
                  type="text"
                  autocomplete="off"
                  placeholder="例如基线探测命中规则"
                  :disabled="submitting"
                />
              </div>
            </div>
            <div class="field">
              <label class="field__label" for="alert-message">
                警报描述
                <span class="field__optional">选填，最多 1000 字符</span>
              </label>
              <textarea
                id="alert-message"
                v-model="form.message"
                class="textarea"
                rows="2"
                maxlength="1000"
                placeholder="简述检测侧观测到的现象，仅用于留痕与关联，不会发送给规划子代理。"
                :disabled="submitting"
              ></textarea>
            </div>
          </div>
        </div>
        <footer class="modal__foot">
          <button class="btn btn--ghost" type="button" :disabled="submitting" @click="emit('close')">取消</button>
          <button class="btn btn--primary" type="button" :disabled="submitting" @click="submit">
            <span v-if="submitting" class="spinner"></span>
            <Icon v-else name="upload" :size="16" />
            {{ submitting ? '正在导入…' : '导入遥测警报' }}
          </button>
        </footer>
      </section>
    </div>
  </Teleport>
</template>
