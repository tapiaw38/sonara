<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { resumeCandidate } from './sessions'
import {
  AIEndpoint,
  AudioSources,
  ClaimWindowFocus,
  DeleteSession,
  GetSessionProfile,
  ListeningStatus,
  NewSession,
  OpenConsultation,
  OpenSession,
  SaveSessionProfile,
  SetAssistantMode,
  SetAudioLanguage,
  SetAudioSource,
  Sessions,
  SessionsByTopic,
  Topics,
  SetSessionTopics,
  RenameSession,
  TakeRequestedSession,
  ToggleAlwaysOnTop,
} from '../wailsjs/go/app/App'
import { EventsOn, WindowSetAlwaysOnTop } from '../wailsjs/runtime/runtime'
import CopilotView from './views/CopilotView.vue'
import MeetingView from './views/MeetingView.vue'
import PracticeView from './views/PracticeView.vue'
import TopBar from './components/TopBar.vue'
import SessionSidebar from './components/SessionSidebar.vue'
import ConsumptionDialog from './components/ConsumptionDialog.vue'
import SettingsDialog from './components/SettingsDialog.vue'
import TopicsDialog from './components/TopicsDialog.vue'
import type { storage } from '../wailsjs/go/models'
import SessionSetupDialog from './components/SessionSetupDialog.vue'
import type { AudioSourceOption, SessionRow } from './types'

const copilotRef = ref<InstanceType<typeof CopilotView> | null>(null)
const meetingRef = ref<InstanceType<typeof MeetingView> | null>(null)
const practiceRef = ref<InstanceType<typeof PracticeView> | null>(null)
// What the Transcribir and Práctica views report, for the sidebar's card.
const meetingLive = ref({ state: 'idle', sessionId: '', elapsedMs: 0, at: Date.now() })
const practiceState = ref({ label: 'Lista para arrancar', active: false, turns: 0 })

// 'meeting' is the transcription view; the four copilot modes share 'copilot'.
// It is UI-only: the copilot keeps its own mode and session underneath.
const storedView = localStorage.getItem('sonara-view')
const view = ref<'copilot' | 'meeting' | 'practice'>(
  storedView === 'meeting' || storedView === 'practice' ? storedView : 'copilot',
)
const meetingSessionID = ref('')
const copilotModes = ['interview', 'daily', 'coding', 'coaching']
const storedMode = localStorage.getItem('sonara-mode') || 'interview'
const assistantMode = ref(copilotModes.includes(storedMode) ? storedMode : 'interview')
const assistantModeLabel = computed(
  () =>
    ({ interview: 'Entrevista', daily: 'Reunión', coding: 'Coding', coaching: 'Coaching' })[
      assistantMode.value
    ] || 'Entrevista',
)

const endpoint = ref('')
const showSettings = ref(false)
const showConsumption = ref(false)
const showSessionSetup = ref(false)
const sessionSetupMessage = ref('')
const sessionScenario = ref('General')
const sessionPerspective = ref('candidate')
const persistedPerspective = ref('candidate')
const perspectiveSaving = ref(false)
const sessionCompany = ref('')
const sessionRole = ref('')
const sessionObjective = ref('')
const sessionNotes = ref('')
const compact = ref(localStorage.getItem('sonara-compact') === 'true')
const ghost = ref(localStorage.getItem('sonara-ghost') === 'true')

watch(view, (value) => localStorage.setItem('sonara-view', value), { flush: 'sync' })
watch(compact, (value) => localStorage.setItem('sonara-compact', String(value)), { flush: 'sync' })
watch(ghost, (value) => localStorage.setItem('sonara-ghost', String(value)), { flush: 'sync' })
const alwaysOnTop = ref(false)
const opacityPercent = ref(Number(localStorage.getItem('sonara-opacity') || 22))
const savedSidebarWidth = Number(localStorage.getItem('sonara-sidebar-width'))
const sidebarWidth = ref(
  Number.isFinite(savedSidebarWidth) && savedSidebarWidth >= 160
    ? Math.min(savedSidebarWidth, 420)
    : 225,
)
const sidebarResizing = ref(false)
const panelsResizing = ref(false)
const codeFontSize = ref(Number(localStorage.getItem('sonara-code-font-size') || 12))
const listening = ref(false)
const startedAt = ref('—')
const captureStatus = ref('Sin captura pendiente')
const analyzingCapture = ref(false)
const audioGuessing = ref(false)
const audioCandidates = ref(0)
const audioSources = ref<AudioSourceOption[]>([])
const selectedAudioSource = ref('')
const audioSourceMessage = ref('')
const audioLanguage = ref(localStorage.getItem('sonara-audio-language') === 'en' ? 'en' : 'es')

