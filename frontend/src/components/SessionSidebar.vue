<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import type { SessionRow } from '../types'
import type { storage } from '../../wailsjs/go/models'
import AppIcon from './AppIcon.vue'

const props = defineProps<{
  assistantModeLabel: string
  startedAt: string
  listening: boolean
  meetingLive: { state: string; sessionId: string; elapsedMs: number; at: number }
  practiceState: { label: string; active: boolean; turns: number }
  sessions: SessionRow[]
  topics: storage.Topic[]
  selectedTopic: string
  currentSessionId: string
  view: 'copilot' | 'meeting' | 'practice'
  meetingSessionId: string
  sessionMessage: string
}>()

const emit = defineEmits<{
  (event: 'new-session'): void
  (event: 'show-current'): void
  (event: 'continue-session', id: string): void
  (event: 'show-recording'): void
  (event: 'start-meeting'): void
  (event: 'new-practice'): void
  (event: 'open-session', id: string): void
  (event: 'consult', kind: 'topic' | 'conversation', id: string): void
  (event: 'remove-session', id: string): void
  (event: 'refresh-sessions'): void
  (event: 'select-topic', id: string): void
  (event: 'manage-topics'): void
  (event: 'set-session-topics', id: string, ids: string[]): void
  (event: 'rename-session', id: string, title: string): void
}>()

const sidebarWidth = defineModel<number>('sidebarWidth', { default: 225 })
const resizing = defineModel<boolean>('resizing', { default: false })

const sidebar = ref<HTMLElement | null>(null)
const sidebarDrag = ref<{ pointerId: number; startX: number; startWidth: number } | null>(null)
const showMobileSessions = ref(false)

// Sessions grouped by topic when no topic is picked. A session in two topics
// shows up in both groups; the "Sin tema" group holds the rest.
type Group = { id: string; name: string; rows: SessionRow[] }
const NO_TOPIC = ''

// Every launch opens a fresh session, so restarts leave empty ones behind.
// They stay hidden unless asked for; the one in use and one in a topic show.
const showEmpty = ref(false)
function isEmpty(row: SessionRow) {
  return (
    row.messages === 0 &&
    !row.topics?.length &&
    row.id !== props.currentSessionId &&
    !(row.mode === 'meeting' && row.id === props.meetingSessionId)
  )
}
const hiddenEmpty = computed(() => props.sessions.filter(isEmpty).length)
const visibleSessions = computed(() =>
  showEmpty.value ? props.sessions : props.sessions.filter((row) => !isEmpty(row)),
)

const groups = computed<Group[]>(() => {
  const sessions = visibleSessions.value
  if (props.selectedTopic) {
    const topic = props.topics.find((item) => item.id === props.selectedTopic)
    return [{ id: props.selectedTopic, name: topic?.name ?? '', rows: sessions }]
  }
  const result: Group[] = props.topics.map((topic) => ({
    id: topic.id,
    name: topic.name,
    rows: sessions.filter((row) => row.topics?.some((item) => item.id === topic.id)),
  }))
  result.push({
    id: NO_TOPIC,
    name: 'Sin tema',
    rows: sessions.filter((row) => !row.topics?.length),
  })
  return result.filter((group) => group.rows.length || group.id !== NO_TOPIC)
})

const collapsedKey = 'sonara-collapsed-topics'
const collapsed = ref<string[]>(JSON.parse(localStorage.getItem(collapsedKey) || '[]'))
function toggleGroup(id: string) {
  collapsed.value = collapsed.value.includes(id)
    ? collapsed.value.filter((item) => item !== id)
    : [...collapsed.value, id]
  localStorage.setItem(collapsedKey, JSON.stringify(collapsed.value))
}
const isCollapsed = (id: string) => !props.selectedTopic && collapsed.value.includes(id)

