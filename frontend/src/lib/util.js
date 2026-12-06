// Small helpers the panes share.

/** The cover served by Go (never a server URL in the page). */
export const coverURL = (id, px = 300) => (id ? `/cover/${encodeURIComponent(id)}?size=${Math.round(px)}` : '')

/** 3725 s → "1 hr 2 min", 290 s → "5 min". */
export function longDuration(seconds) {
  if (seconds > 0 && seconds < 60) return `${Math.round(seconds)} sec`
  const m = Math.round((seconds || 0) / 60)
  if (m < 60) return `${m} min`
  const h = Math.floor(m / 60)
  return m % 60 ? `${h} hr ${m % 60} min` : `${h} hr`
}

export const plural = (n, one, many = one + 's') => `${Number(n).toLocaleString()} ${n === 1 ? one : many}`

/**
 * A short sentence for an error from Go. Wrapped details (after the first colon) and anything with an address in
 * it are left out: the window never shows raw errors with URLs.
 */
export function errorText(e, fallback = 'Something went wrong. Try again.') {
  let m = String(e?.message ?? e ?? '')
  try {
    const j = JSON.parse(m)
    if (j && typeof j.message === 'string') m = j.message
  } catch {}
  m = m.split(':')[0].trim()
  if (!m || /\/\/|https?|\d+\.\d+\.\d+/i.test(m) || m.length > 120) return fallback
  m = m[0].toUpperCase() + m.slice(1)
  return /[.!?]$/.test(m) ? m : m + '.'
}

/** Said wherever the server is reached over plain http. */
export const insecureText = 'This server is reached without encryption (http), so your login can be read on the network.'

/** Whether a key press is typing (in a field), so app shortcuts leave it alone. */
export function isTyping(e) {
  const t = e.target
  if (!(t instanceof HTMLElement)) return false
  return t.isContentEditable || ['INPUT', 'TEXTAREA', 'SELECT'].includes(t.tagName)
}

/** Space should press a focused button or switch, not toggle playback. */
export function spaceBelongsToTarget(e) {
  const t = e.target
  if (!(t instanceof HTMLElement)) return false
  if (isTyping(e) || t.tagName === 'BUTTON') return true
  return ['button', 'switch', 'slider', 'menu', 'menuitem', 'menuitemradio', 'radio', 'checkbox', 'tab'].includes(t.getAttribute('role') ?? '')
}