const meetingState = ref('idle')
const statusLabel = computed(() => {
  if (view.value === 'meeting') {
    if (meetingState.value === 'recording') return 'Grabando'
    if (meetingState.value === 'processing') return 'Procesando'
    return 'En pausa'
  }
  return listening.value ? 'Escuchando' : 'En pausa'
})
const statusClass = computed(() => {
  if (view.value === 'meeting') {
    if (meetingState.value === 'processing') return 'is-busy'
    return meetingState.value === 'idle' ? 'is-idle' : 'is-live'
  }
  return listening.value ? 'is-live' : 'is-idle'
})

async function setAudioLanguage(language: string) {
  audioLanguage.value = await SetAudioLanguage(language)
  localStorage.setItem('sonara-audio-language', audioLanguage.value)
}

async function refreshAudioSources() {
  try {
    audioSources.value = await AudioSources()
    if (
      selectedAudioSource.value &&
      !audioSources.value.some((source) => source.target === selectedAudioSource.value)
    ) {
      selectedAudioSource.value = await SetAudioSource('')
      audioSourceMessage.value = 'Fuente anterior desapareció. Elegí otra.'
    } else {
      audioSourceMessage.value = audioSources.value.length ? '' : 'Abrí Teams y actualizá la lista.'
    }
  } catch {
    audioSourceMessage.value = 'No se pudo leer audio de PipeWire.'
  }
}

async function selectAudioSource(target: string) {
  try {
    selectedAudioSource.value = await SetAudioSource(target)
    audioSourceMessage.value = ''
  } catch {
    await refreshAudioSources()
    audioSourceMessage.value = 'Fuente desapareció. Elegí otra.'
  }
}

async function setMode(mode: string) {
  assistantMode.value = await SetAssistantMode(mode)
  localStorage.setItem('sonara-mode', assistantMode.value)
}

async function selectMode(mode: string) {
  view.value = 'copilot'
  await setMode(mode)
}

const legacySessionProfilePrefix = 'sonara-session-profile:'
function legacySessionProfileKey(id: string) {
  return `${legacySessionProfilePrefix}${id}`
}

async function activateSessionProfile(id: string) {
  sessionCompany.value = ''
  sessionRole.value = ''
  sessionObjective.value = ''
  sessionNotes.value = ''
  sessionScenario.value = 'General'
  sessionPerspective.value = 'candidate'
  persistedPerspective.value = 'candidate'
  if (id) {
    try {
      const saved = await GetSessionProfile(id)
      sessionScenario.value = saved.scenario || 'General'
      sessionPerspective.value = saved.perspective === 'interviewer' ? 'interviewer' : 'candidate'
      persistedPerspective.value = sessionPerspective.value
      sessionCompany.value = saved.company || ''
      sessionRole.value = saved.role || ''
      sessionObjective.value = saved.objective || ''
      sessionNotes.value = saved.notes || ''
    } catch {
      // A session can be created before its first database write during startup.
    }
  }
}

async function migrateLegacySessionProfiles() {
  const keys = Array.from({ length: localStorage.length }, (_, index) =>
    localStorage.key(index),
  ).filter((key): key is string => Boolean(key?.startsWith(legacySessionProfilePrefix)))
  for (const key of keys) {
    const id = key.slice(legacySessionProfilePrefix.length)
    try {
      const profile = JSON.parse(localStorage.getItem(key) || '{}')
      await SaveSessionProfile(id, profile)
      localStorage.removeItem(key)
    } catch (error) {
      console.warn(
        `No se pudo migrar contexto de sesión ${id}; se conserva en localStorage para reintentar.`,
        error,
      )
    }
  }
}

