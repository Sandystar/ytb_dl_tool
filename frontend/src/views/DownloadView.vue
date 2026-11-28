<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  Play,
  Square,
  RefreshCw,
  Workflow,
  Search,
  RotateCcw,
  Copy,
  Check,
  ExternalLink,
  AlertTriangle,
  EyeOff,
  Folder,
  X,
} from 'lucide-vue-next'
import ConsoleDrawer from '../components/ConsoleDrawer.vue'
import { callBackend, formatError } from '../api/client'
import type { DownloadSnapshot, DownloadTaskView } from '../types'

const props = defineProps<{
  snapshot: DownloadSnapshot
  pipelineRunning: boolean
}>()

const emit = defineEmits<{
  (e: 'update:snapshot', next: DownloadSnapshot): void
  (e: 'openSettings'): void
  (e: 'triggerPipeline'): void
}>()

const { t } = useI18n()
const selectedIds = ref<Set<string>>(new Set())
const initializedSelection = ref(false)
const modalTaskId = ref<string | null>(null)
const searchQuery = ref('')
const profileFilter = ref('all')
const statusFilter = ref('all')
const busy = ref(false)
const actionErr = ref('')
const copiedCmd = ref(false)

function handleKeydown(ev: KeyboardEvent) {
  if (ev.key === 'Escape' && modalTaskId.value) {
    modalTaskId.value = null
  }
}

onMounted(() => {
  window.addEventListener('keydown', handleKeydown)
})

onUnmounted(() => {
  window.removeEventListener('keydown', handleKeydown)
})

watch(
  () => props.snapshot.tasks,
  (tasks) => {
    if (!initializedSelection.value && tasks.length > 0) {
      selectedIds.value = new Set(tasks.map((item) => item.id))
      initializedSelection.value = true
      return
    }
    const valid = new Set(tasks.map((item) => item.id))
    const next = new Set<string>()
    selectedIds.value.forEach((id) => {
      if (valid.has(id)) next.add(id)
    })
    selectedIds.value = next
    if (modalTaskId.value && !valid.has(modalTaskId.value)) {
      modalTaskId.value = null
    }
  },
  { immediate: true },
)

const isRunning = computed(() => props.snapshot.phase === 'running' || props.snapshot.phase === 'cancelling')

const profileOptions = computed(() => {
  const s = new Set<string>()
  props.snapshot.tasks.forEach((task) => {
    if (task.profile) s.add(task.profile)
  })
  return Array.from(s)
})

const filteredTasks = computed(() => {
  const q = searchQuery.value.trim().toLowerCase()
  return props.snapshot.tasks.filter((task) => {
    if (profileFilter.value !== 'all' && task.profile !== profileFilter.value) return false
    if (statusFilter.value !== 'all' && task.status !== statusFilter.value) return false
    if (q) {
      const hay = `${task.name} ${task.outputDirectory} ${task.url}`.toLowerCase()
      if (!hay.includes(q)) return false
    }
    return true
  })
})

const allVisibleSelected = computed(
  () => filteredTasks.value.length > 0 && filteredTasks.value.every((task) => selectedIds.value.has(task.id)),
)

function toggleAllVisible(checked: boolean) {
  const next = new Set(selectedIds.value)
  filteredTasks.value.forEach((task) => {
    if (checked) next.add(task.id)
    else next.delete(task.id)
  })
  selectedIds.value = next
}

function toggleOne(id: string) {
  const next = new Set(selectedIds.value)
  if (next.has(id)) next.delete(id)
  else next.add(id)
  selectedIds.value = next
}

function selectFailedTasks() {
  const failed = props.snapshot.tasks.filter((task) => task.status === 'failed').map((task) => task.id)
  if (failed.length > 0) {
    selectedIds.value = new Set(failed)
  }
}

const selectedTasks = computed(() => props.snapshot.tasks.filter((task) => selectedIds.value.has(task.id)))
const succeededCount = computed(() => selectedTasks.value.filter((task) => task.status === 'succeeded').length)
const failedCount = computed(() => selectedTasks.value.filter((task) => task.status === 'failed').length)
const doneCount = computed(
  () => selectedTasks.value.filter((task) => ['succeeded', 'failed', 'cancelled'].includes(task.status)).length,
)