// The ⋯ menu of a topic badge: one open at a time, closed by a click
// elsewhere or Escape. A menu, not a single button, so more actions fit.
const topicMenu = ref('')
// The sidebar clips what overflows it, so an open menu shifts left as far as
// needed to stay inside.
const topicMenuShift = ref(0)
function toggleTopicMenu(event: MouseEvent, id: string) {
  topicMenu.value = topicMenu.value === id ? '' : id
  topicMenuShift.value = 0
  if (!topicMenu.value) return
  const anchor = (event.currentTarget as HTMLElement).closest('.topic-menu')
  void nextTick(() => {
    const menu = anchor?.querySelector<HTMLElement>('.topic-menu-options')
    const bounds = sidebar.value?.getBoundingClientRect()
    if (!menu || !bounds) return
    const rect = menu.getBoundingClientRect()
    topicMenuShift.value = Math.min(0, bounds.right - 8 - rect.right)
    topicMenuShift.value = Math.max(topicMenuShift.value, bounds.left + 8 - rect.left)
  })
}
function closeTopicMenu(event: FocusEvent) {
  const menu = event.currentTarget as HTMLElement
  if (!menu.contains(event.relatedTarget as Node | null)) topicMenu.value = ''
}
function askTopic(id: string) {
  topicMenu.value = ''
  emit('consult', 'topic', id)
}

function topicIDs(row: SessionRow) {
  return row.topics?.map((topic) => topic.id) ?? []
}

// Dragging a row onto a topic (a badge or a group) moves it there out of the
// group it was dragged from; with Ctrl held it is added and keeps the old one.
// Pointer events instead of HTML5 drag and drop: WebKitGTK's native drag is
// unreliable inside Wails, and this matches how the resizers already work.
type Drag = {
  pointerId: number
  row: SessionRow
  from: string
  startX: number
  startY: number
  x: number
  y: number
  active: boolean
  over: string | null
  copy: boolean
}
const drag = ref<Drag | null>(null)
let suppressClick = false

function startRowDrag(event: PointerEvent, row: SessionRow, from: string) {
  if (event.button !== 0 || renamingID.value === row.id) return
  drag.value = {
    pointerId: event.pointerId,
    row,
    from,
    startX: event.clientX,
    startY: event.clientY,
    x: event.clientX,
    y: event.clientY,
    active: false,
    over: null,
    copy: false,
  }
  window.addEventListener('pointermove', moveRowDrag)
  window.addEventListener('pointerup', endRowDrag)
  window.addEventListener('pointercancel', cancelRowDrag)
}

function dropTargetAt(x: number, y: number) {
  const element = document.elementFromPoint(x, y)?.closest<HTMLElement>('[data-drop-topic]')
  return element ? (element.dataset.dropTopic ?? null) : null
}

function moveRowDrag(event: PointerEvent) {
  const current = drag.value
  if (!current || current.pointerId !== event.pointerId) return
  current.x = event.clientX
  current.y = event.clientY
  current.copy = event.ctrlKey || event.metaKey
  if (!current.active && Math.hypot(current.x - current.startX, current.y - current.startY) > 5)
    current.active = true
  if (current.active) current.over = dropTargetAt(current.x, current.y)
}

function stopListening() {
  window.removeEventListener('pointermove', moveRowDrag)
  window.removeEventListener('pointerup', endRowDrag)
  window.removeEventListener('pointercancel', cancelRowDrag)
}

function endRowDrag(event: PointerEvent) {
  const current = drag.value
  if (!current || current.pointerId !== event.pointerId) return
  stopListening()
  drag.value = null
  if (!current.active) return
  suppressClick = true
  setTimeout(() => (suppressClick = false))
  const target = current.over
  if (target === null || target === current.from) return
  const ids = topicIDs(current.row)
  let next: string[]
  if (target === NO_TOPIC) next = current.from ? ids.filter((id) => id !== current.from) : ids
  else {
    const kept = current.copy || !current.from ? ids : ids.filter((id) => id !== current.from)
    next = kept.includes(target) ? kept : [...kept, target]
  }
  if (next.length !== ids.length || next.some((id) => !ids.includes(id)))
    emit('set-session-topics', current.row.id, next)
}

function cancelRowDrag() {
  stopListening()
  drag.value = null
}
onBeforeUnmount(stopListening)

const dragHint = computed(() => {
  const current = drag.value
  if (!current?.active) return ''
  if (current.over === null || current.over === current.from) return 'Soltá sobre un tema'
  if (current.over === NO_TOPIC) return current.from ? 'Quitar del tema' : 'Ya está sin tema'
  const name = props.topics.find((topic) => topic.id === current.over)?.name ?? ''
  return (current.copy || !current.from ? 'Agregar a ' : 'Mover a ') + name
})

