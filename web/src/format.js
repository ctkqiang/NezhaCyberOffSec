export const ACTION_LABELS = {
  http_baseline: 'HTTP 基线探测',
  dns_baseline: 'DNS 基线解析',
  tls_baseline: 'TLS 基线握手',
  port_scan_tcp: 'TCP 端口扫描',
  service_version: '服务与版本探测',
  web_probe: 'Web 存活与指纹',
  tech_fingerprint: '技术栈指纹识别',
  web_crawl: '页面爬行',
  url_gather: '历史 URL 收集',
  dir_brute: '目录枚举',
  param_discover: '参数发现',
  subdomain_enum: '子域名枚举',
  tls_scan: 'TLS 配置检查',
  waf_detect: 'WAF 识别',
  cve_scan: 'CVE 模板扫描',
  vuln_script_scan: 'NSE 漏洞脚本扫描',
  nikto_scan: 'Nikto 扫描',
  wp_scan: 'WordPress 扫描',
  sqli_detect: 'SQL 注入检测',
  xss_scan: 'XSS 检测',
  ssrf_detect: 'SSRF 检测',
  idor_detect: 'IDOR / BOLA 越权检测',
  lfi_detect: 'LFI 文件包含检测',
  ssti_detect: 'SSTI 模板注入检测',
  cors_detect: 'CORS 配置检测',
  redirect_detect: '开放重定向检测',
  crlf_detect: 'CRLF 注入检测',
  xxe_detect: 'XXE 检测',
  camera_probe: '摄像头安全评估',
  vector_db_audit: '向量库攻击面审计',
  port_cve_correlate: '端口 + CVE 关联',
  cred_brute: '凭据爆破'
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
  run_stopped: '运行已停止',
  confirmation_required: '利用类步骤需要人工确认（未启用自动确认）'
}