const batchPercent = computed(() => {
  if (selectedTasks.value.length === 0) return 0
  const activeFrac =
    props.snapshot.currentTaskId && selectedIds.value.has(props.snapshot.currentTaskId)
      ? (props.snapshot.media?.percent ?? 0) / 100
      : 0
  return Math.min(100, Math.round(((doneCount.value + activeFrac) / selectedTasks.value.length) * 100))
})

const inspectedTask = computed<DownloadTaskView | null>(() => {
  if (!modalTaskId.value) return null
  return props.snapshot.tasks.find((task) => task.id === modalTaskId.value) ?? null
})

const liveMedia = computed(() => {
  if (!inspectedTask.value || props.snapshot.currentTaskId !== inspectedTask.value.id) return null
  return props.snapshot.media
})

function formatDuration(sec: number): string {
  const total = Math.max(0, sec)
  const h = Math.floor(total / 3600)
  const m = Math.floor((total % 3600) / 60)
  const s = total % 60
  return [h, m, s].map((v) => String(v).padStart(2, '0')).join(':')
}

function linkTypeLabel(rawUrl: string): string {
  try {
    const u = new URL(rawUrl)
    if (u.pathname.includes('playlist') || u.searchParams.has('list')) {
      return t('download.typePlaylist')
    }
    const segs = u.pathname.replace(/\/+$/, '').split('/')
    const last = segs[segs.length - 1] ?? ''
    if (last === 'videos') return t('download.typeVideos')
    if (last === 'streams') return t('download.typeStreams')
    if (last === 'shorts') return t('download.typeShorts')
  } catch {
    // ignore
  }
  return t('download.typeChannel')
}

function ledClassForStatus(st: string): string {
  if (st === 'running') return 'led-running'
  if (st === 'succeeded' || st === 'ready') return 'led-ready'
  if (st === 'failed' || st === 'error') return 'led-error'
  if (st === 'standby' || st === 'warning' || st === 'cancelled') return 'led-standby'
  return 'led-idle'
}

async function startSelected() {
  busy.value = true
  actionErr.value = ''
  try {
    const res = await callBackend<DownloadSnapshot>('StartDownload', Array.from(selectedIds.value))
    emit('update:snapshot', res)
  } catch (err) {
    actionErr.value = formatError(err)
  } finally {
    busy.value = false
  }
}

async function cancelDownload() {
  busy.value = true
  actionErr.value = ''
  try {
    const res = await callBackend<DownloadSnapshot>('CancelDownload')
    emit('update:snapshot', res)
  } catch (err) {
    actionErr.value = formatError(err)
  } finally {
    busy.value = false
  }
}

async function reloadQueue() {
  busy.value = true
  actionErr.value = ''
  try {
    const res = await callBackend<DownloadSnapshot>('ReloadDownloads')
    emit('update:snapshot', res)
  } catch (err) {
    actionErr.value = formatError(err)
  } finally {
    busy.value = false
  }
}

async function clearLogs() {
  const res = await callBackend<DownloadSnapshot>('ClearDownloadLogs')
  emit('update:snapshot', res)
}

async function copyCommand(cmd: string) {
  await navigator.clipboard.writeText(cmd)
  copiedCmd.value = true
  window.setTimeout(() => {
    copiedCmd.value = false
  }, 1500)
}
</script>

