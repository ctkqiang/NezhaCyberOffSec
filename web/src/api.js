async function request(path, options = {}) {
  const init = {
    ...options,
    headers: {
      Accept: 'application/json',
      ...(options.body ? { 'Content-Type': 'application/json' } : {}),
      ...(options.headers || {})
    }
  }
  let response
  try {
    response = await fetch(path, init)
  } catch {
    const error = new Error('无法连接控制台服务，请确认核心引擎正在运行')
    error.code = 'network_error'
    throw error
  }
  let payload = null
  try {
    payload = await response.json()
  } catch {
    const error = new Error(`服务返回了无法解析的响应（HTTP ${response.status}）`)
    error.code = 'invalid_response'
    throw error
  }
  if (!response.ok || !payload || payload.ok !== true) {
    const error = new Error((payload && payload.message) || `请求失败（HTTP ${response.status}）`)
    error.code = payload && payload.code ? payload.code : 'request_failed'
    error.status = response.status
    throw error
  }
  const data = payload.data && typeof payload.data === 'object' && !Array.isArray(payload.data) ? payload.data : {}
  return {
    ...data,
    ok: true,
    message: payload.message || '',
    message_zh: payload.message || ''
  }
}

function withRun(path, runId) {
  if (!runId) {
    return path
  }
  return `${path}?run_id=${encodeURIComponent(runId)}`
}

export const api = {
  status() {
    return request('/api/v1/status')
  },
  listRuns() {
    return request('/api/v1/runs')
  },
  createRun(body) {
    return request('/api/v1/runs', { method: 'POST', body: JSON.stringify(body) })
  },
  getRun(runId) {
    return request(`/api/v1/runs/${encodeURIComponent(runId)}`)
  },
  restartRun(runId, body) {
    return request(`/api/v1/runs/${encodeURIComponent(runId)}/restart`, {
      method: 'POST',
      body: JSON.stringify(body || {})
    })
  },
  listSteps(runId) {
    return request(`/api/v1/runs/${encodeURIComponent(runId)}/steps`)
  },
  approveStep(runId, stepId) {
    return request(`/api/v1/runs/${encodeURIComponent(runId)}/steps/${encodeURIComponent(stepId)}/approve`, {
      method: 'POST',
      body: JSON.stringify({})
    })
  },
  planRun(runId) {
    return request(`/api/v1/runs/${encodeURIComponent(runId)}/plan`, {
      method: 'POST',
      body: JSON.stringify({})
    })
  },
  importTelemetry(body) {
    return request('/api/v1/telemetry', { method: 'POST', body: JSON.stringify(body) })
  },
  killSwitch(body) {
    return request('/api/v1/kill-switch', { method: 'POST', body: JSON.stringify(body) })
  },
  timeline(runId) {
    return request(withRun('/api/v1/projections/timeline', runId))
  },
  findings(runId) {
    return request(withRun('/api/v1/projections/findings', runId))
  },
  coverage(runId) {
    return request(withRun('/api/v1/projections/coverage', runId))
  }
}
