<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { ArrowUpRight, Square, Download, Archive, Workflow } from 'lucide-vue-next'
import type { ArchiveSnapshot, AutomationSnapshot, DownloadSnapshot } from '../types'

const props = defineProps<{
  download: DownloadSnapshot
  archive: ArchiveSnapshot
  automation: AutomationSnapshot
  activeNav: string
}>()

const emit = defineEmits<{
  (e: 'navigate', key: 'download' | 'archive' | 'scheduler'): void
  (e: 'stop-download'): void
  (e: 'stop-archive'): void
  (e: 'stop-pipeline'): void
}>()

const { t } = useI18n()

const isDownloadRunning = computed(
  () => props.download.phase === 'running' || props.download.phase === 'cancelling',
)
const isArchiveRunning = computed(() =>
  ['inspecting', 'running', 'cancelling'].includes(props.archive.phase),
)
const isPipelineRunning = computed(() => props.automation.running)

const activeKind = computed<'download' | 'archive' | 'pipeline' | null>(() => {
  if (isDownloadRunning.value && props.activeNav !== 'download') return 'download'
  if (isArchiveRunning.value && props.activeNav !== 'archive') return 'archive'
  if (isPipelineRunning.value && props.activeNav !== 'scheduler') return 'pipeline'
  return null
})

const archivePct = computed(() => {
  if (props.archive.totalBytes <= 0) return 0
  return Math.min(100, Math.round((props.archive.uploadedBytes / props.archive.totalBytes) * 100))
})

const displayPct = computed(() => {
  if (activeKind.value === 'download') {
    return Math.round(props.download.media?.percent ?? 0)
  }
  if (activeKind.value === 'archive') {
    return archivePct.value
  }
  const steps = props.automation.currentRun?.steps ?? []
  if (steps.length === 0) return 0
  const done = steps.filter((s) => ['succeeded', 'skipped', 'failed'].includes(s.status)).length
  return Math.round((done / steps.length) * 100)
})

const titleText = computed(() => {
  if (activeKind.value === 'download') return t('fab.downloadTitle')
  if (activeKind.value === 'archive') return t('fab.archiveTitle')
  return t('fab.pipelineTitle')
})

const detailText = computed(() => {
  if (activeKind.value === 'download') {
    return props.download.media?.title || props.download.currentTaskId || t('fab.preparing')
  }
  if (activeKind.value === 'archive') {
    return props.archive.recordMessage || t(`status.${props.archive.phase}`)
  }
  const cur = props.automation.currentRun?.currentStep
  return cur ? t(`automation.step_${cur}`) : t('fab.preparing')
})

const metricText = computed(() => {
  if (activeKind.value === 'download') {
    const spd = props.download.media?.speed || ''
    return spd ? `${spd} | ${displayPct.value}%` : `${displayPct.value}%`
  }
  return `${displayPct.value}%`
})

function onOpen() {
  if (activeKind.value === 'download') emit('navigate', 'download')
  else if (activeKind.value === 'archive') emit('navigate', 'archive')
  else if (activeKind.value === 'pipeline') emit('navigate', 'scheduler')
}

function onStop() {
  if (activeKind.value === 'download') emit('stop-download')
  else if (activeKind.value === 'archive') emit('stop-archive')
  else if (activeKind.value === 'pipeline') emit('stop-pipeline')
}
</script>

<template>
  <Transition
    enter-active-class="transition duration-200 ease-out"
    enter-from-class="translate-y-4 opacity-0"
    enter-to-class="translate-y-0 opacity-100"
    leave-active-class="transition duration-150 ease-in"
    leave-from-class="translate-y-0 opacity-100"
    leave-to-class="translate-y-4 opacity-0"
  >
    <div
      v-if="activeKind"
      class="panel fixed bottom-5 right-5 z-40 w-80 p-4 md:w-96"
      style="border-color: var(--accent)"
    >
      <div class="flex items-start justify-between gap-3">
        <div class="flex min-w-0 items-center gap-2.5">
          <span
            class="relative flex h-9 w-9 shrink-0 items-center justify-center rounded-lg"
            style="background-color: var(--accent-soft); color: var(--accent-text)"
          >
            <Download v-if="activeKind === 'download'" class="h-4 w-4" />
            <Archive v-else-if="activeKind === 'archive'" class="h-4 w-4" />
            <Workflow v-else class="h-4 w-4" />
            <span
              class="absolute -right-0.5 -top-0.5 h-2.5 w-2.5 animate-ping rounded-full"
              style="background-color: var(--status-ok)"
            />
            <span
              class="absolute -right-0.5 -top-0.5 h-2.5 w-2.5 rounded-full"
              style="background-color: var(--status-ok)"
            />
          </span>
          <div class="min-w-0">
            <div class="truncate text-sm font-semibold" style="color: var(--text-heading)">
              {{ titleText }}
            </div>
            <div class="mt-0.5 truncate text-xs" style="color: var(--text-muted)">
              {{ detailText }}
            </div>
          </div>
        </div>
      </div>

      <div class="mt-3">
        <div class="mb-1.5 flex items-center justify-between text-xs" style="color: var(--text-secondary)">
          <span class="truncate max-w-[65%]">
            {{ activeKind === 'download' ? (download.media?.stage || t('status.running')) : t('status.running') }}
          </span>
          <span class="font-mono-num shrink-0 font-medium" style="color: var(--primary)">
            {{ metricText }}
          </span>
        </div>
        <div class="h-2 w-full overflow-hidden rounded-full" style="background-color: var(--bg-surface-3)">
          <div
            class="h-full rounded-full transition-all duration-300"
            :style="{
              width: `${Math.max(4, displayPct)}%`,
              background: 'linear-gradient(90deg, var(--primary), var(--accent))',
            }"
          />
        </div>
      </div>

      <div class="mt-3 flex items-center justify-end gap-2">
        <button type="button" class="btn btn-outlined !min-h-[32px] !px-3 !py-1.5 !text-xs" @click="onOpen">
          <ArrowUpRight class="h-3.5 w-3.5" />
          <span>{{ t('fab.viewDetails') }}</span>
        </button>
        <button type="button" class="btn btn-danger !min-h-[32px] !px-3 !py-1.5 !text-xs" @click="onStop">
          <Square class="h-3.5 w-3.5" />
          <span>{{ t('common.stop') }}</span>
        </button>
      </div>
    </div>
  </Transition>
</template>
