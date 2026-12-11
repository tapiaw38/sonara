import { createApp } from 'vue'
// Fonts ship with the app: it must look the same offline. Latin only covers
// Spanish and English.
import '@fontsource/manrope/latin-400.css'
import '@fontsource/manrope/latin-500.css'
import '@fontsource/manrope/latin-600.css'
import '@fontsource/manrope/latin-700.css'
import '@fontsource/manrope/latin-800.css'
import '@fontsource/dm-mono/latin-400.css'
import '@fontsource/dm-mono/latin-500.css'
import './style.css'

const host = window as Window & { go?: { chatwin?: { App?: unknown } }; __sonaraReady?: boolean }

async function mount() {
  // Native startup runs after Wails has accepted this window as the primary instance.
  if ('wails' in host && !host.__sonaraReady) {
    await new Promise<void>((resolve) => {
      host.addEventListener('sonara:ready', () => resolve(), { once: true })
    })
  }
  const { default: app } = host.go?.chatwin?.App
    ? await import('./ChatWindow.vue')
    : await import('./App.vue')
  createApp(app).mount('#app')
}

void mount()
