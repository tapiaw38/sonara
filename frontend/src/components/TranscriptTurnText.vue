<script setup lang="ts">
import { computed, ref, watch } from 'vue'

const props = defineProps<{
  partial?: boolean
  // Hide translations behind a per-turn "Ver traducción" button.
  collapsed?: boolean
  entry: {
    original: string
    language: string
    translation?: string
    lines?: { original: string; translation: string }[]
    interrupted?: boolean
  }
}>()

const target = computed(() => (props.entry.language === 'en' ? 'es' : 'en'))
const hasTranslation = computed(
  () => !props.partial && !!(props.entry.lines?.length || props.entry.translation),
)
// Opened by hand for this turn only; a new turn starts closed again.
const revealed = ref(false)
watch(
  () => props.entry.original,
  () => (revealed.value = false),
)
const showTranslation = computed(() => !props.collapsed || revealed.value)
</script>

<template>
  <small v-if="entry.interrupted" class="practice-interrupted">Turno interrumpido</small>
  <template v-if="!partial && entry.lines?.length">
    <div v-for="(line, index) in entry.lines" :key="index" class="sentence-pair">
      <p class="transcript-text" :lang="entry.language">{{ line.original }}</p>
      <p v-if="showTranslation" class="interlinear-translation" :lang="target">
        {{ line.translation }}
      </p>
    </div>
  </template>
  <template v-else>
    <p class="transcript-text" :class="{ partial }" :lang="entry.language">{{ entry.original }}</p>
    <p
      v-if="!partial && entry.translation && showTranslation"
      class="interlinear-translation translation-block"
      :lang="target"
    >
      {{ entry.translation }}
    </p>
  </template>
  <button
    v-if="collapsed && hasTranslation"
    type="button"
    class="translation-toggle"
    :aria-expanded="revealed"
    @click="revealed = !revealed"
  >
    {{ revealed ? 'Ocultar traducción' : 'Ver traducción' }}
  </button>
</template>

<style scoped>
.transcript-text,
.interlinear-translation {
  overflow-wrap: anywhere;
}
.transcript-text {
  color: var(--text-strong);
  font-weight: 500;
}
.practice-interrupted {
  display: block;
  opacity: 0.75;
}
.sentence-pair + .sentence-pair {
  margin-top: 8px;
}
.interlinear-translation {
  margin: 2px 0 0;
  color: var(--translation);
  font-family: 'DM Mono', monospace;
  font-size: 12px;
  line-height: 1.55;
}
.translation-toggle {
  margin-top: 4px;
  padding: 0;
  border: 0;
  color: #8a7fb0;
  background: none;
  font:
    11px 'DM Mono',
    monospace;
  cursor: pointer;
}
.translation-toggle:hover {
  color: var(--translation);
}
.translation-block {
  margin-top: 8px;
}
</style>
