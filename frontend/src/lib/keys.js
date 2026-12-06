// The main window's keyboard shortcuts: one table, used both to handle the keys and to list them in the
// shortcuts sheet (Cmd+/). "Mod" is Cmd on the Mac and Ctrl elsewhere (GoobKit's formatShortcut draws it).

/** Shortcuts as shown in the sheet, in groups. `keys` are formatShortcut specs, or plain names. */
export const shortcutGroups = [
  {
    title: 'Playback',
    items: [
      { keys: ['Space'], label: 'Play or pause' },
      { keys: ['Mod+→'], label: 'Next song' },
      { keys: ['Mod+←'], label: 'Previous song' },
    ],
  },
  {
    title: 'Window',
    items: [
      { keys: ['Mod+F', 'Mod+K'], label: 'Search' },
      { keys: ['Mod+['], label: 'Back' },
      { keys: ['Mod+]'], label: 'Forward' },
      { keys: ['Mod+L'], label: 'Show or hide the lyrics' },
      { keys: ['Mod+U'], label: 'Show or hide the queue' },
      { keys: ['Mod+,'], label: 'Settings' },
      { keys: ['Mod+/'], label: 'Keyboard shortcuts' },
      { keys: ['Esc'], label: 'Close Now Playing or Settings' },
    ],
  },
  {
    title: 'Queue',
    items: [
      { keys: ['↑', '↓'], label: 'Move between songs' },
      { keys: ['Enter'], label: 'Play the song' },
      { keys: ['Alt+↑', 'Alt+↓'], label: 'Move the song up or down' },
      { keys: ['Delete'], label: 'Remove the song' },
    ],
  },
]

/**
 * The command for a key press with the platform's modifier, or null. Only plain Mod+key presses count (no Alt, no
 * Shift except where the key needs it), so the system's and the fields' own shortcuts stay theirs.
 */
export function modCommand(e, mac) {
  const mod = mac ? e.metaKey && !e.ctrlKey : e.ctrlKey && !e.metaKey
  if (!mod || e.altKey) return null
  const k = e.key.length === 1 ? e.key.toLowerCase() : e.key
  return (
    {
      ',': 'settings',
      f: 'search',
      k: 'search',
      '[': 'back',
      ']': 'forward',
      l: 'lyrics',
      u: 'queue',
      '/': 'shortcuts',
      '?': 'shortcuts',
      ArrowLeft: 'previous',
      ArrowRight: 'next',
    }[k] ?? null
  )
}
