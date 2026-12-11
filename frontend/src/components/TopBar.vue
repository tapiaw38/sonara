<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import type { AudioSourceOption } from '../types'
import AppIcon from './AppIcon.vue'

const props = defineProps<{
  view: 'copilot' | 'meeting' | 'practice'
  assistantMode: string
  statusClass: string
  statusLabel: string
  alwaysOnTop: boolean
  audioGuessing: boolean
  audioCandidates: number
  audioSources: AudioSourceOption[]
  selectedAudioSource: string
  audioSourceMessage: string
}>()

const emit = defineEmits<{
  (event: 'select-mode', mode: string): void
  (event: 'show-meeting'): void
  (event: 'show-practice'): void
  (event: 'open-settings'): void
  (event: 'open-consumption'): void
  (event: 'open-consultation'): void
  (event: 'toggle-always-on-top'): void
  (event: 'refresh-audio-sources'): void
  (event: 'select-audio-source', target: string): void
}>()

const compact = defineModel<boolean>('compact', { default: false })
const ghost = defineModel<boolean>('ghost', { default: false })
const opacityPercent = defineModel<number>('opacityPercent', { default: 22 })

const showAudioSources = ref(false)

// The four copilot modes live behind one tab: the bar stays short and the
// tab still says which mode is on.
const copilotModes = [
  { id: 'interview', label: 'En vivo', hint: 'Respuestas para tu entrevista' },
  { id: 'daily', label: 'Reunión', hint: 'Ayuda en reuniones del día a día' },
  { id: 'coding', label: 'Coding', hint: 'Problemas técnicos y de código' },
  { id: 'coaching', label: 'Coaching', hint: 'Feedback sobre tus respuestas' },
]
const currentMode = computed(
  () => copilotModes.find((mode) => mode.id === props.assistantMode) ?? copilotModes[0],
)
const modeMenu = ref(false)
const modeMenuEl = ref<HTMLElement | null>(null)

function chooseMode(id: string) {
  modeMenu.value = false
  emit('select-mode', id)
}

const audioButtonEl = ref<HTMLElement | null>(null)
const audioPopoverEl = ref<HTMLElement | null>(null)

// One listener closes whichever floating panel the click or Escape left.
function closeModeMenu(event: Event) {
  const escape = event instanceof KeyboardEvent && event.key === 'Escape'
  if (event instanceof KeyboardEvent && !escape) return
  const target = event.target as Node
  if (escape || !modeMenuEl.value?.contains(target)) modeMenu.value = false
  if (escape || !(audioButtonEl.value?.contains(target) || audioPopoverEl.value?.contains(target)))
    showAudioSources.value = false
}
onMounted(() => {
  document.addEventListener('pointerdown', closeModeMenu)
  document.addEventListener('keydown', closeModeMenu)
})
onBeforeUnmount(() => {
  document.removeEventListener('pointerdown', closeModeMenu)
  document.removeEventListener('keydown', closeModeMenu)
})

function setOpacity(value: string | number) {
  opacityPercent.value = Number(value)
  localStorage.setItem('sonara-opacity', String(opacityPercent.value))
}

function toggleAudioSources() {
  showAudioSources.value = !showAudioSources.value
  if (showAudioSources.value) emit('refresh-audio-sources')
}
</script>

