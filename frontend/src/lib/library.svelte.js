// Library answers kept for the session (album lists can be long), and the likes changed here since they were
// fetched. Both are dropped when the account changes.
const cache = new Map()

/** The answer for `key`, fetched once with `fn`. A failed fetch isn't kept, so the next visit tries again. */
export function cached(key, fn) {
  if (!cache.has(key)) {
    const p = fn()
    cache.set(key, p)
    p.catch(() => cache.delete(key))
  }
  return cache.get(key)
}

export function forget(prefix) {
  for (const k of [...cache.keys()]) if (k.startsWith(prefix)) cache.delete(k)
}

// Likes changed in this session, by song id (the fetched lists keep their old `starred`).
export const likes = $state({})

export const isLiked = (song) => (song.id in likes ? likes[song.id] : !!song.starred)

export function forgetLibrary() {
  cache.clear()
  for (const k of Object.keys(likes)) delete likes[k]
}
