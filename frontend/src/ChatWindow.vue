<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref } from 'vue'
import {
  AlwaysOnTop,
  GetState,
  ListProviders,
  ListTopics,
  NewChat,
  OpenConversation,
  Send,
  SetContext,
  SetProvider,
  Stop,
  ToggleAlwaysOnTop,
} from '../wailsjs/go/chatwin/App'
import type { chatwin, storage } from '../wailsjs/go/models'
import AppIcon from './components/AppIcon.vue'
import { EventsOn, Quit, WindowSetAlwaysOnTop } from '../wailsjs/runtime/runtime'

interface Query {
  name: string
  summary: string
  citations: { id: string; title: string }[]
}
interface Turn {
  question: string
  answer: string
  queries: Query[]
  incomplete: boolean
}

const state = ref<chatwin.State>()
const conversation = ref<{ id: string; title: string }>()
const providers = ref<chatwin.Provider[]>([])
const topics = ref<storage.Topic[]>([])
const turns = ref<Turn[]>([])
const draft = ref('')
const error = ref('')
const busy = ref(false)
const changing = ref(false)
const history = ref<HTMLElement>()
const editor = ref<HTMLTextAreaElement>()
const listeners: (() => void)[] = []
const last = computed(() => turns.value.at(-1))
// Same behaviour as the main window's "Siempre encima": the hint to the
// window system, then the compositor (mango) for the real thing. The window
// opens pinned; the same button unpins it.
const alwaysOnTop = ref(true)
async function toggleAlwaysOnTop() {
  const target = !alwaysOnTop.value
  WindowSetAlwaysOnTop(target)
  if (await ToggleAlwaysOnTop()) alwaysOnTop.value = target
}
const currentProvider = computed(() =>
  providers.value.find((p) => p.name === state.value?.provider),
)
const ready = computed(() => currentProvider.value?.ready === true)
const scopeValue = computed(() => {
  const scope = state.value?.scope
  return scope?.kind === 'topic' ? `topic:${scope.id}` : scope?.kind || 'all'
})
let revision = 0

function scroll() {
  void nextTick(() => history.value?.scrollTo({ top: history.value.scrollHeight }))
}

function reset(next: chatwin.State) {
  revision++
  state.value = next
  if (next.scope.kind === 'conversation') {
    conversation.value = { id: next.scope.id, title: next.title }
  }
  turns.value = []
  error.value = next.error
  busy.value = false
  draft.value = ''
}

onMounted(async () => {
  listeners.push(
    EventsOn('consult:reset', reset),
    EventsOn('consult:tool', (query: Query) => {
      if (busy.value && last.value) last.value.queries.push(query)
      scroll()
    }),
    EventsOn('consult:delta', (text: string) => {
      if (busy.value && last.value) last.value.answer += text
      scroll()
    }),
    EventsOn('consult:done', (incomplete: boolean) => {
      if (busy.value && last.value) last.value.incomplete = incomplete
      busy.value = false
      void nextTick(() => editor.value?.focus())
    }),
    EventsOn('consult:error', (message: string) => (error.value = message)),
    // Pinning on open can fail (the window never got focus): show it unpinned.
    EventsOn('consult:on-top', (on: boolean) => (alwaysOnTop.value = on)),
  )
  void AlwaysOnTop().then((on) => (alwaysOnTop.value = on))
  const initialRevision = revision
  try {
    const [next, available, savedTopics] = await Promise.all([
      GetState(),
      ListProviders(),
      ListTopics(),
    ])
    providers.value = available
    topics.value = savedTopics || []
    if (initialRevision === revision) reset(next)
  } catch (cause) {
    error.value = String(cause)
  }
})
onUnmounted(() => listeners.forEach((off) => off()))

async function send() {
  const question = draft.value.trim()
  if (!question || !ready.value || busy.value || changing.value) return
  const sendingRevision = revision
  const index = turns.value.length
  error.value = ''
  draft.value = ''
  busy.value = true
  turns.value.push({ question, answer: '', queries: [], incomplete: false })
  scroll()
  try {
    await Send(question)
  } catch (cause) {
    if (sendingRevision !== revision) return
    turns.value.splice(index, 1)
    error.value = `${currentProvider.value?.label || state.value?.provider}: ${String(cause)}`
    draft.value = question
    busy.value = false
  }
}

function onComposerKey(event: KeyboardEvent) {
  if (event.key === 'Enter' && !event.shiftKey && !event.isComposing) {
    event.preventDefault()
    void send()
  }
}