<template>
  <header class="topbar">
    <div class="brand">
      <img class="brand-mark" src="/sonara-logo.png" alt="" /><span>SONARA</span>
    </div>
    <nav class="product-nav" aria-label="Modo de trabajo">
      <div ref="modeMenuEl" class="nav-copilot" :class="{ active: view === 'copilot' }">
        <button
          class="nav-copilot-main"
          title="Copiloto"
          aria-label="Copiloto"
          @click="chooseMode(currentMode.id)"
        >
          <svg
            class="nav-icon"
            width="16"
            height="16"
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            stroke-width="2"
            stroke-linecap="round"
            stroke-linejoin="round"
            aria-hidden="true"
          >
            <path d="M12 3l1.9 4.6L18.5 9.5l-4.6 1.9L12 16l-1.9-4.6L5.5 9.5l4.6-1.9L12 3Z" />
            <path d="M19 15l.8 1.9 1.9.8-1.9.8L19 20.4l-.8-1.9-1.9-.8 1.9-.8L19 15Z" />
          </svg>
          <span class="nav-mode">{{ currentMode.label }}</span>
        </button>
        <button
          class="nav-copilot-toggle"
          :aria-expanded="modeMenu"
          aria-haspopup="menu"
          title="Cambiar modo del copiloto"
          @click="modeMenu = !modeMenu"
        >
          <AppIcon name="chevron" :size="13" :class="{ open: modeMenu }" />
        </button>
        <div v-if="modeMenu" class="mode-menu" role="menu">
          <button
            v-for="mode in copilotModes"
            :key="mode.id"
            role="menuitemradio"
            :aria-checked="view === 'copilot' && mode.id === assistantMode"
            :class="{ current: mode.id === currentMode.id }"
            @click="chooseMode(mode.id)"
          >
            <strong>{{ mode.label }}</strong><small>{{ mode.hint }}</small>
          </button>
        </div>
      </div>
      <button
        :class="{ active: view === 'meeting' }"
        title="Transcribir"
        aria-label="Transcribir"
        @click="emit('show-meeting')"
      >
        <svg
          class="nav-icon"
          width="16"
          height="16"
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          stroke-width="2"
          stroke-linecap="round"
          stroke-linejoin="round"
          aria-hidden="true"
        >
          <path d="M3 10v4M7 6v12M11 3v18M15 8v8M19 5v14" />
        </svg>
      </button>
      <button
        :class="{ active: view === 'practice' }"
        title="Práctica"
        aria-label="Práctica"
        @click="emit('show-practice')"
      >
        <svg
          class="nav-icon"
          width="16"
          height="16"
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          stroke-width="2"
          stroke-linecap="round"
          stroke-linejoin="round"
          aria-hidden="true"
        >
          <rect x="9" y="3" width="6" height="11" rx="3" />
          <path d="M5 11a7 7 0 0 0 14 0M12 18v3M9 21h6" />
        </svg>
      </button>
      <!-- An action, not a view: it opens its own window and never shows as
           the active tab. -->
      <button
        class="nav-action"
        title="Consultar conversaciones"
        aria-label="Consultar conversaciones"
        @click="emit('open-consultation')"
      >
        <svg
          class="nav-icon"
          width="16"
          height="16"
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          stroke-width="2"
          stroke-linecap="round"
          stroke-linejoin="round"
          aria-hidden="true"
        >
          <path d="M21 12a8 8 0 0 1-11.6 7.1L4 20l.9-5.4A8 8 0 1 1 21 12Z" />
          <path d="M8.5 11h7M8.5 14.5h4" />
        </svg>
      </button>
    </nav>
    <div class="meeting-state">
      <span class="status-dot" :class="statusClass"></span>{{ statusLabel }}
    </div>
    <div class="overlay-controls">
      <button
        class="overlay-button settings-button"
        title="Configuración"
        aria-label="Configuración"
        @click="emit('open-settings')"
      >
        <AppIcon name="settings" :size="15" />
      </button>
      <button
        class="overlay-button"
        title="Consumo"
        aria-label="Consumo"
        @click="emit('open-consumption')"
      >
        <AppIcon name="chart" :size="15" />
      </button>
      <button
        class="overlay-button"
        :class="{ active: compact }"
        title="Modo compacto"
        aria-label="Modo compacto"
        :aria-pressed="compact"
        @click="compact = !compact"
      >
        <AppIcon :name="compact ? 'expand' : 'compact'" :size="15" />
      </button>
      <button
        class="overlay-button"
        :class="{ active: ghost }"
        title="Modo casi invisible"
        aria-label="Modo casi invisible"
        :aria-pressed="ghost"
        @click="ghost = !ghost"
      >
        <AppIcon name="ghost" :size="15" />
      </button>
      <label v-if="ghost" class="opacity-control" title="Opacidad"
        ><input
          type="range"
          min="5"
          max="100"
          :value="opacityPercent"
          @input="setOpacity(($event.target as HTMLInputElement).value)"
        /><span>{{ opacityPercent }}%</span></label
      >
      <button
        class="overlay-button"
        :class="{ active: alwaysOnTop }"
        title="Siempre encima"
        aria-label="Siempre encima"
        :aria-pressed="alwaysOnTop"
        @click="emit('toggle-always-on-top')"
      >
        <AppIcon name="pin" :size="15" />
      </button>
      <button
        ref="audioButtonEl"
        class="overlay-button audio-source-top-control"
        :class="{ guessing: audioGuessing }"
        :title="
          audioGuessing
            ? `Fuente de audio: adivinando entre ${audioCandidates} posibles, revisá`
            : 'Fuente de audio'
        "
        aria-label="Elegir fuente de audio"
        aria-haspopup="dialog"
        :aria-expanded="showAudioSources"
        @click="toggleAudioSources"
      >
        <AppIcon name="audio" :size="15" />
      </button>
    </div>
    <div
      v-if="showAudioSources"
      ref="audioPopoverEl"
      class="audio-source-popover"
      role="dialog"
      aria-label="Fuente de audio"
    >
      <label for="audio-source-popover-select">Fuente de audio</label>
      <div class="audio-source-controls">
        <select
          id="audio-source-popover-select"
          :value="selectedAudioSource"
          @change="emit('select-audio-source', ($event.target as HTMLSelectElement).value)"
        >
          <option value="">Automática</option>
          <option v-for="source in audioSources" :key="source.target" :value="source.target">
            {{ source.label }} · #{{ source.target }}{{ source.running ? ' · activo' : '' }}
          </option>
        </select>
        <button
          title="Actualizar fuentes"
          aria-label="Actualizar fuentes de audio"
          @click="emit('refresh-audio-sources')"
        >
          <AppIcon name="refresh" :size="13" />
        </button>
      </div>
      <small v-if="audioGuessing" class="audio-source-hint guessing"
        >Hay {{ audioCandidates }} fuentes de audio posibles; Sonara eligió una adivinando. Revisá
        si es la correcta.</small
      >
      <small v-if="audioSourceMessage" class="audio-source-hint">{{ audioSourceMessage }}</small>
    </div>
  </header>
</template>
