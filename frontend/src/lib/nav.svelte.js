// Where the main window is. The content area shows one route at a time; Back and Forward walk a real history
// (buttons in the top bar, Cmd+[ / Cmd+], the mouse's back and forward buttons). Now Playing and Settings are
// full views over the content (`nav.overlay`); they are not history entries, and Esc closes them.
//
// A route is a plain object:
//   { view: 'home' }
//   { view: 'albums' } | { view: 'artists' } | { view: 'songs' } | { view: 'playlists' } | { view: 'liked' }
//   { view: 'search', q }                     the results page for a query
//   { view: 'album', id, title? }             title is shown while the page loads
//   { view: 'artist', id, title? }
//   { view: 'playlist', id, title? }
//   { view: 'shelf', kind, title }            "Show all" of a Home shelf (kind: an album list type)
//   { view: 'downloads' }                     what is downloaded and downloading
// Views not listed fall back to Home.

export const views = ['home', 'albums', 'artists', 'songs', 'playlists', 'liked', 'search', 'album', 'artist', 'playlist', 'shelf', 'downloads']

export const nav = $state({
  route: { view: 'home' },
  // entries behind and ahead of the current one; each keeps the scroll position it was left at
  past: [],
  future: [],
  overlay: null, // null | 'nowplaying' | 'settings'
  settingsPane: 'server', // the pane Settings opens at
})

// Scroll positions by history entry: a view's scroller calls `rememberScroll` / `restoredScroll` with its route.
const scrolls = new WeakMap()

export const sameRoute = (a, b) =>
  !!a && !!b && a.view === b.view && (a.id ?? '') === (b.id ?? '') && (a.q ?? '') === (b.q ?? '') && (a.kind ?? '') === (b.kind ?? '')

/** Opens a route as a new history entry (and closes Now Playing or Settings). Opening the route already shown does nothing. */
export function navigate(route) {
  nav.overlay = null
  if (!views.includes(route.view)) route = { view: 'home' }
  if (sameRoute(route, nav.route)) return
  nav.past.push(nav.route)
  if (nav.past.length > 100) nav.past.shift()
  nav.future = []
  nav.route = route
}

/** Replaces the current entry (a search query being typed changes the results page without piling up history). */
export function replace(route) {
  nav.route = route
}

export function back() {
  if (nav.overlay) return void (nav.overlay = null)
  if (!nav.past.length) return
  nav.future.push(nav.route)
  nav.route = nav.past.pop()
}

export function forward() {
  if (!nav.future.length) return
  nav.overlay = null
  nav.past.push(nav.route)
  nav.route = nav.future.pop()
}

export const canBack = () => nav.past.length > 0 || !!nav.overlay
export const canForward = () => nav.future.length > 0

export function openOverlay(which, pane) {
  if (which === 'settings' && pane) nav.settingsPane = pane
  nav.overlay = nav.overlay === which && !pane ? null : which
}

export function rememberScroll(route, top) {
  scrolls.set(route, top)
}
export function restoredScroll(route) {
  return scrolls.get(route) ?? 0
}
