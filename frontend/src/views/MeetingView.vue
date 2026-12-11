<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
  DeleteVoiceSample,
  ExportMeetingTranscript,
  HasVoiceSample,
  MeetingPeople,
  MeetingTranscriptSegments,
  MeetingTranscriptStatus,
  Microphones,
  RecordVoiceSample,
  RenameMeetingSpeaker,
  RetryMeetingSegments,
  SelectedMicrophone,
  SetMeetingPeople,
  SetMicrophone,
  StartMeetingTranscript,
  ResumeMeetingTranscript,
  StopMeetingTranscript,
} from '../../wailsjs/go/app/App'
import { EventsOn } from '../../wailsjs/runtime/runtime'
import { usePanelResize } from '../composables/usePanelResize'
import CaptureButton from '../components/CaptureButton.vue'
import ResumeCard from '../components/ResumeCard.vue'
import type { SessionRow } from '../types'
import AppIcon from '../components/AppIcon.vue'

type Segment = {
  id: number
  track: string
  startMs: number
  endMs: number
  text: string
  status: string
  speakerKey: string
}
type View = {
  sessionId: string
  startedAt: string
  language: string
  segments: Segment[]
  speakers: Record<string, string>
}
type Status = {
  state: string
  sessionId: string
  elapsedMs: number
  provider: string
  microphoneState: string
  outputState: string
  pending: number
  failed: number
  message: string
  diarizeEnabled: boolean
  diarizeNote: string
  diarizeSessionId: string
  meetSpeakers: string[] | null
}
type Mic = { target: string; label: string; running: boolean; app: string }
// One renameable entity: the microphone track, the generic meeting_output
// label, or one diarized participant (track + speakerKey).
type SpeakerRef = { track: string; speakerKey: string }

// sessionId is the saved meeting to show; empty means none picked yet.
const props = defineProps<{
  sessionId: string
  audioLanguage: string
  // The last meeting worth continuing, offered while nothing is open.
  recent?: SessionRow
}>()
const emit = defineEmits<{
  (event: 'sessions-changed'): void
  (event: 'opened', id: string): void
  (event: 'set-audio-language', language: string): void
  (event: 'live-state', state: string): void
  (event: 'live-status', status: { state: string; sessionId: string; elapsedMs: number }): void
}>()

const status = ref<Status>({
  state: 'idle',
  sessionId: '',
  elapsedMs: 0,
  provider: '',
  microphoneState: '',
  outputState: '',
  pending: 0,
  failed: 0,
  message: '',
  diarizeEnabled: false,
  diarizeNote: '',
  diarizeSessionId: '',
  meetSpeakers: null,
})
const view = ref<View | null>(null)
const mics = ref<Mic[]>([])
const selectedMic = ref('')
const message = ref('')
const busy = ref(false)
const list = ref<HTMLElement | null>(null)
const editing = ref<SpeakerRef | null>(null)
const draftName = ref('')
const tick = ref(0)
// Phase 3: a voluntary voice sample, used to clear echoes of the user's own
// voice from the meeting_output track. Off until one is recorded.
const hasVoiceSample = ref(false)
const recordingSample = ref(false)
const sampleMessage = ref('')

const recording = computed(() => status.value.state === 'recording')
const processing = computed(() => status.value.state === 'processing')
// The meeting on screen is the one being recorded only when ids match: a saved
// meeting can be read while another is recording.
const shownIsLive = computed(
  () =>
    !!view.value &&
    view.value.sessionId === status.value.sessionId &&
    status.value.state !== 'idle',
)
const liveText = computed(() => {
  if (!shownIsLive.value) return 'En pausa'
  return processing.value ? 'Procesando' : 'Grabando'
})
const diarizeNoteShown = computed(
  () =>
    status.value.diarizeEnabled &&
    !!status.value.diarizeNote &&
    !!view.value &&
    status.value.diarizeSessionId === view.value.sessionId,
)
const hasAlerts = computed(
  () =>
    !!status.value.message || !!status.value.failed || diarizeNoteShown.value || !!message.value,
)
const providerLabels: Record<string, string> = {
  deepseek: 'DeepSeek',
  azure: 'Azure OpenAI',
  openai: 'OpenAI',
  local: 'Whisper local',
}
const providerLabel = computed(() => providerLabels[status.value.provider] || 'OpenAI')
const selectedMicAvailable = computed(() => mics.value.some((mic) => mic.app === selectedMic.value))
const canStart = computed(
  () =>
    !busy.value &&
    !recordingSample.value &&
    status.value.state === 'idle' &&
    !!selectedMic.value &&
    selectedMicAvailable.value,
)
const speakers = computed(
  () => view.value?.speakers ?? { microphone: 'Yo', meeting_output: 'Participante' },
)
// Every distinct speaker actually present in this meeting's segments, in
// first-appearance order, so the rename chips match who really spoke instead
// of always showing a fixed microphone/meeting_output pair.
const presentSpeakers = computed<SpeakerRef[]>(() => {
  const seen = new Set<string>()
  const refs: SpeakerRef[] = []
  for (const segment of view.value?.segments ?? []) {
    if (segment.status !== 'ok') continue
    const dedupeKey = `${segment.track}:${segment.speakerKey}`
    if (seen.has(dedupeKey)) continue
    seen.add(dedupeKey)
    refs.push({ track: segment.track, speakerKey: segment.speakerKey })
  }
  return refs
})

