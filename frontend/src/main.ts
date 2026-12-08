import { createApp } from 'vue'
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
