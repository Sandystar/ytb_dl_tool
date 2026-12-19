<script setup lang="ts">
import { computed, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  Play,
  Square,
  RefreshCw,
  AlertTriangle,
  EyeOff,
  Download,
  ExternalLink,
  Copy,
  Check,
  X,
  Folder,
  Video,
  Info,
} from 'lucide-vue-next'
import MainCard from '../components/MainCard.vue'
import { callBackend, formatError } from '../api/client'
import type { CustomDownloadRequest, DownloadSnapshot, DownloadTaskView } from '../types'

const props = defineProps<{
  snapshot: DownloadSnapshot
  pipelineRunning: boolean
  profileOptions: string[]
}>()

const emit = defineEmits<{
  (e: 'update:snapshot', next: DownloadSnapshot): void
  (e: 'open-settings'): void
  (e: 'notify', ok: boolean, text: string): void
}>()

const { t } = useI18n()

const selectedIds = ref<Set<string>>(new Set())
const initializedSelection = ref(false)
const modalTaskId = ref<string | null>(null)
const busy = ref(false)
const actionErr = ref('')
const copiedCmd = ref(false)

const customForm = reactive<CustomDownloadRequest>({
  url: '',
  name: '',
  outputDirectory: '',
  profile: '',
  incremental: true,
})

function handleKeydown(ev: KeyboardEvent) {
  if (ev.key === 'Escape' && modalTaskId.value) {
    modalTaskId.value = null
  }
}

onMounted(() => window.addEventListener('keydown', handleKeydown))
onUnmounted(() => window.removeEventListener('keydown', handleKeydown))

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

const isRunning = computed(
  () => props.snapshot.phase === 'running' || props.snapshot.phase === 'cancelling',
)

const allSelected = computed(
  () =>
    props.snapshot.tasks.length > 0 &&
    props.snapshot.tasks.every((task) => selectedIds.value.has(task.id)),
)

const availableProfiles = computed(() => {
  const s = new Set<string>(props.profileOptions)
  props.snapshot.tasks.forEach((task) => {
    if (task.profile) s.add(task.profile)
  })
  return Array.from(s)
})

const succeededCount = computed(
  () => props.snapshot.tasks.filter((task) => task.status === 'succeeded').length,
)
const failedCount = computed(
  () => props.snapshot.tasks.filter((task) => task.status === 'failed').length,
)
const totalDownloaded = computed(() =>
  props.snapshot.tasks.reduce((acc, task) => acc + (task.downloadedCount || 0), 0),
)
const totalSkipped = computed(() =>
  props.snapshot.tasks.reduce((acc, task) => acc + (task.skippedVideos?.length || 0), 0),
)

const activeTask = computed<DownloadTaskView | null>(() => {
  if (!props.snapshot.currentTaskId) return null
  return props.snapshot.tasks.find((task) => task.id === props.snapshot.currentTaskId) ?? null
})

const mediaPercent = computed(() => {
  const p = props.snapshot.media?.percent
  if (p === null || p === undefined) return 0
  return Math.max(0, Math.min(100, Math.round(p)))
})

const inspectedTask = computed<DownloadTaskView | null>(() => {
  if (!modalTaskId.value) return null
  return props.snapshot.tasks.find((task) => task.id === modalTaskId.value) ?? null
})

function toggleOne(id: string) {
  if (isRunning.value) return
  const next = new Set(selectedIds.value)
  if (next.has(id)) next.delete(id)
  else next.add(id)
  selectedIds.value = next
}

function toggleSelectAll() {
  if (allSelected.value) {
    selectedIds.value = new Set()
  } else {
    selectedIds.value = new Set(props.snapshot.tasks.map((task) => task.id))
  }
}

function formatDuration(sec: number): string {
  const total = Math.max(0, sec)
  const h = Math.floor(total / 3600)
  const m = Math.floor((total % 3600) / 60)
  const s = total % 60
  return [h, m, s].map((v) => String(v).padStart(2, '0')).join(':')
}

function statusChipStyle(status: string): Record<string, string> {
  if (status === 'succeeded') {
    return { backgroundColor: 'var(--status-ok-soft)', color: 'var(--status-ok)', borderColor: 'transparent' }
  }
  if (status === 'running') {
    return { backgroundColor: 'var(--primary-soft)', color: 'var(--primary)', borderColor: 'transparent' }
  }
  if (status === 'failed') {
    return { backgroundColor: 'var(--status-err-soft)', color: 'var(--status-err)', borderColor: 'transparent' }
  }
  if (status === 'cancelled') {
    return { backgroundColor: 'var(--status-warn-soft)', color: 'var(--status-warn)', borderColor: 'transparent' }
  }
  return { backgroundColor: 'var(--bg-surface-3)', color: 'var(--text-secondary)', borderColor: 'transparent' }
}