// One color per person, in order of first appearance, shared by the chips
// above and the names in the transcript.
const speakerPalette = ['#86d6b0', '#c2a8ff', '#f2b880', '#7cc4f2', '#f28aa8', '#d8d27a']
function speakerColor(track: string, speakerKey = '') {
  const refs = presentSpeakers.value
  let index = refs.findIndex((ref) => ref.track === track && ref.speakerKey === speakerKey)
  // Live partials carry no speaker key: borrow the first speaker of the same
  // track, else take the next palette slot not used by a saved speaker.
  if (index < 0) index = refs.findIndex((ref) => ref.track === track)
  if (index < 0) {
    const pending = partialRows.value
      .map(([t]) => t)
      .filter((t) => !refs.some((r) => r.track === t))
    index = refs.length + Math.max(pending.indexOf(track), 0)
  }
  return speakerPalette[index % speakerPalette.length]
}

// Chat-style: name and time only when the speaker changes or after a pause,
// instead of repeating them on every block.
const groupGapMs = 30_000
const rows = computed(() => {
  let previous: Segment | null = null
  return (view.value?.segments ?? []).map((segment) => {
    const continued =
      segment.status === 'ok' &&
      previous?.status === 'ok' &&
      previous.track === segment.track &&
      previous.speakerKey === segment.speakerKey &&
      segment.startMs - previous.endMs < groupGapMs
    previous = segment
    return { segment, continued }
  })
})

const setupOpen = ref(false)
watch(
  () => status.value.state,
  (state) => {
    if (state !== 'idle') setupOpen.value = false
  },
)
const selectedMicLabel = computed(
  () => mics.value.find((mic) => mic.app === selectedMic.value)?.label ?? 'sin micrófono',
)

const trackText: Record<string, string> = {
  ok: 'capturando',
  starting: 'iniciando',
  missing: 'no disponible',
  reconnecting: 'reconectando',
  error: 'error',
}
function trackLabel(state: string) {
  return trackText[state] || '—'
}

function clock(ms: number) {
  const total = Math.max(0, Math.floor(ms / 1000))
  const part = (value: number) => String(value).padStart(2, '0')
  return `${part(Math.floor(total / 3600))}:${part(Math.floor(total / 60) % 60)}:${part(total % 60)}`
}

// elapsed advances locally between status events so the timer does not stutter.
const elapsed = computed(() => {
  void tick.value
  return clock(status.value.elapsedMs + (recording.value ? Date.now() - statusAt.value : 0))
})
const statusAt = ref(Date.now())
let timer = 0

// Mirrors the Go side's speakerDisplayKey/trackLabel: a diarized participant's
// own name, falling back to the track's generic name, falling back to "unknown".
function speaker(track: string, speakerKey = '') {
  const key = speakerKey ? `${track}:${speakerKey}` : track
  return speakers.value[key] || speakers.value[track] || 'Hablante desconocido'
}

function sessionDate(iso: string) {
  const when = new Date(iso)
  return Number.isNaN(when.getTime())
    ? iso
    : when.toLocaleString([], {
        day: '2-digit',
        month: '2-digit',
        year: 'numeric',
        hour: '2-digit',
        minute: '2-digit',
      })
}

async function refreshMics() {
  try {
    mics.value = (await Microphones()) as Mic[]
    selectedMic.value = await SelectedMicrophone()
  } catch {
    message.value = 'No se pudo leer los micrófonos (¿PipeWire está activo?).'
  }
}

async function recordSample() {
  recordingSample.value = true
  sampleMessage.value = 'Grabando 8 segundos… hablá con naturalidad.'
  try {
    await RecordVoiceSample()
    hasVoiceSample.value = true
    sampleMessage.value = 'Muestra guardada. Al terminar una reunión se intenta detectar tu eco.'
  } catch (error) {
    sampleMessage.value = String(error)
  } finally {
    recordingSample.value = false
  }
}

