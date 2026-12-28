<script setup>
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import {
  actionLabel,
  classificationMeta,
  firstOutputLine,
  formatUTC,
  parseGateSummary,
  reasonLabel,
  shortId,
  stepStatusMeta,
  stopReasonLabel,
  summarizeStepOutput
} from '../format'
import Icon from './Icon.vue'
import StatusBadge from './StatusBadge.vue'

const props = defineProps({
  step: { type: Object, default: null },
  run: { type: Object, default: null },
  steps: { type: Array, default: () => [] },
  approving: { type: Boolean, default: false },
  // 从 step.completed 事件还原的完整真实回执（真实执行模式）
  receiptDetail: { type: Object, default: null },
  // 步骤执行输出（step.output 分块拼接）
  outputText: { type: String, default: '' }
})

const emit = defineEmits(['close', 'approve', 'select-step'])

const drawerBody = ref(null)

const open = computed(() => Boolean(props.step))
const statusMeta = computed(() => stepStatusMeta(props.step ? props.step.status : ''))
const classMeta = computed(() => classificationMeta(props.step ? props.step.classification : ''))
const gate = computed(() => parseGateSummary(props.step ? props.step.gate_summary_json : ''))

// 输出结论摘要（与步骤卡片一致的解析规则）
const outputSummary = computed(() => {
  const action = props.step ? props.step.action : ''
  let lines = summarizeStepOutput(action, props.outputText || '')
  if (lines.length === 0) {
    const first = firstOutputLine(props.outputText || '')
    if (first) {
      lines = [{ kind: 'info', text: first }]
    }
  }
  return lines
})
const revisesStep = computed(() => {
  if (!props.step || !props.step.revises_step_id) {
    return null
  }
  return props.steps.find((item) => item.step_id === props.step.revises_step_id) || null
})
const revisedBy = computed(() => {
  if (!props.step) {
    return []
  }
  return props.steps.filter((item) => item.revises_step_id === props.step.step_id)
})
const runStopped = computed(() => Boolean(props.run && props.run.status === 'stopped'))

const correlationNote = computed(() => {
  if (!props.step || !props.step.classification) {
    return ''
  }
  if (props.step.classification === 'missed') {
    return '关联窗口内未检测到与该步骤匹配的警报，判定为检测缺口（漏检）。'
  }
  if (props.step.classification === 'noisy') {
    return '关联窗口内命中多条与该步骤匹配的警报，判定为告警噪声，需要收敛检测规则。'
  }
  return '关联窗口内恰好命中一条与该步骤匹配的警报，判定为已检出。'
})

function receiptStatusLabel(value) {
  if (value === 'ok') {
    return '成功（安全桩回执）'
  }
  return value || '—'
}

function onKeydown(event) {
  if (event.key === 'Escape') {
    emit('close')
  }
}

