<script setup lang="ts">
import AppIcon from './AppIcon.vue'
import { onMounted, ref, watch } from 'vue'
import {
  GetAzureOpenAISettings,
  GetCapabilityProviders,
  GetPracticeVoiceSpeed,
  SetAzureOpenAIConfig,
  SetDeepSeekAPIKey,
  SetGeminiAPIKey,
  SetLiveTranscribeMode,
  SetLiveTranscribeProvider,
  SetMeetingProvider,
  SetDiarizationProvider,
  SetOpenAIAPIKey,
  SetTextProvider,
  SetPracticeVoiceProvider,
  SetPracticeVoiceSpeed,
  SetVisionProvider,
  AIEndpoint,
  ProviderStatus,
  MCPConnection,
} from '../../wailsjs/go/app/App'
import type { AudioSourceOption } from '../types'
import { copyText } from '../clipboard'

defineProps<{
  audioSources: AudioSourceOption[]
  selectedAudioSource: string
  audioGuessing: boolean
  audioCandidates: number
  audioSourceMessage: string
  audioLanguage: string
}>()

const emit = defineEmits<{
  (event: 'refresh-audio-sources'): void
  (event: 'select-audio-source', target: string): void
  (event: 'set-audio-language', language: string): void
}>()

const show = defineModel<boolean>('show', { default: false })
const endpoint = defineModel<string>('endpoint', { default: '' })

const apiKey = ref('')
const apiKeyMessage = ref('')
const savingApiKey = ref(false)

const deepseekKey = ref('')
const deepseekMessage = ref('')

const azureEndpoint = ref('')
const azureChatApiVersion = ref('')
const azureTranscribeApiVersion = ref('')
const azureChatDeployment = ref('')
const azureTranscribeDeployment = ref('')
const azureLiveDeployment = ref('')
const azureSpeechDeployment = ref('')
const azureKey = ref('')
const azureHasKey = ref(false)
const azureMessage = ref('')
const savingAzure = ref(false)

const geminiKey = ref('')
const geminiMessage = ref('')

// Tabs: what changes often (Uso) first; keys are set once (Claves).
type SettingsTab = 'uso' | 'claves' | 'audio' | 'mcp'
const tabs: { id: SettingsTab; label: string }[] = [
  { id: 'uso', label: 'Uso' },
  { id: 'claves', label: 'Claves' },
  { id: 'audio', label: 'Audio' },
  { id: 'mcp', label: 'MCP' },
]
const tabStorageKey = 'sonara.settingsTab'
const storedTab = localStorage.getItem(tabStorageKey)
const tab = ref<SettingsTab>(
  tabs.some((t) => t.id === storedTab) ? (storedTab as SettingsTab) : 'uso',
)
watch(tab, (value) => localStorage.setItem(tabStorageKey, value))
const mcpCommand = ref('')
const mcpJSON = ref('')
const mcpMessage = ref('')
async function loadMCP() {
  try {
    const info = await MCPConnection()
    mcpCommand.value = info.claudeCommand
    mcpJSON.value = info.mcpServersJSON
  } catch (error) {
    mcpMessage.value = String(error)
  }
}
const copied = ref('')
let copiedTimer = 0
async function copyMCP(value: string, which: string) {
  mcpMessage.value = ''
  try {
    await copyText(value)
    copied.value = which
    window.clearTimeout(copiedTimer)
    copiedTimer = window.setTimeout(() => (copied.value = ''), 1400)
  } catch (error) {
    mcpMessage.value = String(error)
  }
}
watch(
  show,
  (open) => {
    if (open) void loadMCP()
  },
  { immediate: true },
)

// Which providers have a key, so the dropdowns can flag the missing ones.
const ready = ref({
  openai: false,
  deepseek: false,
  azure: false,
  azureTranscribe: false,
  gemini: false,
  localDiarization: false,
})
async function loadStatus() {
  try {
    ready.value = await ProviderStatus()
  } catch {
    // Leave every provider unflagged rather than guess.
  }
}
function missing(provider: string, transcribe = false): string {
  const ok =
    provider === 'local' ||
    (provider === 'azure' && transcribe
      ? ready.value.azureTranscribe
      : ready.value[provider as 'openai' | 'deepseek' | 'azure'])
  return ok ? '' : ' (falta configurar)'
}

