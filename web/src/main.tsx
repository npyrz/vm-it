import { createRoot } from 'react-dom/client'
import '@fontsource/departure-mono/latin-400.css'
import '@fontsource-variable/ibm-plex-sans/standard.css'
import '@xterm/xterm/css/xterm.css'
import './styles.css'
import { App } from './App'
import { applyLook } from './lib'

applyLook()
matchMedia('(prefers-color-scheme: dark)').addEventListener('change', applyLook)

createRoot(document.getElementById('root')!).render(<App />)