// Assigning topics without the mouse: a small popover of toggleable badges.
const assigningID = ref('')
function toggleAssign(row: SessionRow) {
  assigningID.value = assigningID.value === row.id ? '' : row.id
  renamingID.value = ''
}
function toggleTopic(row: SessionRow, id: string) {
  const ids = topicIDs(row)
  emit(
    'set-session-topics',
    row.id,
    ids.includes(id) ? ids.filter((item) => item !== id) : [...ids, id],
  )
}

const renamingID = ref('')
const titleDraft = ref('')
const titleInput = ref<HTMLInputElement[] | HTMLInputElement | null>(null)
function editTitle(row: SessionRow) {
  renamingID.value = row.id
  titleDraft.value = row.title || ''
  assigningID.value = ''
  void nextTick(() => {
    const input = Array.isArray(titleInput.value) ? titleInput.value[0] : titleInput.value
    input?.focus()
    input?.select()
  })
}
function saveTitle(row: SessionRow) {
  if (renamingID.value !== row.id) return
  const title = titleDraft.value.trim()
  renamingID.value = ''
  if (title && title !== row.title) emit('rename-session', row.id, title)
}

function setSidebarWidth(width: number) {
  sidebarWidth.value = Math.max(160, Math.min(420, window.innerWidth - 420, Math.round(width)))
}

function startSidebarResize(event: PointerEvent) {
  if (event.button !== 0) return
  event.preventDefault()
  sidebarDrag.value = {
    pointerId: event.pointerId,
    startX: event.clientX,
    startWidth: sidebar.value?.getBoundingClientRect().width ?? sidebarWidth.value,
  }
  resizing.value = true
  const handle = event.currentTarget as HTMLElement
  handle.setPointerCapture(event.pointerId)
}

function resizeSidebar(event: PointerEvent) {
  const current = sidebarDrag.value
  if (current?.pointerId !== event.pointerId) return
  setSidebarWidth(current.startWidth + event.clientX - current.startX)
}

function stopSidebarResize(event: PointerEvent) {
  if (sidebarDrag.value?.pointerId !== event.pointerId) return
  sidebarDrag.value = null
  resizing.value = false
  localStorage.setItem('sonara-sidebar-width', String(sidebarWidth.value))
}

function nudgeSidebar(delta: number) {
  setSidebarWidth((sidebar.value?.getBoundingClientRect().width ?? sidebarWidth.value) + delta)
  localStorage.setItem('sonara-sidebar-width', String(sidebarWidth.value))
}

function newSession() {
  showMobileSessions.value = false
  emit('new-session')
}

function openSession(id: string) {
  if (suppressClick) return
  showMobileSessions.value = false
  emit('open-session', id)
}

function sessionDate(row: SessionRow) {
  const when = new Date(row.startedAt)
  if (Number.isNaN(when.getTime())) return row.id
  return when.toLocaleString([], {
    day: '2-digit',
    month: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
  })
}

// The title arrives a moment after the first exchange. Until then the row says
// so instead of repeating the date, which the line below already shows.
const modeNames: Record<string, string> = {
  interview: 'Entrevista',
  daily: 'Daily',
  coding: 'Coding',
  coaching: 'Coaching',
  meeting: 'Reunión',
}
function sessionLabel(row: SessionRow) {
  return row.title || `${modeNames[row.mode] ?? 'Sesión'} sin título`
}

// The card stands for the copilot session in use: it takes you back to it and
// says what it holds, instead of only the hour listening started.
const currentRow = computed(() => props.sessions.find((row) => row.id === props.currentSessionId))
const currentSummary = computed(() => {
  if (props.listening && props.startedAt !== '—') return `Escuchando desde ${props.startedAt}`
  const row = currentRow.value
  if (!row || !row.messages) return 'Sin mensajes todavía'
  const title = row.title || 'Sin título'
  return `${title} · ${row.messages} ${row.messages === 1 ? 'mensaje' : 'mensajes'}`
})
function showCurrent() {
  showMobileSessions.value = false
  emit('show-current')
}

