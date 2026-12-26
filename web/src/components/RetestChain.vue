<script setup>
import { computed } from 'vue'
import { actionLabel, classificationMeta, reasonLabel, shortId, stepStatusMeta } from '../format'
import Icon from './Icon.vue'
import StatusBadge from './StatusBadge.vue'

const props = defineProps({
  steps: { type: Array, default: () => [] },
  selectedStepId: { type: String, default: '' }
})

const emit = defineEmits(['select'])

const lanes = computed(() => {
  const steps = props.steps || []
  const byId = new Map(steps.map((step) => [step.step_id, step]))
  const children = new Map()
  for (const step of steps) {
    const parent = step.revises_step_id && byId.has(step.revises_step_id) ? step.revises_step_id : null
    if (!parent) {
      continue
    }
    if (!children.has(parent)) {
      children.set(parent, [])
    }
    children.get(parent).push(step)
  }
  const roots = steps.filter((step) => !step.revises_step_id || !byId.has(step.revises_step_id))
  const result = []
  function walk(node, path, seen) {
    const next = [...path, node]
    const kids = (children.get(node.step_id) || []).filter((child) => !seen.has(child.step_id))
    if (kids.length === 0) {
      result.push(next)
      return
    }
    const nextSeen = new Set(seen)
    nextSeen.add(node.step_id)
    for (const child of kids) {
      walk(child, next, nextSeen)
    }
  }
  for (const root of roots) {
    walk(root, [], new Set())
  }
  return result
})

const hasRetest = computed(() => (props.steps || []).some((step) => Boolean(step.revises_step_id)))

function nodeTone(step) {
  if (step.classification) {
    return step.classification
  }
  if (step.status === 'rejected') {
    return 'rejected'
  }
  if (step.status === 'completed') {
    return 'completed'
  }
  if (step.status === 'approved') {
    return 'approved'
  }
  return 'proposed'
}

function roleLabel(index) {
  if (index === 0) {
    return '首轮提案'
  }
  return `复测修订 · 第 ${index} 层`
}

function nodeSummary(step) {
  if (step.classification) {
    return { label: classificationMeta(step.classification).label, tone: classificationMeta(step.classification).tone }
  }
  if (step.status === 'rejected') {
    return { label: reasonLabel(step.reason_code, step.reason_zh), tone: 'danger' }
  }
  const meta = stepStatusMeta(step.status)
  return { label: meta.label, tone: meta.tone }
}
</script>

<template>
  <section class="panel panel--viz">
    <div class="panel__head">
      <div class="panel__title-wrap">
        <h2 class="panel__title">自适应复测链条</h2>
        <p class="panel__sub">展示首轮提案到复测修订的演进路径；点击任意节点查看步骤详情。</p>
      </div>
      <div class="legend-note">
        <span class="legend-note__item"><Icon name="branch" :size="13" /> 修订关系来自 planner 的修订标记</span>
      </div>
    </div>
    <div class="panel__body">
      <div v-if="!steps.length" class="empty">
        <div class="empty__icon"><Icon name="branch" :size="22" /></div>
        <div class="empty__title">暂无复测链条</div>
        <div class="empty__desc">规划子代理生成提案后，这里会展示每条步骤及其自适应复测路径。</div>
      </div>
      <template v-else>
        <div class="chain-wrap">
          <div class="chain-lanes">
            <div v-for="(lane, laneIndex) in lanes" :key="laneIndex" class="chain-lane">
              <template v-for="(node, nodeIndex) in lane" :key="node.step_id">
                <div v-if="nodeIndex > 0" class="chain-arrow" aria-hidden="true">
                  <span class="chain-arrow__label">失败触发复测</span>
                  <span class="chain-arrow__icon">
                    <Icon name="arrowRight" :size="16" />
                  </span>
                </div>
                <button
                  class="chain-node"
                  :class="[
                    `chain-node--${nodeTone(node)}`,
                    { 'chain-node--root': nodeIndex === 0, 'chain-node--selected': node.step_id === selectedStepId }
                  ]"
                  type="button"
                  @click="emit('select', node.step_id)"
                >
                  <span class="chain-node__eyebrow">
                    <span>{{ roleLabel(nodeIndex) }}</span>
                    <span class="mono">{{ shortId(node.step_id, 12) }}</span>
                  </span>
                  <span class="chain-node__title">{{ actionLabel(node.action) }}</span>
                  <span class="chain-node__target">{{ node.target }}</span>
                  <span class="chain-node__foot">
                    <StatusBadge :label="nodeSummary(node).label" :tone="nodeSummary(node).tone" />
                  </span>
                </button>
              </template>
            </div>
          </div>
        </div>
        <div v-if="!hasRetest" class="small muted mt-2" style="line-height: 1.65">
          当前所有步骤均为首轮提案，尚未触发自适应复测。当步骤被闸门拒绝（非终止类原因）或安全桩回执状态非 ok 时，规划子代理会提交不同基线动作的修订提案，每条链最多 2 层、每次运行最多 4 条修订。
        </div>
        <div v-else class="small muted mt-2" style="line-height: 1.65">
          自适应复测规则：失败步骤触发不同基线动作的修订提案，每条链最多 2 层、每次运行最多 4 条修订；因 Kill switch、额度耗尽或运行停止导致的拒绝不会触发复测。
        </div>
      </template>
    </div>
  </section>
</template>