<template>
  <div class="flex h-full min-h-0 flex-col gap-3">
    <!-- Top Header & Controls -->
    <header class="flex shrink-0 flex-wrap items-center justify-between gap-3">
      <div>
        <div class="flex items-center gap-2.5">
          <h1 class="text-lg font-medium tracking-tight">{{ t('download.title') }}</h1>
          <span class="deck-slot inline-flex items-center gap-1.5 px-2 py-0.5 font-mono-num text-[11px] uppercase">
            <span class="led-dot" :class="ledClassForStatus(snapshot.phase === 'completed' ? 'ready' : snapshot.phase)" />
            {{ t(`status.${snapshot.phase}`) }}
          </span>
        </div>
        <p class="mt-0.5 text-xs text-[var(--text-secondary)]">{{ t('download.subtitle') }}</p>
      </div>

      <div class="flex flex-wrap items-center gap-2">
        <button type="button" class="deck-btn" :disabled="isRunning || busy" @click="reloadQueue">
          <RefreshCw :size="14" :stroke-width="1.6" />
          {{ t('download.reload') }}
        </button>
        <button
          type="button"
          class="deck-btn"
          :disabled="isRunning || pipelineRunning || busy"
          @click="emit('triggerPipeline')"
        >
          <Workflow :size="14" :stroke-width="1.6" />
          {{ t('download.runPipeline') }}
        </button>
        <button
          v-if="isRunning"
          type="button"
          class="deck-btn deck-btn-danger"
          :disabled="busy"
          @click="cancelDownload"
        >
          <Square :size="14" :stroke-width="1.6" />
          {{ t('download.safeCancel') }}
        </button>
        <button
          v-else
          type="button"
          class="deck-btn deck-btn-primary"
          :disabled="busy || selectedIds.size === 0 || Boolean(snapshot.configError)"
          @click="startSelected"
        >
          <Play :size="14" :stroke-width="1.6" />
          {{ t('download.startSelected', { n: selectedIds.size }) }}
        </button>
      </div>
    </header>

    <!-- Error Alert -->
    <div
      v-if="actionErr || snapshot.configError"
      class="deck-panel flex shrink-0 items-center justify-between gap-3 border-[var(--fault-red)] bg-[var(--fault-red-soft)] px-3.5 py-2 text-xs text-[var(--fault-red)]"
    >
      <div class="flex items-center gap-2">
        <AlertTriangle :size="15" :stroke-width="1.6" />
        <span>{{ actionErr || snapshot.configError }}</span>
      </div>
      <button type="button" class="deck-btn !py-0.5 !text-xs" @click="emit('openSettings')">
        {{ t('download.openSettings') }}
      </button>
    </div>

    <!-- Hardware Telemetry Strip -->
    <section class="grid shrink-0 grid-cols-2 gap-2 lg:grid-cols-4">
      <div
        v-for="item in snapshot.telemetry"
        :key="item.id"
        class="deck-panel flex items-center justify-between gap-2 px-3 py-2"
        :title="item.detail"
      >
        <div class="min-w-0">
          <div class="text-[11px] uppercase tracking-wider text-[var(--text-muted)]">{{ item.label }}</div>
          <div class="truncate font-mono-num text-xs font-medium">{{ item.value }}</div>
        </div>
        <span class="led-dot" :class="ledClassForStatus(item.status)" />
      </div>
    </section>

    <!-- Batch Progress Bar & Metrics -->
    <section class="deck-panel flex shrink-0 flex-wrap items-center justify-between gap-4 px-4 py-2.5">
      <div class="min-w-[220px] flex-1">
        <div class="mb-1 flex items-center justify-between text-xs">
          <span class="truncate text-[var(--text-secondary)]">
            {{ t('download.batchProgress') }}
            <template v-if="snapshot.media">
              · {{ snapshot.media.title }} ({{ snapshot.media.speed }})
            </template>
          </span>
          <span class="font-mono-num font-medium">{{ batchPercent }}%</span>
        </div>
        <div class="h-1.5 w-full overflow-hidden rounded-[2px] bg-[var(--bg-surface-2)]">
          <div
            class="h-full bg-[var(--signal-orange)] transition-all duration-150"
            :style="{ width: `${batchPercent}%` }"
          />
        </div>
      </div>

      <div class="flex items-center gap-5 font-mono-num text-xs">
        <div>
          <span class="block text-[11px] text-[var(--text-muted)]">{{ t('download.metricSelected') }}</span>
          <strong class="font-medium">{{ selectedTasks.length }}</strong>
        </div>
        <div>
          <span class="block text-[11px] text-[var(--text-muted)]">{{ t('download.metricSucceeded') }}</span>
          <strong class="font-medium text-[var(--telemetry-green)]">{{ succeededCount }}</strong>
        </div>
        <div>
          <span class="block text-[11px] text-[var(--text-muted)]">{{ t('download.metricFailed') }}</span>
          <strong class="font-medium" :class="failedCount > 0 ? 'text-[var(--fault-red)]' : ''">{{ failedCount }}</strong>
        </div>
        <div>
          <span class="block text-[11px] text-[var(--text-muted)]">{{ t('download.metricElapsed') }}</span>
          <strong class="font-medium">{{ formatDuration(snapshot.elapsedSeconds) }}</strong>
        </div>
      </div>

      <button
        type="button"
        class="deck-btn !px-2.5 !py-1 !text-xs"
        :disabled="failedCount === 0 || isRunning"
        @click="selectFailedTasks"
      >
        <RotateCcw :size="13" :stroke-width="1.6" />
        {{ t('download.selectFailed') }}
      </button>
    </section>

    <!-- Full-Width Source Task Matrix (Dedicated Columns) -->
    <section class="deck-panel flex min-h-[260px] flex-1 flex-col overflow-hidden">
      <div class="flex shrink-0 flex-wrap items-center gap-2 border-b border-[var(--border-hairline)] px-3.5 py-2.5">
        <div class="relative min-w-[220px] flex-1">
          <Search :size="14" :stroke-width="1.6" class="pointer-events-none absolute left-2.5 top-2 text-[var(--text-muted)]" />
          <input
            v-model="searchQuery"
            type="search"
            :placeholder="t('download.searchPlaceholder')"
            class="deck-input !py-1 !pl-8 !text-xs"
          />
        </div>
        <select v-model="profileFilter" class="deck-input !w-auto !py-1 !text-xs">
          <option value="all">{{ t('download.allProfiles') }}</option>
          <option v-for="p in profileOptions" :key="p" :value="p">{{ p }}</option>
        </select>
        <select v-model="statusFilter" class="deck-input !w-auto !py-1 !text-xs">
          <option value="all">{{ t('download.allStatuses') }}</option>
          <option value="pending">{{ t('status.pending') }}</option>
          <option value="running">{{ t('status.running') }}</option>
          <option value="succeeded">{{ t('status.succeeded') }}</option>
          <option value="failed">{{ t('status.failed') }}</option>
        </select>
      </div>

      <div class="grid shrink-0 grid-cols-[32px_minmax(150px,1.2fr)_96px_minmax(170px,1.4fr)_116px_74px_98px_68px_90px] items-center gap-3 border-b border-[var(--border-hairline)] bg-[var(--bg-surface-2)] px-3.5 py-2 text-[11px] uppercase tracking-wider text-[var(--text-muted)]">
        <input
          type="checkbox"
          :checked="allVisibleSelected"
          :disabled="isRunning || filteredTasks.length === 0"
          @change="toggleAllVisible(($event.target as HTMLInputElement).checked)"
        />
        <span>{{ t('download.colSource') }}</span>
        <span>{{ t('download.colLinkType') }}</span>
        <span>{{ t('download.colSaveDir') }}</span>
        <span>{{ t('download.colProfile') }}</span>
        <span>{{ t('download.colMode') }}</span>
        <span>{{ t('download.colLastUpdate') }}</span>
        <span>{{ t('download.colInterval') }}</span>
        <span>{{ t('download.colStatus') }}</span>
      </div>

      <div class="min-h-0 flex-1 divide-y divide-[var(--border-hairline)] overflow-y-auto">
        <div v-if="filteredTasks.length === 0" class="py-12 text-center text-xs text-[var(--text-muted)]">
          {{ t('download.noMatchingTasks') }}
        </div>
        <div
          v-for="task in filteredTasks"
          :key="task.id"
          class="grid cursor-pointer grid-cols-[32px_minmax(150px,1.2fr)_96px_minmax(170px,1.4fr)_116px_74px_98px_68px_90px] items-center gap-3 px-3.5 py-2.5 text-xs transition-colors hover:bg-[var(--bg-surface-hover)]"
          :class="{
            'bg-[var(--signal-orange-soft)]': snapshot.currentTaskId === task.id,
          }"
          @click="modalTaskId = task.id"
        >
          <input
            type="checkbox"
            :checked="selectedIds.has(task.id)"
            :disabled="isRunning"
            @click.stop
            @change="toggleOne(task.id)"
          />
          <span class="truncate font-medium" :title="task.name">{{ task.name }}</span>
          <span>
            <span class="deck-slot inline-block px-1.5 py-0.5 font-mono-num text-[11px] text-[var(--text-secondary)]">
              {{ linkTypeLabel(task.url) }}
            </span>
          </span>
          <span class="truncate font-mono-num text-[11.5px] text-[var(--text-secondary)]" :title="task.outputDirectory">
            {{ task.outputDirectory }}
          </span>
          <span class="truncate font-mono-num text-[11.5px] text-[var(--text-secondary)]">
            {{ task.profile || '—' }}
          </span>
          <span class="font-mono-num text-[11px] uppercase text-[var(--text-secondary)]">
            {{ task.incremental ? t('download.modeIncremental') : t('download.modeFull') }}
          </span>
          <span class="font-mono-num text-[11.5px] text-[var(--text-secondary)]">
            {{ task.lastUpdateDate ?? '—' }}
          </span>
          <span class="font-mono-num text-[11.5px] text-[var(--text-muted)]">
            {{ task.updateIntervalDays !== null ? t('common.days', { n: task.updateIntervalDays }) : '—' }}
          </span>
          <span class="inline-flex items-center gap-1.5 font-mono-num text-[11.5px]">
            <span class="led-dot" :class="ledClassForStatus(task.status)" />
            <span class="truncate">{{ t(`status.${task.status}`) }}</span>
          </span>
        </div>
      </div>
    </section>

    <!-- Live Console -->
    <div class="shrink-0">
      <ConsoleDrawer
        :logs="snapshot.logs"
        :scoped-task-id="modalTaskId ?? snapshot.currentTaskId"
        allow-clear
        @clear="clearLogs"
      />
    </div>

    <!-- Channel Inspector Modal (Opens on Row Click) -->
    <div
      v-if="inspectedTask"
      class="fixed inset-0 z-50 flex items-center justify-center bg-black/55 p-4"
      @click.self="modalTaskId = null"
    >
      <div class="deck-panel flex max-h-[84vh] w-full max-w-2xl flex-col overflow-hidden">
        <header class="flex items-center justify-between border-b border-[var(--border-hairline)] px-4 py-3">
          <div class="min-w-0">
            <div class="font-mono-num text-[10px] uppercase tracking-widest text-[var(--text-muted)]">
              {{ snapshot.currentTaskId === inspectedTask.id ? t('download.inspectorRunning') : t('download.inspectorDetail') }}
            </div>
            <h2 class="truncate text-sm font-medium">{{ inspectedTask.name }}</h2>
          </div>

          <div class="flex items-center gap-2">
            <button type="button" class="deck-btn !px-2.5 !py-1 !text-xs" @click="copyCommand(inspectedTask.command)">
              <Check v-if="copiedCmd" :size="13" :stroke-width="1.6" class="text-[var(--telemetry-green)]" />
              <Copy v-else :size="13" :stroke-width="1.6" />
              {{ copiedCmd ? t('common.copied') : t('common.copy') }}
            </button>
            <button type="button" class="deck-btn !px-2 !py-1" @click="modalTaskId = null">
              <X :size="15" :stroke-width="1.6" />
            </button>
          </div>
        </header>

        <div class="flex-1 space-y-3 overflow-y-auto p-4 text-xs">
          <!-- Live Media Transfer Card -->
          <div v-if="liveMedia" class="deck-slot space-y-2 border-[var(--signal-orange)] p-3">
            <div class="flex items-start justify-between gap-2">
              <div class="min-w-0">
                <div class="text-[10px] uppercase tracking-wider text-[var(--signal-orange)]">
                  {{ t('download.mediaDownloading') }} · {{ liveMedia.mediaId }}
                </div>
                <div class="truncate font-medium">{{ liveMedia.title }}</div>
              </div>
              <span class="font-mono-num text-sm font-medium">
                {{ liveMedia.percent !== null ? `${liveMedia.percent.toFixed(1)}%` : '—' }}
              </span>
            </div>
            <div class="h-1.5 w-full overflow-hidden rounded-[2px] bg-[var(--bg-surface-1)]">
              <div
                class="h-full bg-[var(--signal-orange)] transition-all duration-100"
                :style="{ width: `${liveMedia.percent ?? 0}%` }"
              />
            </div>
            <div class="grid grid-cols-4 gap-2 pt-1 font-mono-num text-[11px]">
              <div>
                <span class="block text-[var(--text-muted)]">{{ t('download.downloaded') }}</span>
                <span>{{ liveMedia.downloadedBytes }}</span>
              </div>
              <div>
                <span class="block text-[var(--text-muted)]">{{ t('download.totalSize') }}</span>
                <span>{{ liveMedia.totalBytes }}</span>
              </div>
              <div>
                <span class="block text-[var(--text-muted)]">{{ t('download.speed') }}</span>
                <span>{{ liveMedia.speed }}</span>
              </div>
              <div>
                <span class="block text-[var(--text-muted)]">{{ t('download.eta') }}</span>
                <span>{{ liveMedia.eta }}</span>
              </div>
            </div>
          </div>

          <!-- Fault Reason -->
          <div
            v-if="inspectedTask.failureReason"
            class="rounded-[3px] border border-[var(--fault-red)] bg-[var(--fault-red-soft)] p-2.5 text-[var(--fault-red)]"
          >
            <div class="mb-1 font-medium">{{ t('download.failureReason') }}</div>
            <pre class="whitespace-pre-wrap break-all font-mono-num text-[11px]">{{ inspectedTask.failureReason }}</pre>
          </div>

          <!-- Metadata Spec Rows -->
          <div class="space-y-2">
            <div class="deck-slot p-2.5">
              <div class="flex items-center gap-1.5 text-[11px] text-[var(--text-muted)]">
                <Folder :size="12" :stroke-width="1.6" />
                {{ t('download.outputDir') }}
              </div>
              <div class="mt-0.5 break-all font-mono-num">{{ inspectedTask.outputDirectory }}</div>
            </div>

            <div class="deck-slot p-2.5">
              <div class="flex items-center gap-1.5 text-[11px] text-[var(--text-muted)]">
                <ExternalLink :size="12" :stroke-width="1.6" />
                {{ t('download.sourceUrl') }}
              </div>
              <a
                :href="inspectedTask.url"
                target="_blank"
                rel="noreferrer"
                class="mt-0.5 block break-all font-mono-num underline decoration-[var(--border-strong)] hover:text-[var(--signal-orange)]"
              >
                {{ inspectedTask.url }}
              </a>
            </div>

            <div v-if="inspectedTask.matchFilter" class="deck-slot p-2.5">
              <div class="text-[11px] text-[var(--text-muted)]">{{ t('download.matchFilter') }}</div>
              <code class="mt-0.5 block break-all font-mono-num text-[11px]">{{ inspectedTask.matchFilter }}</code>
            </div>

            <div class="deck-slot p-2.5">
              <div class="text-[11px] text-[var(--text-muted)]">{{ t('download.commandPreview') }}</div>
              <code class="mt-0.5 block break-all font-mono-num text-[11px]">{{ inspectedTask.command }}</code>
            </div>
          </div>

          <!-- Skipped Videos -->
          <div class="pt-1">
            <div class="mb-1.5 flex items-center justify-between">
              <span class="flex items-center gap-1.5 font-medium">
                <EyeOff :size="13" :stroke-width="1.6" />
                {{ t('download.skippedTitle') }}
              </span>
              <span class="deck-slot px-1.5 py-0.5 font-mono-num text-[11px]">
                {{ inspectedTask.skippedVideos.length }}
              </span>
            </div>
            <p class="mb-2 text-[11px] text-[var(--text-muted)]">{{ t('download.skippedDesc') }}</p>

            <div v-if="inspectedTask.skippedVideos.length === 0" class="deck-slot py-4 text-center text-[11px] text-[var(--text-muted)]">
              {{ t('download.skippedEmpty') }}
            </div>
            <div v-else class="space-y-1.5">
              <div
                v-for="vid in inspectedTask.skippedVideos"
                :key="vid.mediaId"
                class="deck-slot p-2 text-[11px]"
              >
                <div class="flex items-center justify-between gap-2">
                  <a
                    :href="vid.url"
                    target="_blank"
                    rel="noreferrer"
                    class="font-mono-num font-medium underline hover:text-[var(--signal-orange)]"
                  >
                    {{ vid.mediaId }}
                  </a>
                  <span v-if="vid.playlistIndex !== null" class="text-[var(--text-muted)]">
                    {{ t('download.playlistItem', { idx: vid.playlistIndex }) }}
                  </span>
                </div>
                <div class="mt-0.5 text-[var(--text-secondary)]">{{ vid.reason }}</div>
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
