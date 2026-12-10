export const isMac = typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test(navigator.userAgent)
export const modKey = isMac ? '⌘' : 'Ctrl'

/** True when a keyboard event comes from a text field, where global shortcuts must not fire. */
export function isTypingTarget(target: EventTarget | null): boolean {
  const t = target as HTMLElement | null
  if (!t) return false
  return t.isContentEditable || t.tagName === 'INPUT' || t.tagName === 'TEXTAREA' || t.tagName === 'SELECT'
}

/**
 * True while a layer above the page is open (a dialog, a menu, a picker): Escape closes that layer
 * first, not the sheet under it. Read when the key is pressed, before the layer unmounts.
 */
export function overlayOpen(): boolean {
  return !!document.querySelector('[role="dialog"],[role="alertdialog"],[data-radix-popper-content-wrapper]')
}
