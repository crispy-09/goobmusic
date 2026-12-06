// Colour taken from a cover: Now Playing's backdrop, page headers and (with artworkColors 'app') the accent.
// The cover is read once at 48 px through the app's /cover route (same origin, so the canvas may read it) and the
// answer is kept for the session. The colour is never used as-is for text or as a background under text: callers
// mix it with theme tokens (color-mix with --bg / --surface), so contrast comes from the theme.

const cache = new Map() // cover id -> Promise<{ r, g, b } | null>

/** The cover's characteristic colour: the average of its more saturated pixels (a grey cover gives its grey), or null. */
export function coverColor(id) {
  if (!id) return Promise.resolve(null)
  if (!cache.has(id)) {
    const p = read(id).catch(() => null)
    cache.set(id, p)
  }
  return cache.get(id)
}

function read(id) {
  return new Promise((resolve, reject) => {
    const img = new Image()
    img.decoding = 'async'
    img.onload = () => {
      const n = 24
      const c = document.createElement('canvas')
      c.width = c.height = n
      const g = c.getContext('2d', { willReadFrequently: true })
      g.drawImage(img, 0, 0, n, n)
      const d = g.getImageData(0, 0, n, n).data
      let r = 0, gr = 0, b = 0, w = 0, ar = 0, ag = 0, ab = 0
      for (let i = 0; i < d.length; i += 4) {
        const R = d[i], G = d[i + 1], B = d[i + 2]
        const max = Math.max(R, G, B), min = Math.min(R, G, B)
        const sat = max === 0 ? 0 : (max - min) / max
        // favour colourful, mid-bright pixels; near-black and near-white say little about a cover
        const light = max / 255
        const weight = sat * sat * (light > 0.12 && light < 0.97 ? 1 : 0.1)
        r += R * weight; gr += G * weight; b += B * weight; w += weight
        ar += R; ag += G; ab += B
      }
      const px = d.length / 4
      if (w < px * 0.02) resolve({ r: Math.round(ar / px), g: Math.round(ag / px), b: Math.round(ab / px) })
      else resolve({ r: Math.round(r / w), g: Math.round(gr / w), b: Math.round(b / w) })
    }
    img.onerror = reject
    img.src = `/cover/${encodeURIComponent(id)}?size=48`
  })
}

/** "r g b" for a CSS custom property used as rgb(var(--art-rgb)) / color-mix(in srgb, rgb(var(--art-rgb)) …). */
export const rgbVar = (c) => (c ? `${c.r} ${c.g} ${c.b}` : '')
