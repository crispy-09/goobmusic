import '@goobkit/ui/tokens.css'
import '@goobkit/ui/base.css'
import { mount } from 'svelte'
import { System } from '@wailsio/runtime'
import { setAccent } from '@goobkit/ui'
import { loadSettings, followThemeSetting } from './lib/settings.svelte.js'
import App from './App.svelte'
import Panel from './Panel.svelte'

// Each app picks its accent once (GoobMessages blue, GoobLink teal, …).
setAccent('pink')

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
followThemeSetting()

mount(isPanel ? Panel : App, { target: document.getElementById('app') })
