<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Search, Trash2, Copy, Check, ArrowDownToLine, ScrollText } from 'lucide-vue-next'
import MainCard from '../components/MainCard.vue'
import type { AppLogEntry } from '../types'

const props = defineProps<{
  logs: AppLogEntry[]
}>()

const emit = defineEmits<{
  (e: 'clear-logs'): void
}>()

const { t } = useI18n()

const selectedLevel = ref<string>('all')
const searchQuery = ref('')
const autoScroll = ref(true)
const copied = ref(false)
const logContainerRef = ref<HTMLElement | null>(null)

const levels = ['all', 'info', 'warn', 'error', 'debug'] as const

const filteredLogs = computed(() => {
  const q = searchQuery.value.trim().toLowerCase()
  return props.logs.filter((log) => {
    if (selectedLevel.value !== 'all' && log.level.toUpperCase() !== selectedLevel.value.toUpperCase()) {
      return false
    }
    if (q) {
      const hay = `${log.time} ${log.level} ${log.source} ${log.message}`.toLowerCase()
      if (!hay.includes(q)) return false
    }
    return true
  })
})

function scrollToBottom() {
  if (!autoScroll.value) return
  void nextTick(() => {
    if (logContainerRef.value) {
      logContainerRef.value.scrollTop = logContainerRef.value.scrollHeight
    }
  })
}

watch(
  () => props.logs.length,
  () => {
    scrollToBottom()
  },
)

async function handleCopy() {
  const text = filteredLogs.value
    .map((l) => `[${l.time}] [${l.level.toUpperCase()}] [${l.source}] ${l.message}`)
    .join('\n')
  await navigator.clipboard.writeText(text)
  copied.value = true
  window.setTimeout(() => {
    copied.value = false
  }, 1800)
}

function levelBadgeStyle(level: string): Record<string, string> {
  const l = level.toUpperCase()
  if (l === 'INFO') {
    return { backgroundColor: 'var(--primary-soft)', color: 'var(--primary)', borderColor: 'transparent' }
  }
  if (l === 'WARN' || l === 'WARNING') {
    return { backgroundColor: 'var(--status-warn-soft)', color: 'var(--status-warn)', borderColor: 'transparent' }
  }
  if (l === 'ERROR' || l === 'FATAL') {
    return { backgroundColor: 'var(--status-err-soft)', color: 'var(--status-err)', borderColor: 'transparent' }
  }
  if (l === 'DEBUG') {
    return { backgroundColor: 'var(--accent-soft)', color: 'var(--accent-text)', borderColor: 'transparent' }
  }
  return { backgroundColor: 'var(--bg-surface-3)', color: 'var(--text-secondary)', borderColor: 'transparent' }
}
</script>

<template>
  <MainCard :title="t('logs.title')">
    <template #secondary>
      <div class="flex flex-wrap items-center gap-2">
        <div class="flex items-center gap-1">
          <button
            v-for="lvl in levels"
            :key="lvl"
            type="button"
            class="btn h-[38px] !px-3 !text-xs font-semibold uppercase"
            :class="selectedLevel === lvl ? 'btn-primary' : 'btn-outlined'"
            @click="selectedLevel = lvl"
          >
            {{ lvl === 'all' ? t('common.all') : lvl }}
          </button>
        </div>

        <div class="relative w-52 md:w-64">
          <Search
            class="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2"
            style="color: var(--text-muted)"
          />
          <input
            v-model="searchQuery"
            type="search"
            :placeholder="t('logs.searchPlaceholder')"
            class="input-base h-[38px] pl-9 !text-xs"
          />
        </div>

        <button
          type="button"
          class="btn h-[38px] !px-3 !text-xs"
          :class="autoScroll ? 'btn-secondary' : 'btn-outlined'"
          @click="autoScroll = !autoScroll"
        >
          <ArrowDownToLine class="h-3.5 w-3.5" />
          <span class="hidden sm:inline">{{ t('logs.autoScroll') }}</span>
        </button>

        <button
          type="button"
          class="btn btn-outlined h-[38px] !px-3 !text-xs"
          :disabled="filteredLogs.length === 0"
          @click="handleCopy"
        >
          <Check v-if="copied" class="h-3.5 w-3.5" style="color: var(--status-ok)" />
          <Copy v-else class="h-3.5 w-3.5" />
          <span class="hidden sm:inline">{{ copied ? t('common.copied') : t('common.copy') }}</span>
        </button>

        <button
          type="button"
          class="btn btn-danger h-[38px] !px-3 !text-xs"
          :disabled="logs.length === 0"
          @click="emit('clear-logs')"
        >
          <Trash2 class="h-3.5 w-3.5" />
          <span class="hidden sm:inline">{{ t('logs.clear') }}</span>
        </button>
      </div>
    </template>

    <div
      ref="logContainerRef"
      class="panel-sub font-mono-num flex h-[calc(100vh-240px)] min-h-[420px] w-full flex-col gap-0.5 overflow-y-auto p-3 text-xs select-text"
    >
      <template v-if="filteredLogs.length > 0">
        <div
          v-for="(log, idx) in filteredLogs"
          :key="`${log.sequence}-${idx}`"
          class="flex items-start gap-2.5 rounded-md px-2 py-1 leading-relaxed transition-colors hover:bg-[var(--bg-surface-3)]"
        >
          <span class="w-9 shrink-0 select-none text-right" style="color: var(--text-muted)">
            {{ idx + 1 }}
          </span>
          <span class="shrink-0 select-none" style="color: var(--text-muted)">
            {{ log.time }}
          </span>
          <span
            class="chip shrink-0 select-none !px-1.5 !py-0 !text-[10px] font-semibold uppercase"
            :style="levelBadgeStyle(log.level)"
          >
            {{ log.level }}
          </span>
          <span
            v-if="log.source"
            class="shrink-0 select-none rounded px-1.5 text-[10px]"
            style="background-color: var(--bg-surface-3); color: var(--text-secondary)"
          >
            {{ log.source }}
          </span>
          <span class="flex-1 whitespace-pre-wrap break-all" style="color: var(--text-primary)">
            {{ log.message }}
          </span>
        </div>
      </template>
      <div
        v-else
        class="flex h-full flex-col items-center justify-center gap-2 select-none"
        style="color: var(--text-muted)"
      >
        <ScrollText class="h-7 w-7 opacity-40" />
        <span class="text-sm">{{ t('logs.empty') }}</span>
      </div>
    </div>
  </MainCard>
</template>