async function saveSessionSetup() {
  if (perspectiveSaving.value) return
  perspectiveSaving.value = true
  const id = currentSessionID.value
  const previous = persistedPerspective.value
  const profile = {
    scenario: sessionScenario.value,
    perspective: sessionPerspective.value,
    company: sessionCompany.value.trim(),
    role: sessionRole.value.trim(),
    objective: sessionObjective.value.trim(),
    notes: sessionNotes.value.trim(),
  }
  try {
    if (!id) throw new Error('No hay sesión activa')
    await SaveSessionProfile(id, profile)
    if (id !== currentSessionID.value) return
    persistedPerspective.value = profile.perspective
    if (previous !== profile.perspective) await copilotRef.value?.clearPreviousSuggestion()
    sessionSetupMessage.value = 'Contexto aplicado a esta sesión.'
  } catch {
    if (id === currentSessionID.value) {
      sessionPerspective.value = previous
      sessionSetupMessage.value = 'No se pudo aplicar el contexto.'
    }
  } finally {
    perspectiveSaving.value = false
  }
}

async function changePerspective(value: string) {
  if (perspectiveSaving.value || value === sessionPerspective.value) return
  sessionPerspective.value = value
  await saveSessionSetup()
}

const sessions = ref<SessionRow[]>([])
const topics = ref<storage.Topic[]>([])
const selectedTopic = ref('')
const showTopics = ref(false)
let sessionsRequest = 0

async function selectTopic(id: string) {
  selectedTopic.value = id
  await refreshSessions()
}
async function setSessionTopics(id: string, ids: string[]) {
  try {
    await SetSessionTopics(id, ids)
    await refreshSessions()
  } catch (error) {
    sessionMessage.value = String(error)
  }
}
async function renameSession(id: string, title: string) {
  try {
    await RenameSession(id, title)
    await refreshSessions()
  } catch (error) {
    sessionMessage.value = String(error)
  }
}
const currentSessionID = ref('')
const sessionMessage = ref('')

async function refreshSessions() {
  const request = ++sessionsRequest
  try {
    // The whole list too while a topic filters the sidebar: what to offer to
    // continue must not depend on the filter.
    const [newTopics, newSessions, everything] = await Promise.all([
      Topics(),
      selectedTopic.value ? SessionsByTopic(selectedTopic.value) : Sessions(),
      selectedTopic.value ? Sessions() : Promise.resolve(null),
    ])
    if (request !== sessionsRequest) return
    topics.value = newTopics
    if (selectedTopic.value && !newTopics.some((topic) => topic.id === selectedTopic.value)) {
      selectedTopic.value = ''
      sessions.value = await Sessions()
    } else {
      sessions.value = newSessions
    }
    allSessions.value = everything ?? sessions.value
    sessionMessage.value = sessions.value.length ? '' : 'Sin sesiones guardadas todavía.'
  } catch (error) {
    sessionMessage.value = String(error || 'No se pudo leer las sesiones guardadas.')
  }
}

// What each view offers to continue: never the session already in use, nor
// the meeting being recorded.
const allSessions = ref<SessionRow[]>([])
const recentMeeting = computed(() =>
  resumeCandidate(
    allSessions.value,
    'meeting',
    meetingLive.value.state !== 'idle' ? [meetingLive.value.sessionId] : [],
  ),
)
const recentCopilot = computed(() =>
  resumeCandidate(allSessions.value, 'copilot', [currentSessionID.value]),
)

// Continue a saved session and pick it up at once: a meeting records more of
// itself, a copilot session reopens and listens.
async function continueSession(id: string) {
  const row =
    allSessions.value.find((item) => item.id === id) ??
    sessions.value.find((item) => item.id === id)
  if (row?.mode === 'meeting') {
    meetingSessionID.value = id
    view.value = 'meeting'
    await nextTick()
    await meetingRef.value?.resume(id)
    return
  }
  view.value = 'copilot'
  await openSession(id)
  if (currentSessionID.value === id) await copilotRef.value?.startListening()
}

