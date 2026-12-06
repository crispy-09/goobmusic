// Where the main window is: a pane from the sidebar, and on top of it the pages opened from there (an artist, an
// album, a playlist). Back pops a page; choosing a pane in the sidebar starts from that pane again.
export const nav = $state({
  pane: 'albums',
  stack: [], // [{ kind: 'album' | 'artist' | 'playlist', id, title }]
  albumSort: 'alphabeticalByName',
  query: '',
})

export function go(pane) {
  nav.pane = pane
  nav.stack = []
}

export function open(page) {
  const top = nav.stack.at(-1)
  if (top && top.kind === page.kind && top.id === page.id) return
  nav.stack.push(page)
}

export function back() {
  nav.stack.pop()
}
