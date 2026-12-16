/**
 * 读取 xterm 选区文本；合并软换行，避免 less 等分页器把视觉换行拷成硬换行。
 * tail/grep 依赖终端 soft-wrap（isWrapped）；less 常把续行写成满宽硬换行。
 *
 * 注意：满宽续行的猜测只能用在备用缓冲（less/top 等分页器），主缓冲里
 * 一条恰好写满整行的日志后面跟的是下一条日志，硬合并会把所有日志粘成一行。
 */
export function getTerminalSelectionText(term) {
  if (!term) return ''
  const pos = term.getSelectionPosition?.()
  if (!pos) return term.getSelection?.() || ''

  const buf = term.buffer?.active
  if (!buf || typeof buf.getLine !== 'function') {
    return term.getSelection?.() || ''
  }

  const cols = term.cols || 80
  const startY = pos.start.y
  const endY = pos.end.y
  /** 只有备用缓冲里的满宽换行才当作分页器的视觉折行 */
  const mergeHardWrap = buf.type === 'alternate'
  let out = ''

  for (let y = startY; y <= endY; y++) {
    const line = buf.getLine(y)
    if (!line) continue
    const startX = y === startY ? pos.start.x : 0
    const endX = y === endY ? pos.end.x : undefined
    const text = line.translateToString(true, startX, endX)

    if (y === startY) {
      out = text
      continue
    }

    const prev = buf.getLine(y - 1)
    const join = !!(line.isWrapped || (mergeHardWrap && isFullWidthHardWrap(prev, cols)))
    out += join ? text : `\n${text}`
  }

  return out.replace(/\r\n/g, '\n').replace(/\r/g, '\n')
}

/** less 等工具按列硬折行时，上一行会写满终端宽度且末列非空 */
function isFullWidthHardWrap(prevLine, cols) {
  if (!prevLine || !cols || cols < 2) return false
  try {
    if (typeof prevLine.getCell === 'function') {
      const last = prevLine.getCell(cols - 1)
      if (last) {
        const chars = last.getChars?.() || ''
        const width = last.getWidth?.()
        // 末列有可见字符，或宽字符占位（width === 0）
        if ((chars && chars !== ' ') || width === 0) return true
      }
    }
    // 退化：去掉右侧空白后仍达到列宽，说明末列有内容
    // （不能用未裁剪长度，那样任何一行都会 ≥ cols）
    const raw = prevLine.translateToString?.(true) || ''
    return raw.length >= cols
  } catch {
    return false
  }
}
