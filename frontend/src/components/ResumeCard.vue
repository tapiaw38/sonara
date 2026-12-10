<script setup lang="ts">
// Offers to continue the last session in an empty view. Not a dialog: it
// waits quietly, and starting anything else simply leaves it behind.
import type { SessionRow } from '../types'
import { whenStarted } from '../sessions'

const props = defineProps<{ row: SessionRow; disabled?: boolean }>()
const emit = defineEmits<{ (event: 'continue', id: string): void }>()

function label() {
  if (props.row.title) return props.row.title
  return props.row.mode === 'meeting' ? 'Reunión sin título' : 'Sesión sin título'
}
function size() {
  const n = props.row.messages
  if (props.row.mode === 'meeting') return `${n} ${n === 1 ? 'fragmento' : 'fragmentos'}`
  return `${n} ${n === 1 ? 'mensaje' : 'mensajes'}`
}
</script>

<template>
  <button
    type="button"
    class="resume-card"
    :disabled="disabled"
    :title="`Continuar ${label()}`"
    @click="emit('continue', row.id)"
  >
    <span class="resume-icon" aria-hidden="true">↻</span>
    <span class="resume-text">
      <strong>Continuar «{{ label() }}»</strong>
      <small>{{ whenStarted(row.startedAt) }} · {{ size() }}</small>
    </span>
  </button>
</template>

<style scoped>
.resume-card {
  max-width: min(420px, 100%);
  margin: 16px auto 0;
  padding: 11px 14px;
  display: flex;
  gap: 12px;
  align-items: center;
  text-align: left;
  border: 1px solid #2f6b5b;
  border-radius: 10px;
  color: #dfe2e6;
  background: rgb(20 40 34 / var(--surface-opacity));
  transition:
    background 0.15s ease,
    border-color 0.15s ease;
}
.resume-card:hover:not(:disabled) {
  border-color: #55d6b0;
  background: rgb(27 57 47 / var(--surface-opacity));
}
.resume-card:disabled {
  cursor: default;
  opacity: 0.5;
}
.resume-icon {
  color: #86dfc2;
  font-size: 18px;
}
.resume-text {
  min-width: 0;
  display: grid;
  gap: 3px;
}
.resume-text strong {
  overflow: hidden;
  font-size: 12px;
  font-weight: 600;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.resume-text small {
  color: #9fb8ae;
  font:
    10px 'DM Mono',
    monospace;
}
</style>