// One explicit provider per capability, no fallback chain — see
// providers_settings.go. Each dropdown change takes effect immediately.
const providerText = ref('openai')
const providerVision = ref('openai')
const providerLiveTranscribe = ref('openai')
const providerMeeting = ref('openai')
const providerDiarization = ref('local')
const providerVoice = ref('openai')
const voiceSpeed = ref(1)
const savingVoiceSpeed = ref(false)
const voiceSpeedFormat = new Intl.NumberFormat('es', { maximumFractionDigits: 2 })
const liveMode = ref('batch')
const providersMessage = ref('')

async function loadAzureSettings() {
  try {
    const form = await GetAzureOpenAISettings()
    azureEndpoint.value = form.endpoint
    azureChatApiVersion.value = form.chatApiVersion
    azureTranscribeApiVersion.value = form.transcribeApiVersion
    azureChatDeployment.value = form.chatDeployment
    azureTranscribeDeployment.value = form.transcribeDeployment
    azureLiveDeployment.value = form.liveDeployment
    azureSpeechDeployment.value = form.speechDeployment
    azureHasKey.value = form.hasKey
  } catch {
    // Settings dialog just shows blank fields; not worth a user-facing error.
  }
}

async function loadProviders() {
  try {
    const providers = await GetCapabilityProviders()
    providerText.value = providers.text
    providerVision.value = providers.vision
    providerLiveTranscribe.value = providers.liveTranscribe
    providerMeeting.value = providers.meeting
    providerDiarization.value = providers.diarization || 'local'
    providerVoice.value = providers.practiceVoice
    liveMode.value = providers.liveMode || 'batch'
    voiceSpeed.value = await GetPracticeVoiceSpeed()
  } catch {
    // Keep the "openai" defaults the refs already have.
  }
}

async function saveApiKey() {
  if (savingApiKey.value) return
  savingApiKey.value = true
  apiKeyMessage.value = ''
  try {
    const removing = !apiKey.value
    await SetOpenAIAPIKey(apiKey.value)
    apiKey.value = ''
    await loadStatus()
    await refreshEndpoint()
    apiKeyMessage.value = removing
      ? 'API key eliminada de esta sesión'
      : 'API key configurada para esta sesión'
  } catch (error) {
    apiKeyMessage.value = String(error || 'No se pudo guardar la API key')
  } finally {
    savingApiKey.value = false
  }
}

function removeApiKey() {
  apiKey.value = ''
  void saveApiKey()
}

async function saveDeepSeekKey() {
  if (savingApiKey.value) return
  savingApiKey.value = true
  deepseekMessage.value = ''
  try {
    const removing = !deepseekKey.value
    await SetDeepSeekAPIKey(deepseekKey.value)
    deepseekKey.value = ''
    await loadStatus()
    await refreshEndpoint()
    deepseekMessage.value = removing
      ? 'Clave quitada.'
      : 'Clave guardada. Elegí DeepSeek en "Proveedores" para usarla.'
  } catch (error) {
    deepseekMessage.value = String(error || 'No se pudo guardar la clave')
  } finally {
    savingApiKey.value = false
  }
}

function removeDeepSeekKey() {
  deepseekKey.value = ''
  void saveDeepSeekKey()
}

async function saveAzureConfig(clearKey: boolean) {
  if (savingAzure.value) return
  savingAzure.value = true
  azureMessage.value = ''
  try {
    await SetAzureOpenAIConfig(
      azureEndpoint.value,
      azureChatApiVersion.value,
      azureTranscribeApiVersion.value,
      azureChatDeployment.value,
      azureTranscribeDeployment.value,
      azureLiveDeployment.value,
      azureSpeechDeployment.value,
      azureKey.value,
      clearKey,
    )
    azureKey.value = ''
    await loadAzureSettings() // reload hasKey from the backend rather than guess it here
    await loadStatus()
    await refreshEndpoint()
    azureMessage.value = clearKey
      ? 'Clave quitada.'
      : 'Guardado. Elegí Azure en "Proveedores" para usarlo.'
  } catch (error) {
    azureMessage.value = String(error || 'No se pudo guardar')
  } finally {
    savingAzure.value = false
  }
}

async function setLiveMode(mode: string) {
  providersMessage.value = ''
  try {
    await SetLiveTranscribeMode(mode)
    liveMode.value = mode
  } catch (error) {
    providersMessage.value = String(error || 'No se pudo cambiar el modo')
    await loadProviders()
  }
}

// The footer's "IA: …" names the text provider and whether it is set up.
async function refreshEndpoint() {
  endpoint.value = await AIEndpoint()
}

