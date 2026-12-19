<script setup lang="ts">
import { useSlots } from 'vue'

defineProps<{
  title?: string
  noPadding?: boolean
}>()

const slots = useSlots()
</script>

<template>
  <section
    class="flex flex-col rounded-xl transition-colors"
    style="
      background-color: var(--bg-surface-1);
      border: 1px solid var(--border-hairline);
      box-shadow: var(--shadow-card);
    "
  >
    <header
      v-if="title || slots.title || slots.secondary"
      class="flex min-h-[72px] shrink-0 flex-wrap items-center justify-between gap-3 px-5 py-3.5 md:px-6"
      style="border-bottom: 1px solid var(--border-hairline)"
    >
      <div class="min-w-0">
        <slot name="title">
          <h2
            v-if="title"
            class="truncate text-lg font-semibold leading-snug tracking-tight"
            style="color: var(--text-heading)"
          >
            {{ title }}
          </h2>
        </slot>
      </div>
      <div v-if="slots.secondary" class="flex shrink-0 flex-wrap items-center gap-2.5">
        <slot name="secondary" />
      </div>
    </header>

    <div :class="noPadding ? 'flex-1 min-h-0' : 'flex-1 min-h-0 p-5 md:p-6'">
      <slot />
    </div>
  </section>
</template>
