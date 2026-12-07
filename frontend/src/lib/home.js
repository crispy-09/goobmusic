// Home's sections: what each is called, and the edits Edit Home and Settings > Home make to the "home" setting
// (an array of { id, on } in the order shown). A stored list is read through `homeSections`, so a section added
// in a later version still shows up (switched off, at the end) and an unknown id is dropped.
import { settings, setSetting, defaults } from './settings.svelte.js'

export const sectionInfo = {
  picks: { label: 'Quick picks', text: 'Songs picked at random, a page of them at a time.' },
  playlists: { label: 'Playlists', text: 'Your playlists as quick tiles.' },
  liked: { label: 'Liked', text: 'Liked songs and albums.' },
  newest: { label: 'Recently added', text: 'Albums new to the library.' },
  recent: { label: 'Recently played', text: 'Albums you played lately.' },
  frequent: { label: 'Most played', text: 'The albums you play most.' },
  random: { label: 'Random picks', text: 'A few albums picked at random, reshuffled when you like.' },
}

/** The sections in order, each { id, on, label, text }. */
export function homeSections() {
  const stored = Array.isArray(settings.home) ? settings.home : defaults.home
  const seen = new Set()
  const list = []
  for (const s of stored) {
    if (!s || !(s.id in sectionInfo) || seen.has(s.id)) continue
    seen.add(s.id)
    list.push({ id: s.id, on: !!s.on })
  }
  for (const id of Object.keys(sectionInfo)) if (!seen.has(id)) list.push({ id, on: false })
  return list.map((s) => ({ ...s, ...sectionInfo[s.id] }))
}

const save = (list) => setSetting('home', list.map(({ id, on }) => ({ id, on })))

export function setSectionOn(id, on) {
  save(homeSections().map((s) => (s.id === id ? { ...s, on } : s)))
}

/** Moves a section to `to` (an index in the full list). */
export function moveSection(id, to) {
  const list = homeSections()
  const from = list.findIndex((s) => s.id === id)
  if (from < 0) return
  to = Math.max(0, Math.min(list.length - 1, to))
  if (to === from) return
  const [s] = list.splice(from, 1)
  list.splice(to, 0, s)
  save(list)
}

export const resetHome = () => setSetting('home', defaults.home.map((s) => ({ ...s })))