async function setProvider(
  capability: 'text' | 'vision' | 'liveTranscribe' | 'meeting' | 'diarization' | 'voice',
  name: string,
) {
  providersMessage.value = ''
  try {
    if (capability === 'text') {
      await SetTextProvider(name)
      await loadProviders()
    } else if (capability === 'vision') {
      await SetVisionProvider(name)
      providerVision.value = name
    } else if (capability === 'liveTranscribe') {
      await SetLiveTranscribeProvider(name)
      providerLiveTranscribe.value = name
    } else if (capability === 'voice') {
      await SetPracticeVoiceProvider(name)
      await loadProviders()
    } else if (capability === 'diarization') {
      await SetDiarizationProvider(name)
      providerDiarization.value = name
    } else {
      await SetMeetingProvider(name)
      providerMeeting.value = name
    }
    await refreshEndpoint()
  } catch (error) {
    providersMessage.value = String(error || 'No se pudo cambiar el proveedor')
    await loadProviders() // revert the dropdown to what is actually active
  }
}

async function saveVoiceSpeed(event: Event) {
  const speed = (event.target as HTMLInputElement).valueAsNumber
  savingVoiceSpeed.value = true
  providersMessage.value = ''
  try {
    await SetPracticeVoiceSpeed(speed)
    voiceSpeed.value = speed
  } catch (error) {
    providersMessage.value = String(error)
    await loadProviders()
  } finally {
    savingVoiceSpeed.value = false
  }
}

async function saveGeminiKey() {
  if (savingApiKey.value) return
  savingApiKey.value = true
  geminiMessage.value = ''
  try {
    const removing = !geminiKey.value
    await SetGeminiAPIKey(geminiKey.value)
    geminiKey.value = ''
    await loadStatus()
    geminiMessage.value = removing
      ? 'Clave quitada: las reuniones ya no separan participantes.'
      : 'Clave guardada. Se usa sólo si elegís Gemini en Proveedores → Separación de participantes.'
  } catch (error) {
    geminiMessage.value = String(error || 'No se pudo guardar la clave')
  } finally {
    savingApiKey.value = false
  }
}

function removeGeminiKey() {
  geminiKey.value = ''
  void saveGeminiKey()
}

onMounted(async () => {
  await Promise.all([loadAzureSettings(), loadProviders(), loadStatus()])
})
</script>