// Transcribir: the card is the recording in progress, if any.
const meetingBusy = computed(() => props.meetingLive.state !== 'idle')
const meetingRecording = computed(() => props.meetingLive.state === 'recording')
const now = ref(Date.now())
let clockTimer = 0
watch(
  meetingRecording,
  (recording) => {
    window.clearInterval(clockTimer)
    if (recording) clockTimer = window.setInterval(() => (now.value = Date.now()), 1000)
  },
  { immediate: true },
)
onBeforeUnmount(() => window.clearInterval(clockTimer))
function clock(ms: number) {
  const total = Math.max(0, Math.floor(ms / 1000))
  const part = (value: number) => String(value).padStart(2, '0')
  return `${part(Math.floor(total / 3600))}:${part(Math.floor(total / 60) % 60)}:${part(total % 60)}`
}
const meetingTitle = computed(() =>
  meetingRecording.value
    ? 'Reunión en curso'
    : meetingBusy.value
      ? 'Procesando reunión'
      : 'Transcripción',
)
const meetingSummary = computed(() => {
  if (meetingRecording.value)
    return `Grabando · ${clock(props.meetingLive.elapsedMs + now.value - props.meetingLive.at)}`
  if (meetingBusy.value) return 'Terminando de transcribir lo grabado'
  return 'Sin grabar'
})
// The card is "here" unless another meeting is open while one records.
const watchingRecording = computed(
  () => !meetingBusy.value || props.meetingSessionId === props.meetingLive.sessionId,
)
function showRecording() {
  showMobileSessions.value = false
  if (!watchingRecording.value) emit('show-recording')
}

const practiceSummary = computed(() => {
  const turns = props.practiceState.turns
  if (props.practiceState.active || !turns) return props.practiceState.label
  return `${turns} ${turns === 1 ? 'pregunta' : 'preguntas'} · ${props.practiceState.label}`
})

// ▶ on a row continues it: hidden where there is nothing to continue — the
// meeting being recorded, or the copilot session already listening.
function canContinue(row: SessionRow) {
  if (row.mode === 'meeting') return props.meetingLive.state === 'idle'
  return !(props.listening && row.id === props.currentSessionId)
}

function isOpen(row: SessionRow) {
  return row.mode === 'meeting'
    ? props.view === 'meeting' && row.id === props.meetingSessionId
    : row.id === props.currentSessionId
}
</script>

