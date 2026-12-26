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
  }
})