// Reopening replaces the conversation and shows every saved message. The
// backend keeps only the recent messages in prompt context.
async function openSession(id: string, requestedMode?: string) {
  const mode = requestedMode ?? sessions.value.find((item) => item.id === id)?.mode
  // A saved meeting is read, not resumed: opening it must not replace the
  // copilot's conversation, so it never goes through OpenSession.
  if (mode === 'meeting') {
    meetingSessionID.value = id
    view.value = 'meeting'
    return
  }
  view.value = 'copilot'
  if (id === currentSessionID.value) return
  copilotRef.value?.beginSessionSwitch()
  try {
    const opened = await OpenSession(id)
    sessions.value = opened.sessions
    await copilotRef.value?.restoreOpenedSession(opened)
    currentSessionID.value = id
    await setMode(mode && copilotModes.includes(mode) ? mode : assistantMode.value)
    await activateSessionProfile(id)
    sessionMessage.value = 'Sesión reabierta. El contexto volvió al prompt.'
  } catch (error) {
    sessionMessage.value = String(error || 'No se pudo abrir la sesión')
  }
}

async function removeSession(id: string) {
  try {
    sessions.value = await DeleteSession(id)
    localStorage.removeItem(legacySessionProfileKey(id))
    sessionMessage.value = 'Sesión borrada.'
  } catch (error) {
    sessionMessage.value = String(error || 'No se pudo borrar la sesión')
  }
}

async function newSession() {
  // A new copilot session from Transcribir or Práctica must show up, or the
  // button looks like it did nothing.
  view.value = 'copilot'
  copilotRef.value?.beginSessionSwitch()
  await NewSession()
  await copilotRef.value?.resetAfterNewSession()
  currentSessionID.value = (await ListeningStatus()).sessionId
  await activateSessionProfile(currentSessionID.value)
  await refreshSessions()
}

async function loadState() {
  try {
    endpoint.value = await AIEndpoint()
    await setAudioLanguage(audioLanguage.value)
    await setMode(assistantMode.value)
    const state = await ListeningStatus()
    selectedAudioSource.value = state.audioSource || ''
    currentSessionID.value = state.sessionId
    await migrateLegacySessionProfiles()
    await activateSessionProfile(currentSessionID.value)
    await refreshAudioSources()
    await refreshSessions()
  } catch {
    endpoint.value = 'Servicio local no disponible'
  }
}

window.addEventListener('mouseenter', () => {
  void ClaimWindowFocus()
})
window.addEventListener('focus', () => {
  void refreshSessions()
})
document.addEventListener('visibilitychange', () => {
  if (!document.hidden) void refreshSessions()
})

const initialized = loadState()
let openingSession = initialized
let offRequestedSession: (() => void) | undefined

function openRequestedSession() {
  openingSession = openingSession.then(async () => {
    try {
      const target = await TakeRequestedSession()
      if (target.id) await openSession(target.id, target.mode)
    } catch (error) {
      sessionMessage.value = String(error)
    }
  })
}

onMounted(() => {
  if (!('runtime' in window)) return
  offRequestedSession = EventsOn('session:open-requested', openRequestedSession)
  openRequestedSession()
})
onUnmounted(() => offRequestedSession?.())

async function consult(kind: string, id = '') {
  try {
    await OpenConsultation(kind, id)
  } catch (error) {
    sessionMessage.value = String(error)
  }
}

async function toggleAlwaysOnTop() {
  const target = !alwaysOnTop.value
  WindowSetAlwaysOnTop(target)
  if (await ToggleAlwaysOnTop()) {
    alwaysOnTop.value = target
  }
}
</script>

