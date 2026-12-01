/**
 * xterm 选区列号用 ceil((x + cellWidth/2) / cellWidth)，
 * 分界在格子中线：点在字形中后部会选中下一个字符。
 * 选区事件的 clientX 左移半格后，整格都落在当前字符上。
 * 应用鼠标协议（vim 等）不改，避免点击偏移。
 */
export function bindTerminalSelectionHit(terminal) {
  const screen = terminal?.element?.querySelector?.('.xterm-screen')
  if (!screen || screen.dataset.fdSelectionHit === '1') return
  screen.dataset.fdSelectionHit = '1'
  let bypass = false

  const onMouse = (event) => {
    if (bypass) return
    const selecting = event.type === 'mousemove' ? (event.buttons & 1) !== 0 : event.button === 0
    if (!selecting) return
    if (terminal.modes?.mouseTrackingMode && !event.shiftKey && !event.altKey) return
    const cellW = terminal._core?._renderService?.dimensions?.css?.cell?.width
    if (!cellW) return
    bypass = true
    const shifted = new MouseEvent(event.type, {
      bubbles: true,
      cancelable: true,
      composed: true,
      view: window,
      detail: event.detail,
      clientX: event.clientX - cellW / 2,
      clientY: event.clientY,
      screenX: event.screenX - cellW / 2,
      screenY: event.screenY,
      button: event.button,
      buttons: event.buttons,
      ctrlKey: event.ctrlKey,
      altKey: event.altKey,
      shiftKey: event.shiftKey,
      metaKey: event.metaKey,
    })
    event.stopImmediatePropagation()
    event.preventDefault()
    screen.dispatchEvent(shifted)
    bypass = false
  }

  screen.addEventListener('mousedown', onMouse, true)
  screen.addEventListener('mousemove', onMouse, true)
  screen.addEventListener('mouseup', onMouse, true)
}