<template>
  <div v-if="show" class="modal-overlay" @click.self="show = false" @keydown.esc="show = false">
    <section
      class="settings-dialog"
      role="dialog"
      aria-modal="true"
      aria-labelledby="settings-title"
    >
      <header class="dialog-header">
        <div>
          <p class="eyebrow">SONARA</p>
          <h2 id="settings-title">Configuración</h2>
        </div>
        <button class="dialog-close" aria-label="Cerrar configuración" @click="show = false">
          <AppIcon name="close" :size="15" />
        </button>
      </header>
      <nav class="settings-tabs" role="tablist" aria-label="Secciones de configuración">
        <button
          v-for="item in tabs"
          :id="`settings-tab-${item.id}`"
          :key="item.id"
          role="tab"
          :aria-selected="tab === item.id"
          :aria-controls="`settings-panel-${item.id}`"
          :class="{ active: tab === item.id }"
          @click="tab = item.id"
        >
          {{ item.label }}
        </button>
      </nav>
      <div
        v-show="tab === 'uso'"
        :id="'settings-panel-uso'"
        class="settings-section settings-grid"
        role="tabpanel"
        :aria-labelledby="'settings-tab-uso'"
      >
        <h3>Proveedores</h3>
        <small class="provider-hint"
          >Un proveedor exacto por capacidad. Si falla, se muestra el error — nunca se prueba otro
          en silencio.</small
        >
        <label for="provider-text">Texto (copiloto)</label>
        <select
          id="provider-text"
          :value="providerText"
          @change="setProvider('text', ($event.target as HTMLSelectElement).value)"
        >
          <option value="openai">OpenAI{{ missing('openai') }}</option>
          <option value="deepseek">DeepSeek{{ missing('deepseek') }}</option>
          <option value="azure">Azure OpenAI{{ missing('azure') }}</option>
        </select>
        <label for="provider-vision">Visión (capturas de pantalla)</label>
        <select
          id="provider-vision"
          :value="providerVision"
          @change="setProvider('vision', ($event.target as HTMLSelectElement).value)"
        >
          <option value="openai">OpenAI{{ missing('openai') }}</option>
          <option value="deepseek">DeepSeek (no soporta visión){{ missing('deepseek') }}</option>
          <option value="azure">Azure OpenAI{{ missing('azure') }}</option>
        </select>
        <label for="provider-live-transcribe">Transcripción en vivo (copiloto)</label>
        <select
          id="provider-live-transcribe"
          :value="providerLiveTranscribe"
          @change="setProvider('liveTranscribe', ($event.target as HTMLSelectElement).value)"
        >
          <option value="openai">OpenAI{{ missing('openai') }}</option>
          <option value="deepseek">DeepSeek{{ missing('deepseek') }}</option>
          <option value="azure">Azure OpenAI{{ missing('azure', true) }}</option>
          <option value="local">Whisper local (gratis)</option>
        </select>
        <label for="provider-meeting">Transcripción de reuniones</label>
        <select
          id="provider-meeting"
          :value="providerMeeting"
          @change="setProvider('meeting', ($event.target as HTMLSelectElement).value)"
        >
          <option value="openai">OpenAI{{ missing('openai') }}</option>
          <option value="deepseek">DeepSeek{{ missing('deepseek') }}</option>
          <option value="azure">Azure OpenAI{{ missing('azure', true) }}</option>
          <option value="local">Whisper local (gratis)</option>
        </select>
        <label for="provider-diarization">Separación de participantes</label>
        <select
          id="provider-diarization"
          :value="providerDiarization"
          @change="setProvider('diarization', ($event.target as HTMLSelectElement).value)"
        >
          <option value="local">
            Local, sherpa-onnx (gratis){{ ready.localDiarization ? '' : ' (no instalado)' }}
          </option>
          <option value="gemini">Gemini{{ ready.gemini ? '' : ' (falta la clave)' }}</option>
          <option value="off">Desactivada</option>
        </select>
        <small v-if="providerDiarization === 'gemini'" class="provider-hint"
          >Envía el audio de la reunión a Gemini cada 3 minutos y al terminar. En el nivel gratuito
          el cupo es de 20 pedidos por día.</small
        >
        <small
          v-else-if="providerDiarization === 'local' && !ready.localDiarization"
          class="provider-hint"
          >sherpa-onnx no está instalado: las reuniones se transcriben sin separar participantes.
          Instalación en el README.</small
        >
        <label for="provider-voice">Voz (Práctica)</label>
        <select
          id="provider-voice"
          :value="providerVoice"
          @change="setProvider('voice', ($event.target as HTMLSelectElement).value)"
        >
          <option value="openai">OpenAI{{ missing('openai') }}</option>
          <option value="azure">
            Azure OpenAI{{
              !azureHasKey || !azureSpeechDeployment || !azureTranscribeDeployment
                ? ' (falta configurar)'
                : ''
            }}
          </option>
          <option value="local">Kokoro local (gratis)</option>
        </select>
        <small v-if="providerVoice === 'azure'" class="provider-hint"
          >Azure usa los deployments de voz y transcripción de Claves. Los cambios se aplican a la
          próxima práctica.</small
        >
        <small v-else-if="providerVoice === 'local'" class="provider-hint"
          >Kokoro genera la voz sin conexión. Práctica usa el proveedor de transcripción en vivo y
          el proveedor de texto seleccionados. Instalación en el README.</small
        >
        <label for="voice-speed">
          Velocidad de la voz
          <output for="voice-speed">{{ voiceSpeedFormat.format(voiceSpeed) }}×</output>
        </label>
        <input
          id="voice-speed"
          :value="voiceSpeed"
          @input="voiceSpeed = ($event.target as HTMLInputElement).valueAsNumber"
          type="range"
          min="0.5"
          max="1.5"
          step="0.05"
          :disabled="savingVoiceSpeed"
          @change="saveVoiceSpeed"
        />
        <small class="provider-hint">Se aplica cuando el entrevistador vuelve a hablar.</small>
        <label for="live-mode">Modo de transcripción en vivo (copiloto)</label>
        <select
          id="live-mode"
          :value="liveMode"
          @change="setLiveMode(($event.target as HTMLSelectElement).value)"
        >
          <option value="batch">Por lotes (grabar, subir, transcribir)</option>
          <option value="stream">
            En vivo (OpenAI o Azure, experimental): texto mientras hablan
          </option>
        </select>
        <small class="provider-hint"
          >En vivo requiere OpenAI o Azure OpenAI como proveedor de transcripción en vivo (Azure usa
          su deployment de transcripción en vivo, o el de transcripción), envía audio a 24 kHz y no
          admite el modo manual.</small
        >
        <small v-if="providersMessage" role="status" class="provider-error">{{
          providersMessage
        }}</small>
      </div>
      <div
        v-show="tab === 'claves'"
        :id="'settings-panel-claves'"
        class="settings-section"
        role="tabpanel"
        :aria-labelledby="'settings-tab-claves'"
      >
        <small class="provider-hint"
          >Se guardan localmente. Configurá una vez; después elegí el proveedor en "Uso".</small
        >
        <details class="key-group">
          <summary>
            OpenAI
            <span :class="['key-state', ready.openai ? 'ok' : 'missing']">{{
              ready.openai ? '✓ configurado' : 'sin configurar'
            }}</span>
          </summary>
          <form class="api-key-form" @submit.prevent="saveApiKey">
            <label for="openai-key">API key</label
            ><input
              id="openai-key"
              v-model="apiKey"
              type="password"
              autocomplete="off"
              spellcheck="false"
              placeholder="sk-…"
            /><small>Se guarda localmente en la configuración de Sonara.</small>
            <div class="api-key-actions">
              <button type="submit" :disabled="savingApiKey || !apiKey">
                {{ savingApiKey ? 'Guardando…' : 'Guardar clave' }}</button><button
                type="button"
                :disabled="savingApiKey"
                @click="removeApiKey"
              >
                Quitar
              </button>
            </div>
            <small v-if="apiKeyMessage" role="status">{{ apiKeyMessage }}</small><small
              class="endpoint-status"
              >{{ endpoint || 'Sin conectar' }}</small
            >
          </form>
        </details>
        <details class="key-group">
          <summary>
            Azure OpenAI
            <span :class="['key-state', ready.azure ? 'ok' : 'missing']">{{
              ready.azure ? '✓ configurado' : 'sin configurar'
            }}</span>
          </summary>
          <form class="api-key-form" @submit.prevent="saveAzureConfig(false)">
            <label for="azure-endpoint">Endpoint</label
            ><input
              id="azure-endpoint"
              v-model="azureEndpoint"
              autocomplete="off"
              spellcheck="false"
              placeholder="https://tu-recurso.openai.azure.com"
            />
            <label for="azure-chat-api-version">Versión de API (chat/visión)</label
            ><input
              id="azure-chat-api-version"
              v-model="azureChatApiVersion"
              autocomplete="off"
              spellcheck="false"
              placeholder="vacío = 2025-04-01-preview"
            />
            <label for="azure-transcribe-api-version">Versión de API (transcripción)</label
            ><input
              id="azure-transcribe-api-version"
              v-model="azureTranscribeApiVersion"
              autocomplete="off"
              spellcheck="false"
              placeholder="vacío = 2025-03-01-preview"
            />
            <label for="azure-chat-deployment">Deployment de chat/visión</label
            ><input
              id="azure-chat-deployment"
              v-model="azureChatDeployment"
              autocomplete="off"
              spellcheck="false"
              placeholder="Nombre del deployment"
            />
            <label for="azure-transcribe-deployment">Deployment de transcripción</label
            ><input
              id="azure-transcribe-deployment"
              v-model="azureTranscribeDeployment"
              autocomplete="off"
              spellcheck="false"
              placeholder="Nombre del deployment (opcional)"
            />
            <label for="azure-live-deployment">Deployment de transcripción en vivo</label
            ><input
              id="azure-live-deployment"
              v-model="azureLiveDeployment"
              autocomplete="off"
              spellcheck="false"
              placeholder="gpt-live-transcribe (vacío = el de transcripción)"
            />
            <label for="azure-speech-deployment">Deployment de voz (TTS)</label>
            <input
              id="azure-speech-deployment"
              v-model="azureSpeechDeployment"
              autocomplete="off"
              spellcheck="false"
              placeholder="Ej. gpt-4o-mini-tts"
            />
            <label for="azure-key">API key</label
            ><input
              id="azure-key"
              v-model="azureKey"
              type="password"
              autocomplete="off"
              spellcheck="false"
              :placeholder="
                azureHasKey ? 'Ya guardada — dejar en blanco para mantenerla' : 'Clave del recurso'
              "
            />
            <small
              >Mismo recurso que ya usás para transcribir. La visión sólo funciona si el deployment
              de chat tiene un modelo con visión (GPT-4o o similar). Nada de esto se manda a
              OpenAI/DeepSeek/Gemini.</small
            >
            <div class="api-key-actions">
              <button type="submit" :disabled="savingAzure">
                {{ savingAzure ? 'Guardando…' : 'Guardar' }}</button><button
                type="button"
                :disabled="savingAzure || !azureHasKey"
                @click="saveAzureConfig(true)"
              >
                Quitar clave
              </button>
            </div>
            <small v-if="azureMessage" role="status">{{ azureMessage }}</small>
          </form>
        </details>
        <details class="key-group">
          <summary>
            DeepSeek
            <span :class="['key-state', ready.deepseek ? 'ok' : 'missing']">{{
              ready.deepseek ? '✓ configurado' : 'sin configurar'
            }}</span>
          </summary>
          <form class="api-key-form" @submit.prevent="saveDeepSeekKey">
            <label for="deepseek-key">API key</label
            ><input
              id="deepseek-key"
              v-model="deepseekKey"
              type="password"
              autocomplete="off"
              spellcheck="false"
              placeholder="sk-…"
            /><small
              >Modelo más barato para texto, visión o transcripción. Guardar la clave no cambia nada
              por sí solo: elegí DeepSeek en "Proveedores" para cada capacidad donde lo quieras
              usar.</small
            >
            <div class="api-key-actions">
              <button type="submit" :disabled="savingApiKey || !deepseekKey">
                {{ savingApiKey ? 'Guardando…' : 'Guardar clave' }}</button><button
                type="button"
                :disabled="savingApiKey"
                @click="removeDeepSeekKey"
              >
                Quitar
              </button>
            </div>
            <small v-if="deepseekMessage" role="status">{{ deepseekMessage }}</small>
          </form>
        </details>
        <details class="key-group">
          <summary>
            Gemini (experimental)
            <span :class="['key-state', ready.gemini ? 'ok' : 'missing']">{{
              ready.gemini ? '✓ configurado' : 'sin configurar'
            }}</span>
          </summary>
          <form class="api-key-form" @submit.prevent="saveGeminiKey">
            <label for="gemini-key">API key</label
            ><input
              id="gemini-key"
              v-model="geminiKey"
              type="password"
              autocomplete="off"
              spellcheck="false"
              placeholder="AI…"
            /><small
              >Sólo se usa si elegís Gemini en Uso → Proveedores → Separación de participantes:
              entonces envía a Gemini el audio de la reunión para separar participantes y, si
              grabaste una muestra de voz, también la envía para detectar tu eco. Guardar la clave
              no lo activa por sí sola.</small
            >
            <div class="api-key-actions">
              <button type="submit" :disabled="savingApiKey || !geminiKey">
                {{ savingApiKey ? 'Guardando…' : 'Guardar clave' }}</button><button
                type="button"
                :disabled="savingApiKey"
                @click="removeGeminiKey"
              >
                Quitar
              </button>
            </div>
            <small v-if="geminiMessage" role="status">{{ geminiMessage }}</small>
          </form>
        </details>
      </div>
      <div
        v-show="tab === 'audio'"
        :id="'settings-panel-audio'"
        class="settings-section"
        role="tabpanel"
        :aria-labelledby="'settings-tab-audio'"
      >
        <h3>Audio</h3>
        <label for="settings-audio-source">Fuente de captura</label>
        <div class="audio-source-controls">
          <select
            id="settings-audio-source"
            :value="selectedAudioSource"
            @change="emit('select-audio-source', ($event.target as HTMLSelectElement).value)"
          >
            <option value="">Automática</option>
            <option v-for="source in audioSources" :key="source.target" :value="source.target">
              {{ source.label }} · #{{ source.target }}{{ source.running ? ' · activo' : '' }}
            </option></select
          ><button
            title="Actualizar fuentes"
            aria-label="Actualizar fuentes de audio"
            @click="emit('refresh-audio-sources')"
          >
            <AppIcon name="refresh" :size="13" />
          </button>
        </div>
        <small v-if="audioGuessing" class="audio-source-hint guessing"
          >Hay {{ audioCandidates }} fuentes posibles; revisa cuál corresponde a la reunión.</small
        ><small v-if="audioSourceMessage" class="audio-source-hint">{{ audioSourceMessage }}</small
        ><label>Idioma hablado</label>
        <div class="language-switch">
          <button
            :class="{ active: audioLanguage === 'es' }"
            @click="emit('set-audio-language', 'es')"
          >
            Español</button
          ><button
            :class="{ active: audioLanguage === 'en' }"
            @click="emit('set-audio-language', 'en')"
          >
            English
          </button>
        </div>
      </div>
      <div
        v-show="tab === 'mcp'"
        id="settings-panel-mcp"
        class="settings-section"
        role="tabpanel"
        aria-labelledby="settings-tab-mcp"
      >
        <h3>Conexión MCP</h3>
        <small class="provider-hint"
          >Conectá Claude Code u otro cliente MCP para preguntar sobre tus conversaciones y
          organizarlas en temas. Corre en tu equipo, sin abrir puertos.</small
        >
        <div class="mcp-permissions">
          <div>
            <span class="mcp-permissions-title ok">Puede</span>
            <ul>
              <li>Consultar, buscar y leer conversaciones</li>
              <li>Resumir y responder preguntas</li>
              <li>Crear, editar y borrar temas</li>
              <li>Asignar conversaciones y renombrarlas</li>
            </ul>
          </div>
          <div>
            <span class="mcp-permissions-title no">Nunca</span>
            <ul>
              <li>Borrar conversaciones</li>
              <li>Cambiar mensajes o transcripciones</li>
              <li>Ver claves de API, ajustes o consumo</li>
              <li>Gastar créditos de tus proveedores</li>
            </ul>
          </div>
        </div>
        <label>Claude Code</label>
        <div class="mcp-snippet">
          <pre id="mcp-claude">{{ mcpCommand || '…' }}</pre>
          <button
            type="button"
            class="copy-code-button"
            :disabled="!mcpCommand"
            @click="copyMCP(mcpCommand, 'claude')"
          >
            {{ copied === 'claude' ? 'Copiado' : 'Copiar' }}
          </button>
        </div>
        <label>Otros clientes <span>mcpServers</span></label>
        <div class="mcp-snippet">
          <pre id="mcp-json">{{ mcpJSON || '…' }}</pre>
          <button
            type="button"
            class="copy-code-button"
            :disabled="!mcpJSON"
            @click="copyMCP(mcpJSON, 'json')"
          >
            {{ copied === 'json' ? 'Copiado' : 'Copiar' }}
          </button>
        </div>
        <small class="provider-hint mcp-privacy"
          >Lo que consulte el cliente se envía a su proveedor de IA. Registrá sólo clientes de
          confianza. Los cambios hechos por MCP aparecen al volver a esta ventana.</small
        >
        <small v-if="mcpMessage" class="provider-error" role="alert">{{ mcpMessage }}</small>
      </div>
    </section>
  </div>
