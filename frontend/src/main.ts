import { createApp } from 'vue'
import './style.css'

const bindings = (window as Window & { go?: { chatwin?: { App?: unknown } } }).go
const root = bindings?.chatwin?.App ? import('./ChatWindow.vue') : import('./App.vue')
void root.then(({ default: app }) => createApp(app).mount('#app'))