watch(
  () => (props.step ? props.step.step_id : ''),
  (stepId) => {
    if (stepId) {
      window.addEventListener('keydown', onKeydown)
      nextTick(() => {
        if (drawerBody.value) {
          drawerBody.value.scrollTop = 0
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
    <div v-if="open" class="drawer-backdrop" @click.self="emit('close')">
      <aside class="drawer" role="dialog" aria-modal="true" aria-labelledby="step-drawer-title">
        <header class="drawer__head">
          <div class="grow">
            <div class="drawer__kicker">步骤详情</div>
            <h2 id="step-drawer-title" class="drawer__title">
              {{ actionLabel(step.action) }}
              <StatusBadge :label="statusMeta.label" :tone="statusMeta.tone" />
            </h2>
            <div class="drawer__sub">{{ step.step_id }} · {{ step.run_id }}</div>
          </div>
          <button class="icon-btn" type="button" aria-label="关闭步骤详情抽屉" @click="emit('close')">
            <Icon name="close" :size="18" />
          </button>
        </header>
        <div ref="drawerBody" class="drawer__body">
          <section class="drawer__section">
            <div class="drawer__section-title">提案字段</div>
            <div class="drawer__card">
              <div class="kv">
                <div class="kv__k">提案 ID</div>
                <div class="kv__v mono small">{{ step.proposal_id || '—' }}</div>
                <div class="kv__k">提出子代理</div>
                <div class="kv__v">{{ step.agent || '—' }}</div>
                <div class="kv__k">声明动作</div>
                <div class="kv__v">
                  {{ actionLabel(step.action) }}
                  <span class="mono small muted">（{{ step.action }}）</span>
                </div>
                <div class="kv__k">目标</div>
                <div class="kv__v mono">{{ step.target }}</div>
                <div class="kv__k">提出时间</div>
                <div class="kv__v">{{ formatUTC(step.proposed_at) }}</div>
                <div v-if="step.revises_step_id" class="kv__k">修订关系</div>
                <div v-if="step.revises_step_id" class="kv__v">
                  <button
                    v-if="revisesStep"
                    class="inline-link"
                    type="button"
                    @click="emit('select-step', revisesStep.step_id)"
                  >
                    修订自 {{ shortId(step.revises_step_id, 16) }}
                  </button>
                  <span v-else class="mono">{{ step.revises_step_id }}</span>
                  <span class="small muted">（自适应复测链条）</span>
                </div>
                <template v-if="revisedBy.length > 0">
                  <div class="kv__k">后续修订</div>
                  <div class="kv__v">
                    <div class="chips">
                      <button
                        v-for="child in revisedBy"
                        :key="child.step_id"
                        class="chip chip--gold"
                        type="button"
                        @click="emit('select-step', child.step_id)"
                      >
                        <Icon name="branch" :size="12" />
                        {{ shortId(child.step_id, 16) }}
                      </button>
                    </div>
                  </div>
                </template>
              </div>
              <div class="mt-4">
                <div class="kv__k" style="margin-bottom: 4px">提出理由</div>
                <div class="break" style="font-size: 13px; line-height: 1.7">{{ step.rationale || '—' }}</div>
              </div>
              <div v-if="step.expected_signals && step.expected_signals.length" class="mt-4">
                <div class="kv__k" style="margin-bottom: 6px">预期信号</div>
                <ul class="signal-list">
                  <li v-for="(signal, index) in step.expected_signals" :key="index">{{ signal }}</li>
                </ul>
              </div>
            </div>
          </section>

          <section class="drawer__section">
            <div class="drawer__section-title">策略闸门判定</div>
            <div
              class="gate-box"
              :class="{
                'gate-box--approved': step.gate_result === 'approved',
                'gate-box--rejected': step.gate_result === 'rejected' || step.status === 'rejected'
              }"
            >
              <template v-if="step.gate_result === 'approved'">
                <div class="gate-box__result" style="color: var(--jade-ink)">
                  <Icon name="shieldCheck" :size="18" />
                  <span>闸门通过 · 允许进入安全桩执行器</span>
                </div>
                <div class="kv">
                  <div class="kv__k">批准计数</div>
                  <div class="kv__v mono">
                    {{ gate ? `${gate.approved_count} / ${gate.max_steps}` : `${(run && run.approved_steps) || '—'} / ${(run && run.max_steps) || '—'}` }}
                  </div>
                  <div class="kv__k">近一分钟批准</div>
                  <div class="kv__v mono">
                    {{ gate ? `${gate.approvals_last_minute} / ${gate.max_steps_per_minute}` : '—' }}
                  </div>
                  <div class="kv__k">判定时间</div>
                  <div class="kv__v">{{ formatUTC(gate ? gate.checked_at : step.approved_at) }}</div>
                  <div class="kv__k">批准时间</div>
                  <div class="kv__v">{{ formatUTC(step.approved_at) }}</div>
                </div>
              </template>
              <template v-else-if="step.status === 'rejected' || step.gate_result === 'rejected'">
                <div class="gate-box__result" style="color: var(--danger-ink)">
                  <Icon name="xCircle" :size="18" />
                  <span>闸门拒绝 · 未进入执行器</span>
                </div>
                <div class="kv">
                  <div class="kv__k">拒绝原因</div>
                  <div class="kv__v">{{ reasonLabel(step.reason_code, step.reason_zh) }}</div>
                  <div class="kv__k">原因码</div>
                  <div class="kv__v mono">{{ step.reason_code || '—' }}</div>
                  <div class="kv__k">拒绝时间</div>
                  <div class="kv__v">{{ formatUTC(step.rejected_at) }}</div>
                  <template v-if="gate">
                    <div class="kv__k">判定时批准计数</div>
                    <div class="kv__v mono">{{ gate.approved_count }} / {{ gate.max_steps }}</div>
                    <div class="kv__k">判定时速率</div>
                    <div class="kv__v mono">{{ gate.approvals_last_minute }} / {{ gate.max_steps_per_minute }}</div>
                  </template>
                </div>
              </template>
              <template v-else>
                <div class="gate-box__result" style="color: var(--ink-1)">
                  <Icon name="clock" :size="18" />
                  <span>尚未经过策略闸门审批</span>
                </div>
                <div class="small muted" style="line-height: 1.65">
                  任何来源的步骤提案都必须先经失效关闭策略闸门判定，只有闸门通过的步骤才会写入
                  <span class="mono">step.approved</span> 并进入执行器。
                </div>
              </template>
            </div>
          </section>

          <section class="drawer__section">
            <div class="drawer__section-title">{{ receiptDetail && !receiptDetail.simulated ? '真实执行回执' : '安全桩回执' }}</div>
            <div class="drawer__card">
              <template v-if="step.status === 'completed'">
                <div class="kv">
                  <div class="kv__k">回执状态</div>
                  <div class="kv__v">{{ receiptStatusLabel(step.receipt_status) }}</div>
                  <div class="kv__k">耗时</div>
                  <div class="kv__v mono">{{ step.receipt_elapsed_ms }} ms</div>
                  <template v-if="receiptDetail && !receiptDetail.simulated">
                    <div class="kv__k">执行工具</div>
                    <div class="kv__v mono">{{ receiptDetail.tool || '—' }}</div>
                    <div class="kv__k">能力</div>
                    <div class="kv__v mono">{{ receiptDetail.capability || '—' }}</div>
                    <div class="kv__k">退出码</div>
                    <div class="kv__v mono">{{ receiptDetail.exit_code }}</div>
                    <div class="kv__k">输出哈希</div>
                    <div class="kv__v mono">{{ receiptDetail.output_hash || '—' }}</div>
                    <div class="kv__k">产物路径</div>
                    <div class="kv__v mono" style="word-break: break-all">{{ receiptDetail.artifact_path || '—' }}</div>
                    <div class="kv__k">自动安装</div>
                    <div class="kv__v">{{ receiptDetail.provisioned ? `是（${receiptDetail.provision_method || '—'}）` : '否' }}</div>
                    <div v-if="receiptDetail.error_zh" class="kv__k">失败原因</div>
                    <div v-if="receiptDetail.error_zh" class="kv__v">{{ receiptDetail.error_zh }}</div>
                  </template>
                  <template v-else>
                    <div class="kv__k">安全桩标记</div>
                    <div class="kv__v">
                      <StatusBadge
                        :label="step.receipt_simulated ? '是 · 未发起真实网络请求' : '否'"
                        :tone="step.receipt_simulated ? 'done' : 'danger'"
                      />
                    </div>
                  </template>
                  <div class="kv__k">完成时间</div>
                  <div class="kv__v">{{ formatUTC(step.completed_at) }}</div>
                </div>
                <div class="small muted mt-3" style="line-height: 1.65">
                  {{ receiptDetail && !receiptDetail.simulated
                    ? '真实执行模式：工具由注册表参数模板驱动（不经 shell），输出完整落盘并记录 SHA-256 哈希，供审计复现。'
                    : '安全桩模式：不发起任何真实网络请求，只返回确定性安全回执；请求头携带运行 ID、步骤 ID、时间戳与 HMAC-SHA256 签名，密钥仅来自环境变量。' }}
                </div>
              </template>
              <template v-else-if="step.status === 'rejected'">
                <div class="small muted" style="line-height: 1.65">
                  步骤在策略闸门阶段被拒绝，没有进入执行器，因此不存在执行回执。
                </div>
              </template>
              <template v-else>
                <div class="small muted" style="line-height: 1.65">
                  {{ step.status === 'approved' ? '步骤已批准，等待执行器写入回执。' : '步骤尚未批准执行，暂无回执。' }}
                </div>
              </template>
            </div>
          </section>

          <section v-if="outputText" class="drawer__section">
            <div class="drawer__section-title">执行输出</div>
            <div v-if="outputSummary.length" class="drawer-summary">
              <div v-for="(line, index) in outputSummary" :key="index" class="drawer-summary__line" :class="`drawer-summary__line--${line.kind}`">
                <span class="drawer-summary__tag">{{ line.kind === 'warn' ? '风险' : line.kind === 'ok' ? '发现' : '结论' }}</span>
                {{ line.text }}
              </div>
            </div>
            <div class="drawer-console mono">{{ outputText }}</div>
          </section>

          <section class="drawer__section">
            <div class="drawer__section-title">遥测关联结果</div>
            <div class="drawer__card">
              <template v-if="step.classification">
                <div class="flex items-center gap-3 flex-wrap">
                  <StatusBadge :label="classMeta.label" :tone="classMeta.tone" />
                  <span class="mono small muted">{{ step.classification }}</span>
                </div>
                <p class="mt-3" style="font-size: 13px; line-height: 1.65; color: var(--ink-1)">{{ correlationNote }}</p>
                <div class="kv mt-4">
                  <div class="kv__k">关联警报</div>
                  <div class="kv__v">
                    <div v-if="step.alert_ids && step.alert_ids.length" class="chips">
                      <span
                        v-for="alertId in step.alert_ids"
                        :key="alertId"
                        class="chip"
                        :class="`chip--${step.classification}`"
                      >
                        {{ alertId }}
                      </span>
                    </div>
                    <span v-else class="muted">无关联警报</span>
                  </div>
                  <div class="kv__k">关联窗口</div>
                  <div class="kv__v small">
                    {{ formatUTC(step.window_start) }} 至 {{ formatUTC(step.window_end) }}
                  </div>
                  <div class="kv__k">关联时间</div>
                  <div class="kv__v">{{ formatUTC(step.correlated_at) }}</div>
                </div>
              </template>
              <template v-else>
                <div class="small muted" style="line-height: 1.65">
                  {{ step.status === 'completed' ? '尚未生成关联结果，遥测警报导入后会在关联窗口内自动重新计算。' : '只有已完成的步骤才会进入遥测关联，当前暂无关联结果。' }}
                </div>
              </template>
            </div>
          </section>

          <section v-if="step.status === 'proposed'" class="drawer__section">
            <div class="drawer__section-title">人工复核</div>
            <div v-if="runStopped" class="banner banner--danger">
              <Icon class="banner__icon" name="alert" :size="16" />
              <div>
                运行已终止（{{ stopReasonLabel(run && run.stop_reason) || '已停止' }}），策略闸门失效关闭，不再批准新步骤。
              </div>
            </div>
            <div v-else class="flex items-center gap-3 flex-wrap">
              <button class="btn btn--primary" type="button" :disabled="approving" @click="emit('approve', step.step_id)">
                <span v-if="approving" class="spinner"></span>
                <Icon v-else name="shieldCheck" :size="16" />
                {{ approving ? '正在提交审批…' : '提交策略闸门审批' }}
              </button>
              <span class="small muted">审批请求仍须通过策略闸门全部校验。</span>
            </div>
          </section>
        </div>
      </aside>
    </div>
  </Teleport>
</template>
