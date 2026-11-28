<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  Search,
  Play,
  Square,
  Sparkles,
  Trash2,
  ShieldCheck,
  AlertTriangle,
  HardDriveUpload,
} from 'lucide-vue-next'
import ConsoleDrawer from '../components/ConsoleDrawer.vue'
import { callBackend, formatError } from '../api/client'
import type { ArchiveSnapshot, HygieneCleanResult, HygieneReport } from '../types'

const props = defineProps<{
  snapshot: ArchiveSnapshot
  downloadRunning: boolean
}>()

const emit = defineEmits<{
  (e: 'update:snapshot', next: ArchiveSnapshot): void
}>()

const { t } = useI18n()
const subTab = ref<'webdav' | 'hygiene'>('webdav')
const busy = ref(false)
const errBanner = ref('')
const filterQuery = ref('')

// Hygiene state
const includeRemote = ref(true)
const hygieneReport = ref<HygieneReport | null>(null)
const selectedNoiseIds = ref<Set<string>>(new Set())
const categoryFilter = ref<string>('all')
const cleanFeedback = ref('')

const isArchiveActive = computed(() =>
  ['inspecting', 'running', 'cancelling'].includes(props.snapshot.phase),
)

const counts = computed(() => ({
  ready: props.snapshot.files.filter((f) => f.status === 'ready').length,
  invalid: props.snapshot.files.filter((f) => f.status === 'invalid').length,
  deleted: props.snapshot.files.filter((f) => f.status === 'deleted').length,
}))

const uploadPercent = computed(() => {
  if (props.snapshot.phase === 'completed') return 100
  if (props.snapshot.totalBytes <= 0) return 0
  return Math.min(100, Math.round((props.snapshot.uploadedBytes / props.snapshot.totalBytes) * 100))
})

const filteredArchiveFiles = computed(() => {
  const q = filterQuery.value.trim().toLowerCase()
  if (!q) return props.snapshot.files
  return props.snapshot.files.filter((f) =>
    `${f.relativePath} ${f.remotePath} ${f.videoTitle} ${f.videoId}`.toLowerCase().includes(q),
  )
})

const filteredNoiseItems = computed(() => {
  if (!hygieneReport.value) return []
  return hygieneReport.value.items.filter((item) =>
    categoryFilter.value === 'all' ? true : item.category === categoryFilter.value,
  )
})

function formatBytes(bytes: number): string {
  if (bytes <= 0) return '0 B'
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 ** 2) return `${(bytes / 1024).toFixed(1)} KiB`
  if (bytes < 1024 ** 3) return `${(bytes / 1024 ** 2).toFixed(1)} MiB`
  return `${(bytes / 1024 ** 3).toFixed(2)} GiB`
}

async function runPlan() {
  busy.value = true
  errBanner.value = ''
  try {
    const res = await callBackend<ArchiveSnapshot>('PlanArchive')
    emit('update:snapshot', res)
  } catch (err) {
    errBanner.value = formatError(err)
  } finally {
    busy.value = false
  }
}

async function startArchive() {
  if (counts.value.ready > 0) {
    const ok = window.confirm(t('archive.confirmPrompt', { n: counts.value.ready }))
    if (!ok) return
  }
  busy.value = true
  errBanner.value = ''
  try {
    const res = await callBackend<ArchiveSnapshot>('StartArchive')
    emit('update:snapshot', res)
  } catch (err) {
    errBanner.value = formatError(err)
  } finally {
    busy.value = false
  }
}

async function cancelArchive() {
  busy.value = true
  try {
    const res = await callBackend<ArchiveSnapshot>('CancelArchive')
    emit('update:snapshot', res)
  } catch (err) {
    errBanner.value = formatError(err)
  } finally {
    busy.value = false
  }
}

async function scanNoise() {
  busy.value = true
  errBanner.value = ''
  cleanFeedback.value = ''
  try {
    const rep = await callBackend<HygieneReport>('ScanNoise', includeRemote.value)
    hygieneReport.value = rep
    selectedNoiseIds.value = new Set(rep.items.map((i) => i.id))
  } catch (err) {
    errBanner.value = formatError(err)
  } finally {
    busy.value = false
  }
}

function toggleNoiseItem(id: string) {
  const next = new Set(selectedNoiseIds.value)
  if (next.has(id)) next.delete(id)
  else next.add(id)
  selectedNoiseIds.value = next
}