async function deleteSample() {
  try {
    await DeleteVoiceSample()
    hasVoiceSample.value = false
    sampleMessage.value = 'Muestra borrada.'
  } catch (error) {
    sampleMessage.value = String(error)
  }
}

const people = ref(0)
const transcriptResize = usePanelResize('sonara-meeting-transcript-height', 300)

async function choosePeople(value: string) {
  people.value = await SetMeetingPeople(Number(value))
}

async function chooseMic(target: string) {
  try {
    selectedMic.value = await SetMicrophone(target)
    message.value = ''
  } catch (error) {
    message.value = String(error)
    await refreshMics()
  }
}

async function load(id: string) {
  partials.value = {}
  if (!id) {
    view.value = null
    return
  }
  try {
    view.value = (await MeetingTranscriptSegments(id)) as View
    message.value = ''
    await scrollToEnd(true)
  } catch (error) {
    view.value = null
    message.value = String(error)
  }
}

// Separation and naming add participants after the text arrived: only the
// names are refreshed, the segments already on screen stay as they are.
async function refreshSpeakers() {
  const id = view.value?.sessionId
  if (!id) return
  try {
    const fresh = (await MeetingTranscriptSegments(id)) as View
    if (view.value?.sessionId === id) view.value.speakers = fresh.speakers
  } catch {
    // keep the names already shown
  }
}

function applyStatus(next: Status) {
  const wasBusy = status.value.state !== 'idle'
  status.value = next
  statusAt.value = Date.now()
  emit('live-state', next.state)
  emit('live-status', { state: next.state, sessionId: next.sessionId, elapsedMs: next.elapsedMs })
  if (wasBusy && next.state === 'idle') {
    emit('sessions-changed')
    void refreshSpeakers()
  }
}

async function scrollToEnd(force = false) {
  const el = list.value
  if (!el) return
  // Same rule as the chat panel: follow new text only if already at the end.
  if (!force && el.scrollHeight - el.scrollTop - el.clientHeight > 90) return
  await nextTick()
  list.value?.scrollTo({ top: list.value.scrollHeight })
}

function upsert(segment: Segment) {
  if (!view.value) return
  const segments = view.value.segments
  const index = segments.findIndex((item) => item.id === segment.id)
  if (index >= 0) segments.splice(index, 1, segment)
  else segments.push(segment)
  // Blocks finish out of order across the two tracks; the shared clock is the order.
  segments.sort((a, b) => a.startMs - b.startMs || a.id - b.id)
  void scrollToEnd()
}

// With a saved meeting open, ▶ continues it; otherwise, and always from the
// sidebar's "Nueva transcripción", it starts a new one.
const resumable = computed(() => !!view.value && status.value.state === 'idle')
async function start(fresh = false) {
  await begin(!fresh && resumable.value ? view.value!.sessionId : '')
}

// begin continues resumeID, or starts a new meeting when it is empty.
async function begin(resumeID: string) {
  if (busy.value) return
  busy.value = true
  message.value = ''
  try {
    const next = (
      resumeID ? await ResumeMeetingTranscript(resumeID) : await StartMeetingTranscript()
    ) as Status
    applyStatus(next)
    emit('opened', next.sessionId)
    emit('sessions-changed')
    await load(next.sessionId)
  } catch (error) {
    message.value = String(error)
  } finally {
    busy.value = false
  }
}

async function stop() {
  applyStatus((await StopMeetingTranscript()) as Status)
}

// The sidebar's "Nueva transcripción" starts the same way as the button here.
defineExpose({ start: () => start(true), resume: (id: string) => begin(id) })

// The summary at the end is written by the model, so exporting takes a few
// seconds; the button says so meanwhile.
const exportMenu = ref(false)
const exporting = ref(false)
// Closes when focus leaves the button and its options, i.e. a click elsewhere.
function closeExportMenu(event: FocusEvent) {
  const menu = event.currentTarget as HTMLElement
  if (!menu.contains(event.relatedTarget as Node | null)) exportMenu.value = false
}
async function exportAs(format: 'txt' | 'md') {
  exportMenu.value = false
  if (!view.value || exporting.value) return
  exporting.value = true
  try {
    const path = await ExportMeetingTranscript(view.value.sessionId, format)
    message.value = path ? `Exportado en ${path}` : ''
  } catch (error) {
    message.value = String(error)
  } finally {
    exporting.value = false
  }
}

async function retry() {
  if (!view.value) return
  try {
    const count = await RetryMeetingSegments(view.value.sessionId)
    message.value = count
      ? `Se recuperaron ${count} fragmento(s).`
      : 'No se pudo recuperar ningún fragmento.'
    await load(view.value.sessionId)
  } catch (error) {
    message.value = String(error)
  }
}