<template>
  <aside ref="sidebar" class="sidebar" :class="{ 'dragging-session': drag?.active }">
    <div class="section-label">SESIÓN</div>
    <template v-if="view === 'meeting'">
      <button
        type="button"
        class="session-card current-card"
        :class="{ active: watchingRecording }"
        :title="watchingRecording ? 'Transcripción' : 'Ver la reunión que se está grabando'"
        @click="showRecording"
      >
        <span class="session-icon" :class="{ live: meetingRecording, idle: !meetingBusy }">◉</span
        ><span class="current-card-text"
          ><strong>{{ meetingTitle }}</strong
          ><small>{{ meetingSummary }}</small></span
        >
      </button>
      <button class="session-card" :disabled="meetingBusy" @click="emit('start-meeting')">
        <span class="session-icon muted">+</span
        ><span
          ><strong>Nueva transcripción</strong
          ><small>{{
            meetingBusy ? 'Detené la actual para empezar otra' : 'Grabar tu micrófono y la reunión'
          }}</small></span
        >
      </button>
    </template>
    <template v-else-if="view === 'practice'">
      <div class="session-card current-card active" role="status">
        <span class="session-icon" :class="{ live: practiceState.active }">◉</span
        ><span class="current-card-text"
          ><strong>Práctica</strong><small>{{ practiceSummary }}</small></span
        >
      </div>
      <button class="session-card" @click="emit('new-practice')">
        <span class="session-icon muted">+</span
        ><span
          ><strong>Nueva práctica</strong
          ><small>{{
            practiceState.active ? 'Terminar esta y empezar de cero' : 'Limpiar la conversación'
          }}</small></span
        >
      </button>
    </template>
    <template v-else>
      <button
        type="button"
        class="session-card current-card"
        :class="{ active: view === 'copilot' }"
        :aria-current="view === 'copilot' ? 'page' : undefined"
        title="Sesión en uso del copiloto"
        @click="showCurrent"
      >
        <span class="session-icon" :class="{ live: listening }">◉</span
        ><span class="current-card-text"
          ><strong>{{ assistantModeLabel }} actual</strong><small>{{ currentSummary }}</small></span
        >
      </button>
      <button class="session-card" @click="newSession">
        <span class="session-icon muted">+</span
        ><span
          ><strong>Nueva sesión</strong><small>Limpiar contexto y empezar de nuevo</small></span
        >
      </button>
    </template>

    <button
      class="mobile-sessions-toggle"
      type="button"
      :aria-expanded="showMobileSessions"
      aria-controls="saved-sessions"
      title="Sesiones guardadas"
      aria-label="Sesiones guardadas"
      @click="showMobileSessions = !showMobileSessions"
    >
      <AppIcon name="list" :size="17" />
    </button>
    <div id="saved-sessions" class="session-history" :class="{ 'mobile-open': showMobileSessions }">
      <div class="section-label history-heading">
        <span>GUARDADAS</span>
        <button
          class="session-refresh"
          title="Actualizar lista"
          aria-label="Actualizar sesiones guardadas"
          @click="emit('refresh-sessions')"
        >
          <AppIcon name="refresh" :size="11" />
        </button>
        <button
          class="session-refresh topics-manage"
          title="Administrar temas"
          aria-label="Administrar temas"
          @click="emit('manage-topics')"
        >
          + Tema
        </button>
      </div>

      <div class="topic-badges" role="toolbar" aria-label="Filtrar por tema">
        <button
          type="button"
          class="topic-badge"
          :class="{ active: !selectedTopic }"
          :aria-pressed="!selectedTopic"
          @click="emit('select-topic', '')"
        >
          Todas
        </button>
        <div v-for="topic in topics" :key="topic.id" class="topic-badge-group">
          <button
            type="button"
            class="topic-badge"
            :class="{
              active: selectedTopic === topic.id,
              'drop-over': drag?.active && drag.over === topic.id,
            }"
            :data-drop-topic="topic.id"
            :aria-pressed="selectedTopic === topic.id"
            :title="topic.description || topic.name"
            @click="emit('select-topic', selectedTopic === topic.id ? '' : topic.id)"
          >
            {{ topic.name }}<span class="badge-count">{{ topic.conversations }}</span>
          </button>
          <span class="topic-menu" @focusout="closeTopicMenu" @keydown.esc="topicMenu = ''">
            <button
              type="button"
              class="topic-badge topic-menu-toggle"
              :aria-expanded="topicMenu === topic.id"
              aria-haspopup="menu"
              :aria-label="`Acciones de ${topic.name}`"
              :title="`Acciones de ${topic.name}`"
              @click="toggleTopicMenu($event, topic.id)"
            >
              ⋯
            </button>
            <span
              v-if="topicMenu === topic.id"
              class="topic-menu-options"
              role="menu"
              :style="{ transform: `translateX(${topicMenuShift}px)` }"
            >
              <button role="menuitem" @click="askTopic(topic.id)">
                <svg
                  width="14"
                  height="14"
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
                <span>Preguntar</span>
              </button>
            </span>
          </span>
        </div>
      </div>

      <div v-if="visibleSessions.length" class="session-list">
        <section
          v-for="group in groups"
          :key="group.id || 'none'"
          class="session-group"
          :class="{ 'drop-over': drag?.active && drag.over === group.id }"
          :data-drop-topic="group.id"
        >
          <button
            v-if="!selectedTopic"
            type="button"
            class="group-heading"
            :aria-expanded="!isCollapsed(group.id)"
            @click="toggleGroup(group.id)"
          >
            <span
              class="group-caret"
              :class="{ closed: isCollapsed(group.id) }"
              aria-hidden="true"
            ></span>
            <span class="group-name">{{ group.name }}</span>
            <span class="badge-count">{{ group.rows.length }}</span>
          </button>
          <ul v-show="!isCollapsed(group.id)" class="group-rows">
            <li v-if="!group.rows.length" class="group-empty">Arrastrá conversaciones acá</li>
            <li
              v-for="row in group.rows"
              :key="row.id"
              class="session-row"
              :class="{
                current: row.mode !== 'meeting' && row.id === currentSessionId,
                dragging: drag?.active && drag.row.id === row.id,
              }"
            >
              <input
                v-if="renamingID === row.id"
                ref="titleInput"
                v-model="titleDraft"
                class="session-title-input"
                maxlength="120"
                :aria-label="`Nuevo título de ${sessionLabel(row)}`"
                @keydown.enter.prevent="saveTitle(row)"
                @keydown.esc.prevent="renamingID = ''"
                @blur="saveTitle(row)"
              />
              <button
                v-else
                class="session-open"
                :disabled="isOpen(row)"
                :title="row.preview || 'Sesión sin mensajes'"
                @pointerdown="startRowDrag($event, row, group.id)"
                @click="openSession(row.id)"
              >
                <strong
                  ><span v-if="row.mode === 'meeting'">◔ </span>{{ sessionLabel(row)
                  }}<span v-if="row.mode !== 'meeting' && row.id === currentSessionId">
                    · en curso</span
                  ></strong
                >
                <small
                  >{{ sessionDate(row) }} · {{ row.messages }}
                  {{ row.mode === 'meeting' ? 'frag' : 'msg' }}</small
                >
              </button>
              <span class="row-actions">
                <button
                  v-if="canContinue(row)"
                  class="row-action continue"
                  :title="row.mode === 'meeting' ? 'Continuar grabando' : 'Continuar escuchando'"
                  :aria-label="`Continuar ${sessionLabel(row)}`"
                  @click="emit('continue-session', row.id)"
                >
                  ▶
                </button>
                <button
                  type="button"
                  class="row-action"
                  title="Preguntar"
                  :aria-label="`Preguntar sobre ${sessionLabel(row)}`"
                  @click="emit('consult', 'conversation', row.id)"
                >
                  <svg
                    width="12"
                    height="12"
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
                <button
                  class="row-action"
                  :class="{ active: assigningID === row.id }"
                  title="Temas"
                  :aria-label="`Temas de ${sessionLabel(row)}`"
                  :aria-expanded="assigningID === row.id"
                  @click="toggleAssign(row)"
                >
                  #
                </button>
                <button
                  class="row-action"
                  title="Renombrar"
                  :aria-label="`Renombrar ${sessionLabel(row)}`"
                  @click="editTitle(row)"
                >
                  <AppIcon name="pencil" :size="11" />
                </button>
                <button
                  v-if="row.id !== currentSessionId"
                  class="row-action session-delete"
                  title="Borrar sesión"
                  :aria-label="'Borrar sesión ' + sessionLabel(row)"
                  @click="emit('remove-session', row.id)"
                >
                  ×
                </button>
              </span>
              <div v-if="assigningID === row.id" class="topic-picker">
                <button
                  v-for="topic in topics"
                  :key="topic.id"
                  type="button"
                  class="topic-badge"
                  :class="{ active: topicIDs(row).includes(topic.id) }"
                  :aria-pressed="topicIDs(row).includes(topic.id)"
                  @click="toggleTopic(row, topic.id)"
                >
                  {{ topic.name }}
                </button>
                <button type="button" class="topic-badge add" @click="emit('manage-topics')">
                  + Nuevo
                </button>
              </div>
            </li>
          </ul>
        </section>
      </div>
      <button
        v-if="hiddenEmpty || showEmpty"
        type="button"
        class="empty-toggle"
        @click="showEmpty = !showEmpty"
      >
        {{
          showEmpty
            ? 'Ocultar sesiones vacías'
            : `${hiddenEmpty} ${hiddenEmpty === 1 ? 'sesión vacía oculta' : 'sesiones vacías ocultas'} · mostrar`
        }}
      </button>
      <small v-if="topics.length && sessions.length && !drag?.active" class="session-hint"
        >Arrastrá una conversación a un tema · Ctrl para copiar</small
      >
      <small v-if="sessionMessage" class="session-hint">{{ sessionMessage }}</small>
    </div>
  </aside>
  <div
    v-if="drag?.active"
    class="drag-ghost"
    :class="{ ready: drag.over !== null && drag.over !== drag.from }"
    :style="{ left: `${drag.x + 12}px`, top: `${drag.y + 10}px` }"
    aria-hidden="true"
  >
    <strong>{{ sessionLabel(drag.row) }}</strong><small>{{ dragHint }}</small>
  </div>
  <div
    class="sidebar-resizer"
    role="separator"
    aria-label="Cambiar ancho de barra lateral"
    aria-orientation="vertical"
    tabindex="0"
    :aria-valuenow="sidebarWidth"
    aria-valuemin="160"
    aria-valuemax="420"
    @pointerdown="startSidebarResize"
    @pointermove="resizeSidebar"
    @pointerup="stopSidebarResize"
    @pointercancel="stopSidebarResize"
    @lostpointercapture="stopSidebarResize"
    @keydown.left.prevent="nudgeSidebar(-16)"
    @keydown.right.prevent="nudgeSidebar(16)"
  ></div>