</template>

<style scoped>
.mcp-permissions {
  margin-top: 12px;
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 8px;
}
.mcp-permissions > div {
  padding: 11px 13px;
  border: 1px solid var(--line);
  border-radius: 10px;
  background: var(--surface-sunken);
}
.mcp-permissions-title {
  font-size: 11px;
  font-weight: 700;
}
.mcp-permissions-title.ok {
  color: var(--accent-mid);
}
.mcp-permissions-title.no {
  color: #d99aa8;
}
.mcp-permissions ul {
  margin: 7px 0 0;
  padding: 0;
  display: grid;
  gap: 4px;
  list-style: none;
}
.mcp-permissions li {
  color: var(--text-2);
  font-size: 11px;
  line-height: 1.4;
}
.mcp-permissions li::before {
  margin-right: 6px;
  color: var(--accent-mid);
  content: '✓';
}
.mcp-permissions > div:last-child li::before {
  color: #d99aa8;
  content: '✕';
}
.settings-section > label span {
  color: var(--text-faint);
  font:
    400 10.5px 'DM Mono',
    monospace;
}
.mcp-snippet {
  position: relative;
}
.mcp-snippet pre {
  margin: 0;
  padding: 11px 70px 11px 11px;
  overflow-x: auto;
  border: 1px solid var(--line-input);
  border-radius: 8px;
  color: #cfd3d9;
  background: var(--surface-input);
  font:
    11px/1.55 'DM Mono',
    monospace;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
.mcp-snippet .copy-code-button {
  position: absolute;
  top: 7px;
  right: 7px;
}
.mcp-privacy {
  margin-top: 12px;
}
</style>
