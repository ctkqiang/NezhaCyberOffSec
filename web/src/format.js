export const ACTION_LABELS = {
  http_baseline: 'HTTP 基线探测',
  dns_baseline: 'DNS 基线解析',
  tls_baseline: 'TLS 基线握手'
}

export const STOP_REASON_LABELS = {
  kill_switch: 'Kill switch 触发',
  budget_exhausted: '步骤额度耗尽',
  shutdown: '服务安全停机',
  manual: '人工停止'
}

export const REASON_LABELS = {
  kill_switch: 'Kill switch 已触发',
  ownership_unverified: '未确认资产所有权',
  target_not_allowed: '目标不在允许列表内',
  invalid_target: '目标格式无效',
  outside_time_window: '当前时间不在授权时间窗内',
  quota_exhausted: '步骤总额度已耗尽',
  rate_limited: '触发每分钟速率限制',
  run_stopped: '运行已停止'
}

export const EVENT_LABELS = {
  'run.created': '授权运行已创建',
  'step.proposed': '步骤提案已生成',
  'step.approved': '策略闸门已批准',
  'step.rejected': '策略闸门已拒绝',
  'step.completed': '安全桩回执已记录',
  'telemetry.imported': '遥测警报已导入',
  'telemetry.correlated': '遥测关联已完成',
  'run.stopped': '运行已终止',
  'engagement.scope_verified': '授权范围已验证'
}

export function actionLabel(action) {
  return ACTION_LABELS[action] || action || '未知动作'
}

export function runStatusMeta(run) {
  if (!run) {
    return { label: '未知状态', tone: 'neutral' }
  }
  if (run.status === 'stopped') {
    const reason = STOP_REASON_LABELS[run.stop_reason] || '运行已停止'
    let tone = 'stopped'
    if (run.stop_reason === 'kill_switch' || run.stop_reason === 'budget_exhausted') {
      tone = 'danger'
    }
    return { label: `已终止 · ${reason}`, tone }
  }
  return { label: '进行中', tone: 'active' }
}

export function stepStatusMeta(status) {
  switch (status) {
    case 'proposed':
      return { label: '待审批', tone: 'pending' }
    case 'approved':
      return { label: '已批准', tone: 'approved' }
    case 'rejected':
      return { label: '已拒绝', tone: 'danger' }
    case 'completed':
      return { label: '已完成', tone: 'done' }
    default:
      return { label: status || '未知', tone: 'neutral' }
  }
}

export function classificationMeta(classification) {
  switch (classification) {
    case 'detected':
      return { label: '已检出', code: 'detected', tone: 'detected' }
    case 'missed':
      return { label: '漏检', code: 'missed', tone: 'missed' }
    case 'noisy':
      return { label: '告警噪声', code: 'noisy', tone: 'noisy' }
    default:
      return { label: '尚未关联', code: '', tone: 'neutral' }
  }
}

export function reasonLabel(code, reasonZh) {
  if (reasonZh) {
    return reasonZh
  }
  return REASON_LABELS[code] || code || '未提供原因'
}

export function eventLabel(type) {
  return EVENT_LABELS[type] || type
}

export function stopReasonLabel(reason) {
  return STOP_REASON_LABELS[reason] || reason || ''
}

export function formatUTC(value) {
  if (!value) {
    return '—'
  }
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) {
    return value
  }
  const pad = (number) => String(number).padStart(2, '0')
  return `${date.getUTCFullYear()}-${pad(date.getUTCMonth() + 1)}-${pad(date.getUTCDate())} ${pad(date.getUTCHours())}:${pad(date.getUTCMinutes())}:${pad(date.getUTCSeconds())} UTC`
}

export function formatClock(value) {
  if (!value) {
    return '—'
  }
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) {
    return value
  }
  const pad = (number) => String(number).padStart(2, '0')
  return `${pad(date.getUTCHours())}:${pad(date.getUTCMinutes())}:${pad(date.getUTCSeconds())}`
}

export function formatDateTimeParts(value) {
  if (!value) {
    return { date: '—', time: '' }
  }
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) {
    return { date: value, time: '' }
  }
  const pad = (number) => String(number).padStart(2, '0')
  return {
    date: `${date.getUTCFullYear()}-${pad(date.getUTCMonth() + 1)}-${pad(date.getUTCDate())}`,
    time: `${pad(date.getUTCHours())}:${pad(date.getUTCMinutes())}:${pad(date.getUTCSeconds())} UTC`
  }
}

export function shortId(value, length = 10) {
  if (!value) {
    return '—'
  }
  if (value.length <= length) {
    return value
  }
  return `${value.slice(0, length)}…`
}

export function percent(part, total) {
  if (!total || total <= 0) {
    return 0
  }
  return Math.round((part / total) * 100)
}

export function parseGateSummary(raw) {
  if (!raw) {
    return null
  }
  try {
    return JSON.parse(raw)
  } catch {
    return null
  }
}

export function parsePayload(event) {
  if (!event) {
    return {}
  }
  if (event.payload && typeof event.payload === 'object') {
    return event.payload
  }
  if (typeof event.payload_json === 'string' && event.payload_json) {
    try {
      return JSON.parse(event.payload_json)
    } catch {
      return {}
    }
  }
  return {}
}

const RUN_COUNTER_FIELDS = [
  'max_steps',
  'max_steps_per_minute',
  'approved_steps',
  'rejected_steps',
  'completed_steps',
  'proposed_steps',
  'detected_steps',
  'missed_steps',
  'noisy_steps'
]

export function normalizeRun(run) {
  if (!run || typeof run !== 'object') {
    return run
  }
  const normalized = { ...run }
  for (const field of RUN_COUNTER_FIELDS) {
    if (normalized[field] === undefined || normalized[field] === null) {
      normalized[field] = 0
    }
  }
  if (!Array.isArray(normalized.allowlist)) {
    normalized.allowlist = []
  }
  return normalized
}
