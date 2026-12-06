// Artwork colours (setting "artworkColors"):
//   'headers'  Now Playing's backdrop and the album/playlist/artist headers take colour from the cover;
//   'app'      the same, and the whole app's accent follows the song while one is loaded;
//   'off'      no colour from artwork.
// The 'app' accent is made in one place, accentFrom() below, so it can be swapped for GoobKit's palette generator
// once the suite theme exists. It only sets tokens on this page (never a shared theme file), and keeps contrast:
// white (--on-accent) on --accent at least 4.5:1, and --accent-text at least 4.5:1 on the window's backgrounds, in
// light and in dark.
import { settings } from './settings.svelte.js'

/** Whether headers (and Now Playing) take colour from the cover. Reactive in a template or $derived. */
export const artworkColorsOn = () => settings.artworkColors !== 'off'

// --- colour maths (sRGB, WCAG relative luminance) ---

const lin = (c) => ((c /= 255) <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4)
const luminance = ({ r, g, b }) => 0.2126 * lin(r) + 0.7152 * lin(g) + 0.0722 * lin(b)

function toHsl({ r, g, b }) {
  r /= 255; g /= 255; b /= 255
  const max = Math.max(r, g, b), min = Math.min(r, g, b), l = (max + min) / 2
  if (max === min) return { h: 0, s: 0, l }
  const d = max - min
  const s = l > 0.5 ? d / (2 - max - min) : d / (max + min)
  const h = max === r ? (g - b) / d + (g < b ? 6 : 0) : max === g ? (b - r) / d + 2 : (r - g) / d + 4
  return { h: h / 6, s, l }
}
function fromHsl({ h, s, l }) {
  const f = (n) => {
    const k = (n + h * 12) % 12
    const a = s * Math.min(l, 1 - l)
    return Math.round(255 * (l - a * Math.max(-1, Math.min(k - 3, 9 - k, 1))))
  }
  return { r: f(0), g: f(8), b: f(4) }
}

// The lightness (same hue and saturation) whose luminance is closest to `target` on the wanted side: luminance
// grows with HSL lightness, so a binary search finds it.
function withLuminance(hsl, target, darker) {
  let lo = 0, hi = 1
  for (let i = 0; i < 20; i++) {
    const mid = (lo + hi) / 2
    if (luminance(fromHsl({ ...hsl, l: mid })) > target) hi = mid
    else lo = mid
  }
  return fromHsl({ ...hsl, l: darker ? lo : hi })
}

// Luminance limits for 4.5:1, with a margin for the hover fills drawn under text:
//  white on the accent: (1.05) / (L + 0.05) >= 4.5   ->  L <= 0.183; 0.17 keeps hover/pressed darker still fine.
//  accent text on light backgrounds (white, --surface, under --hover ~ #f4f4f4): L <= 0.16.
//  accent text on dark backgrounds (up to #2c2c2e under --hover, L ~0.04): L >= 0.37.
const FILL_MAX = 0.17
const TEXT_LIGHT_MAX = 0.16
const TEXT_DARK_MIN = 0.37

const css = ({ r, g, b }) => `rgb(${r} ${g} ${b})`

/**
 * The accent tokens for a cover colour, for light and dark, or null when the cover is too grey to give one (the
 * suite's accent stays then). The one function to replace with GoobKit's palette generator.
 */
export function accentFrom(rgb) {
  if (!rgb) return null
  const hsl = toHsl(rgb)
  if (hsl.s < 0.18 || hsl.l < 0.06 || hsl.l > 0.96) return null
  // A fill that is neither washed out nor muddy: saturation at least 45%, lightness kept in a middle band, then
  // darkened only as far as white text on it needs.
  const base = { h: hsl.h, s: Math.max(hsl.s, 0.45), l: Math.min(Math.max(hsl.l, 0.34), 0.56) }
  let fill = fromHsl(base)
  if (luminance(fill) > FILL_MAX) fill = withLuminance(base, FILL_MAX, true)
  let textLight = fromHsl(base)
  if (luminance(textLight) > TEXT_LIGHT_MAX) textLight = withLuminance(base, TEXT_LIGHT_MAX, true)
  let textDark = fromHsl(base)
  if (luminance(textDark) < TEXT_DARK_MIN) textDark = withLuminance(base, TEXT_DARK_MIN, false)
  return {
    light: { accent: css(fill), text: css(textLight) },
    dark: { accent: css(fill), text: css(textDark) },
  }
}