async function startSelected() {
  busy.value = true
  actionErr.value = ''
  try {
    const res = await callBackend<DownloadSnapshot>('StartDownload', Array.from(selectedIds.value))
    emit('update:snapshot', res)
  } catch (err) {
    actionErr.value = formatError(err)
    emit('notify', false, actionErr.value)
  } finally {
    busy.value = false
  }
}

async function startCustom() {
  const url = customForm.url.trim()
  if (!url) {
    emit('notify', false, t('download.customUrlRequired'))
    return
  }
  busy.value = true
  actionErr.value = ''
  try {
    const req: CustomDownloadRequest = {
      url,
      name: customForm.name.trim(),
      outputDirectory: customForm.outputDirectory.trim(),
      profile: customForm.profile,
      incremental: customForm.incremental,
    }
    const res = await callBackend<DownloadSnapshot>('StartCustomDownload', req)
    emit('update:snapshot', res)
    emit('notify', true, t('download.customStarted'))
    customForm.url = ''
    customForm.name = ''
  } catch (err) {
    actionErr.value = formatError(err)
    emit('notify', false, actionErr.value)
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

async function copyCommand(cmd: string) {
  await navigator.clipboard.writeText(cmd)
  copiedCmd.value = true
  window.setTimeout(() => {
    copiedCmd.value = false
  }, 1500)
}
</script>

<template>
  <div class="flex flex-col gap-5">
    <!-- Top Full-Width Live Progress Card -->
    <MainCard :title="t('download.progressTitle')">
      <template #secondary>
        <span class="chip font-semibold" :style="statusChipStyle(snapshot.phase === 'completed' ? 'succeeded' : snapshot.phase)">
          <span
            v-if="isRunning"
            class="h-2 w-2 animate-pulse rounded-full"
            style="background-color: var(--status-ok)"
          />
          {{ t(`status.${snapshot.phase}`) }}
        </span>
        <span class="font-mono-num chip">
          {{ t('download.metricElapsed') }}: {{ formatDuration(snapshot.elapsedSeconds) }}
        </span>
        <button
          v-if="isRunning"
          type="button"
          class="btn btn-danger h-[38px]"
          :disabled="busy"
          @click="cancelDownload"
        >
          <Square class="h-4 w-4" />
          <span>{{ t('common.stop') }}</span>
        </button>
      </template>

      <div
        v-if="actionErr || snapshot.configError"
        class="mb-4 flex flex-wrap items-center justify-between gap-3 rounded-lg px-4 py-2.5 text-sm"
        style="background-color: var(--status-err-soft); color: var(--status-err)"
      >
        <div class="flex items-center gap-2 min-w-0">
          <AlertTriangle class="h-4 w-4 shrink-0" />
          <span class="truncate">{{ actionErr || snapshot.configError }}</span>
        </div>
        <button type="button" class="btn btn-outlined !min-h-[32px] !px-3 !py-1 !text-xs" @click="emit('open-settings')">
          {{ t('download.openSettings') }}
        </button>
      </div>

      <div v-if="isRunning" class="space-y-3">
        <div class="flex flex-wrap items-center justify-between gap-2 text-sm">
          <div class="min-w-0 truncate font-medium" style="color: var(--text-heading)">
            <span v-if="activeTask" class="code-chip mr-2">{{ activeTask.name }}</span>
            <span>{{ snapshot.media?.title || t('fab.preparing') }}</span>
          </div>
          <div class="font-mono-num flex shrink-0 items-center gap-3 text-xs" style="color: var(--text-secondary)">
            <span v-if="snapshot.media?.speed">{{ t('download.speed') }}: {{ snapshot.media.speed }}</span>
            <span v-if="snapshot.media?.eta">{{ t('download.eta') }}: {{ snapshot.media.eta }}</span>
            <span class="font-semibold" style="color: var(--primary)">{{ mediaPercent }}%</span>
          </div>
        </div>
        <div class="h-2.5 w-full overflow-hidden rounded-full" style="background-color: var(--bg-surface-3)">
          <div
            class="h-full rounded-full transition-all duration-200"
            :style="{
              width: `${Math.max(2, mediaPercent)}%`,
              background: 'linear-gradient(90deg, var(--primary), var(--accent))',
            }"
          />
        </div>
      </div>

      <!-- Idle Summary Strip -->
      <div v-else class="grid grid-cols-2 gap-3 sm:grid-cols-4">
        <div class="panel-sub flex items-center justify-between px-4 py-3">
          <span class="text-xs font-medium" style="color: var(--text-muted)">{{ t('download.metricSelected') }}</span>
          <span class="font-mono-num text-base font-bold" style="color: var(--text-heading)">{{ selectedIds.size }} / {{ snapshot.tasks.length }}</span>
        </div>
        <div class="panel-sub flex items-center justify-between px-4 py-3">
          <span class="text-xs font-medium" style="color: var(--text-muted)">{{ t('download.metricSucceeded') }}</span>
          <span class="font-mono-num text-base font-bold" style="color: var(--status-ok)">{{ succeededCount }}</span>
        </div>
        <div class="panel-sub flex items-center justify-between px-4 py-3">
          <span class="text-xs font-medium" style="color: var(--text-muted)">{{ t('download.metricNewVideos') }}</span>
          <span class="font-mono-num text-base font-bold" style="color: var(--primary)">{{ totalDownloaded }}</span>
        </div>
        <div class="panel-sub flex items-center justify-between px-4 py-3">
          <span class="text-xs font-medium" style="color: var(--text-muted)">{{ t('download.metricSkipped') }}</span>
          <span
            class="font-mono-num text-base font-bold"
            :style="{ color: totalSkipped > 0 ? 'var(--status-warn)' : failedCount > 0 ? 'var(--status-err)' : 'var(--text-heading)' }"
          >
            {{ totalSkipped }}
          </span>
        </div>
      </div>
    </MainCard>

    <!-- Bottom 50/50 Horizontal Split -->
    <div class="grid grid-cols-1 gap-5 xl:grid-cols-2 items-stretch">
      <!-- Left: Preset Sources -->
      <MainCard :title="t('download.presetTitle')">
        <template #secondary>
          <button
            type="button"
            class="btn btn-outlined h-[38px] !px-3 !text-xs"
            :disabled="isRunning || busy"
            @click="reloadQueue"
          >
            <RefreshCw class="h-3.5 w-3.5" />
            <span>{{ t('download.reload') }}</span>
          </button>
          <button
            type="button"
            class="btn btn-outlined h-[38px] !px-3 !text-xs"
            :disabled="isRunning || snapshot.tasks.length === 0"
            @click="toggleSelectAll"
          >
            <span>{{ allSelected ? t('common.deselectAll') : t('common.selectAll') }}</span>
          </button>
          <button
            v-if="isRunning"
            type="button"
            class="btn btn-danger h-[38px] !px-3.5 !text-xs"
            :disabled="busy"
            @click="cancelDownload"
          >
            <Square class="h-3.5 w-3.5" />
            <span>{{ t('common.stop') }}</span>
          </button>
          <button
            v-else
            type="button"
            class="btn btn-primary h-[38px] !px-3.5 !text-xs"
            :disabled="busy || pipelineRunning || selectedIds.size === 0 || Boolean(snapshot.configError)"
            @click="startSelected"
          >
            <Play class="h-3.5 w-3.5" />
            <span>{{ t('download.startSelected', { n: selectedIds.size }) }}</span>
          </button>
        </template>

        <div
          v-if="snapshot.tasks.length === 0"
          class="flex flex-col items-center justify-center py-12 text-center text-sm"
          style="color: var(--text-muted)"
        >
          {{ t('download.noMatchingTasks') }}
        </div>

        <div v-else class="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
          <div
            v-for="task in snapshot.tasks"
            :key="task.id"
            class="panel-sub flex cursor-pointer flex-col gap-2 p-3.5 transition-all"
            :style="
              selectedIds.has(task.id)
                ? { borderColor: 'var(--accent)', backgroundColor: 'var(--accent-soft)' }
                : {}
            "
            @click="toggleOne(task.id)"
          >
            <div class="flex items-start justify-between gap-2">
              <span class="truncate text-sm font-semibold" style="color: var(--text-heading)" :title="task.name">
                {{ task.name }}
              </span>
              <div class="flex shrink-0 items-center gap-1">
                <span class="chip !px-2 !py-0.5 !text-[11px]" :style="statusChipStyle(task.status)">
                  {{ t(`status.${task.status}`) }}
                </span>
                <button
                  type="button"
                  class="flex h-6 w-6 items-center justify-center rounded-md transition-colors hover:bg-[var(--bg-surface-3)]"
                  style="color: var(--text-muted)"
                  :title="t('download.inspectDetail')"
                  @click.stop="modalTaskId = task.id"
                >
                  <Info class="h-3.5 w-3.5" />
                </button>
              </div>
            </div>

            <div class="flex flex-wrap items-center gap-1.5">
              <span v-if="task.profile" class="chip !px-2 !py-0.5 !text-[11px]">{{ task.profile }}</span>
              <span class="chip !px-2 !py-0.5 !text-[11px]">
                {{ task.incremental ? t('download.modeIncremental') : t('download.modeFull') }}
              </span>
              <span
                v-if="task.downloadedCount > 0"
                class="chip font-mono-num !px-2 !py-0.5 !text-[11px]"
                style="background-color: var(--status-ok-soft); color: var(--status-ok); border-color: transparent"
              >
                <Video class="h-3 w-3" />
                +{{ task.downloadedCount }}
              </span>
              <span
                v-if="task.skippedVideos && task.skippedVideos.length > 0"
                class="chip font-mono-num !px-2 !py-0.5 !text-[11px]"
                style="background-color: var(--status-warn-soft); color: var(--status-warn); border-color: transparent"
                @click.stop="modalTaskId = task.id"
              >
                <EyeOff class="h-3 w-3" />
                {{ task.skippedVideos.length }}
              </span>
            </div>

            <div class="font-mono-num flex items-center justify-between gap-2 text-[11px]" style="color: var(--text-muted)">
              <span class="truncate" :title="task.outputDirectory">{{ task.outputDirectory || '—' }}</span>
              <span class="shrink-0">{{ task.lastUpdateDate || '—' }}</span>
            </div>
          </div>
        </div>
      </MainCard>

      <!-- Right: Custom Ad-Hoc Download -->
      <MainCard :title="t('download.customTitle')">
        <form class="flex flex-col gap-4" @submit.prevent="startCustom">
          <div class="flex min-h-[42px] items-center gap-3">
            <label class="w-32 shrink-0 text-sm font-medium" style="color: var(--text-secondary)">
              {{ t('download.customUrl') }}
            </label>
            <input
              v-model="customForm.url"
              type="text"
              placeholder="https://www.youtube.com/watch?v=..."
              class="input-base font-mono-num h-[38px] min-w-0 flex-1"
            />
          </div>

          <div class="flex min-h-[42px] items-center gap-3">
            <label class="w-32 shrink-0 text-sm font-medium" style="color: var(--text-secondary)">
              {{ t('download.customName') }}
            </label>
            <input
              v-model="customForm.name"
              type="text"
              :placeholder="t('common.optional')"
              class="input-base h-[38px] min-w-0 flex-1"
            />
          </div>

          <div class="flex min-h-[42px] items-center gap-3">
            <label class="w-32 shrink-0 text-sm font-medium" style="color: var(--text-secondary)">
              {{ t('download.customOutputDir') }}
            </label>
            <input
              v-model="customForm.outputDirectory"
              type="text"
              placeholder="category/author"
              class="input-base font-mono-num h-[38px] min-w-0 flex-1"
            />
          </div>

          <div class="flex min-h-[42px] items-center gap-3">
            <label class="w-32 shrink-0 text-sm font-medium" style="color: var(--text-secondary)">
              {{ t('download.colProfile') }}
            </label>
            <select v-model="customForm.profile" class="input-base h-[38px] min-w-0 flex-1">
              <option value="">{{ t('settings.noProfile') }}</option>
              <option v-for="p in availableProfiles" :key="p" :value="p">{{ p }}</option>
            </select>
          </div>

          <div class="flex min-h-[42px] items-center gap-3">
            <label class="w-32 shrink-0 text-sm font-medium" style="color: var(--text-secondary)">
              {{ t('download.colMode') }}
            </label>
            <div class="grid min-w-0 flex-1 grid-cols-2 gap-2">
              <button
                type="button"
                class="btn h-[38px] text-sm"
                :class="customForm.incremental ? 'btn-primary' : 'btn-outlined'"
                @click="customForm.incremental = true"
              >
                {{ t('download.modeIncremental') }}
              </button>
              <button
                type="button"
                class="btn h-[38px] text-sm"
                :class="!customForm.incremental ? 'btn-primary' : 'btn-outlined'"
                @click="customForm.incremental = false"
              >
                {{ t('download.modeFull') }}
              </button>
            </div>
          </div>

          <div class="pt-2">
            <button
              type="submit"
              class="btn btn-primary h-[38px] w-full"
              :disabled="busy || isRunning || pipelineRunning || !customForm.url.trim()"
            >
              <Download class="h-4 w-4" />
              <span>{{ t('download.startCustomBtn') }}</span>
            </button>
          </div>
        </form>
      </MainCard>
    </div>

    <!-- Task Detail Modal -->
    <div
      v-if="inspectedTask"
      class="fixed inset-0 z-50 flex items-center justify-center bg-black/55 p-4 backdrop-blur-[1px]"
      @click.self="modalTaskId = null"
    >
      <div class="panel flex max-h-[84vh] w-full max-w-2xl flex-col overflow-hidden">
        <header
          class="flex min-h-[64px] shrink-0 items-center justify-between gap-3 px-5 py-3"
          style="border-bottom: 1px solid var(--border-hairline)"
        >
          <div class="min-w-0">
            <h3 class="truncate text-base font-semibold" style="color: var(--text-heading)">
              {{ inspectedTask.name }}
            </h3>
          </div>
          <div class="flex shrink-0 items-center gap-2">
            <button type="button" class="btn btn-outlined !min-h-[34px] !px-3 !text-xs" @click="copyCommand(inspectedTask.command)">
              <Check v-if="copiedCmd" class="h-3.5 w-3.5" style="color: var(--status-ok)" />
              <Copy v-else class="h-3.5 w-3.5" />
              <span>{{ copiedCmd ? t('common.copied') : t('common.copy') }}</span>
            </button>
            <button type="button" class="btn !min-h-[34px] !px-2.5" @click="modalTaskId = null">
              <X class="h-4 w-4" />
            </button>
          </div>
        </header>

        <div class="flex-1 space-y-4 overflow-y-auto p-5 text-sm">
          <div
            v-if="inspectedTask.failureReason"
            class="rounded-lg p-3 text-xs font-mono-num"
            style="background-color: var(--status-err-soft); color: var(--status-err)"
          >
            {{ inspectedTask.failureReason }}
          </div>

          <div class="grid grid-cols-1 gap-2.5">
            <div class="panel-sub p-3 text-xs">
              <div class="mb-1 flex items-center gap-1.5" style="color: var(--text-muted)">
                <Folder class="h-3.5 w-3.5" />
                <span>{{ t('download.outputDir') }}</span>
              </div>
              <div class="font-mono-num break-all">{{ inspectedTask.outputDirectory }}</div>
            </div>

            <div class="panel-sub p-3 text-xs">
              <div class="mb-1 flex items-center gap-1.5" style="color: var(--text-muted)">
                <ExternalLink class="h-3.5 w-3.5" />
                <span>{{ t('download.sourceUrl') }}</span>
              </div>
              <a
                :href="inspectedTask.url"
                target="_blank"
                rel="noreferrer"
                class="font-mono-num break-all underline"
                style="color: var(--primary)"
              >
                {{ inspectedTask.url }}
              </a>
            </div>

            <div class="panel-sub p-3 text-xs">
              <div class="mb-1" style="color: var(--text-muted)">{{ t('download.commandPreview') }}</div>
              <code class="font-mono-num block break-all">{{ inspectedTask.command }}</code>
            </div>
          </div>

          <!-- Skipped Videos -->
          <div class="space-y-2">
            <div class="flex items-center justify-between text-xs font-semibold">
              <span class="flex items-center gap-1.5" style="color: var(--status-warn)">
                <EyeOff class="h-4 w-4" />
                {{ t('download.skippedTitle') }}
              </span>
              <span class="chip font-mono-num">{{ inspectedTask.skippedVideos?.length || 0 }}</span>
            </div>
            <div
              v-if="!inspectedTask.skippedVideos || inspectedTask.skippedVideos.length === 0"
              class="panel-sub py-4 text-center text-xs"
              style="color: var(--text-muted)"
            >
              {{ t('download.skippedEmpty') }}
            </div>
            <div v-else class="space-y-1.5">
              <div
                v-for="vid in inspectedTask.skippedVideos"
                :key="vid.mediaId"
                class="panel-sub p-2.5 text-xs"
              >
                <div class="flex items-center justify-between gap-2">
                  <a
                    :href="vid.url || `https://www.youtube.com/watch?v=${vid.mediaId}`"
                    target="_blank"
                    rel="noreferrer"
                    class="font-mono-num font-semibold underline"
                    style="color: var(--primary)"
                  >
                    {{ vid.mediaId }}
                  </a>
                  <span v-if="vid.playlistIndex !== null" class="font-mono-num" style="color: var(--text-muted)">
                    #{{ vid.playlistIndex }}
                  </span>
                </div>
                <div v-if="vid.title" class="mt-0.5 font-medium" style="color: var(--text-heading)">
                  {{ vid.title }}
                </div>
                <div class="mt-0.5" style="color: var(--text-secondary)">{{ vid.reason }}</div>
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
