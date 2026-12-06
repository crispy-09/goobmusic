// Artwork colours (setting "artworkColors"):
//   'headers'  Now Playing's backdrop and the album/playlist/artist headers take colour from the cover;
//   'app'      the same, and the whole app's colour follows the song while one is loaded;
//   'off'      no colour from artwork.
// 'app' gives GoobKit's suite theme a local seed (setLocalSeed): the palette is made from the cover with the same
// generator and contrast checks as the suite's own colour, cross-fades, and is never written to the shared theme
// file, so other Goob apps keep the suite colour.
import { seedFromImage, setLocalSeed } from '@goobkit/ui'
import { settings } from './settings.svelte.js'
import { coverURL } from './util.js'

/** Whether headers (and Now Playing) take colour from the cover. Reactive in a template or $derived. */
export const artworkColorsOn = () => settings.artworkColors !== 'off'

let seq = 0
/** Follows the cover `id` with the app's colour ('app' mode), or goes back to the suite colour with null. */
export async function followCover(id) {
  const n = ++seq
  if (!id) return setLocalSeed(null)
  try {
    // Same-origin (/cover/), so the canvas may read it.
    const seed = await seedFromImage(coverURL(id, 128))
    if (n === seq) setLocalSeed(seed)
  } catch {
    if (n === seq) setLocalSeed(null)
  }
}
