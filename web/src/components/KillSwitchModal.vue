<script setup>
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { api } from '../api'
import { store } from '../store'
import Icon from './Icon.vue'

const props = defineProps({
  open: { type: Boolean, default: false },
  mode: { type: String, default: 'global' },
  run: { type: Object, default: null }
})

const emit = defineEmits(['close', 'done'])

const confirmed = ref(false)
const submitting = ref(false)
const error = ref('')

const isGlobal = computed(() => props.mode === 'global')
const targetRunId = computed(() => (props.run && props.run.run_id) || '')

function reset() {
  confirmed.value = false
  submitting.value = false
  error.value = ''
  if (isGlobal.value) {
    confirmed.value = false
  }
}

async function submit() {
  if (!confirmed.value || submitting.value) {
    return
  }
  error.value = ''
  submitting.value = true
  try {
    const data = await api.killSwitch({
      run_id: isGlobal.value ? '' : targetRunId.value,
      confirmed: true
    })
    store.pushToast(data.message_zh || 'Kill switch 已触发', 'success')
    await Promise.all([store.refreshStatus(), store.refreshRuns()])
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
      <section class="modal modal--danger" role="alertdialog" aria-modal="true" aria-labelledby="kill-title">
        <header class="modal__head">
          <div>
            <div class="modal__kicker">失效关闭控制</div>
            <h2 id="kill-title" class="modal__title">{{ isGlobal ? '触发全局 Kill switch？' : '终止此运行？' }}</h2>
            <p v-if="!isGlobal && targetRunId" class="modal__sub">
              目标运行：<span class="mono">{{ targetRunId }}</span>
            </p>
          </div>
          <button class="icon-btn" type="button" aria-label="关闭 Kill switch 确认对话框" :disabled="submitting" @click="emit('close')">
            <Icon name="close" :size="18" />
          </button>
        </header>
        <div class="modal__body">
          <div class="form-grid">
            <div v-if="error" class="form-error" role="alert">
              <Icon name="alert" :size="16" />
              <span>{{ error }}</span>
            </div>
            <div class="warning-box">
              <div class="warning-box__title">
                <Icon name="alert" :size="17" />
                <span>{{ isGlobal ? '以下操作将立即生效且不可撤销' : '以下操作将立即作用于该运行' }}</span>
              </div>
              <ul class="warning-list">
                <template v-if="isGlobal">
                  <li>立即终止全部活跃运行，并追加 <span class="mono">run.stopped(kill_switch)</span> 事件。</li>
                  <li>取消所有在途执行上下文，在途步骤不会再写入完成回执。</li>
                  <li>策略闸门失效关闭：不再批准任何新步骤，后续审批只记录 <span class="mono">step.rejected</span>。</li>
                  <li>冻结控制台：禁止创建新的授权运行，直至重启核心引擎。</li>
                </template>
                <template v-else>
                  <li>立即终止该运行并追加 <span class="mono">run.stopped(kill_switch)</span> 事件。</li>
                  <li>取消该运行的在途执行上下文，在途步骤不会再写入完成回执。</li>
                  <li>该运行不再批准新步骤，后续审批只会记录 <span class="mono">step.rejected</span>。</li>
                  <li>其他授权运行不受影响。</li>
                </template>
              </ul>
            </div>
            <label class="checkbox-row checkbox-row--danger">
              <input v-model="confirmed" type="checkbox" :disabled="submitting" />
              <span class="checkbox-row__text">
                <strong>{{ isGlobal ? '我确认立即终止所有活跃运行并冻结控制台。' : '我确认立即终止该运行及其在途执行。' }}</strong>
                Kill switch 是最终安全熔断，触发前请确认现场情况。
              </span>
            </label>
          </div>
        </div>
        <footer class="modal__foot">
          <button class="btn btn--ghost" type="button" :disabled="submitting" @click="emit('close')">取消</button>
          <button class="btn btn--danger" type="button" :disabled="!confirmed || submitting" @click="submit">
            <span v-if="submitting" class="spinner"></span>
            <Icon v-else name="stop" :size="16" />
            {{ submitting ? '正在终止…' : isGlobal ? '确认触发全局 Kill switch' : '确认终止该运行' }}
          </button>
        </footer>
      </section>
    </div>
  </Teleport>
</template>