function editName(ref: SpeakerRef) {
  editing.value = ref
  draftName.value = speaker(ref.track, ref.speakerKey)
}

async function saveName() {
  const ref = editing.value
  if (!ref || !view.value) return
  editing.value = null
  try {
    view.value.speakers = await RenameMeetingSpeaker(
      view.value.sessionId,
      ref.track,
      ref.speakerKey,
      draftName.value,
    )
  } catch (error) {
    message.value = String(error)
  }
}

let offStatus: (() => void) | undefined
let offSegment: (() => void) | undefined
let offPartial: (() => void) | undefined
let offSpeakers: (() => void) | undefined

// Words being spoken right now, per track, before their block is stored.
const partials = ref<Record<string, string>>({})
const partialRows = computed(() =>
  Object.entries(partials.value).filter(([, text]) => text.trim() !== ''),
)

onMounted(async () => {
  applyStatus((await MeetingTranscriptStatus()) as Status)
  await refreshMics()
  hasVoiceSample.value = await HasVoiceSample().catch(() => false)
  people.value = await MeetingPeople().catch(() => 0)
  offStatus = EventsOn('meeting:status', (next: Status) => applyStatus(next))
  offSegment = EventsOn('meeting:segment', (event: { sessionId: string; segment: Segment }) => {
    if (event.sessionId !== view.value?.sessionId) return
    upsert(event.segment)
    const { track, speakerKey } = event.segment
    if (speakerKey && !speakers.value[`${track}:${speakerKey}`]) void refreshSpeakers()
  })
  offSpeakers = EventsOn('meeting:speakers', (sessionId: string) => {
    if (sessionId === view.value?.sessionId) void refreshSpeakers()
  })
  offPartial = EventsOn(
    'meeting:partial',
    (event: { sessionId: string; track: string; text: string }) => {
      if (event.sessionId !== view.value?.sessionId) return
      partials.value = { ...partials.value, [event.track]: event.text ?? '' }
      void scrollToEnd()
    },
  )
  timer = window.setInterval(() => {
    tick.value++
  }, 1000)
  // Coming back to the tab while a meeting records shows that meeting.
  await load(props.sessionId || (status.value.state !== 'idle' ? status.value.sessionId : ''))
})

onBeforeUnmount(() => {
  offStatus?.()
  offSegment?.()
  offPartial?.()
  offSpeakers?.()
  window.clearInterval(timer)
})

watch(
  () => props.sessionId,
  (id) => {
    void load(id)
  },
)
</script>

