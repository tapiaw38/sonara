<script setup lang="ts">
import AppIcon from './AppIcon.vue'
import { nextTick, ref, watch } from 'vue'
import { CreateTopic, DeleteTopic, UpdateTopic } from '../../wailsjs/go/app/App'
import type { storage } from '../../wailsjs/go/models'

const props = defineProps<{ topics: storage.Topic[] }>()
const show = defineModel<boolean>('show', { default: false })
const emit = defineEmits<{ (event: 'changed'): void }>()

const descriptionMaxChars = 4000
const editing = ref('')
const name = ref('')
const description = ref('')
const error = ref('')
const status = ref('')
const saving = ref(false)
const confirmingDelete = ref('')
const nameInput = ref<HTMLInputElement | null>(null)

function edit(topic?: storage.Topic) {
  editing.value = topic?.id ?? ''
  name.value = topic?.name ?? ''
  description.value = topic?.description ?? ''
  error.value = ''
  confirmingDelete.value = ''
  if (topic) void nextTick(() => nameInput.value?.focus())
}
watch(show, (open) => {
  if (!open) return
  edit()
  status.value = ''
  void nextTick(() => nameInput.value?.focus())
})

async function save() {
  if (saving.value || !name.value.trim()) return
  saving.value = true
  error.value = ''
  try {
    if (editing.value) await UpdateTopic(editing.value, name.value.trim(), description.value)
    else await CreateTopic(name.value.trim(), description.value)
    status.value = editing.value ? 'Tema actualizado' : 'Tema creado'
    emit('changed')
    edit()
  } catch (cause) {
    error.value = String(cause)
  } finally {
    saving.value = false
  }
}

async function remove(topic: storage.Topic) {
  if (confirmingDelete.value !== topic.id) {
    confirmingDelete.value = topic.id
    return
  }
  error.value = ''
  try {
    await DeleteTopic(topic.id)
    if (editing.value === topic.id) edit()
    confirmingDelete.value = ''
    status.value = `«${topic.name}» borrado; sus conversaciones siguen guardadas`
    emit('changed')
  } catch (cause) {
    error.value = String(cause)
  }
}
</script>

<template>
  <div v-if="show" class="modal-overlay" @click.self="show = false" @keydown.esc="show = false">
    <section
      class="settings-dialog session-dialog"
      role="dialog"
      aria-modal="true"
      aria-labelledby="topics-title"
    >
      <header class="dialog-header">
        <div>
          <p class="eyebrow">ORGANIZACIÓN</p>
          <h2 id="topics-title">Temas</h2>
          <p>Agrupá conversaciones por épica o proyecto y dale contexto a la IA por MCP.</p>
        </div>
        <button class="dialog-close" aria-label="Cerrar temas" @click="show = false">
          <AppIcon name="close" :size="15" />
        </button>
      </header>

      <ul v-if="props.topics.length" class="topic-cards" aria-label="Temas">
        <li
          v-for="topic in props.topics"
          :key="topic.id"
          class="topic-card"
          :class="{ editing: editing === topic.id }"
        >
          <div class="topic-card-main">
            <strong>{{ topic.name }}</strong>
            <span class="topic-count"
              >{{ topic.conversations }}
              {{ topic.conversations === 1 ? 'conversación' : 'conversaciones' }}</span
            >
            <small v-if="topic.description">{{ topic.description }}</small>
          </div>
          <div class="topic-card-actions">
            <button
              type="button"
              class="row-action"
              title="Editar"
              :aria-label="`Editar ${topic.name}`"
              @click="edit(topic)"
            >
              <AppIcon name="pencil" :size="12" />
            </button>
            <button
              type="button"
              class="row-action danger"
              :class="{ confirming: confirmingDelete === topic.id }"
              :title="confirmingDelete === topic.id ? 'Tocá de nuevo para borrar' : 'Borrar'"
              :aria-label="
                confirmingDelete === topic.id
                  ? `Confirmar borrar ${topic.name}`
                  : `Borrar ${topic.name}`
              "
              @click="remove(topic)"
            >
              <template v-if="confirmingDelete === topic.id">¿Borrar?</template>
              <AppIcon v-else name="close" :size="12" />
            </button>
          </div>
        </li>
      </ul>
      <p v-else class="topics-empty">
        Todavía no hay temas. Creá uno y arrastrá conversaciones desde la barra lateral.
      </p>

      <form class="session-setup-form topic-form" @submit.prevent="save">
        <h3>{{ editing ? 'Editar tema' : 'Nuevo tema' }}</h3>
        <label for="topic-name">Nombre</label>
        <input
          id="topic-name"
          ref="nameInput"
          v-model="name"
          required
          maxlength="80"
          placeholder="Ej. Épica pagos"
        />
        <label for="topic-description"
          >Descripción para la IA
          <span>{{ description.length }}/{{ descriptionMaxChars }}</span></label
        >
        <textarea
          id="topic-description"
          v-model="description"
          :maxlength="descriptionMaxChars"
          rows="5"
          placeholder="Objetivo, personas involucradas, glosario… La IA lo recibe junto con las conversaciones del tema."
        />
        <small v-if="error" role="alert" class="provider-error">{{ error }}</small>
        <div class="dialog-actions">
          <span role="status">{{ status }}</span>
          <span class="topic-form-buttons">
            <button v-if="editing" type="button" class="ghost-button" @click="edit()">
              Cancelar
            </button>
            <button type="submit" class="primary-action" :disabled="saving || !name.trim()">
              {{ saving ? 'Guardando…' : editing ? 'Guardar cambios' : 'Crear tema' }}
            </button>
          </span>
        </div>
      </form>
    </section>
  </div>
