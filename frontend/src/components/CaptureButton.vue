<script setup lang="ts">
// The one start/stop control for listening (copilot) and recording
// (Transcribir), so both views look and behave the same: a round button at
// the start of the transcript panel's heading.
const props = defineProps<{
  live: boolean
  busy?: boolean
  disabled?: boolean
  startLabel: string
  stopLabel: string
  busyLabel?: string
  // Why it cannot start, shown as the tooltip while disabled.
  reason?: string
  // lg matches the height of the view header's action buttons.
  size?: 'md' | 'lg'
}>()
const emit = defineEmits<{ (event: 'toggle'): void }>()

function label() {
  if (props.busy) return props.busyLabel || props.stopLabel
  if (props.disabled && !props.live && props.reason) return props.reason
  return props.live ? props.stopLabel : props.startLabel
}
</script>

<template>
  <button
    type="button"
    class="capture-button"
    :class="[{ live, busy }, size === 'lg' ? 'lg' : '']"
    :disabled="disabled || busy"
    :title="label()"
    :aria-label="label()"
    :aria-pressed="live"
    @click="emit('toggle')"
  >
    <svg v-if="busy" class="spin" width="14" height="14" viewBox="0 0 24 24" aria-hidden="true">
      <path
        d="M21 12a9 9 0 1 1-6.2-8.6"
        fill="none"
        stroke="currentColor"
        stroke-width="2.5"
        stroke-linecap="round"
      />
    </svg>
    <svg v-else-if="live" width="12" height="12" viewBox="0 0 24 24" aria-hidden="true">
      <rect x="4" y="4" width="16" height="16" rx="3" fill="currentColor" />
    </svg>
    <svg v-else width="13" height="13" viewBox="0 0 24 24" aria-hidden="true">
      <path
        d="M7 4.5v15a1 1 0 0 0 1.5.9l12-7.5a1 1 0 0 0 0-1.8l-12-7.5A1 1 0 0 0 7 4.5Z"
        fill="currentColor"
      />
    </svg>
  </button>
</template>

<style scoped>
.capture-button {
  width: 30px;
  height: 30px;
  flex: none;
  display: grid;
  place-items: center;
  border: 1px solid var(--accent-muted);
  border-radius: 50%;
  color: var(--accent-ink);
  background: var(--accent-strong);
  box-shadow: 0 0 0 0 rgb(98 215 179 / 0);
  transition:
    background 0.15s ease,
    box-shadow 0.15s ease,
    transform 0.1s ease;
}
.capture-button.lg {
  width: 36px;
  height: 36px;
}
.capture-button:hover:not(:disabled) {
  background: var(--accent-hover);
  box-shadow: 0 0 0 4px rgb(98 215 179 / 0.14);
}
.capture-button:active:not(:disabled) {
  transform: scale(0.94);
}
.capture-button.live {
  border-color: rgb(150 82 104 / 0.9);
  color: var(--danger-pale);
  background: rgb(99 61 77 / var(--surface-opacity));
  animation: capture-pulse 1.8s ease-in-out infinite;
}
.capture-button.live:hover:not(:disabled) {
  background: rgb(122 72 92 / var(--surface-opacity));
  box-shadow: 0 0 0 4px rgb(224 120 150 / 0.14);
}
.capture-button.busy {
  border-color: var(--line-input);
  color: var(--accent-text);
  background: var(--surface-1);
  cursor: wait;
}
.capture-button:disabled:not(.busy) {
  cursor: not-allowed;
  opacity: 0.45;
}
.spin {
  animation: capture-spin 0.9s linear infinite;
}
@keyframes capture-pulse {
  50% {
    box-shadow: 0 0 0 4px rgb(224 120 150 / 0.16);
  }
}
@keyframes capture-spin {
  to {
    transform: rotate(360deg);
  }
}
</style>