<template>
  <div class="meeting">
    <div class="content-header">
      <div>
        <p class="eyebrow">
          TRANSCRIBIR ·
          {{
            shownIsLive
              ? 'EN CURSO'
              : view
                ? resumable
                  ? 'REUNIÓN GUARDADA · ▶ CONTINÚA'
                  : 'REUNIÓN GUARDADA'
                : 'NUEVA'
          }}
        </p>
        <h1>
          {{ view ? `Reunión · ${sessionDate(view.startedAt)}` : 'Transcripción de reunión' }}
        </h1>
        <p class="workspace-subtitle">Quién habla y qué dijo, línea por línea.</p>
      </div>
      <div class="content-actions">
        <CaptureButton
          size="lg"
          :live="recording"
          :busy="busy || processing"
          :disabled="!recording && !canStart"
          :start-label="resumable ? 'Continuar esta reunión' : 'Iniciar transcripción'"
          stop-label="Detener transcripción"
          :busy-label="processing ? 'Terminando de transcribir lo grabado…' : 'Iniciando…'"
          :reason="selectedMicAvailable ? undefined : 'Elegí un micrófono en Ajustes para empezar'"
          @toggle="recording ? stop() : start()"
        />
      </div>
    </div>
    <div class="meeting-controls" :class="{ 'setup-open': setupOpen }">
      <div class="meeting-toolbar">
        <div class="capture-summary">
          <span :title="selectedMicLabel">{{ selectedMicLabel }}</span>
          <span>{{ audioLanguage === 'en' ? 'English' : 'Español' }}</span>
          <span>{{ providerLabel }}</span>
          <span v-if="!status.diarizeEnabled">sin separación</span>
        </div>
        <button
          class="meeting-secondary setup-toggle"
          :aria-expanded="setupOpen"
          aria-controls="meeting-setup"
          @click="setupOpen = !setupOpen"
        >
          Ajustes <AppIcon name="chevron" :size="12" :class="{ flipped: setupOpen }" />
        </button>
      </div>
      <div
        v-if="!selectedMicAvailable && !recording && !processing && !setupOpen"
        class="meeting-note"
      >
        Elegí un micrófono en Ajustes para empezar.
      </div>
      <section
        v-show="setupOpen"
        id="meeting-setup"
        class="meeting-setup"
        aria-label="Ajustes de grabación"
      >
        <div class="setup-grid">
          <div class="field">
            <label for="meeting-mic">Micrófono</label>
            <div class="meeting-mic">
              <select
                id="meeting-mic"
                :value="selectedMic"
                :disabled="recording || processing"
                @change="chooseMic(($event.target as HTMLSelectElement).value)"
              >
                <option value="">Elegí un micrófono…</option>
                <option v-for="mic in mics" :key="mic.target" :value="mic.app">
                  {{ mic.label }}
                </option>
              </select>
              <button
                title="Actualizar micrófonos"
                aria-label="Actualizar micrófonos"
                :disabled="recording"
                @click="refreshMics"
              >
                <AppIcon name="refresh" :size="13" />
              </button>
            </div>
          </div>
          <div class="field">
            <label
              for="meeting-language"
              title="Idioma en que se habla: forzar otro inventa palabras"
              >Idioma</label
            >
            <select
              id="meeting-language"
              :value="audioLanguage"
              :disabled="recording || processing"
              @change="emit('set-audio-language', ($event.target as HTMLSelectElement).value)"
            >
              <option value="es">Español</option>
              <option value="en">English</option>
            </select>
          </div>
        </div>
        <details v-if="status.diarizeEnabled" class="speaker-setup">
          <summary>Participantes y detección de eco</summary>
          <div class="speaker-setup-grid">
            <div class="field">
              <label for="meeting-people" title="Cuántas personas hablan por este micrófono"
                >Personas en la sala</label
              >
              <select
                id="meeting-people"
                :value="people"
                @change="choosePeople(($event.target as HTMLSelectElement).value)"
              >
                <option :value="0">Automático</option>
                <option v-for="n in 6" :key="n" :value="n">{{ n }}</option>
              </select>
            </div>
            <div class="field">
              <span class="field-label">Muestra de voz</span>
              <div class="sample-actions">
                <button
                  v-if="!hasVoiceSample"
                  class="meeting-secondary"
                  :disabled="recordingSample || recording || processing"
                  @click="recordSample"
                >
                  {{ recordingSample ? 'Grabando…' : 'Grabar muestra' }}
                </button>
                <template v-else>
                  <span class="sample-status">✓ Grabada</span>
                  <button
                    class="link-button"
                    :disabled="recordingSample || recording || processing"
                    @click="recordSample"
                  >
                    Regrabar
                  </button>
                  <button
                    class="link-button"
                    :disabled="recordingSample || recording || processing"
                    @click="deleteSample"
                  >
                    Borrar
                  </button>
                </template>
              </div>
            </div>
          </div>
          <small v-if="sampleMessage" class="meeting-message" role="status">{{
            sampleMessage
          }}</small>
        </details>
        <p v-if="!status.diarizeEnabled" class="meeting-note">
          Separación de participantes desactivada. Requiere sherpa-onnx o una clave de Gemini.
        </p>
        <p
          class="meeting-note"
          title="Graba tu micrófono y el audio de la reunión (Teams o navegador, fuente elegida con el botón de audio de la barra superior)."
        >
          El audio no se guarda. Avisá que estás transcribiendo.
        </p>
      </section>
      <div v-if="status.state !== 'idle'" class="track-status" role="status">
        <span class="rec-dot" :class="{ live: recording }"></span>
        <span
          >Tu micrófono:
          <em :class="status.microphoneState">{{ trackLabel(status.microphoneState) }}</em></span
        >
        <span
          >Reunión: <em :class="status.outputState">{{ trackLabel(status.outputState) }}</em></span
        >
        <span v-if="status.meetSpeakers?.length"
          >Google Meet: {{ status.meetSpeakers.join(', ') }}</span
        >
        <span v-if="status.pending">En cola: {{ status.pending }}</span>
        <span v-if="processing">Terminando de transcribir lo grabado…</span>
      </div>
      <div v-if="hasAlerts" class="meeting-alerts">
        <div v-if="status.message" class="meeting-warning" role="alert">{{ status.message }}</div>
        <div v-if="status.failed" class="meeting-warning" role="alert">
          {{ status.failed }} fragmento(s) no se pudieron transcribir y quedan marcados.
          <button class="meeting-secondary" @click="retry">Reintentar</button>
        </div>
        <div v-if="diarizeNoteShown" class="meeting-warning" role="status">
          {{ status.diarizeNote }}
        </div>
        <small v-if="message" class="meeting-message" role="status">{{ message }}</small>
      </div>
    </div>

    <section
      class="panel meeting-transcript resizable-panel"
      :class="{ resizing: transcriptResize.resizing.value }"
      :style="transcriptResize.style.value"
    >
      <div class="panel-heading transcript-heading">
        <span>Transcripción</span>
        <span
          class="live-label"
          :class="{ 'is-live': shownIsLive && recording, 'is-busy': shownIsLive && processing }"
          role="status"
        >
          <i></i>{{ liveText }}<template v-if="shownIsLive"> · {{ elapsed }}</template>
        </span>
        <span v-if="view" class="speaker-names">
          <template v-for="ref in presentSpeakers" :key="ref.track + ':' + ref.speakerKey">
            <input
              v-if="editing && editing.track === ref.track && editing.speakerKey === ref.speakerKey"
              v-model="draftName"
              class="speaker-input"
              maxlength="60"
              :placeholder="speaker(ref.track, ref.speakerKey)"
              @keydown.enter.prevent="saveName"
              @keydown.esc="editing = null"
              @blur="saveName"
            />
            <button
              v-else
              class="speaker-chip"
              :style="{ color: speakerColor(ref.track, ref.speakerKey) }"
              :title="'Cambiar nombre de ' + speaker(ref.track, ref.speakerKey)"
              @click="editName(ref)"
            >
              {{ speaker(ref.track, ref.speakerKey) }} <AppIcon name="pencil" :size="11" />
            </button>
          </template>
        </span>
        <div v-if="view?.segments.length" class="transcript-actions">
          <span class="export-menu" @focusout="closeExportMenu" @keydown.esc="exportMenu = false">
            <button
              class="meeting-secondary"
              :disabled="exporting"
              :aria-expanded="exportMenu"
              aria-haspopup="menu"
              @click="exportMenu = !exportMenu"
            >
              {{ exporting ? 'Exportando…' : 'Exportar' }} <AppIcon name="chevron" :size="12" />
            </button>
            <span v-if="exportMenu" class="export-options" role="menu">
              <button role="menuitem" @click="exportAs('txt')">
                <strong>Texto</strong><small>.txt, para cualquier editor</small>
              </button>
              <button role="menuitem" @click="exportAs('md')">
                <strong>Markdown</strong><small>.md, con títulos y hablantes en negrita</small>
              </button>
            </span>
          </span>
        </div>
      </div>
      <div v-if="view && (view.segments.length || partialRows.length)" ref="list" class="segments">
        <template v-for="{ segment, continued } in rows" :key="segment.id">
          <div v-if="segment.status === 'ok'" class="turn" :class="{ continued }">
            <div v-if="!continued" class="turn-head">
              <strong :style="{ color: speakerColor(segment.track, segment.speakerKey) }">{{
                speaker(segment.track, segment.speakerKey)
              }}</strong>
              <time>{{ clock(segment.startMs) }}</time>
            </div>
            <p>{{ segment.text }}</p>
          </div>
          <p v-else-if="segment.status === 'echo'" class="segment echo">
            <time>{{ clock(segment.startMs) }}</time><span>{{
              segment.track === 'microphone'
                ? 'Voz de los parlantes captada por tu micrófono, omitida como duplicado.'
                : 'Eco de tu propia voz, omitido como duplicado.'
            }}</span>
          </p>
          <p v-else class="segment gap" :class="segment.status">
            <time>{{ clock(segment.startMs) }}–{{ clock(segment.endMs) }}</time>
            <span
              >{{
                segment.status === 'failed'
                  ? 'Sin transcribir: falló la transcripción'
                  : 'Sin transcribir: audio no capturado'
              }}
              ({{ speaker(segment.track, segment.speakerKey) }})</span
            >
          </p>
        </template>
        <div v-for="[track, text] in partialRows" :key="'partial:' + track" class="turn partial">
          <div class="turn-head">
            <strong :style="{ color: speakerColor(track) }">{{ speaker(track) }}</strong>
            <time>ahora</time>
          </div>
          <p>{{ text }}</p>
        </div>
      </div>
      <div v-else class="empty-state">
        <span class="empty-icon" aria-hidden="true"><AppIcon name="sparkle" :size="22" /></span>
        <p v-if="shownIsLive">Escuchando… el texto aparece mientras hablan.</p>
        <p v-else-if="view">Esta reunión no tiene texto guardado.</p>
        <template v-else>
          <p>Tocá ▶ para empezar una reunión nueva, o abrí una guardada desde la barra lateral.</p>
          <ResumeCard
            v-if="recent && status.state === 'idle'"
            :row="recent"
            :disabled="!canStart"
            @continue="begin"
          />
        </template>
      </div>
      <div
        class="panel-resizer"
        role="separator"
        aria-label="Cambiar alto de la transcripción"
        aria-orientation="horizontal"
        tabindex="0"
        @pointerdown="transcriptResize.start"
        @pointermove="transcriptResize.move"
        @pointerup="transcriptResize.stop"
        @pointercancel="transcriptResize.stop"
        @lostpointercapture="transcriptResize.stop"
        @keydown.up.prevent="transcriptResize.nudge($event, -16)"
        @keydown.down.prevent="transcriptResize.nudge($event, 16)"
      ></div>
    </section>
  </div>