</template>

<style scoped>
.topic-cards {
  margin: 0 0 4px;
  padding: 0;
  display: grid;
  gap: 8px;
  list-style: none;
}
.topic-card {
  padding: 11px 13px;
  display: flex;
  gap: 10px;
  align-items: flex-start;
  border: 1px solid var(--line);
  border-radius: 10px;
  background: var(--surface-sunken);
}
.topic-card.editing {
  border-color: var(--accent-muted);
}
.topic-card-main {
  flex: 1;
  min-width: 0;
}
.topic-card-main strong {
  color: var(--text-strong);
  font-size: 13px;
  font-weight: 600;
}
.topic-count {
  margin-left: 8px;
  color: var(--text-faint);
  font:
    10.5px 'DM Mono',
    monospace;
}
.topic-card-main small {
  margin-top: 5px;
  display: -webkit-box;
  overflow: hidden;
  color: var(--text-hint);
  font-size: 11px;
  line-height: 1.45;
  -webkit-box-orient: vertical;
  -webkit-line-clamp: 2;
}
.topic-card-actions {
  display: flex;
  gap: 2px;
}
.row-action {
  min-width: 24px;
  height: 24px;
  padding: 0 5px;
  border-radius: 6px;
  color: var(--text-muted);
  background: transparent;
  font-size: 13px;
}
.row-action:hover {
  color: var(--text-strong);
  background: var(--surface-3);
}
.row-action.danger:hover,
.row-action.confirming {
  color: var(--danger-pale);
  background: rgb(99 61 77 / 0.9);
  font-size: 11px;
}
.topics-empty {
  margin: 0 0 4px;
  padding: 14px;
  border: 1px dashed var(--line);
  border-radius: 10px;
  color: var(--text-hint);
  font-size: 12px;
  text-align: center;
}
.topic-form {
  margin-top: 14px;
  padding-top: 16px;
  border-top: 1px solid var(--line);
}
.topic-form h3 {
  margin: 0;
  color: var(--text-strong);
  font-size: 13px;
}
.topic-form-buttons {
  display: flex;
  gap: 8px;
  margin-left: auto;
}
.topic-form-buttons .ghost-button {
  padding: 8px 12px;
  font-size: 11px;
}
.primary-action:disabled {
  opacity: 0.5;
  cursor: default;
}
</style>
