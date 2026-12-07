import '@goobkit/ui/tokens.css'
import '@goobkit/ui/base.css'
import './frame.css'
import { mount } from 'svelte'
import { Events, System } from '@wailsio/runtime'
import { followSuiteTheme } from '@goobkit/ui'
import { Service as SuiteTheme } from '../bindings/goobkit/theme/index.js'
import { loadSettings } from './lib/settings.svelte.js'
import App from './App.svelte'
import Panel from './Panel.svelte'

// One page, two surfaces: the main window loads "/", the macOS menu bar panel loads "/#panel".
const isPanel = location.hash === '#panel'
const root = document.documentElement
root.dataset.surface = isPanel ? 'panel' : 'window'
// On macOS the main window's title bar is hidden and the traffic lights sit over the sidebar. System.IsMac() can
// still be unset this early in a packaged build (the sidebar then slid under the traffic lights), so the web view's
// own user agent decides too.
const mac = System.IsMac() || /Macintosh/.test(navigator.userAgent)
if (mac && !isPanel) root.dataset.titlebar = 'inset'

await loadSettings().catch(() => {})
// Light or dark and the colour come from the suite theme shared by every Goob app (Settings > Appearance); pink is
// GoobMusic's own accent, for the "each app's own colour" choice and as the last fallback.
await followSuiteTheme({
  accent: 'pink',
  get: () => SuiteTheme.Get(),
  set: (change) => SuiteTheme.Set(change),
  subscribe: (fn) => Events.On('goob:theme', (e) => fn(e.data)),
}).catch(() => {})

mount(isPanel ? Panel : App, { target: document.getElementById('app') })