async function cleanSelectedNoise() {
  if (selectedNoiseIds.value.size === 0) return
  if (!window.confirm(t('archive.cleanConfirm', { n: selectedNoiseIds.value.size }))) return
  busy.value = true
  errBanner.value = ''
  try {
    const res = await callBackend<HygieneCleanResult>(
      'CleanNoise',
      Array.from(selectedNoiseIds.value),
      includeRemote.value,
    )
    cleanFeedback.value = t('archive.cleanResult', {
      n: res.removedCount,
      size: formatBytes(res.freedBytes),
    })
    if (res.errors.length > 0) {
      errBanner.value = res.errors.join('；')
    }
    const fresh = await callBackend<HygieneReport>('ScanNoise', includeRemote.value)
    hygieneReport.value = fresh
    selectedNoiseIds.value = new Set(fresh.items.map((i) => i.id))
  } catch (err) {
    errBanner.value = formatError(err)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div class="flex h-full min-h-0 flex-col gap-3">
    <!-- Top Header & Segmented Switch -->
    <header class="flex shrink-0 flex-wrap items-center justify-between gap-3">
      <div>
        <h1 class="text-lg font-medium tracking-tight">{{ t('archive.title') }}</h1>
        <p class="mt-0.5 text-xs text-[var(--text-secondary)]">{{ t('archive.subtitle') }}</p>
      </div>

      <div class="flex flex-wrap items-center gap-2">
        <div class="deck-slot inline-flex p-0.5">
          <button
            type="button"
            class="rounded-[2px] px-3 py-1 text-xs font-medium transition-colors"
            :class="
              subTab === 'webdav'
                ? 'bg-[var(--bg-surface-1)] text-[var(--text-primary)] border border-[var(--border-hairline)]'
                : 'text-[var(--text-secondary)]'
            "
            @click="subTab = 'webdav'"
          >
            {{ t('archive.tabWebdav') }}
          </button>
          <button
            type="button"
            class="rounded-[2px] px-3 py-1 text-xs font-medium transition-colors"
            :class="
              subTab === 'hygiene'
                ? 'bg-[var(--bg-surface-1)] text-[var(--text-primary)] border border-[var(--border-hairline)]'
                : 'text-[var(--text-secondary)]'
            "
            @click="subTab = 'hygiene'"
          >
            {{ t('archive.tabHygiene') }}
          </button>
        </div>

        <template v-if="subTab === 'webdav'">
          <button
            type="button"
            class="deck-btn"
            :disabled="busy || isArchiveActive || downloadRunning"
            @click="runPlan"
          >
            <Search :size="14" :stroke-width="1.6" />
            {{ snapshot.phase === 'ready' ? t('archive.planBtn') : t('archive.replanBtn') }}
          </button>

          <button
            v-if="isArchiveActive"
            type="button"
            class="deck-btn deck-btn-danger"
            :disabled="busy"
            @click="cancelArchive"
          >
            <Square :size="14" :stroke-width="1.6" />
            {{ t('archive.cancelBtn') }}
          </button>
          <button
            v-else
            type="button"
            class="deck-btn deck-btn-primary"
            :disabled="busy || downloadRunning || !snapshot.canStart"
            @click="startArchive"
          >
            <Play :size="14" :stroke-width="1.6" />
            {{ t('archive.startBtn') }}
          </button>
        </template>
      </div>
    </header>

    <div
      v-if="errBanner || snapshot.error"
      class="deck-panel flex shrink-0 items-center gap-2 border-[var(--fault-red)] bg-[var(--fault-red-soft)] px-3.5 py-2 text-xs text-[var(--fault-red)]"
    >
      <AlertTriangle :size="15" :stroke-width="1.6" />
      <span class="flex-1">{{ errBanner || snapshot.error }}</span>
    </div>

    <!-- SUB-VIEW A: WEBDAV ARCHIVE -->
    <template v-if="subTab === 'webdav'">
      <!-- Standby Notice when WebDAV NAS is powered off -->
      <div
        v-if="snapshot.webdav.status === 'standby'"
        class="deck-panel flex shrink-0 items-center gap-2.5 border-[var(--standby-amber)] bg-[var(--standby-amber-soft)] px-3.5 py-2.5 text-xs"
      >
        <span class="led-dot led-standby" />
        <span>{{ t('archive.offlineStandbyBanner') }}</span>
      </div>

      <!-- Vertical Label + Textbox Path Rows (No Arrow) -->
      <section class="deck-panel shrink-0 space-y-2.5 p-3.5">
        <div class="flex flex-col gap-1.5 sm:flex-row sm:items-center sm:gap-3">
          <label class="w-36 shrink-0 text-xs font-medium text-[var(--text-secondary)]">
            {{ t('archive.localSource') }}
          </label>
          <input
            type="text"
            readonly
            :value="snapshot.sourceRoot || '—'"
            class="deck-input font-mono-num !text-xs"
          />
        </div>

        <div class="flex flex-col gap-1.5 sm:flex-row sm:items-center sm:gap-3">
          <label class="flex w-36 shrink-0 items-center gap-2 text-xs font-medium text-[var(--text-secondary)]">
            <span
              class="led-dot"
              :class="
                snapshot.webdav.online
                  ? 'led-ready'
                  : snapshot.webdav.status === 'error'
                    ? 'led-error'
                    : 'led-standby'
              "
            />
            <span>{{ t('archive.remoteTarget') }}</span>
          </label>
          <input
            type="text"
            readonly
            :value="snapshot.webdav.url ? `${snapshot.webdav.url}${snapshot.remoteRoot}` : '—'"
            class="deck-input font-mono-num !text-xs"
          />
        </div>
      </section>

      <!-- Progress & Counters -->
      <section class="deck-panel flex shrink-0 flex-wrap items-center justify-between gap-4 px-4 py-2.5">
        <div class="min-w-[220px] flex-1">
          <div class="mb-1 flex items-center justify-between text-xs">
            <span class="truncate text-[var(--text-secondary)]">
              {{ snapshot.recordMessage || t(`status.${snapshot.phase}`) }}
            </span>
            <span class="font-mono-num font-medium">
              {{ formatBytes(snapshot.uploadedBytes) }} / {{ formatBytes(snapshot.totalBytes) }} ({{ uploadPercent }}%)
            </span>
          </div>
          <div class="h-1.5 w-full overflow-hidden rounded-[2px] bg-[var(--bg-surface-2)]">
            <div
              class="h-full bg-[var(--signal-orange)] transition-all duration-150"
              :style="{ width: `${uploadPercent}%` }"
            />
          </div>
        </div>

        <div class="flex items-center gap-5 font-mono-num text-xs">
          <div>
            <span class="block text-[11px] text-[var(--text-muted)]">{{ t('archive.metricScanned') }}</span>
            <strong>{{ snapshot.files.length }}</strong>
          </div>
          <div>
            <span class="block text-[11px] text-[var(--text-muted)]">{{ t('archive.metricReady') }}</span>
            <strong>{{ counts.ready }}</strong>
          </div>
          <div>
            <span class="block text-[11px] text-[var(--text-muted)]">{{ t('archive.metricBlocked') }}</span>
            <strong :class="counts.invalid > 0 ? 'text-[var(--fault-red)]' : ''">{{ counts.invalid }}</strong>
          </div>
          <div>
            <span class="block text-[11px] text-[var(--text-muted)]">{{ t('archive.metricArchived') }}</span>
            <strong class="text-[var(--telemetry-green)]">{{ counts.deleted }}</strong>
          </div>
          <div>
            <span class="block text-[11px] text-[var(--text-muted)]">{{ t('archive.metricAuthors') }}</span>
            <strong>{{ snapshot.syncedAuthors }}</strong>
          </div>
        </div>
      </section>

      <!-- File List -->
      <section class="deck-panel flex min-h-[220px] flex-1 flex-col overflow-hidden">
        <div class="flex shrink-0 items-center justify-between border-b border-[var(--border-hairline)] px-3.5 py-2">
          <div class="flex items-center gap-2 text-xs font-medium">
            <HardDriveUpload :size="15" :stroke-width="1.6" />
            <span>{{ filteredArchiveFiles.length }} / {{ snapshot.files.length }}</span>
          </div>
          <input
            v-model="filterQuery"
            type="search"
            :placeholder="t('common.search')"
            class="deck-input !w-60 !py-1 !text-xs"
          />
        </div>

        <div class="grid shrink-0 grid-cols-[1fr_150px_90px_110px] gap-2 border-b border-[var(--border-hairline)] bg-[var(--bg-surface-2)] px-3.5 py-1.5 text-[11px] uppercase text-[var(--text-muted)]">
          <span>{{ t('archive.colFile') }}</span>
          <span>{{ t('archive.colMeta') }}</span>
          <span>{{ t('archive.colSize') }}</span>
          <span>{{ t('archive.colState') }}</span>
        </div>

        <div class="min-h-0 flex-1 divide-y divide-[var(--border-hairline)] overflow-y-auto">
          <div v-if="filteredArchiveFiles.length === 0" class="py-12 text-center text-xs text-[var(--text-muted)]">
            {{ t('archive.emptyPlan') }}
          </div>
          <div
            v-for="f in filteredArchiveFiles"
            :key="f.id"
            class="grid grid-cols-[1fr_150px_90px_110px] items-center gap-2 px-3.5 py-2 text-xs"
            :class="{ 'bg-[var(--signal-orange-soft)]': snapshot.currentFileId === f.id }"
          >
            <div class="min-w-0">
              <div class="truncate font-mono-num font-medium">{{ f.relativePath }}</div>
              <div class="truncate font-mono-num text-[11px] text-[var(--text-muted)]">
                {{ f.remotePath || f.message }}
              </div>
            </div>
            <div class="min-w-0 font-mono-num text-[11px]">
              <div>{{ f.videoDate || '—' }}</div>
              <div class="truncate text-[var(--text-muted)]">{{ f.videoId || '—' }}</div>
            </div>
            <span class="font-mono-num text-[11px]">{{ formatBytes(f.size) }}</span>
            <span class="font-mono-num text-[11px]">{{ t(`status.${f.status}`) }}</span>
          </div>
        </div>
      </section>

      <div class="shrink-0">
        <ConsoleDrawer :logs="snapshot.logs" />
      </div>
    </template>

    <!-- SUB-VIEW B: WORKSPACE HYGIENE / NOISE CLEANER -->
    <template v-else>
      <section class="deck-panel flex shrink-0 flex-wrap items-center justify-between gap-3 p-3.5">
        <label class="flex cursor-pointer items-center gap-2 text-xs">
          <input v-model="includeRemote" type="checkbox" />
          <span>{{ t('archive.includeRemoteCheck') }}</span>
        </label>

        <div class="flex items-center gap-2">
          <span
            v-if="hygieneReport?.gitIgnoreSynced"
            class="deck-slot inline-flex items-center gap-1 px-2 py-1 text-[11px] text-[var(--telemetry-green)]"
          >
            <ShieldCheck :size="13" :stroke-width="1.6" />
            {{ t('archive.gitIgnoreSynced') }}
          </span>

          <button type="button" class="deck-btn" :disabled="busy || downloadRunning || isArchiveActive" @click="scanNoise">
            <Sparkles :size="14" :stroke-width="1.6" />
            {{ t('archive.scanNoiseBtn') }}
          </button>

          <button
            type="button"
            class="deck-btn deck-btn-danger"
            :disabled="busy || selectedNoiseIds.size === 0"
            @click="cleanSelectedNoise"
          >
            <Trash2 :size="14" :stroke-width="1.6" />
            {{ t('archive.cleanSelectedBtn', { n: selectedNoiseIds.size }) }}
          </button>
        </div>
      </section>

      <div
        v-if="cleanFeedback"
        class="deck-panel shrink-0 border-[var(--telemetry-green)] bg-[var(--telemetry-green-soft)] px-3.5 py-2 text-xs text-[var(--telemetry-green)]"
      >
        {{ cleanFeedback }}
      </div>

      <section v-if="hygieneReport" class="deck-panel flex min-h-0 flex-1 flex-col overflow-hidden">
        <div class="flex shrink-0 flex-wrap items-center gap-1.5 border-b border-[var(--border-hairline)] px-3.5 py-2">
          <button
            v-for="cat in ['all', 'partial', 'orphan_meta', 'na_dir', 'empty_dir', 'remote_pending']"
            :key="cat"
            type="button"
            class="deck-btn !px-2.5 !py-0.5 !text-xs"
            :class="{ 'deck-btn-primary': categoryFilter === cat }"
            @click="categoryFilter = cat"
          >
            {{ cat === 'all' ? t('common.all') : t(`archive.cat_${cat}`) }}
          </button>
          <span class="ml-auto font-mono-num text-xs text-[var(--text-secondary)]">
            {{ hygieneReport.items.length }} · {{ formatBytes(hygieneReport.totalBytes) }}
          </span>
        </div>

        <div v-if="filteredNoiseItems.length === 0" class="py-14 text-center">
          <div class="text-sm font-medium">{{ t('archive.zeroNoiseTitle') }}</div>
          <div class="mt-1 text-xs text-[var(--text-muted)]">{{ t('archive.zeroNoiseDesc') }}</div>
        </div>

        <div v-else class="min-h-0 flex-1 divide-y divide-[var(--border-hairline)] overflow-y-auto">
          <label
            v-for="item in filteredNoiseItems"
            :key="item.id"
            class="grid cursor-pointer grid-cols-[26px_118px_68px_1fr_86px] items-center gap-2.5 px-3.5 py-2 text-xs hover:bg-[var(--bg-surface-hover)]"
          >
            <input
              type="checkbox"
              :checked="selectedNoiseIds.has(item.id)"
              @change="toggleNoiseItem(item.id)"
            />
            <span class="deck-slot px-1.5 py-0.5 text-center text-[11px]">
              {{ t(`archive.cat_${item.category}`) }}
            </span>
            <span class="font-mono-num text-[10px] uppercase text-[var(--text-muted)]">
              {{ item.location }}
            </span>
            <div class="min-w-0">
              <div class="truncate font-mono-num font-medium">{{ item.relPath }}</div>
              <div class="truncate text-[11px] text-[var(--text-secondary)]">{{ item.reason }}</div>
            </div>
            <span class="text-right font-mono-num text-[11px]">{{ formatBytes(item.size) }}</span>
          </label>
        </div>
      </section>
    </template>
  </div>
</template>