export const EVENT_LABELS = {
  'run.created': '授权运行已创建',
  'step.proposed': '步骤提案已生成',
  'step.approved': '策略闸门已批准',
  'step.rejected': '策略闸门已拒绝',
  'step.executing': '工具开始执行',
  'step.output': '执行输出',
  'step.completed': '执行回执已记录',
  'telemetry.imported': '遥测警报已导入',
  'telemetry.correlated': '遥测关联已完成',
  'run.stopped': '运行已终止',
  'engagement.scope_verified': '授权范围已验证',
  'toolbox.inventoried': '工具环境盘点',
  'toolbox.provisioning': '工具自动安装',
  'toolbox.provisioned': '工具自动安装',
  'toolbox.cleaned': '工具前缀已清理',
  'planner.failed': '规划子代理调用失败',
  'system.kill_switch_engaged': '全局 Kill switch 已触发'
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

// ===== 扫描结果解析：从工具输出中提取「发现了什么」 =====

export const RESULT_KIND_META = {
  ok: { label: '发现', tone: 'jade' },
  warn: { label: '风险', tone: 'vermilion' },
  info: { label: '结论', tone: 'sky' }
}

// summarizeStepOutput 把工具输出解析为 0-2 条人类可读的结论。
export function summarizeStepOutput(action, text) {
  if (!text) {
    return []
  }
  switch (action) {
    case 'port_scan_tcp': {
      const ports = []
      let match
      const re = /Open\s+([\d.]+):(\d+)/g
      while ((match = re.exec(text))) {
        if (!ports.includes(match[2])) {
          ports.push(match[2])
        }
      }
      const reNmap = /(\d+)\/tcp\s+open/g
      while ((match = reNmap.exec(text))) {
        if (!ports.includes(match[1])) {
          ports.push(match[1])
        }
      }
      if (ports.length === 0) {
        return [{ kind: 'info', text: '未发现开放端口' }]
      }
      const sorted = ports.map(Number).sort((a, b) => a - b)
      const shown = sorted.slice(0, 12).join(', ')
      return [{ kind: 'ok', text: `发现 ${sorted.length} 个开放端口：${shown}${sorted.length > 12 ? ' …' : ''}` }]
    }
    case 'cve_scan':
    case 'ssrf_detect':
    case 'idor_detect':
    case 'lfi_detect':
    case 'ssti_detect':
    case 'cors_detect':
    case 'redirect_detect':
    case 'crlf_detect':
    case 'xxe_detect': {
      const counts = { critical: 0, high: 0, medium: 0, low: 0, info: 0 }
      const re = /\[(critical|high|medium|low|info)\]/g
      let match
      while ((match = re.exec(text))) {
        counts[match[1]] = (counts[match[1]] || 0) + 1
      }
      const total = counts.critical + counts.high + counts.medium + counts.low + counts.info
      if (total === 0) {
        return [{ kind: 'info', text: '未检出相关漏洞模板命中' }]
      }
      const parts = []
      if (counts.critical) parts.push(`critical ${counts.critical}`)
      if (counts.high) parts.push(`high ${counts.high}`)
      if (counts.medium) parts.push(`medium ${counts.medium}`)
      if (counts.low) parts.push(`low ${counts.low}`)
      const kind = counts.critical + counts.high > 0 ? 'warn' : 'ok'
      return [{ kind, text: `检出 ${total} 条模板命中（${parts.join('、')}）` }]
    }
    case 'sqli_detect': {
      const vulnerable = /(is vulnerable|注入|injectable|appears to be)/i.test(text) && !/(not injectable|not appear|no parameter)/i.test(text)
      if (vulnerable) {
        return [{ kind: 'warn', text: '疑似存在 SQL 注入点' }]
      }
      if (/(not injectable|not appear|no parameter)/i.test(text)) {
        return [{ kind: 'info', text: '未发现可注入参数' }]
      }
      return []
    }
    case 'xss_scan': {
      const hits = (text.match(/\[POC\]/g) || []).length
      if (hits > 0) {
        return [{ kind: 'warn', text: `发现 ${hits} 处疑似 XSS` }]
      }
      if (/no reflected|no xss/i.test(text)) {
        return [{ kind: 'info', text: '未发现反射型 XSS' }]
      }
      return []
    }
    case 'dir_brute': {
      const lines = text.split('\n').filter((line) => /\b(200|201|204|301|302|307|401|403)\b/.test(line))
      if (lines.length > 0) {
        return [{ kind: 'ok', text: `发现 ${lines.length} 个路径（200/301/401/403 等）` }]
      }
      return [{ kind: 'info', text: '未发现常见目录与文件' }]
    }
    case 'subdomain_enum': {
      const domains = text.split('\n').map((line) => line.trim()).filter((line) => /^[a-z0-9.-]+\.[a-z]{2,}$/i.test(line) && !line.includes(' '))
      if (domains.length > 0) {
        return [{ kind: 'ok', text: `枚举到 ${domains.length} 个子域名` }]
      }
      return [{ kind: 'info', text: '未枚举到子域名' }]
    }
    case 'web_probe': {
      const statuses = []
      const re = /\[(\d{3})\]/g
      let match
      while ((match = re.exec(text))) {
        if (!statuses.includes(match[1])) {
          statuses.push(match[1])
        }
      }
      if (statuses.length > 0) {
        return [{ kind: 'ok', text: `HTTP 状态码：${statuses.join(', ')}` }]
      }
      return []
    }
    case 'tech_fingerprint': {
      const line = text.split('\n').map((item) => item.trim()).filter(Boolean).find((item) => !item.startsWith('http'))
      if (line && line.length > 4) {
        return [{ kind: 'ok', text: `技术栈：${line.slice(0, 80)}` }]
      }
      return []
    }
    case 'waf_detect': {
      if (/is behind/i.test(text) || (/WAF/i.test(text) && !/no WAF/i.test(text))) {
        return [{ kind: 'warn', text: '检测到 Web 应用防火墙' }]
      }
      if (/no WAF/i.test(text)) {
        return [{ kind: 'info', text: '未检测到 WAF' }]
      }
      return []
    }
    case 'tls_scan':
    case 'tls_baseline': {
      if (/expired|not valid/i.test(text)) {
        return [{ kind: 'warn', text: 'TLS 证书异常（已过期或无效）' }]
      }
      return []
    }
    default:
      return []
  }
}

// firstOutputLine 兜底：无解析规则时取输出首行摘要。
export function firstOutputLine(text) {
  if (!text) {
    return ''
  }
  const line = text.split('\n').map((item) => item.trim()).filter(Boolean)[0] || ''
  return line.length > 100 ? `${line.slice(0, 100)}…` : line
}

// ===== 扫描发现聚合：把时间线事件还原为「发现了什么」清单 =====

// collectScanFindings 从时间线事件聚合真实扫描发现（风险在前，仅统计执行成功的步骤）。
export function collectScanFindings(timelineEvents) {
  const steps = {}
  const order = []
  for (const event of timelineEvents) {
    const payload = event.payload || {}
    if (event.type === 'step.proposed' && !steps[payload.step_id]) {
      steps[payload.step_id] = { action: payload.action, target: payload.target, chunks: [], tool: '', status: '', completed_at: '' }
      order.push(payload.step_id)
    } else if (event.type === 'step.executing' && steps[payload.step_id]) {
      steps[payload.step_id].tool = payload.tool
    } else if (event.type === 'step.output' && steps[payload.step_id]) {
      steps[payload.step_id].chunks.push({ seq: payload.seq || 0, chunk: payload.chunk || '' })
    } else if (event.type === 'step.completed' && steps[payload.step_id]) {
      steps[payload.step_id].status = payload.receipt ? payload.receipt.status : ''
      steps[payload.step_id].completed_at = payload.completed_at
    }
  }
  const findings = []
  for (const stepId of order) {
    const step = steps[stepId]
    if (step.status !== 'ok') {
      continue
    }
    const chunks = [...step.chunks].sort((a, b) => a.seq - b.seq)
    const text = chunks.map((item) => item.chunk).join('')
    for (const line of summarizeStepOutput(step.action, text)) {
      findings.push({
        step_id: stepId,
        target: step.target,
        action: step.action,
        tool: step.tool,
        kind: line.kind,
        text: line.text,
        at: step.completed_at
      })
    }
  }
  const rank = { warn: 0, ok: 1, info: 2 }
  findings.sort((a, b) => (rank[a.kind] ?? 9) - (rank[b.kind] ?? 9))
  return findings
}