// --- applying it ---

// The page's tokens read these variables while <html data-art> is set (see the style injected below), per theme.
const STYLE = `
:root[data-art] { --accent: var(--art-accent-light); --accent-text: var(--art-accent-text-light); }
:root[data-art][data-theme="dark"] { --accent: var(--art-accent-dark); --accent-text: var(--art-accent-text-dark); }
@media (prefers-color-scheme: dark) {
  :root[data-art]:not([data-theme="light"]) { --accent: var(--art-accent-dark); --accent-text: var(--art-accent-text-dark); }
}`

const root = () => document.documentElement
const reduceMotion = () => window.matchMedia('(prefers-reduced-motion: reduce)').matches

function write(rgb) {
  const t = accentFrom(rgb)
  if (!t) return false
  const s = root().style
  s.setProperty('--art-accent-light', t.light.accent)
  s.setProperty('--art-accent-text-light', t.light.text)
  s.setProperty('--art-accent-dark', t.dark.accent)
  s.setProperty('--art-accent-text-dark', t.dark.text)
  root().dataset.art = ''
  return true
}
function clear() {
  delete root().dataset.art
  for (const k of ['light', 'text-light', 'dark', 'text-dark']) root().style.removeProperty(`--art-accent-${k}`)
}

// The suite accent as a colour, to fade from and back to.
function suiteColour() {
  const had = 'art' in root().dataset
  if (had) delete root().dataset.art
  const probe = document.createElement('span')
  probe.style.color = 'var(--accent)'
  probe.style.display = 'none'
  document.body.appendChild(probe)
  const m = getComputedStyle(probe).color.match(/[\d.]+/g)
  probe.remove()
  if (had) root().dataset.art = ''
  return m ? { r: +m[0], g: +m[1], b: +m[2] } : null
}

// A short cross-fade: the cover colour moves from the old one to the new one over 400 ms (a few dozen style
// writes on a song change, nothing in between).
let shown = null // the colour applied now (null: suite accent)
let anim = 0
let live = null // mid-fade: the colour written last, so a new fade starts from it
function fadeTo(target) {
  cancelAnimationFrame(anim)
  const from = live ?? shown ?? suiteColour()
  const to = target ?? suiteColour()
  if (!from || !to || reduceMotion()) return finish(target)
  const t0 = performance.now()
  const step = (now) => {
    const k = Math.min(1, (now - t0) / 400)
    const e = 1 - (1 - k) ** 3
    const mix = { r: from.r + (to.r - from.r) * e, g: from.g + (to.g - from.g) * e, b: from.b + (to.b - from.b) * e }
    // Mid-fade the colour can pass through a grey that accentFrom refuses; then keep the last one written.
    live = { r: Math.round(mix.r), g: Math.round(mix.g), b: Math.round(mix.b) }
    write(live)
    if (k < 1) anim = requestAnimationFrame(step)
    else finish(target)
  }
  anim = requestAnimationFrame(step)
}
function finish(target) {
  live = null
  shown = target && write(target) ? target : null
  if (!shown) clear()
}

let styled = false
/**
 * Sets the app's accent from a cover colour (null: back to the suite accent), with the cross-fade. A colour too
 * grey to give an accent counts as null. The main window calls it when the song or the setting changes.
 */
export function showArtAccent(rgb) {
  if (!styled) {
    styled = true
    const style = document.createElement('style')
    style.textContent = STYLE
    document.head.appendChild(style)
  }
  const usable = accentFrom(rgb) ? rgb : null
  if (usable || shown) fadeTo(usable)
}