</template>

<style scoped>
.meeting {
  display: grid;
  gap: 12px;
}
.meeting > .content-header {
  margin-bottom: 0;
}
.meeting-controls {
  padding: 6px 10px;
  display: grid;
  gap: 6px;
  border: 1px solid rgb(41 45 53 / var(--surface-opacity));
  border-radius: 9px;
  background: rgb(19 20 27 / calc(0.9 * var(--surface-opacity)));
}
.meeting-controls.setup-open {
  padding: 10px 12px;
  gap: 8px;
}
.meeting-toolbar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px 10px;
}
.capture-summary {
  flex: 1 1 180px;
  min-width: 0;
  display: flex;
  align-items: center;
  gap: 8px;
  color: #a7a9b5;
  font-size: 12px;
}
.capture-summary span {
  white-space: nowrap;
}
.capture-summary span:first-child {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
}
.capture-summary span + span {
  padding-left: 8px;
  border-left: 1px solid rgb(90 92 105 / var(--surface-opacity));
}
.setup-toggle {
  margin-left: auto;
}
.setup-toggle span {
  padding-left: 3px;
}
.meeting-mic {
  flex: 1;
  min-width: 0;
  display: flex;
  gap: 5px;
}
.meeting-mic select,
#meeting-people,
#meeting-language {
  min-width: 0;
  flex: 1;
  padding: 9px 32px 9px 10px;
  border: 1px solid var(--line-input);
  border-radius: 8px;
  color: var(--text-strong);
  background: var(--surface-input)
    url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='12' height='12' viewBox='0 0 24 24' fill='none' stroke='%23858b95' stroke-width='2.5' stroke-linecap='round' stroke-linejoin='round'%3E%3Cpath d='M6 9l6 6 6-6'/%3E%3C/svg%3E")
    no-repeat right 11px center;
  appearance: none;
  font-size: 13px;
}
#meeting-people,
#meeting-language {
  flex: none;
  width: 100%;
}
.setup-grid {
  display: grid;
  grid-template-columns: minmax(0, 2fr) minmax(90px, 1fr);
  gap: 10px;
  align-items: end;
}
.field {
  display: grid;
  gap: 7px;
  min-width: 0;
}
.field > label,
.field-label {
  color: #9b9daa;
  font-size: 12px;
  letter-spacing: 0.02em;
}
.sample-actions .meeting-secondary {
  padding: 5px 9px;
}
.sample-actions {
  display: flex;
  gap: 10px;
  align-items: center;
  flex-wrap: wrap;
  min-height: 30px;
}
.track-status {
  display: flex;
  flex-wrap: wrap;
  gap: 6px 16px;
  align-items: center;
  color: var(--text-muted);
  font:
    12px 'DM Mono',
    monospace;
}
.track-status strong {
  color: var(--text-strong);
  font-weight: 500;
}
.track-status em {
  font-style: normal;
  color: var(--live);
}
.track-status em.missing,
.track-status em.error,
.track-status em.reconnecting {
  color: var(--warn);
}
.rec-dot {
  display: inline-block;
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: var(--text-dim);
}
.rec-dot.live {
  background: #e0687e;
  animation: rec-blink 1.2s ease-in-out infinite;
}
@keyframes rec-blink {
  50% {
    opacity: 0.35;
  }
}
.meeting-alerts {
  display: grid;
  gap: 6px;
  max-height: 96px;
  overflow-y: auto;
  scrollbar-width: thin;
}
.live-label.is-busy {
  color: var(--warn);
}
.live-label.is-busy i {
  background: var(--warn);
}
.meeting > .content-header h1,
.meeting > .content-header .workspace-subtitle {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.meeting-warning {
  padding: 8px 10px;
  display: flex;
  gap: 10px;
  align-items: center;
  justify-content: space-between;
  border-radius: 6px;
  border: 1px solid rgb(122 103 60 / var(--surface-opacity));
  color: var(--warn);
  background: rgb(57 44 32 / var(--surface-opacity));
  font-size: 12px;
}
.meeting-message {
  color: var(--text-tinted);
  font-size: 12px;
  overflow-wrap: anywhere;
}
.export-menu {
  position: relative;
}
.export-options {
  position: absolute;
  z-index: 30;
  top: calc(100% + 6px);
  right: 0;
  width: 250px;
  padding: 5px;
  display: grid;
  gap: 2px;
  border: 1px solid var(--line-input);
  border-radius: 9px;
  background: var(--surface-1);
  box-shadow: 0 16px 40px #000a;
}
.export-options button {
  padding: 8px 10px;
  display: grid;
  gap: 2px;
  text-align: left;
  border-radius: 6px;
  background: transparent;
}
.export-options button:hover {
  background: var(--surface-2);
}
.export-options strong {
  color: var(--text-strong);
  font-size: 12px;
}
.export-options small {
  color: var(--text-hint);
  font-size: 11px;
}
.meeting-transcript {
  min-height: 300px;
  height: clamp(300px, calc(100vh - 300px), 700px);
}
.speaker-names {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}
.speaker-input {
  width: 110px;
  padding: 4px 6px;
  border: 1px solid #3d6a5c;
  border-radius: 5px;
  outline: none;
  color: #eee;
  background: var(--surface-input);
  font:
    11px 'DM Mono',
    monospace;
}
.segments {
  flex: 1;
  min-height: 0;
  padding: 14px 18px;
  overflow-y: auto;
  overscroll-behavior: contain;
  scrollbar-width: thin;
  scrollbar-color: #3d6a5c transparent;
}
.turn {
  margin-top: 14px;
}
.turn:first-child {
  margin-top: 0;
}
.turn.continued {
  margin-top: 4px;
}
.turn.partial p {
  color: var(--text-muted);
  font-style: italic;
}
.turn.partial p::after {
  content: '▍';
  margin-left: 2px;
  color: var(--accent-strong);
  animation: rec-blink 1s steps(1) infinite;
}
.turn-head {
  display: flex;
  gap: 8px;
  align-items: baseline;
  margin-bottom: 2px;
}
.turn-head strong {
  font-size: 13px;
  font-weight: 600;
}
.turn-head time {
  color: var(--text-dim);
  font:
    11px 'DM Mono',
    monospace;
}
.turn p {
  margin: 0;
  color: #d4d5dc;
  font-size: 13px;
  line-height: 1.55;
  overflow-wrap: anywhere;
}
.meeting-setup {
  display: grid;
  gap: 9px;
  padding-top: 8px;
  border-top: 1px solid rgb(41 45 53 / var(--surface-opacity));
}
.speaker-setup {
  border-top: 1px solid rgb(41 45 53 / var(--surface-opacity));
  padding-top: 8px;
}
.speaker-setup summary {
  cursor: pointer;
  color: #c9cad3;
  font-size: 13px;
}
.speaker-setup-grid {
  display: grid;
  grid-template-columns: minmax(90px, 1fr) minmax(0, 2fr);
  gap: 10px;
  margin: 8px 0;
}
.transcript-heading {
  height: auto;
  min-height: 40px;
  padding: 5px 12px;
  flex-wrap: wrap;
  justify-content: flex-start;
  gap: 6px 10px;
}
.transcript-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-left: auto;
}
@media (max-width: 520px) {
  .setup-grid,
  .speaker-setup-grid {
    grid-template-columns: minmax(0, 1fr);
  }
  .capture-summary {
    order: 1;
    flex-basis: 100%;
  }
}
.segment {
  margin: 10px 0;
  display: grid;
  grid-template-columns: 62px 96px minmax(0, 1fr);
  gap: 8px;
  font-size: 13px;
  line-height: 1.55;
  overflow-wrap: anywhere;
}
.segment time {
  color: var(--text-dim);
  font:
    11px 'DM Mono',
    monospace;
  padding-top: 2px;
}
.segment strong {
  color: var(--live);
  font-weight: 600;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.segment.meeting_output strong {
  color: var(--accent-pale);
}
.segment span {
  color: #d4d5dc;
}
.segment.gap {
  grid-template-columns: 130px minmax(0, 1fr);
  color: var(--text-muted);
  font-style: italic;
}
.segment.gap span {
  color: #b5a37a;
}
.segment.echo {
  grid-template-columns: 62px minmax(0, 1fr);
  color: var(--text-hint);
  font-style: italic;
  opacity: 0.75;
}
@media (max-width: 760px) {
  .segment {
    grid-template-columns: 56px minmax(0, 1fr);
  }
  .segment strong {
    grid-column: 2;
  }
  .segment span {
    grid-column: 2;
  }
}
</style>
