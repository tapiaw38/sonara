<script setup lang="ts">
import { ref, watch } from 'vue'
import { CreateTopic, DeleteTopic, UpdateTopic } from '../../wailsjs/go/app/App'
import type { storage } from '../../wailsjs/go/models'

const props = defineProps<{ topics: storage.Topic[] }>()
const show = defineModel<boolean>('show', { default: false })
const emit = defineEmits<{ (event: 'changed'): void }>()
const editing = ref('')
const name = ref('')
const description = ref('')
const error = ref('')
const saving = ref(false)

function edit(topic?: storage.Topic) {
  editing.value = topic?.id ?? ''
  name.value = topic?.name ?? ''
  description.value = topic?.description ?? ''
  error.value = ''
}
watch(show, (open) => {
  if (open) edit()
})

async function save() {
  if (saving.value) return
  saving.value = true
  error.value = ''
  try {
    if (editing.value) await UpdateTopic(editing.value, name.value, description.value)
    else await CreateTopic(name.value, description.value)
    emit('changed')
    edit()
  } catch (cause) {
    error.value = String(cause)
  } finally {
    saving.value = false
  }
}
async function remove(topic: storage.Topic) {
  if (!window.confirm(`¿Borrar el tema «${topic.name}»? Sus conversaciones se conservan.`)) return
  error.value = ''
  try {
    await DeleteTopic(topic.id)
    if (editing.value === topic.id) edit()
    emit('changed')
  } catch (cause) {
    error.value = String(cause)
  }
}
</script>

<template>
  <div v-if="show" class="modal-overlay" @click.self="show = false" @keydown.esc="show = false">
    <section class="settings-dialog" role="dialog" aria-modal="true" aria-labelledby="topics-title">
      <header class="dialog-header">
        <h2 id="topics-title">Temas</h2>
        <button class="dialog-close" aria-label="Cerrar temas" @click="show = false">×</button>
      </header>
      <div class="settings-section">
        <ul aria-label="Temas">
          <li v-for="topic in props.topics" :key="topic.id">
            {{ topic.name }} · {{ topic.conversations }} conversaciones
            <button type="button" :aria-label="`Editar ${topic.name}`" @click="edit(topic)">
              Editar
            </button>
            <button type="button" :aria-label="`Borrar ${topic.name}`" @click="remove(topic)">
              Borrar
            </button>
          </li>
        </ul>
        <form @submit.prevent="save">
          <h3>{{ editing ? 'Editar tema' : 'Nuevo tema' }}</h3>
          <label for="topic-name">Nombre</label>
          <input id="topic-name" v-model="name" required maxlength="80" />
          <label for="topic-description">Descripción para la IA</label>
          <textarea id="topic-description" v-model="description" maxlength="4000" rows="4" />
          <button type="submit" :disabled="saving">
            {{ editing ? 'Guardar cambios' : 'Crear tema' }}
          </button>
          <button v-if="editing" type="button" @click="edit()">Cancelar edición</button>
          <small v-if="error" role="alert" class="provider-error">{{ error }}</small>
        </form>
      </div>
    </section>
  </div>
</template>
