/**
 * 独立文件管理：路径 / 尺寸 / 时间 / 类型等纯函数（本地路径兼容 Windows 分隔符，远端统一 POSIX）。
 */

/** 拖拽载荷 MIME：同窗口内面板间拖拽 */
export const FILE_DRAG_MIME = 'application/x-flashshell-files'

export function formatFileSize(n) {
  if (n == null || n <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  let v = n
  let i = 0
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024
    i++
  }
  return i === 0 ? `${v} ${units[i]}` : `${v.toFixed(v >= 100 ? 0 : 1)} ${units[i]}`
}

export function formatFileTime(sec) {
  if (!sec) return '—'
  const d = new Date(sec * 1000)
  const now = new Date()
  const pad = (x) => String(x).padStart(2, '0')
  const hm = `${pad(d.getHours())}:${pad(d.getMinutes())}`
  if (d.toDateString() === now.toDateString()) return `今天 ${hm}`
  const y = new Date(now)
  y.setDate(now.getDate() - 1)
  if (d.toDateString() === y.toDateString()) return `昨天 ${hm}`
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${hm}`
}

const KIND_BY_EXT = {
  txt: '纯文本', md: 'Markdown', log: '日志', json: 'JSON', yaml: 'YAML', yml: 'YAML', xml: 'XML',
  html: 'HTML', htm: 'HTML', css: 'CSS', js: 'JavaScript', ts: 'TypeScript', vue: 'Vue',
  go: 'Go', py: 'Python', java: 'Java', sh: 'Shell 脚本', sql: 'SQL', conf: '配置', ini: '配置',
  jpg: 'JPEG 图像', jpeg: 'JPEG 图像', png: 'PNG 图像', gif: 'GIF 图像', svg: 'SVG 图像', webp: 'WebP 图像',
  pdf: 'PDF 文稿', zip: 'ZIP 归档', gz: 'GZip 归档', tgz: 'TGZ 归档', tar: 'TAR 归档', rar: 'RAR 归档',
  '7z': '7z 归档', dmg: '磁盘映像', iso: '磁盘映像', mp4: 'MPEG-4 影片', mov: 'QuickTime 影片',
  mp3: 'MP3 音频', wav: 'WAV 音频', jar: 'Java 归档', war: 'Web 归档', exe: '可执行文件', apk: 'Android 应用',
  doc: 'Word 文稿', docx: 'Word 文稿', xls: 'Excel 表格', xlsx: 'Excel 表格', ppt: '演示文稿', pptx: '演示文稿',
}

export function fileKindLabel(entry) {
  if (!entry) return ''
  if (entry.isDir) return '文件夹'
  if (entry.linkTarget) return '替身'
  const name = String(entry.name || '')
  const dot = name.lastIndexOf('.')
  if (dot <= 0) return '文稿'
  const ext = name.slice(dot + 1).toLowerCase()
  return KIND_BY_EXT[ext] || `${ext.toUpperCase()} 文件`
}

function sepOf(p) {
  return /^[A-Za-z]:[\\/]/.test(p) || (p.includes('\\') && !p.includes('/')) ? '\\' : '/'
}

export function normalizeLocalPath(p) {
  let s = String(p || '').trim()
  if (s.length > 1 && !/^[A-Za-z]:[\\/]$/.test(s)) s = s.replace(/[\\/]+$/, '')
  return s
}

export function localBasename(p) {
  const s = normalizeLocalPath(p)
  const i = Math.max(s.lastIndexOf('/'), s.lastIndexOf('\\'))
  return i >= 0 ? s.slice(i + 1) || s : s
}

export function localJoin(dir, name) {
  const d = normalizeLocalPath(dir)
  const sep = sepOf(d)
  return d.endsWith('/') || d.endsWith('\\') ? d + name : d + sep + name
}

export function localParent(p) {
  const s = normalizeLocalPath(p)
  if (!s || s === '/' || /^[A-Za-z]:[\\/]?$/.test(s)) return s
  const i = Math.max(s.lastIndexOf('/'), s.lastIndexOf('\\'))
  if (i < 0) return s
  if (i === 0) return '/'
  const parent = s.slice(0, i)
  return /^[A-Za-z]:$/.test(parent) ? parent + '\\' : parent
}

/** 面包屑：[{ label, path }] */
export function localCrumbs(p) {
  const s = normalizeLocalPath(p)
  if (!s) return []
  if (/^[A-Za-z]:[\\/]/.test(s)) {
    const parts = s.split(/[\\/]/).filter(Boolean)
    const out = [{ label: parts[0], path: parts[0] + '\\' }]
    let cur = parts[0] + '\\'
    for (let i = 1; i < parts.length; i++) {
      cur = cur.endsWith('\\') ? cur + parts[i] : cur + '\\' + parts[i]
      out.push({ label: parts[i], path: cur })
    }
    return out
  }
  const parts = s.split('/').filter(Boolean)
  const out = [{ label: '/', path: '/' }]
  let cur = ''
  for (const part of parts) {
    cur += `/${part}`
    out.push({ label: part, path: cur })
  }
  return out
}

export function remoteNormalize(p) {
  let s = String(p || '').trim().replace(/\/+/g, '/')
  if (s.length > 1) s = s.replace(/\/+$/, '')
  return s || '/'
}

export function remoteJoin(dir, name) {
  const d = remoteNormalize(dir)
  return d === '/' ? `/${name}` : `${d}/${name}`
}

export function remoteParent(p) {
  const s = remoteNormalize(p)
  if (s === '/') return '/'
  const i = s.lastIndexOf('/')
  return i <= 0 ? '/' : s.slice(0, i)
}

export function remoteBasename(p) {
  const s = remoteNormalize(p)
  if (s === '/') return '/'
  return s.slice(s.lastIndexOf('/') + 1)
}

export function remoteCrumbs(p) {
  const s = remoteNormalize(p)
  const out = [{ label: '/', path: '/' }]
  let cur = ''
  for (const part of s.split('/').filter(Boolean)) {
    cur += `/${part}`
    out.push({ label: part, path: cur })
  }
  return out
}

/** "drwxr-xr-x" / "-rw-r--r--" → 八进制数 */
export function modeStringToOctal(mode) {
  const s = String(mode || '')
  const bits = s.length >= 10 ? s.slice(s.length - 9) : ''
  if (!/^[rwxsStT-]{9}$/.test(bits)) return null
  let v = 0
  for (let i = 0; i < 9; i++) {
    const c = bits[i]
    const on = c !== '-' && c !== 'S' && c !== 'T'
    if (on) v |= 1 << (8 - i)
  }
  return v
}

export function octalToModeBits(v) {
  const n = Number(v) || 0
  const chars = 'rwxrwxrwx'
  let out = ''
  for (let i = 0; i < 9; i++) out += n & (1 << (8 - i)) ? chars[i] : '-'
  return out
}
