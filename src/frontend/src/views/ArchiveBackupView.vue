<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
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
  GitBranch,
  RefreshCw,
  UploadCloud,
  FileCode2,
  X,
} from 'lucide-vue-next'
import MainCard from '../components/MainCard.vue'
import { callBackend, formatError } from '../api/client'
import type {
  ArchiveSnapshot,
  GitFileDetail,
  GitStatusSnapshot,
  GitSyncResult,
  HygieneCleanResult,
  HygieneReport,
} from '../types'

const props = defineProps<{
  snapshot: ArchiveSnapshot
  downloadRunning: boolean
}>()

const emit = defineEmits<{
  (e: 'update:snapshot', next: ArchiveSnapshot): void
  (e: 'notify', ok: boolean, text: string): void
}>()

const { t } = useI18n()

const busy = ref(false)
const filterQuery = ref('')
const confirmArchive = ref(false)

// Hygiene state
const includeRemote = ref(true)
const hygieneReport = ref<HygieneReport | null>(null)
const selectedNoiseIds = ref<Set<string>>(new Set())
const categoryFilter = ref<string>('all')
const confirmClean = ref(false)

// Git state
const gitStatus = ref<GitStatusSnapshot | null>(null)
const customCommitMsg = ref('')
const fileModalOpen = ref(false)
const selectedFilePath = ref('')
const fileDetail = ref<GitFileDetail | null>(null)
const detailLoading = ref(false)
const detailTab = ref<'diff' | 'content'>('diff')

function handleEsc(ev: KeyboardEvent) {
  if (ev.key === 'Escape' && fileModalOpen.value) {
    fileModalOpen.value = false
  }
}

onMounted(() => {
  void refreshGit()
  window.addEventListener('keydown', handleEsc)
})

onUnmounted(() => {
  window.removeEventListener('keydown', handleEsc)
})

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

const allNoiseSelected = computed(
  () =>
    filteredNoiseItems.value.length > 0 &&
    filteredNoiseItems.value.every((i) => selectedNoiseIds.value.has(i.id)),
)

function formatBytes(bytes: number): string {
  if (bytes <= 0) return '0 B'
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 ** 2) return `${(bytes / 1024).toFixed(1)} KiB`
  if (bytes < 1024 ** 3) return `${(bytes / 1024 ** 2).toFixed(1)} MiB`
  return `${(bytes / 1024 ** 3).toFixed(2)} GiB`
}

function statusChipStyle(status: string): Record<string, string> {
  if (['ready', 'deleted', 'succeeded', 'online'].includes(status)) {
    return { backgroundColor: 'var(--status-ok-soft)', color: 'var(--status-ok)', borderColor: 'transparent' }
  }
  if (['uploading', 'verifying', 'inspecting', 'syncing_records', 'running'].includes(status)) {
    return { backgroundColor: 'var(--primary-soft)', color: 'var(--primary)', borderColor: 'transparent' }
  }
  if (['invalid', 'failed', 'error'].includes(status)) {
    return { backgroundColor: 'var(--status-err-soft)', color: 'var(--status-err)', borderColor: 'transparent' }
  }
  if (['standby', 'cancelled', 'cancelling'].includes(status)) {
    return { backgroundColor: 'var(--status-warn-soft)', color: 'var(--status-warn)', borderColor: 'transparent' }
  }
  return { backgroundColor: 'var(--bg-surface-3)', color: 'var(--text-secondary)', borderColor: 'transparent' }
}

async function runPlan() {
  busy.value = true
  try {
    const res = await callBackend<ArchiveSnapshot>('PlanArchive')
    emit('update:snapshot', res)
  } catch (err) {
    emit('notify', false, formatError(err))
  } finally {
    busy.value = false
  }
}

async function startArchive() {
  if (!confirmArchive.value && counts.value.ready > 0) {
    confirmArchive.value = true
    window.setTimeout(() => {
      confirmArchive.value = false
    }, 4500)
    return
  }
  confirmArchive.value = false
  busy.value = true
  try {
    const res = await callBackend<ArchiveSnapshot>('StartArchive')
    emit('update:snapshot', res)
  } catch (err) {
    emit('notify', false, formatError(err))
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
    emit('notify', false, formatError(err))
  } finally {
    busy.value = false
  }
}

