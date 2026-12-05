<script setup lang="ts">
// Shows or folds away a panel's translations: the "languages" icon while they
// are on screen, a crossed-out eye while they are folded.
const collapsed = defineModel<boolean>({ default: false })
</script>

<template>
  <button
    type="button"
    class="translations-switch"
    :class="{ active: !collapsed }"
    :aria-pressed="!collapsed"
    :aria-label="collapsed ? 'Mostrar traducciones' : 'Comprimir traducciones'"
    :title="
      collapsed
        ? 'Traducciones comprimidas: tocá para mostrarlas todas'
        : 'Traducciones visibles: tocá para comprimirlas y abrir sólo las que necesites'
    "
    @click="collapsed = !collapsed"
  >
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
      <template v-if="collapsed">
        <path
          d="M10.733 5.076a10.744 10.744 0 0 1 11.205 6.575 1 1 0 0 1 0 .696 10.747 10.747 0 0 1-1.444 2.49"
        />
        <path d="M14.084 14.158a3 3 0 0 1-4.242-4.242" />
        <path
          d="M17.479 17.499a10.75 10.75 0 0 1-15.417-5.151 1 1 0 0 1 0-.696 10.75 10.75 0 0 1 4.446-5.143"
        />
        <path d="m2 2 20 20" />
      </template>
      <template v-else>
        <path d="m5 8 6 6" />
        <path d="m4 14 6-6 2-3" />
        <path d="M2 5h12" />
        <path d="M7 2h1" />
        <path d="m22 22-5-10-5 10" />
        <path d="M14 18h6" />
      </template>
    </svg>
  </button>
</template>
