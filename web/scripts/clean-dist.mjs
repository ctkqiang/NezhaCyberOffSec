import { existsSync, readdirSync, readFileSync, statSync, writeFileSync } from 'node:fs'
import { dirname, join, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..')
const distDir = resolve(root, 'dist')
const viteMarker = new RegExp('/\\*\\$vite\\$:\\d+\\*/', 'g')
const sourceMapMarker = new RegExp('/\\*# sourceMappingURL=[^*]*\\*/', 'g')

function collect(dir) {
  if (!existsSync(dir)) {
    return []
  }
  const files = []
  for (const entry of readdirSync(dir)) {
    const full = join(dir, entry)
    if (statSync(full).isDirectory()) {
      files.push(...collect(full))
    } else if (full.endsWith('.js') || full.endsWith('.css')) {
      files.push(full)
    }
  }
  return files
}

let cleaned = 0

for (const file of collect(distDir)) {
  const before = readFileSync(file, 'utf8')
  const after = before.replace(viteMarker, '').replace(sourceMapMarker, '')
  if (after !== before) {
    writeFileSync(file, after)
    cleaned += 1
  }
}

console.log(`构建产物已清理生成器标记（${cleaned} 个文件）`)
