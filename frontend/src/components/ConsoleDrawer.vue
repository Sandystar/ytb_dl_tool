<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { TerminalSquare, Trash2, ChevronDown, ChevronUp, Search } from 'lucide-vue-next'
import type { LogEntry } from '../types'

const props = defineProps<{
  logs: LogEntry[]
  scopedTaskId?: string | null
  allowClear?: boolean
}>()

const emit = defineEmits<{
  (e: 'clear'): void
}>()

const { t } = useI18n()
const expanded = ref(true)
const streamFilter = ref<'all' | 'system' | 'stdout' | 'stderr'>('all')
const scopeFilter = ref<'all' | 'current'>('all')
const query = ref('')
const viewportRef = ref<HTMLDivElement | null>(null)

const filteredLogs = computed(() => {
  const q = query.value.trim().toLowerCase()
  return props.logs.filter((entry) => {
    if (streamFilter.value !== 'all' && entry.stream !== streamFilter.value) return false
    if (scopeFilter.value === 'current' && props.scopedTaskId && entry.taskId !== props.scopedTaskId) return false
    if (q) {
      const hay = `${entry.message} ${entry.sourceName ?? ''}`.toLowerCase()
      if (!hay.includes(q)) return false
    }
    return true
  })
})

watch(
  () => filteredLogs.value.length,
  async () => {
    await nextTick()
    if (viewportRef.value) {
      viewportRef.value.scrollTop = viewportRef.value.scrollHeight
    }
  },
)
</script>

<template>
  <section class="deck-panel flex flex-col overflow-hidden">
    <header class="flex flex-wrap items-center justify-between gap-2 border-b border-[var(--border-hairline)] px-3.5 py-2">
      <button
        type="button"
        class="flex items-center gap-2 text-left text-xs font-medium text-[var(--text-primary)]"
        @click="expanded = !expanded"
      >
        <TerminalSquare :size="15" :stroke-width="1.6" />
        <span>{{ t('console.title') }}</span>
        <span class="deck-slot px-1.5 py-0.5 font-mono-num text-[11px] text-[var(--text-secondary)]">
          {{ t('console.records', { n: filteredLogs.length }) }}
        </span>
        <ChevronDown v-if="expanded" :size="14" :stroke-width="1.6" class="text-[var(--text-muted)]" />
        <ChevronUp v-else :size="14" :stroke-width="1.6" class="text-[var(--text-muted)]" />
      </button>

      <div v-if="expanded" class="flex flex-wrap items-center gap-2">
        <select v-model="streamFilter" class="deck-input !w-auto !py-1 !text-xs">
          <option value="all">{{ t('console.allStreams') }}</option>
          <option value="system">system</option>
          <option value="stdout">stdout</option>
          <option value="stderr">stderr</option>
        </select>

        <select v-if="scopedTaskId" v-model="scopeFilter" class="deck-input !w-auto !py-1 !text-xs">
          <option value="all">{{ t('console.allTasks') }}</option>
          <option value="current">{{ t('console.currentTask') }}</option>
        </select>

        <div class="relative flex items-center">
          <Search :size="13" :stroke-width="1.6" class="pointer-events-none absolute left-2.5 text-[var(--text-muted)]" />
          <input
            v-model="query"
            type="search"
            :placeholder="t('console.searchLogs')"
            class="deck-input !w-44 !py-1 !pl-7 !text-xs"
          />
        </div>

        <button
          v-if="allowClear"
          type="button"
          class="deck-btn !px-2 !py-1 !text-xs"
          :title="t('console.clearLogs')"
          @click="emit('clear')"
        >
          <Trash2 :size="13" :stroke-width="1.6" />
        </button>
      </div>
    </header>

    <!-- Strict 3-Column Table Header: Time | Stream | Log Content -->
    <div
      v-show="expanded"
      class="grid shrink-0 grid-cols-[84px_96px_minmax(0,1fr)] items-center gap-3 border-b border-[var(--border-hairline)] bg-[var(--bg-surface-1)] px-3.5 py-1.5 text-[11px] uppercase tracking-wider text-[var(--text-muted)]"
    >
      <span>{{ t('console.colTime') }}</span>
      <span>{{ t('console.colStream') }}</span>
      <span>{{ t('console.colContent') }}</span>
    </div>

    <div
      v-show="expanded"
      ref="viewportRef"
      class="h-40 divide-y divide-[var(--border-hairline)] overflow-y-auto bg-[var(--bg-surface-2)] font-mono-num text-[12px]"
    >
      <div v-if="filteredLogs.length === 0" class="py-10 text-center text-xs text-[var(--text-muted)]">
        {{ t('console.emptyLogs') }}
      </div>
      <div
        v-for="line in filteredLogs"
        :key="line.sequence"
        class="grid grid-cols-[84px_96px_minmax(0,1fr)] items-start gap-3 px-3.5 py-1 leading-relaxed"
        :class="{
          'text-[var(--fault-red)]': line.stream === 'stderr',
          'text-[var(--text-secondary)]': line.stream === 'system',
          'text-[var(--text-primary)]': line.stream === 'stdout',
        }"
      >
        <span class="whitespace-nowrap text-[var(--text-muted)]">{{ line.occurredAt }}</span>
        <span
          class="whitespace-nowrap uppercase"
          :class="line.stream === 'stderr' ? 'text-[var(--fault-red)]' : 'text-[var(--text-muted)]'"
        >
          [{{ line.stream }}]
        </span>
        <div class="min-w-0 break-all">
          <span v-if="line.sourceName" class="mr-1.5 text-[var(--signal-orange)]">[{{ line.sourceName }}]</span>
          <span>{{ line.message }}</span>
        </div>
      </div>
    </div>
  </section>
</template>