async function changeScope(event: Event) {
  const select = event.target as HTMLSelectElement
  const value = select.value
  if (value === scopeValue.value) return
  changing.value = true
  const before = revision
  try {
    const next =
      value === 'all'
        ? await SetContext('all', '')
        : value === 'conversation' && conversation.value
          ? await SetContext('conversation', conversation.value.id)
          : await SetContext('topic', value.slice(6))
    if (before === revision) reset(next)
  } catch (cause) {
    select.value = scopeValue.value
    error.value = String(cause)
  } finally {
    changing.value = false
  }
}

async function changeProvider(event: Event) {
  const select = event.target as HTMLSelectElement
  try {
    const next = await SetProvider(select.value)
    if (state.value) state.value.provider = next.provider
    error.value = ''
  } catch (cause) {
    select.value = state.value?.provider || ''
    error.value = String(cause)
  }
}

async function action(run: () => Promise<void>) {
  try {
    await run()
  } catch (cause) {
    error.value = String(cause)
  }
}

// Render only supported Markdown as Vue nodes, never interpret provider HTML
// or navigate to model-supplied URLs. The special link opens Sonara by ID.
function markdown(text: string) {
  const pattern =
    /```(?:[\w+-]*\n)?([\s\S]*?)```|`([^`\n]+)`|\*\*([^*\n]+)\*\*|\[([^\]\n]+)\]\(sonara-session:([\w.-]+)\)|^[-*] /gm
  const parts: { kind: string; text: string; id?: string }[] = []
  let end = 0
  for (const match of text.matchAll(pattern)) {
    if (match.index > end) parts.push({ kind: 'text', text: text.slice(end, match.index) })
    if (match[1] !== undefined) parts.push({ kind: 'pre', text: match[1] })
    else if (match[2]) parts.push({ kind: 'code', text: match[2] })
    else if (match[3]) parts.push({ kind: 'strong', text: match[3] })
    else if (match[4]) parts.push({ kind: 'link', text: match[4], id: match[5] })
    else parts.push({ kind: 'text', text: '• ' })
    end = match.index + match[0].length
  }
  if (end < text.length) parts.push({ kind: 'text', text: text.slice(end) })
  return parts
}
</script>

<template>
  <main class="shell consultation" aria-label="Consulta de conversaciones">
    <header class="topbar consultation-heading">
      <span class="brand"><img class="brand-mark" src="/sonara-logo.png" alt="" /> CONSULTA</span>
      <span class="consultation-actions">
        <button
          type="button"
          class="overlay-button"
          :disabled="!state"
          aria-label="Nuevo chat"
          title="Nuevo chat"
          @click="action(NewChat)"
        >
          <AppIcon name="chat-new" :size="16" />
        </button>
        <button
          type="button"
          class="overlay-button"
          :class="{ active: alwaysOnTop }"
          :aria-pressed="alwaysOnTop"
          aria-label="Siempre encima"
          :title="
            alwaysOnTop ? 'Fijada encima · clic para soltar' : 'Fijar encima de otras ventanas'
          "
          @click="toggleAlwaysOnTop"
        >
          <AppIcon name="pin" :size="15" />
        </button>
        <!-- The window manager may draw no title bar, so the window closes itself.
             Only this process ends; the main window keeps running. -->
        <button
          type="button"
          class="dialog-close"
          aria-label="Cerrar consulta"
          title="Cerrar consulta"
          @click="Quit()"
        >
          <AppIcon name="close" :size="15" />
        </button>
      </span>
    </header>
    <section class="settings-section consultation-options" aria-label="Opciones de consulta">
      <label>
        Contexto
        <select :value="scopeValue" :disabled="!state || changing" @change="changeScope">
          <option value="all">Todas las conversaciones</option>
          <option v-if="conversation" value="conversation">
            {{ conversation.title }}
          </option>
          <option v-for="topic in topics" :key="topic.id" :value="`topic:${topic.id}`">
            {{ topic.name }}
          </option>
          <option
            v-if="state?.scope.kind === 'topic' && !topics.some((t) => t.id === state?.scope.id)"
            :value="scopeValue"
          >
            {{ state.title }}
          </option>
        </select>
      </label>
      <label>
        Proveedor
        <select :value="state?.provider" :disabled="!state || busy" @change="changeProvider">
          <option v-if="state?.provider && !currentProvider" :value="state.provider" disabled>
            {{ state.provider }} (no compatible)
          </option>
          <option
            v-for="provider in providers"
            :key="provider.name"
            :value="provider.name"
            :disabled="!provider.ready"
          >
            {{ provider.label }}{{ provider.ready ? '' : ' (sin configurar)' }}
          </option>
        </select>
      </label>
    </section>
    <section class="panel consultation-panel">
      <p v-if="state && !ready && !error" class="session-hint consultation-note" role="status">
        {{ currentProvider?.label || state.provider || 'El proveedor de texto' }} no está
        configurado para consulta. Elegí un proveedor disponible o configuralo en Ajustes de Sonara.
      </p>
      <p v-if="error" class="session-hint consultation-note" role="alert">{{ error }}</p>
      <div
        ref="history"
        class="messages consultation-history"
        role="log"
        aria-label="Chat temporal"
      >
        <p v-if="!turns.length" class="session-hint consultation-empty">
          Preguntá sobre tus conversaciones guardadas. Este chat es temporal y sólo puede leer.
        </p>
        <template v-for="(turn, i) in turns" :key="i">
          <article class="message user">
            <div class="message-role">Vos</div>
            <div class="message-content consultation-text">{{ turn.question }}</div>
          </article>
          <article class="message">
            <div class="message-role">Sonara</div>
            <div
              v-if="turn.queries.length"
              class="consultation-queries"
              aria-label="Consultas hechas"
            >
              <div
                v-for="(query, j) in turn.queries"
                :key="j"
                class="ghost-button consultation-chip"
              >
                <span>{{ query.summary }}</span>
                <button
                  v-for="citation in query.citations"
                  :key="citation.id"
                  class="citation"
                  type="button"
                  @click="action(() => OpenConversation(citation.id))"
                >
                  {{ citation.title || 'Conversación sin título' }}
                </button>
              </div>
            </div>
            <div class="message-content consultation-text">
              <template v-for="(part, j) in markdown(turn.answer)" :key="j">
                <strong v-if="part.kind === 'strong'">{{ part.text }}</strong>
                <code v-else-if="part.kind === 'code'">{{ part.text }}</code>
                <pre v-else-if="part.kind === 'pre'"><code>{{ part.text }}</code></pre>
                <button
                  v-else-if="part.id"
                  type="button"
                  class="citation"
                  @click="action(() => OpenConversation(part.id!))"
                >
                  {{ part.text }}
                </button>
                <template v-else>{{ part.text }}</template>
              </template>
              <span v-if="busy && i === turns.length - 1 && !turn.answer">Consultando…</span>
            </div>
            <p v-if="turn.incomplete" class="session-hint">
              Respuesta incompleta: se alcanzó el límite de consultas.
            </p>
          </article>
        </template>
      </div>
      <form class="composer consultation-composer" @submit.prevent="send">
        <textarea
          ref="editor"
          v-model="draft"
          aria-label="Pregunta"
          placeholder="Preguntá sobre tus conversaciones…"
          rows="2"
          :disabled="!ready || changing"
          @keydown="onComposerKey"
        />
        <button v-if="busy" type="button" class="ghost-button" @click="action(Stop)">
          Detener
        </button>
        <button
          v-else
          type="submit"
          class="ghost-button"
          :disabled="!ready || !draft.trim() || changing"
        >
          Enviar
        </button>
      </form>
    </section>
  </main>
</template>

<style scoped>
.consultation {
  height: 100vh;
  display: flex;
  flex-direction: column;
}
.consultation .ghost-button {
  font-size: 12px;
}
.consultation-heading {
  flex: none;
  justify-content: space-between;
  padding: 0 16px;
}
.consultation-actions {
  display: flex;
  gap: 2px;
  align-items: center;
}
.consultation-options {
  display: flex;
  gap: 12px;
  margin: 14px 16px 0;
  padding: 0;
  border-top: 0;
}
.consultation-options label {
  display: flex;
  flex: 1;
  flex-direction: column;
  min-width: 0;
  gap: 6px;
  color: var(--text-2);
  font-size: 12px;
  font-weight: 600;
}
.consultation-options select {
  align-self: stretch;
  width: 100%;
}
.consultation-panel {
  display: flex;
  flex-direction: column;
  flex: 1;
  min-height: 0;
  margin: 12px 16px 16px;
}
.consultation-history {
  flex: 1;
  min-height: 0;
  overflow: auto;
  padding: 12px;
}
.consultation-note {
  margin: 12px 14px 0;
  color: var(--text-3);
  font:
    13px Manrope,
    sans-serif;
  line-height: 1.55;
}
.consultation-empty {
  max-width: 46ch;
  margin: 18px auto 0;
  color: var(--text-3);
  text-align: center;
  font:
    13px Manrope,
    sans-serif;
  line-height: 1.6;
}
.consultation-text {
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
.consultation-queries {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin: 6px 0;
}
.consultation-chip {
  display: inline-flex;
  flex-wrap: wrap;
  gap: 6px;
  height: auto;
  min-width: 0;
  overflow-wrap: anywhere;
}
.citation {
  background: transparent;
  color: inherit;
  padding: 0;
  font: inherit;
  text-decoration: underline;
}
.consultation-composer {
  display: flex;
  align-items: center;
  gap: 8px;
  margin: 0 12px 12px;
}
.consultation-composer textarea {
  flex: 1;
  min-width: 0;
  padding-right: 14px;
}
</style>
