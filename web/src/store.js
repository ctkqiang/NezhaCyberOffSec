import { reactive } from 'vue'
import { api } from './api'
import { normalizeRun } from './format'

let toastSeed = 0

export const store = reactive({
  status: null,
  statusError: '',
  runs: [],
  runsLoaded: false,
  runsError: '',
  liveState: 'connecting',
  eventTick: 0,
  lastEvent: null,
  recentEvents: [],
  clock: new Date().toISOString(),
  toasts: [],
  // 实时活动：正在执行的步骤（key 为 run_id + ':' + step_id）
  executing: {},
  activityTick: 0,
  // 工具链台账（按 run_id）：盘点快照、安装记录、清理状态
  toolbox: {},

  async refreshStatus() {
    try {
      this.status = await api.status()
      this.statusError = ''
    } catch (error) {
      this.status = null
      this.statusError = error.message
    }
  },

  async refreshRuns() {
    try {
      const data = await api.listRuns()
      this.runs = (data.runs || []).map(normalizeRun)
      this.runsLoaded = true
      this.runsError = ''
    } catch (error) {
      this.runsError = error.message
      this.runsLoaded = true
    }
  },

  pushToast(message, tone = 'info') {
    const id = ++toastSeed
    this.toasts.push({ id, message, tone })
    window.setTimeout(() => {
      this.removeToast(id)
    }, 4800)
  },

  removeToast(id) {
    const index = this.toasts.findIndex((item) => item.id === id)
    if (index >= 0) {
      this.toasts.splice(index, 1)
    }
  },

  recordEvent(event) {
    this.lastEvent = event
    this.recentEvents.unshift(event)
    if (this.recentEvents.length > 12) {
      this.recentEvents.length = 12
    }
    this.eventTick += 1
    this.trackActivity(event)
  },

  trackActivity(event) {
    const payload = event.payload || {}
    if (event.type === 'step.executing') {
      const key = `${payload.run_id}:${payload.step_id}`
      this.executing[key] = {
        run_id: payload.run_id,
        step_id: payload.step_id,
        tool: payload.tool,
        capability: payload.capability,
        target: payload.target,
        argv: payload.argv || [],
        started_at: payload.started_at,
        outputs: []
      }
      this.activityTick += 1
      return
    }
    if (event.type === 'step.output') {
      const key = `${payload.run_id}:${payload.step_id}`
      const entry = this.executing[key]
      if (entry) {
        entry.outputs.push({ seq: payload.seq, chunk: payload.chunk })
        if (entry.outputs.length > 200) {
          entry.outputs.splice(0, entry.outputs.length - 200)
        }
        this.activityTick += 1
      }
      return
    }
    if (event.type === 'step.completed' || event.type === 'step.rejected') {
      const key = `${payload.run_id}:${payload.step_id}`
      if (this.executing[key]) {
        delete this.executing[key]
        this.activityTick += 1
      }
      if (event.type === 'step.completed' && payload.receipt && payload.receipt.status !== 'ok') {
        const tool = payload.receipt.tool ? `工具 ${payload.receipt.tool}` : '步骤'
        const reason = payload.receipt.error_zh || payload.receipt.status || '执行失败'
        this.pushToast(`${tool} 执行失败：${reason}`, 'danger')
      }
      return
    }
    if (event.type === 'run.stopped') {
      const runId = payload.run_id
      Object.keys(this.executing).forEach((key) => {
        if (key.startsWith(`${runId}:`)) {
          delete this.executing[key]
          this.activityTick += 1
        }
      })
      return
    }
    if (event.type === 'toolbox.inventoried') {
      const entry = this.toolbox[payload.run_id] || { provisions: [], cleaned: false }
      entry.inventoried = payload
      this.toolbox[payload.run_id] = entry
      this.activityTick += 1
      return
    }
    if (event.type === 'planner.failed') {
      this.pushToast(`规划子代理调用失败：${payload.error_zh || '未知原因'}`, 'danger')
      return
    }
    if (event.type === 'toolbox.provisioned') {
      const entry = this.toolbox[payload.run_id] || { provisions: [], cleaned: false }
      entry.provisions.push(payload)
      this.toolbox[payload.run_id] = entry
      this.activityTick += 1
      this.pushToast(`工具 ${payload.tool} 自动安装完成（${payload.method || '—'}）`, 'success')
      return
    }
    if (event.type === 'toolbox.cleaned') {
      const entry = this.toolbox[payload.run_id] || { provisions: [], cleaned: false }
      entry.cleaned = true
      entry.cleaned_at = payload.removed_at
      this.toolbox[payload.run_id] = entry
      this.activityTick += 1
    }
  }
})
