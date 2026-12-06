// Scroll kept per history entry: put use:keepScroll={route} on a view's scrolling element. Going back to an entry
// puts the scroll where it was left. The content often arrives after the element mounts (library calls, virtual
// lists), so the position is put back as soon as the element is tall enough, or given up on after 2 s.
import { rememberScroll, restoredScroll } from './nav.svelte.js'

export function keepScroll(node, route) {
  let r = route
  let restoring = 0
  let ro = null
  let giveUp = 0

  function stopRestoring() {
    ro?.disconnect()
    ro = null
    clearTimeout(giveUp)
  }

  function restore() {
    const want = restoredScroll(r)
    stopRestoring()
    if (!want) return
    const tryNow = () => {
      if (node.scrollHeight - node.clientHeight >= want) {
        restoring = want
        node.scrollTop = want
        stopRestoring()
      }
    }
    tryNow()
    if (node.scrollTop === want) return
    ro = new ResizeObserver(tryNow)
    ro.observe(node)
    for (const c of node.children) ro.observe(c)
    giveUp = setTimeout(stopRestoring, 2000)
  }

  function onScroll() {
    // The scroll event of our own restore isn't the user's.
    if (restoring && Math.abs(node.scrollTop - restoring) < 1) { restoring = 0; return }
    restoring = 0
    stopRestoring()
    rememberScroll(r, node.scrollTop)
  }

  node.addEventListener('scroll', onScroll, { passive: true })
  restore()
  return {
    update(next) {
      if (next === r) return
      r = next
      restore()
    },
    destroy() {
      stopRestoring()
      node.removeEventListener('scroll', onScroll)
    },
  }
}
