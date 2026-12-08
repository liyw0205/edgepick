export async function copyText(value: string): Promise<boolean> {
  if (!value) return false
  // Keep the selection copy inside the original click, before any permission wait.
  if (copySelection(value)) return true

  let timer: ReturnType<typeof setTimeout> | undefined
  try {
    if (!navigator.clipboard?.writeText) return false
    return await Promise.race([
      navigator.clipboard.writeText(value).then(() => true, () => false),
      new Promise<boolean>(resolve => { timer = setTimeout(() => resolve(false), 2000) }),
    ])
  } catch {
    return false
  } finally {
    clearTimeout(timer)
  }
}

function copySelection(value: string): boolean {
  const previous = document.activeElement instanceof HTMLElement ? document.activeElement : null
  const selection = window.getSelection()
  const ranges = selection ? Array.from({ length: selection.rangeCount }, (_, i) => selection.getRangeAt(i).cloneRange()) : []
  const input = document.createElement('textarea')
  input.value = value
  input.readOnly = true
  input.tabIndex = -1
  input.style.cssText = 'position:fixed;top:0;left:0;width:1px;height:1px;opacity:0;font-size:16px'
  // Elements outside the active modal are inert and cannot receive selection.
  const container = previous?.closest('dialog[open]') ?? Array.from(document.querySelectorAll('dialog[open]')).at(-1) ?? document.body
  container.appendChild(input)
  try {
    input.focus({ preventScroll: true })
    if (document.activeElement !== input) return false
    input.select()
    input.setSelectionRange(0, value.length)
    return document.execCommand('copy')
  } catch {
    return false
  } finally {
    input.remove()
    previous?.focus({ preventScroll: true })
    if (selection) {
      selection.removeAllRanges()
      for (const range of ranges) selection.addRange(range)
    }
  }
}