</template>

<style scoped>
.current-card-text {
  min-width: 0;
}
.current-card-text small {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.session-card.current-card:not(.active):hover {
  background: rgb(31 35 43 / calc(0.6 * var(--surface-opacity)));
}
.session-card.current-card.active {
  cursor: default;
}
.session-icon.idle {
  color: #70727f;
}
.session-card:disabled {
  cursor: default;
  opacity: 0.55;
}
.session-icon.live {
  color: var(--accent);
  animation: live-pulse 1.6s ease-in-out infinite;
}
@keyframes live-pulse {
  50% {
    opacity: 0.45;
  }
}
.session-history {
  flex: 1;
  min-height: 0;
  padding-bottom: 4px;
}
.history-heading {
  display: flex;
  align-items: center;
}
.topics-manage {
  margin-left: auto;
  padding: 2px 6px;
  border-radius: 5px;
  color: var(--accent-text-2);
  font:
    500 10.5px 'DM Mono',
    monospace;
  letter-spacing: 0.04em;
}
.topics-manage:hover {
  background: rgb(23 38 34 / var(--surface-opacity));
}
.topic-badges,
.topic-picker {
  display: flex;
  flex-wrap: wrap;
  gap: 5px;
}
.topic-badges {
  padding: 0 10px 12px 0;
}
.topic-badge {
  max-width: 100%;
  padding: 4px 8px;
  display: inline-flex;
  gap: 6px;
  align-items: center;
  overflow: hidden;
  border: 1px solid #2c3038;
  border-radius: 999px;
  color: #a4a7b3;
  background: rgb(24 27 33 / calc(0.3 * var(--surface-opacity)));
  font-size: 11px;
  font-weight: 600;
  white-space: nowrap;
  text-overflow: ellipsis;
  transition:
    border-color 0.08s ease,
    background 0.08s ease,
    color 0.08s ease;
}
.topic-badge-group {
  display: inline-flex;
  min-width: 0;
}
.topic-badge-group > button {
  border-radius: 999px 0 0 999px;
}
.topic-menu {
  position: relative;
  display: flex;
}
.topic-menu-toggle {
  padding: 4px 7px;
  border-left: 0;
  border-radius: 0 999px 999px 0;
}
.topic-menu-options {
  position: absolute;
  z-index: 30;
  top: calc(100% + 5px);
  left: 0;
  min-width: 120px;
  padding: 4px;
  display: grid;
  gap: 2px;
  border: 1px solid var(--line-input);
  border-radius: 9px;
  background: var(--surface-1);
  box-shadow: 0 14px 34px #000a;
}
.topic-menu-options button {
  padding: 7px 9px;
  display: flex;
  gap: 9px;
  align-items: center;
  border-radius: 6px;
  color: #cfd3d9;
  background: transparent;
  font-size: 12px;
  text-align: left;
  white-space: nowrap;
}
.topic-menu-options button:hover {
  color: #f0f4f5;
  background: #1d2128;
}
.topic-menu-options svg {
  flex: none;
  color: var(--accent-text-2);
}
.topic-badge:hover {
  color: var(--text-strong);
  border-color: #3d434c;
}
.topic-badge.active {
  color: var(--accent-text-2);
  border-color: var(--accent-muted);
  background: rgb(23 38 34 / var(--surface-opacity));
}
.topic-badge.add {
  color: var(--accent-text-2);
  border-style: dashed;
}
.badge-count {
  color: var(--text-faint);
  font:
    500 10.5px 'DM Mono',
    monospace;
}
.topic-badge.active .badge-count {
  color: #5fb59b;
}
.session-list {
  flex: 1;
  min-height: 0;
  max-height: none;
  overflow-y: auto;
}
.session-group {
  margin-bottom: 6px;
  border: 1px dashed transparent;
  border-radius: 8px;
  transition:
    border-color 0.12s ease,
    background 0.12s ease;
}
.dragging-session .session-group {
  border-color: var(--line);
}
.topic-badge.drop-over,
.session-group.drop-over {
  color: var(--text-strong);
  border-color: var(--accent);
  border-style: solid;
  background: rgb(23 38 34 / var(--surface-opacity));
}
.group-heading {
  width: 100%;
  padding: 5px 4px;
  display: flex;
  gap: 6px;
  align-items: center;
  color: #8f959e;
  text-align: left;
  background: none;
  font:
    500 10.5px 'DM Mono',
    monospace;
  letter-spacing: 0.06em;
  text-transform: uppercase;
}
.group-heading:hover {
  color: var(--text-strong);
}
.group-caret {
  width: 5px;
  height: 5px;
  margin: 0 3px 2px 1px;
  flex: none;
  border-right: 1.5px solid var(--text-faint);
  border-bottom: 1.5px solid var(--text-faint);
  transform: rotate(45deg);
  transition: transform 0.12s ease;
}
.group-caret.closed {
  margin: 0 3px 0 0;
  transform: rotate(-45deg);
}
.empty-toggle {
  margin-top: 6px;
  padding: 0;
  align-self: flex-start;
  color: var(--text-faint);
  background: none;
  font:
    10.5px 'DM Mono',
    monospace;
}
.empty-toggle:hover {
  color: var(--accent-text-2);
}
.group-name {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.group-rows {
  margin: 0;
  padding: 0;
  display: grid;
  gap: 3px;
  list-style: none;
}
.group-empty {
  padding: 8px 9px;
  color: #5d6370;
  font:
    10.5px 'DM Mono',
    monospace;
}
.session-row {
  position: relative;
  flex-wrap: wrap;
}
.session-row.dragging {
  opacity: 0.4;
}
.session-open {
  touch-action: none;
  cursor: grab;
}
.session-open:disabled {
  cursor: default;
}
.dragging-session,
.dragging-session * {
  cursor: grabbing !important;
  user-select: none;
}
.session-title-input {
  flex: 1;
  min-width: 0;
  padding: 7px 9px;
  border: 1px solid var(--accent-deep);
  border-radius: 7px;
  outline: none;
  color: var(--text-bright);
  background: var(--surface-input);
  box-shadow: 0 0 0 3px rgb(72 180 148 / 0.09);
  font:
    600 11px Manrope,
    sans-serif;
}
.row-actions {
  position: absolute;
  top: 5px;
  right: 5px;
  display: flex;
  gap: 2px;
  padding: 2px;
  border-radius: 6px;
  background: #15181e;
  opacity: 0;
  pointer-events: none;
  transition: opacity 0.12s ease;
}
.session-row:hover .row-actions,
.session-row:focus-within .row-actions {
  opacity: 1;
  pointer-events: auto;
}
.dragging-session .row-actions {
  display: none;
}
.row-action {
  width: 20px;
  height: 22px;
  flex: none;
  display: grid;
  place-items: center;
  border-radius: 5px;
  color: #8a8c9a;
  background: transparent;
  font-size: 12px;
  line-height: 1;
}
.row-action:hover,
.row-action.active {
  color: var(--text-strong);
  background: rgb(31 35 43 / var(--surface-opacity));
}
.row-action.continue {
  color: var(--accent-text-2);
  font-size: 10.5px;
}
.row-action.continue:hover {
  color: var(--accent-ink);
  background: var(--accent-strong);
}
.row-action.session-delete {
  font-size: 14px;
}
.row-action.session-delete:hover {
  color: var(--danger-pale);
  background: rgb(99 61 77 / var(--surface-opacity));
}
.topic-picker {
  width: 100%;
  margin: 2px 0 6px;
  padding: 8px;
  border: 1px solid var(--line);
  border-radius: 8px;
  background: var(--surface-sunken);
}
.drag-ghost {
  position: fixed;
  z-index: 200;
  max-width: 220px;
  padding: 7px 10px;
  border: 1px solid var(--line-input);
  border-radius: 8px;
  background: var(--surface-1);
  box-shadow: 0 12px 30px #000a;
  pointer-events: none;
}
.drag-ghost.ready {
  border-color: var(--accent);
}
.drag-ghost strong,
.drag-ghost small {
  display: block;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.drag-ghost strong {
  color: var(--text-strong);
  font-size: 11px;
}
.drag-ghost small {
  margin-top: 2px;
  color: var(--accent-text-2);
  font:
    10.5px 'DM Mono',
    monospace;
}
</style>