async function scanNoise() {
  busy.value = true
  try {
    const rep = await callBackend<HygieneReport>('ScanNoise', includeRemote.value)
    hygieneReport.value = rep
    selectedNoiseIds.value = new Set(rep.items.map((i) => i.id))
  } catch (err) {
    emit('notify', false, formatError(err))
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

function toggleSelectAllNoise() {
  const next = new Set(selectedNoiseIds.value)
  if (allNoiseSelected.value) {
    filteredNoiseItems.value.forEach((i) => next.delete(i.id))
  } else {
    filteredNoiseItems.value.forEach((i) => next.add(i.id))
  }
  selectedNoiseIds.value = next
}

async function cleanSelectedNoise() {
  if (selectedNoiseIds.value.size === 0) return
  if (!confirmClean.value) {
    confirmClean.value = true
    window.setTimeout(() => {
      confirmClean.value = false
    }, 4500)
    return
  }
  confirmClean.value = false
  busy.value = true
  try {
    const res = await callBackend<HygieneCleanResult>(
      'CleanNoise',
      Array.from(selectedNoiseIds.value),
      includeRemote.value,
    )
    emit(
      'notify',
      res.errors.length === 0,
      t('archive.cleanResult', { n: res.removedCount, size: formatBytes(res.freedBytes) }),
    )
    const fresh = await callBackend<HygieneReport>('ScanNoise', includeRemote.value)
    hygieneReport.value = fresh
    selectedNoiseIds.value = new Set(fresh.items.map((i) => i.id))
  } catch (err) {
    emit('notify', false, formatError(err))
  } finally {
    busy.value = false
  }
}

async function refreshGit() {
  try {
    gitStatus.value = await callBackend<GitStatusSnapshot>('GetGitStatus')
  } catch (err) {
    emit('notify', false, formatError(err))
  }
}

async function openFileDetailsModal(initialPath?: string) {
  await refreshGit()
  fileModalOpen.value = true
  const target = initialPath || gitStatus.value?.changedFiles[0]?.path
  if (target) {
    await loadFileDetail(target)
  } else {
    selectedFilePath.value = ''
    fileDetail.value = null
  }
}

async function loadFileDetail(relPath: string) {
  selectedFilePath.value = relPath
  detailLoading.value = true
  try {
    const det = await callBackend<GitFileDetail>('GetGitFileDetail', relPath)
    fileDetail.value = det
    detailTab.value = !det.diff && det.content ? 'content' : 'diff'
  } catch (err) {
    emit('notify', false, formatError(err))
  } finally {
    detailLoading.value = false
  }
}

async function testGitAuth() {
  busy.value = true
  try {
    const msg = await callBackend<string>('TestGitConnection')
    emit('notify', true, msg)
  } catch (err) {
    emit('notify', false, formatError(err))
  } finally {
    busy.value = false
  }
}

async function syncGitNow() {
  busy.value = true
  try {
    const res = await callBackend<GitSyncResult>('SyncGitNow', customCommitMsg.value)
    emit('notify', true, res.summary)
    customCommitMsg.value = ''
    await refreshGit()
  } catch (err) {
    emit('notify', false, formatError(err))
  } finally {
    busy.value = false
  }
}

const noiseCategories = ['all', 'partial', 'orphan_meta', 'na_dir', 'empty_dir', 'remote_pending'] as const
</script>

<template>
  <div class="flex flex-col gap-5">
    <!-- Top Status KPI Strip -->
    <div class="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-4 items-stretch">
      <div class="panel flex flex-col justify-between p-5">
        <div class="flex items-center justify-between">
          <span class="text-sm font-medium" style="color: var(--text-muted)">{{ t('archive.kpiWebdav') }}</span>
          <HardDriveUpload class="h-4 w-4" style="color: var(--primary)" />
        </div>
        <div class="mt-3 flex items-center gap-2">
          <span class="chip font-semibold" :style="statusChipStyle(snapshot.webdav.status)">
            {{ t(`status.${snapshot.webdav.status}`) }}
          </span>
        </div>
        <div class="font-mono-num mt-2 truncate text-xs" style="color: var(--text-muted)">
          {{ snapshot.remoteRoot || '—' }}
        </div>
      </div>

      <div class="panel flex flex-col justify-between p-5">
        <div class="flex items-center justify-between">
          <span class="text-sm font-medium" style="color: var(--text-muted)">{{ t('archive.metricReady') }}</span>
          <Search class="h-4 w-4" style="color: var(--status-ok)" />
        </div>
        <div class="font-mono-num mt-3 text-2xl font-bold" style="color: var(--text-heading)">
          {{ counts.ready }}
        </div>
        <div class="font-mono-num mt-2 text-xs" style="color: var(--text-muted)">
          {{ t('archive.metricScanned') }}: {{ snapshot.files.length }} · {{ t('archive.metricBlocked') }}: {{ counts.invalid }}
        </div>
      </div>

      <div class="panel flex flex-col justify-between p-5">
        <div class="flex items-center justify-between">
          <span class="text-sm font-medium" style="color: var(--text-muted)">{{ t('archive.metricArchived') }}</span>
          <ShieldCheck class="h-4 w-4" style="color: var(--accent)" />
        </div>
        <div class="font-mono-num mt-3 text-2xl font-bold" style="color: var(--text-heading)">
          {{ counts.deleted }}
        </div>
        <div class="font-mono-num mt-2 text-xs" style="color: var(--text-muted)">
          {{ t('archive.metricAuthors') }}: {{ snapshot.syncedAuthors }}
        </div>
      </div>

      <div class="panel flex flex-col justify-between p-5">
        <div class="flex items-center justify-between">
          <span class="text-sm font-medium" style="color: var(--text-muted)">{{ t('archive.kpiGit') }}</span>
          <GitBranch class="h-4 w-4" style="color: var(--primary)" />
        </div>
        <div class="mt-3 flex items-center gap-2">
          <span class="font-mono-num text-lg font-bold" style="color: var(--text-heading)">
            {{ gitStatus?.branch || '—' }}
          </span>
          <span v-if="gitStatus" class="chip font-mono-num !text-[11px]">
            ↑{{ gitStatus.ahead }} ↓{{ gitStatus.behind }}
          </span>
        </div>
        <div class="mt-2 truncate text-xs" style="color: var(--text-muted)">
          {{
            !gitStatus
              ? '—'
              : gitStatus.changedFiles.length === 0
                ? t('automation.workspaceClean')
                : t('automation.pendingFiles', { n: gitStatus.changedFiles.length })
          }}
        </div>
      </div>
    </div>

    <!-- Section 1: WebDAV Cold Backup -->
    <MainCard :title="t('archive.tabWebdav')" no-padding>
      <template #secondary>
        <div class="relative w-48 sm:w-60">
          <Search
            class="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2"
            style="color: var(--text-muted)"
          />
          <input
            v-model="filterQuery"
            type="search"
            :placeholder="t('common.search')"
            class="input-base h-[38px] pl-9 !text-xs"
          />
        </div>
        <button
          type="button"
          class="btn btn-outlined h-[38px]"
          :disabled="busy || isArchiveActive || downloadRunning"
          @click="runPlan"
        >
          <Search class="h-4 w-4" />
          <span>{{ snapshot.phase === 'ready' ? t('archive.planBtn') : t('archive.replanBtn') }}</span>
        </button>
        <button
          v-if="isArchiveActive"
          type="button"
          class="btn btn-danger h-[38px]"
          :disabled="busy"
          @click="cancelArchive"
        >
          <Square class="h-4 w-4" />
          <span>{{ t('common.stop') }}</span>
        </button>
        <button
          v-else
          type="button"
          class="btn btn-primary h-[38px]"
          :disabled="busy || downloadRunning || !snapshot.canStart"
          @click="startArchive"
        >
          <Play class="h-4 w-4" />
          <span>{{ confirmArchive ? t('common.confirm') : t('archive.startBtn') }}</span>
        </button>
      </template>

      <div
        v-if="snapshot.error || snapshot.totalBytes > 0 || isArchiveActive"
        class="space-y-3 px-5 py-3.5 md:px-6"
        style="border-bottom: 1px solid var(--border-hairline); background-color: var(--bg-surface-2)"
      >
        <div
          v-if="snapshot.error"
          class="flex items-center gap-2 rounded-lg px-3 py-2 text-xs"
          style="background-color: var(--status-err-soft); color: var(--status-err)"
        >
          <AlertTriangle class="h-4 w-4 shrink-0" />
          <span>{{ snapshot.error }}</span>
        </div>

        <div v-if="snapshot.totalBytes > 0 || isArchiveActive" class="space-y-1.5">
          <div class="flex items-center justify-between text-xs" style="color: var(--text-secondary)">
            <span class="truncate">{{ snapshot.recordMessage || t(`status.${snapshot.phase}`) }}</span>
            <span class="font-mono-num shrink-0 font-semibold" style="color: var(--primary)">
              {{ formatBytes(snapshot.uploadedBytes) }} / {{ formatBytes(snapshot.totalBytes) }} ({{ uploadPercent }}%)
            </span>
          </div>
          <div class="h-2 w-full overflow-hidden rounded-full" style="background-color: var(--bg-surface-3)">
            <div
              class="h-full rounded-full transition-all duration-200"
              :style="{
                width: `${uploadPercent}%`,
                background: 'linear-gradient(90deg, var(--primary), var(--accent))',
              }"
            />
          </div>
        </div>
      </div>

      <div
        v-if="filteredArchiveFiles.length === 0"
        class="py-12 text-center text-sm"
        style="color: var(--text-muted)"
      >
        {{ t('archive.emptyPlan') }}
      </div>
      <div v-else class="max-h-[320px] overflow-auto">
        <table class="w-full border-collapse text-left text-xs">
          <thead
            class="sticky top-0 text-[11px] font-semibold uppercase tracking-wide"
            style="
              background-color: var(--bg-surface-2);
              color: var(--text-muted);
              border-bottom: 1px solid var(--border-hairline);
            "
          >
            <tr>
              <th class="px-5 py-2.5">{{ t('archive.colFile') }}</th>
              <th class="px-4 py-2.5">{{ t('archive.colMeta') }}</th>
              <th class="px-4 py-2.5 text-right">{{ t('archive.colSize') }}</th>
              <th class="px-5 py-2.5 text-right">{{ t('archive.colState') }}</th>
            </tr>
          </thead>
          <tbody class="divide-y" style="border-color: var(--border-hairline)">
            <tr
              v-for="f in filteredArchiveFiles"
              :key="f.id"
              :style="snapshot.currentFileId === f.id ? { backgroundColor: 'var(--primary-soft)' } : {}"
            >
              <td class="px-5 py-2.5">
                <div class="font-mono-num truncate font-medium" style="color: var(--text-heading)">
                  {{ f.relativePath }}
                </div>
                <div class="font-mono-num truncate" style="color: var(--text-muted)">
                  {{ f.remotePath || f.message }}
                </div>
              </td>
              <td class="font-mono-num whitespace-nowrap px-4 py-2.5" style="color: var(--text-secondary)">
                <div>{{ f.videoDate || '—' }}</div>
                <div style="color: var(--text-muted)">{{ f.videoId || '—' }}</div>
              </td>
              <td class="font-mono-num whitespace-nowrap px-4 py-2.5 text-right">
                {{ formatBytes(f.size) }}
              </td>
              <td class="whitespace-nowrap px-5 py-2.5 text-right">
                <span class="chip !px-2 !py-0.5 !text-[11px] font-semibold" :style="statusChipStyle(f.status)">
                  {{ t(`status.${f.status}`) }}
                </span>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </MainCard>

    <!-- Bottom 50/50 Split: Noise Hygiene | Git Sync -->
    <div class="grid grid-cols-1 gap-5 xl:grid-cols-2 items-stretch">
      <!-- Section 2: Noise Hygiene -->
      <MainCard :title="t('archive.tabHygiene')">
        <template #secondary>
          <button
            type="button"
            class="btn btn-outlined h-[38px] !px-3 !text-xs"
            :disabled="busy || downloadRunning || isArchiveActive"
            @click="scanNoise"
          >
            <Sparkles class="h-3.5 w-3.5" />
            <span>{{ t('archive.scanNoiseBtn') }}</span>
          </button>
          <button
            type="button"
            class="btn btn-danger h-[38px] !px-3 !text-xs"
            :disabled="busy || selectedNoiseIds.size === 0"
            @click="cleanSelectedNoise"
          >
            <Trash2 class="h-3.5 w-3.5" />
            <span>
              {{ confirmClean ? t('common.confirm') : t('archive.cleanSelectedBtn', { n: selectedNoiseIds.size }) }}
            </span>
          </button>
        </template>

        <div class="flex flex-col gap-3">
          <label class="panel-sub flex h-12 cursor-pointer items-center justify-between px-4 text-sm">
            <span style="color: var(--text-primary)">{{ t('archive.includeRemoteCheck') }}</span>
            <input v-model="includeRemote" type="checkbox" class="h-4 w-4 accent-[var(--accent)]" />
          </label>

          <div v-if="hygieneReport" class="flex flex-wrap items-center gap-1.5">
            <button
              v-for="cat in noiseCategories"
              :key="cat"
              type="button"
              class="btn !min-h-[30px] !px-2.5 !py-0.5 !text-xs"
              :class="categoryFilter === cat ? 'btn-secondary' : 'btn-outlined'"
              @click="categoryFilter = cat"
            >
              {{ cat === 'all' ? t('common.all') : t(`archive.cat_${cat}`) }}
            </button>
            <button
              v-if="filteredNoiseItems.length > 0"
              type="button"
              class="btn btn-outlined ml-auto !min-h-[30px] !px-2.5 !py-0.5 !text-xs"
              @click="toggleSelectAllNoise"
            >
              {{ allNoiseSelected ? t('common.deselectAll') : t('common.selectAll') }}
            </button>
          </div>

          <div
            v-if="hygieneReport && filteredNoiseItems.length === 0"
            class="panel-sub py-10 text-center text-sm"
            style="color: var(--status-ok)"
          >
            {{ t('archive.zeroNoiseTitle') }}
          </div>

          <div
            v-else-if="hygieneReport"
            class="panel-sub max-h-[280px] divide-y overflow-y-auto"
            style="border-color: var(--border-hairline)"
          >
            <label
              v-for="item in filteredNoiseItems"
              :key="item.id"
              class="flex cursor-pointer items-center gap-3 px-3.5 py-2.5 text-xs hover:bg-[var(--bg-surface-3)]"
              style="border-color: var(--border-hairline)"
            >
              <input
                type="checkbox"
                class="h-4 w-4 shrink-0 accent-[var(--accent)]"
                :checked="selectedNoiseIds.has(item.id)"
                @change="toggleNoiseItem(item.id)"
              />
              <span class="chip shrink-0 !px-2 !py-0.5 !text-[10px]">
                {{ t(`archive.cat_${item.category}`) }}
              </span>
              <div class="min-w-0 flex-1">
                <div class="font-mono-num truncate font-medium" style="color: var(--text-heading)">
                  {{ item.relPath }}
                </div>
                <div class="truncate" style="color: var(--text-muted)">{{ item.reason }}</div>
              </div>
              <span class="font-mono-num shrink-0" style="color: var(--text-secondary)">
                {{ formatBytes(item.size) }}
              </span>
            </label>
          </div>

          <div v-else class="panel-sub py-10 text-center text-sm" style="color: var(--text-muted)">
            {{ t('archive.scanPrompt') }}
          </div>
        </div>
      </MainCard>

      <!-- Section 3: Git Sync -->
      <MainCard :title="t('automation.gitCardTitle')">
        <template #secondary>
          <button type="button" class="btn btn-outlined h-[38px] !px-2.5" @click="refreshGit">
            <RefreshCw class="h-4 w-4" />
          </button>
          <button type="button" class="btn btn-outlined h-[38px] !px-3 !text-xs" :disabled="busy" @click="testGitAuth">
            <ShieldCheck class="h-3.5 w-3.5" />
            <span>{{ t('automation.testAuthBtn') }}</span>
          </button>
          <button
            type="button"
            class="btn btn-primary h-[38px] !px-3 !text-xs"
            :disabled="busy || Boolean(gitStatus && !gitStatus.available)"
            @click="syncGitNow"
          >
            <UploadCloud class="h-3.5 w-3.5" />
            <span>{{ t('automation.syncNowBtn') }}</span>
          </button>
        </template>

        <div v-if="!gitStatus" class="py-10 text-center text-sm" style="color: var(--text-muted)">
          {{ t('common.loading') }}
        </div>

        <div
          v-else-if="gitStatus.error"
          class="rounded-lg p-3 text-xs"
          style="background-color: var(--status-warn-soft); color: var(--status-warn)"
        >
          {{ gitStatus.error }}
        </div>

        <div v-else class="flex flex-col gap-3">
          <div class="flex min-h-[42px] items-center gap-2.5">
            <input
              v-model="customCommitMsg"
              type="text"
              :placeholder="t('automation.commitMsgPlaceholder', { preview: gitStatus.previewMessage })"
              class="input-base h-[38px] min-w-0 flex-1 !text-xs"
            />
            <button
              type="button"
              class="btn btn-outlined h-[38px] shrink-0 !px-3 !text-xs"
              @click="openFileDetailsModal()"
            >
              <FileCode2 class="h-3.5 w-3.5" />
              <span>{{ t('automation.viewFilesBtn') }}</span>
              <span class="chip font-mono-num !px-1.5 !py-0 !text-[10px]">
                {{ gitStatus.changedFiles.length }}
              </span>
            </button>
          </div>

          <div
            v-if="gitStatus.oversizedFiles.length > 0"
            class="rounded-lg px-3 py-2 text-xs"
            style="background-color: var(--status-err-soft); color: var(--status-err)"
          >
            {{ t('automation.oversizedWarning', { n: gitStatus.oversizedFiles.length }) }}
          </div>

          <div v-if="gitStatus.changedFiles.length > 0" class="panel-sub max-h-[160px] divide-y overflow-y-auto" style="border-color: var(--border-hairline)">
            <button
              v-for="cf in gitStatus.changedFiles"
              :key="cf.path"
              type="button"
              class="flex w-full items-center gap-2.5 px-3.5 py-2 text-left text-xs transition-colors hover:bg-[var(--bg-surface-3)]"
              @click="openFileDetailsModal(cf.path)"
            >
              <span class="code-chip !px-1.5 !py-0 !text-[10px] uppercase">{{ cf.status }}</span>
              <span class="font-mono-num flex-1 truncate" style="color: var(--text-heading)">{{ cf.path }}</span>
              <span class="font-mono-num shrink-0" style="color: var(--text-muted)">{{ formatBytes(cf.size) }}</span>
            </button>
          </div>
          <div v-else class="panel-sub px-4 py-3 text-center text-xs" style="color: var(--status-ok)">
            {{ t('automation.workspaceClean') }}
          </div>

          <div v-if="gitStatus.recentCommits.length > 0" class="space-y-1.5 pt-1">
            <div class="text-xs font-semibold uppercase tracking-wide" style="color: var(--text-muted)">
              {{ t('automation.recentCommits') }}
            </div>
            <div class="space-y-1 font-mono-num text-xs">
              <div
                v-for="cm in gitStatus.recentCommits.slice(0, 5)"
                :key="cm.hash"
                class="flex items-center gap-2"
              >
                <span class="code-chip !px-1.5 !py-0 !text-[11px]">{{ cm.hash }}</span>
                <span class="shrink-0" style="color: var(--text-muted)">{{ cm.date }}</span>
                <span class="truncate" style="color: var(--text-primary)">{{ cm.subject }}</span>
              </div>
            </div>
          </div>
        </div>
      </MainCard>
    </div>

    <!-- Git Diff / File Content Modal -->
    <div
      v-if="fileModalOpen"
      class="fixed inset-0 z-50 flex items-center justify-center bg-black/55 p-4 backdrop-blur-[1px]"
      @click.self="fileModalOpen = false"
    >
      <div class="panel flex h-[80vh] w-full max-w-5xl flex-col overflow-hidden">
        <header
          class="flex min-h-[64px] shrink-0 items-center justify-between px-5 py-3"
          style="border-bottom: 1px solid var(--border-hairline)"
        >
          <div class="flex items-center gap-2.5">
            <FileCode2 class="h-5 w-5" style="color: var(--primary)" />
            <h3 class="text-base font-semibold" style="color: var(--text-heading)">
              {{ t('automation.fileModalTitle') }}
            </h3>
            <span v-if="gitStatus" class="chip font-mono-num">{{ gitStatus.changedFiles.length }}</span>
          </div>
          <button type="button" class="btn !min-h-[34px] !px-2.5" @click="fileModalOpen = false">
            <X class="h-4 w-4" />
          </button>
        </header>

        <div
          v-if="!gitStatus || gitStatus.changedFiles.length === 0"
          class="flex flex-1 items-center justify-center text-sm"
          style="color: var(--status-ok)"
        >
          {{ t('automation.workspaceClean') }}
        </div>

        <div v-else class="grid min-h-0 flex-1 grid-cols-1 md:grid-cols-12">
          <div
            class="min-h-0 overflow-y-auto p-3 md:col-span-4"
            style="border-right: 1px solid var(--border-hairline)"
          >
            <button
              v-for="cf in gitStatus.changedFiles"
              :key="cf.path"
              type="button"
              class="flex w-full items-center gap-2 rounded-lg px-3 py-2 text-left font-mono-num text-xs transition-colors"
              :style="
                selectedFilePath === cf.path
                  ? { backgroundColor: 'var(--accent-soft)', color: 'var(--accent-text)', fontWeight: '600' }
                  : { color: 'var(--text-primary)' }
              "
              @click="loadFileDetail(cf.path)"
            >
              <span class="w-6 shrink-0 uppercase" style="color: var(--primary)">{{ cf.status }}</span>
              <span class="flex-1 truncate" :title="cf.path">{{ cf.path }}</span>
              <span class="shrink-0 text-[10px]" style="color: var(--text-muted)">{{ formatBytes(cf.size) }}</span>
            </button>
          </div>

          <div class="flex min-h-0 flex-col overflow-hidden md:col-span-8">
            <div
              class="flex shrink-0 items-center justify-between gap-2 px-4 py-2.5"
              style="
                background-color: var(--bg-surface-2);
                border-bottom: 1px solid var(--border-hairline);
              "
            >
              <span class="font-mono-num truncate text-xs" style="color: var(--text-secondary)">
                {{ selectedFilePath }}
              </span>
              <div class="flex shrink-0 gap-1.5">
                <button
                  type="button"
                  class="btn !min-h-[30px] !px-2.5 !py-0.5 !text-xs"
                  :class="detailTab === 'diff' ? 'btn-primary' : 'btn-outlined'"
                  @click="detailTab = 'diff'"
                >
                  {{ t('automation.tabDiff') }}
                </button>
                <button
                  type="button"
                  class="btn !min-h-[30px] !px-2.5 !py-0.5 !text-xs"
                  :class="detailTab === 'content' ? 'btn-primary' : 'btn-outlined'"
                  @click="detailTab = 'content'"
                >
                  {{ t('automation.tabContent') }}
                </button>
              </div>
            </div>

            <div class="font-mono-num min-h-0 flex-1 overflow-auto p-4 text-xs leading-relaxed">
              <div v-if="detailLoading" class="py-10 text-center" style="color: var(--text-muted)">
                {{ t('common.loading') }}
              </div>
              <template v-else-if="fileDetail">
                <div v-if="fileDetail.status.includes('D') && !fileDetail.diff" class="py-10 text-center" style="color: var(--text-muted)">
                  {{ t('automation.deletedFileNotice') }}
                </div>
                <div v-else-if="fileDetail.isBinary" class="py-10 text-center" style="color: var(--text-muted)">
                  {{ t('automation.binaryFileNotice') }}
                </div>
                <template v-else-if="detailTab === 'diff'">
                  <pre v-if="fileDetail.diff" class="whitespace-pre-wrap break-all">{{ fileDetail.diff }}</pre>
                  <div v-else class="py-10 text-center" style="color: var(--text-muted)">
                    {{ t('automation.noDiffContent') }}
                  </div>
                </template>
                <template v-else>
                  <div v-if="fileDetail.truncated" class="mb-2 text-xs" style="color: var(--status-warn)">
                    {{ t('automation.truncatedNotice') }}
                  </div>
                  <pre class="whitespace-pre-wrap break-all">{{ fileDetail.content }}</pre>
                </template>
              </template>
            </div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