<template>
  <main
    class="shell"
    :class="{ compact, ghost, 'is-analyzing': analyzingCapture }"
    :style="{
      '--surface-opacity': ghost ? opacityPercent / 100 : 1,
      '--code-font-size': `${codeFontSize}px`,
    }"
  >
    <TopBar
      :view="view"
      :assistant-mode="assistantMode"
      :status-class="statusClass"
      :status-label="statusLabel"
      :always-on-top="alwaysOnTop"
      :audio-guessing="audioGuessing"
      :audio-candidates="audioCandidates"
      :audio-sources="audioSources"
      :selected-audio-source="selectedAudioSource"
      :audio-source-message="audioSourceMessage"
      v-model:compact="compact"
      v-model:ghost="ghost"
      v-model:opacity-percent="opacityPercent"
      @select-mode="selectMode"
      @show-meeting="view = 'meeting'"
      @show-practice="view = 'practice'"
      @open-settings="showSettings = true"
      @open-consumption="showConsumption = true"
      @open-consultation="consult('all')"
      @toggle-always-on-top="toggleAlwaysOnTop"
      @refresh-audio-sources="refreshAudioSources"
      @select-audio-source="selectAudioSource"
    />

    <section
      class="workspace"
      :class="{ 'resizing-sidebar': sidebarResizing, 'resizing-panels': panelsResizing }"
      :style="{ '--sidebar-width': `${sidebarWidth}px` }"
    >
      <SessionSidebar
        :assistant-mode-label="assistantModeLabel"
        :started-at="startedAt"
        :listening="listening"
        :meeting-live="meetingLive"
        :practice-state="practiceState"
        :sessions="sessions"
        :topics="topics"
        :selected-topic="selectedTopic"
        :current-session-id="currentSessionID"
        :view="view"
        :meeting-session-id="meetingSessionID"
        :session-message="sessionMessage"
        v-model:sidebar-width="sidebarWidth"
        v-model:resizing="sidebarResizing"
        @new-session="newSession"
        @show-current="view = 'copilot'"
        @continue-session="continueSession"
        @show-recording="meetingSessionID = meetingLive.sessionId"
        @start-meeting="meetingRef?.start()"
        @new-practice="practiceRef?.reset()"
        @open-session="openSession"
        @consult="consult"
        @remove-session="removeSession"
        @refresh-sessions="refreshSessions"
        @select-topic="selectTopic"
        @manage-topics="showTopics = true"
        @set-session-topics="setSessionTopics"
        @rename-session="renameSession"
      />

      <div class="content">
        <MeetingView
          v-if="view === 'meeting'"
          ref="meetingRef"
          :session-id="meetingSessionID"
          :audio-language="audioLanguage"
          @set-audio-language="setAudioLanguage"
          @opened="meetingSessionID = $event"
          @live-state="meetingState = $event"
          @live-status="meetingLive = { ...$event, at: Date.now() }"
          :recent="recentMeeting"
          @sessions-changed="refreshSessions"
        />
        <PracticeView
          v-if="view === 'practice'"
          ref="practiceRef"
          @open-session-setup="showSessionSetup = true"
          @state="practiceState = $event"
        />
        <div v-show="view === 'copilot'" style="display: contents">
          <CopilotView
            ref="copilotRef"
            :assistant-mode="assistantMode"
            :perspective="sessionPerspective"
            v-model:listening="listening"
            v-model:started-at="startedAt"
            v-model:capture-status="captureStatus"
            v-model:analyzing-capture="analyzingCapture"
            v-model:audio-guessing="audioGuessing"
            v-model:audio-candidates="audioCandidates"
            v-model:code-font-size="codeFontSize"
            v-model:panels-resizing="panelsResizing"
            @open-session-setup="showSessionSetup = true"
            @change-perspective="changePerspective"
            :recent-session="recentCopilot"
            @continue-session="continueSession"
          />
        </div>

        <footer class="footer">
          <span v-if="view === 'copilot'">{{ captureStatus }} · Ctrl+Alt+C</span
          ><span class="footer-right"
            ><span
              class="status-dot"
              :class="endpoint.includes('Falta') ? 'is-idle' : 'is-live'"
            ></span>
            IA: {{ endpoint || 'sin conectar' }}</span
          >
        </footer>
      </div>
    </section>

    <TopicsDialog v-model:show="showTopics" :topics="topics" @changed="refreshSessions" />
    <ConsumptionDialog v-if="showConsumption" @close="showConsumption = false" />
    <SettingsDialog
      v-model:show="showSettings"
      v-model:endpoint="endpoint"
      :audio-sources="audioSources"
      :selected-audio-source="selectedAudioSource"
      :audio-guessing="audioGuessing"
      :audio-candidates="audioCandidates"
      :audio-source-message="audioSourceMessage"
      :audio-language="audioLanguage"
      @refresh-audio-sources="refreshAudioSources"
      @select-audio-source="selectAudioSource"
      @set-audio-language="setAudioLanguage"
    />

    <SessionSetupDialog
      v-model:show="showSessionSetup"
      v-model:session-scenario="sessionScenario"
      v-model:session-perspective="sessionPerspective"
      :show-perspective="view === 'copilot'"
      v-model:session-company="sessionCompany"
      v-model:session-role="sessionRole"
      v-model:session-objective="sessionObjective"
      v-model:session-notes="sessionNotes"
      :session-setup-message="sessionSetupMessage"
      @save="saveSessionSetup"
    />
  </main>
</template>
