<script setup lang="ts">
import { onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  Clock,
  Play,
  Square,
  Save,
  GitBranch,
  RefreshCw,
  ShieldCheck,
  UploadCloud,
  AlertTriangle,
  FileCode2,
  ListChecks,
  SlidersHorizontal,
  X,
} from 'lucide-vue-next'
import { callBackend, formatError } from '../api/client'
import type {
  AutomationSnapshot,
  BaseConfig,
  GitFileDetail,
  GitStatusSnapshot,
  GitSyncResult,
  ScheduleConfig,
} from '../types'

const props = defineProps<{
  automation: AutomationSnapshot
  baseConfig: BaseConfig
}>()

const emit = defineEmits<{
  (e: 'update:automation', next: AutomationSnapshot): void
  (e: 'saveBaseConfig', next: BaseConfig): Promise<void>
  (e: 'openGitSettings'): void
}>()

const { t, tm } = useI18n()
const busy = ref(false)
const feedback = ref('')
const errMsg = ref('')

const schedDraft = reactive<ScheduleConfig>({
  enabled: false,
  mode: 'daily',
  daily_time: '03:00',
  week_days: [0],
  cron_expr: '0 3 * * *',
  steps: {
    update_ytdlp: false,
    download: true,
    clean_noise: true,
    archive_webdav: true,
    git_sync: true,
  },
})

watch(
  () => props.baseConfig.schedule,
  (s) => {
    schedDraft.enabled = s.enabled
    schedDraft.mode = s.mode
    schedDraft.daily_time = s.daily_time
    schedDraft.week_days = [...s.week_days]
    schedDraft.cron_expr = s.cron_expr
    schedDraft.steps = { ...s.steps }
  },
  { immediate: true, deep: true },
)

const gitStatus = ref<GitStatusSnapshot | null>(null)
const customCommitMsg = ref('')

// File Detail Modal state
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

async function refreshGit() {
  try {
    gitStatus.value = await callBackend<GitStatusSnapshot>('GetGitStatus')
  } catch (err) {
    errMsg.value = formatError(err)
  }
}

async function openFileDetailsModal() {
  await refreshGit()
  fileModalOpen.value = true
  const first = gitStatus.value?.changedFiles[0]
  if (first) {
    await loadFileDetail(first.path)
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
    if (!det.diff && det.content) {
      detailTab.value = 'content'
    } else {
      detailTab.value = 'diff'
    }
  } catch (err) {
    errMsg.value = formatError(err)
  } finally {
    detailLoading.value = false
  }
}

function toggleWeekDay(day: number) {
  const idx = schedDraft.week_days.indexOf(day)
  if (idx >= 0) {
    if (schedDraft.week_days.length > 1) schedDraft.week_days.splice(idx, 1)
  } else {
    schedDraft.week_days.push(day)
  }
}

async function saveSchedule() {
  busy.value = true
  errMsg.value = ''
  feedback.value = ''
  try {
    const nextCfg: BaseConfig = {
      ...props.baseConfig,
      schedule: {
        ...schedDraft,
        week_days: [...schedDraft.week_days],
        steps: { ...schedDraft.steps },
      },
    }
    await emit('saveBaseConfig', nextCfg)
    const snap = await callBackend<AutomationSnapshot>('GetAutomationSnapshot')
    emit('update:automation', snap)
    feedback.value = t('settings.savedNotice')
  } catch (err) {
    errMsg.value = formatError(err)
  } finally {
    busy.value = false
  }
}

async function triggerPipeline() {
  busy.value = true
  errMsg.value = ''
  try {
    const snap = await callBackend<AutomationSnapshot>('TriggerPipelineNow')
    emit('update:automation', snap)
  } catch (err) {
    errMsg.value = formatError(err)
  } finally {
    busy.value = false
  }
}

async function cancelPipeline() {
  const snap = await callBackend<AutomationSnapshot>('CancelPipeline')
  emit('update:automation', snap)
}

async function testGitAuth() {
  busy.value = true
  errMsg.value = ''
  feedback.value = ''
  try {
    feedback.value = await callBackend<string>('TestGitConnection')
  } catch (err) {
    errMsg.value = formatError(err)
  } finally {
    busy.value = false
  }
}

async function syncGitNow() {
  busy.value = true
  errMsg.value = ''
  feedback.value = ''
  try {
    const res = await callBackend<GitSyncResult>('SyncGitNow', customCommitMsg.value)
    feedback.value = res.summary
    customCommitMsg.value = ''
    await refreshGit()
  } catch (err) {
    errMsg.value = formatError(err)
  } finally {
    busy.value = false
  }
}

function formatBytes(bytes: number): string {
  if (bytes <= 0) return '0 B'
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 ** 2) return `${(bytes / 1024).toFixed(1)} KiB`
  return `${(bytes / 1024 ** 2).toFixed(2)} MiB`
}

const stepKeys = ['update_ytdlp', 'download', 'clean_noise', 'archive_webdav', 'git_sync'] as const
</script>

<template>
  <div class="flex h-full min-h-0 flex-col gap-3">
    <!-- Pinned Page Header -->
    <header class="flex shrink-0 flex-wrap items-center justify-between gap-3">
      <div>
        <h1 class="text-lg font-medium tracking-tight">{{ t('automation.title') }}</h1>
        <p class="mt-0.5 text-xs text-[var(--text-secondary)]">{{ t('automation.subtitle') }}</p>
      </div>

      <div class="flex items-center gap-2">
        <button type="button" class="deck-btn" :disabled="busy" @click="saveSchedule">
          <Save :size="14" :stroke-width="1.6" />
          {{ t('automation.saveScheduleBtn') }}
        </button>

        <button
          v-if="automation.running"
          type="button"
          class="deck-btn deck-btn-danger"
          @click="cancelPipeline"
        >
          <Square :size="14" :stroke-width="1.6" />
          {{ t('automation.stopPipelineBtn') }}
        </button>
        <button
          v-else
          type="button"
          class="deck-btn deck-btn-primary"
          :disabled="busy"
          @click="triggerPipeline"
        >
          <Play :size="14" :stroke-width="1.6" />
          {{ t('automation.triggerNowBtn') }}
        </button>
      </div>
    </header>

    <div
      v-if="errMsg"
      class="deck-panel flex shrink-0 items-center gap-2 border-[var(--fault-red)] bg-[var(--fault-red-soft)] px-3.5 py-2 text-xs text-[var(--fault-red)]"
    >
      <AlertTriangle :size="15" :stroke-width="1.6" />
      <span>{{ errMsg }}</span>
    </div>

    <div
      v-if="feedback"
      class="deck-panel shrink-0 border-[var(--telemetry-green)] bg-[var(--telemetry-green-soft)] px-3.5 py-2 text-xs text-[var(--telemetry-green)]"
    >
      {{ feedback }}
    </div>

    <!-- Vertically Adapted Scrollable Body (Fills 100% Remaining Viewport Height) -->
    <div class="flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto pr-1">
      <!-- Area 1: Cron Schedule Card (Vertical Mode -> Trigger Time Layout) -->
      <section class="deck-panel shrink-0 space-y-3.5 p-4">
        <div class="flex flex-wrap items-center justify-between gap-3 border-b border-[var(--border-hairline)] pb-2.5">
          <div class="flex items-center gap-2.5">
            <Clock :size="16" :stroke-width="1.6" />
            <h2 class="text-sm font-medium">{{ t('automation.scheduleCardTitle') }}</h2>
          </div>

          <label class="inline-flex cursor-pointer items-center gap-1.5 text-xs">
            <input v-model="schedDraft.enabled" type="checkbox" />
            <span>{{ t('automation.enableSchedule') }}</span>
          </label>
        </div>

        <div class="flex flex-col gap-3">
          <div class="space-y-1.5">
            <div class="text-xs text-[var(--text-secondary)]">{{ t('automation.modeLabel') }}</div>
            <div class="deck-slot inline-flex p-0.5">
              <button
                v-for="m in (['daily', 'weekly', 'cron'] as const)"
                :key="m"
                type="button"
                class="rounded-[2px] px-3 py-1 text-xs transition-colors"
                :class="
                  schedDraft.mode === m
                    ? 'bg-[var(--bg-surface-1)] font-medium border border-[var(--border-hairline)]'
                    : 'text-[var(--text-secondary)]'
                "
                @click="schedDraft.mode = m"
              >
                {{ t(`automation.mode${m.charAt(0).toUpperCase() + m.slice(1)}`) }}
              </button>
            </div>
          </div>

          <div v-if="schedDraft.mode === 'daily'" class="space-y-1.5">
            <label class="block text-xs text-[var(--text-secondary)]">{{ t('automation.executionTime') }}</label>
            <input v-model="schedDraft.daily_time" type="time" class="deck-input font-mono-num !w-44" />
          </div>

          <div v-else-if="schedDraft.mode === 'weekly'" class="space-y-2.5">
            <div class="space-y-1.5">
              <label class="block text-xs text-[var(--text-secondary)]">{{ t('automation.executionTime') }}</label>
              <input v-model="schedDraft.daily_time" type="time" class="deck-input font-mono-num !w-44" />
            </div>
            <div class="space-y-1.5">
              <div class="text-xs text-[var(--text-secondary)]">{{ t('automation.weekDays') }}</div>
              <div class="flex flex-wrap gap-1.5">
                <button
                  v-for="(label, idx) in (tm('automation.days') as string[])"
                  :key="idx"
                  type="button"
                  class="deck-btn !px-2.5 !py-1 !text-xs"
                  :class="{ 'deck-btn-primary': schedDraft.week_days.includes(idx) }"
                  @click="toggleWeekDay(idx)"
                >
                  {{ label }}
                </button>
              </div>
            </div>
          </div>

          <div v-else class="space-y-1.5">
            <label class="block text-xs text-[var(--text-secondary)]">{{ t('automation.cronExpr') }}</label>
            <input v-model="schedDraft.cron_expr" type="text" placeholder="0 3 * * *" class="deck-input font-mono-num !max-w-xs" />
          </div>

          <div class="deck-slot flex flex-wrap items-center justify-between gap-3 px-3 py-2 text-xs">
            <div class="flex items-center gap-2">
              <span class="text-[var(--text-muted)]">{{ t('automation.effectiveCron') }}:</span>
              <code class="font-mono-num font-medium">{{ automation.effectiveCron }}</code>
            </div>
            <div class="flex flex-wrap items-center gap-2 font-mono-num text-[11px] text-[var(--text-secondary)]">
              <span class="text-[var(--text-muted)]">{{ t('automation.nextRuns') }}:</span>
              <span v-for="nr in automation.nextRuns" :key="nr" class="rounded-[2px] bg-[var(--bg-surface-1)] px-1.5 py-0.5">
                {{ nr }}
              </span>
            </div>
          </div>
        </div>
      </section>

      <!-- Area 2: Dedicated "Task Steps" Card -->
      <section class="deck-panel shrink-0 space-y-3 p-4">
        <div class="border-b border-[var(--border-hairline)] pb-2.5">
          <div class="flex items-center gap-2">
            <ListChecks :size="16" :stroke-width="1.6" />
            <h2 class="text-sm font-medium">{{ t('automation.taskStepsTitle') }}</h2>
          </div>
          <p class="mt-0.5 text-xs text-[var(--text-secondary)]">{{ t('automation.pipelineSteps') }}</p>
        </div>

        <div class="grid grid-cols-1 gap-2 sm:grid-cols-5">
          <label
            v-for="stepKey in stepKeys"
            :key="stepKey"
            class="deck-slot flex cursor-pointer flex-col justify-between gap-2 p-2.5 text-xs"
          >
            <div class="flex items-center justify-between gap-1">
              <span class="font-medium">{{ t(`automation.step_${stepKey}`) }}</span>
              <input v-model="schedDraft.steps[stepKey]" type="checkbox" />
            </div>
            <div
              v-if="automation.currentRun"
              class="truncate font-mono-num text-[11px] text-[var(--text-secondary)]"
            >
              <template v-for="sr in automation.currentRun.steps" :key="sr.step">
                <span v-if="sr.step === stepKey">
                  [{{ t(`status.${sr.status}`) }}] {{ sr.summary }}
                </span>
              </template>
            </div>
          </label>
        </div>
      </section>

      <!-- Area 3 (Vertical Top): Work Repo Git Sync Console -->
      <section class="deck-panel flex shrink-0 flex-col gap-3 p-4">
        <header class="flex flex-wrap items-center justify-between gap-2 border-b border-[var(--border-hairline)] pb-2.5">
          <div class="flex items-center gap-2">
            <GitBranch :size="16" :stroke-width="1.6" />
            <h2 class="text-sm font-medium">{{ t('automation.gitCardTitle') }}</h2>
            <span v-if="gitStatus?.branch" class="deck-slot px-1.5 py-0.5 font-mono-num text-[11px]">
              {{ gitStatus.branch }}
            </span>
            <span class="deck-slot px-1.5 py-0.5 font-mono-num text-[10px] uppercase text-[var(--text-muted)]">
              {{ baseConfig.git.auth_mode }}
            </span>
          </div>

          <div class="flex flex-wrap items-center gap-1.5">
            <button type="button" class="deck-btn !px-2 !py-1 !text-xs" @click="refreshGit">
              <RefreshCw :size="13" :stroke-width="1.6" />
            </button>
            <button type="button" class="deck-btn !px-2.5 !py-1 !text-xs" @click="emit('openGitSettings')">
              <SlidersHorizontal :size="13" :stroke-width="1.6" />
              {{ t('settings.secGit') }}
            </button>
            <button type="button" class="deck-btn !px-2.5 !py-1 !text-xs" :disabled="busy" @click="testGitAuth">
              <ShieldCheck :size="13" :stroke-width="1.6" />
              {{ t('automation.testAuthBtn') }}
            </button>
            <button type="button" class="deck-btn deck-btn-primary !px-2.5 !py-1 !text-xs" :disabled="busy || Boolean(gitStatus && !gitStatus.available)" @click="syncGitNow">
              <UploadCloud :size="13" :stroke-width="1.6" />
              {{ t('automation.syncNowBtn') }}
            </button>
          </div>
        </header>

        <template v-if="gitStatus">
          <div
            v-if="gitStatus.error"
            class="rounded-[3px] border border-[var(--standby-amber)] bg-[var(--standby-amber-soft)] px-3 py-2 text-xs"
          >
            {{ gitStatus.error }}
          </div>

          <template v-else>
            <div class="flex flex-wrap items-center justify-between gap-2 font-mono-num text-xs text-[var(--text-secondary)]">
              <span class="truncate">{{ gitStatus.remoteUrl || gitStatus.workDir }}</span>
              <div class="flex items-center gap-3">
                <span :class="gitStatus.changedFiles.length === 0 ? 'text-[var(--telemetry-green)]' : 'text-[var(--signal-orange)]'">
                  {{
                    gitStatus.changedFiles.length === 0
                      ? t('automation.workspaceClean')
                      : t('automation.pendingFiles', { n: gitStatus.changedFiles.length })
                  }}
                </span>
                <span>{{ t('automation.aheadBehind', { ahead: gitStatus.ahead, behind: gitStatus.behind }) }}</span>
              </div>
            </div>

            <div
              v-if="gitStatus.oversizedFiles.length > 0"
              class="rounded-[3px] border border-[var(--fault-red)] bg-[var(--fault-red-soft)] p-2.5 text-xs text-[var(--fault-red)]"
            >
              {{ t('automation.oversizedWarning', { n: gitStatus.oversizedFiles.length }) }}
            </div>

            <div class="flex flex-col gap-2 sm:flex-row sm:items-center">
              <input
                v-model="customCommitMsg"
                type="text"
                :placeholder="t('automation.commitMsgPlaceholder', { preview: gitStatus.previewMessage })"
                class="deck-input flex-1 !text-xs"
              />
              <button type="button" class="deck-btn shrink-0 !text-xs" @click="openFileDetailsModal">
                <FileCode2 :size="14" :stroke-width="1.6" />
                {{ t('automation.viewFilesBtn') }}
                <span class="deck-slot px-1.5 py-0 font-mono-num text-[11px]">
                  {{ gitStatus.changedFiles.length }}
                </span>
              </button>
            </div>

            <div v-if="gitStatus.recentCommits.length > 0">
              <div class="mb-1.5 text-xs font-medium text-[var(--text-secondary)]">{{ t('automation.recentCommits') }}</div>
              <div class="space-y-1 font-mono-num text-[11px]">
                <div
                  v-for="cm in gitStatus.recentCommits"
                  :key="cm.hash"
                  class="flex items-center gap-2 text-[var(--text-secondary)]"
                >
                  <span class="deck-slot px-1.5 py-0 text-[var(--text-primary)]">{{ cm.hash }}</span>
                  <span class="shrink-0 text-[var(--text-muted)]">{{ cm.date }}</span>
                  <span class="truncate text-[var(--text-primary)]">{{ cm.subject }}</span>
                </div>
              </div>
            </div>
          </template>
        </template>
      </section>

      <!-- Area 4 (Vertical Bottom — Expands to Fill Remaining Screen Height) -->
      <section class="deck-panel flex min-h-[160px] flex-1 flex-col gap-3 p-4">
        <header class="shrink-0 border-b border-[var(--border-hairline)] pb-2.5">
          <h2 class="text-sm font-medium">{{ t('automation.historyCardTitle') }}</h2>
        </header>

        <div v-if="automation.history.length === 0" class="flex flex-1 items-center justify-center py-6 text-center text-xs text-[var(--text-muted)]">
          {{ t('automation.noHistory') }}
        </div>
        <div v-else class="space-y-2">
          <div v-for="rec in automation.history" :key="rec.id" class="deck-slot space-y-1.5 p-3 text-xs">
            <div class="flex items-center justify-between font-mono-num">
              <span class="font-medium">
                [{{ rec.trigger === 'manual' ? t('automation.triggerManual') : t('automation.triggerScheduled') }}]
                {{ rec.startedAt }}
              </span>
              <span>{{ t(`status.${rec.status}`) }}</span>
            </div>
            <div class="space-y-0.5 font-mono-num text-[11px] text-[var(--text-secondary)]">
              <div v-for="st in rec.steps" :key="st.step" class="flex justify-between gap-2">
                <span>{{ t(`automation.step_${st.step}`) }}</span>
                <span class="truncate">{{ st.summary || t(`status.${st.status}`) }}</span>
              </div>
            </div>
          </div>
        </div>
      </section>
    </div>

    <!-- Git Changed Files & Content Viewer Modal -->
    <div
      v-if="fileModalOpen"
      class="fixed inset-0 z-50 flex items-center justify-center bg-black/55 p-4"
      @click.self="fileModalOpen = false"
    >
      <div class="deck-panel flex h-[80vh] w-full max-w-5xl flex-col overflow-hidden">
        <header class="flex shrink-0 items-center justify-between border-b border-[var(--border-hairline)] px-4 py-3">
          <div class="flex items-center gap-2">
            <FileCode2 :size="16" :stroke-width="1.6" />
            <h3 class="text-sm font-medium">{{ t('automation.fileModalTitle') }}</h3>
            <span v-if="gitStatus" class="deck-slot px-1.5 py-0.5 font-mono-num text-[11px]">
              {{ gitStatus.changedFiles.length }}
            </span>
          </div>
          <button type="button" class="deck-btn !px-2 !py-1" @click="fileModalOpen = false">
            <X :size="15" :stroke-width="1.6" />
          </button>
        </header>

        <div v-if="!gitStatus || gitStatus.changedFiles.length === 0" class="flex flex-1 items-center justify-center text-xs text-[var(--telemetry-green)]">
          {{ t('automation.workspaceClean') }}
        </div>

        <div v-else class="grid min-h-0 flex-1 grid-cols-1 divide-y divide-[var(--border-hairline)] md:grid-cols-12 md:divide-x md:divide-y-0">
          <div class="min-h-0 overflow-y-auto p-2 md:col-span-4">
            <button
              v-for="cf in gitStatus.changedFiles"
              :key="cf.path"
              type="button"
              class="flex w-full items-center gap-2 rounded-[3px] px-2.5 py-2 text-left font-mono-num text-xs transition-colors"
              :class="
                selectedFilePath === cf.path
                  ? 'bg-[var(--signal-orange-soft)] font-medium text-[var(--signal-orange)]'
                  : 'hover:bg-[var(--bg-surface-hover)]'
              "
              @click="loadFileDetail(cf.path)"
            >
              <span class="w-6 shrink-0 uppercase text-[var(--signal-orange)]">{{ cf.status }}</span>
              <span class="flex-1 truncate" :title="cf.path">{{ cf.path }}</span>
              <span class="shrink-0 text-[10px] text-[var(--text-muted)]">{{ formatBytes(cf.size) }}</span>
            </button>
          </div>

          <div class="flex min-h-0 flex-col overflow-hidden md:col-span-8">
            <div class="flex shrink-0 items-center justify-between border-b border-[var(--border-hairline)] bg-[var(--bg-surface-2)] px-3.5 py-2">
              <span class="truncate font-mono-num text-xs text-[var(--text-secondary)]">
                {{ selectedFilePath }}
              </span>
              <div class="deck-slot inline-flex bg-[var(--bg-surface-1)] p-0.5">
                <button
                  type="button"
                  class="rounded-[2px] px-2.5 py-0.5 text-xs"
                  :class="detailTab === 'diff' ? 'bg-[var(--bg-surface-2)] font-medium' : 'text-[var(--text-secondary)]'"
                  @click="detailTab = 'diff'"
                >
                  {{ t('automation.tabDiff') }}
                </button>
                <button
                  type="button"
                  class="rounded-[2px] px-2.5 py-0.5 text-xs"
                  :class="detailTab === 'content' ? 'bg-[var(--bg-surface-2)] font-medium' : 'text-[var(--text-secondary)]'"
                  @click="detailTab = 'content'"
                >
                  {{ t('automation.tabContent') }}
                </button>
              </div>
            </div>

            <div class="min-h-0 flex-1 overflow-auto bg-[var(--bg-surface-2)] p-3.5 font-mono-num text-xs leading-relaxed">
              <div v-if="detailLoading" class="py-10 text-center text-[var(--text-muted)]">
                {{ t('common.loading') }}
              </div>
              <template v-else-if="fileDetail">
                <div v-if="fileDetail.status.includes('D') && !fileDetail.diff" class="py-10 text-center text-[var(--text-muted)]">
                  {{ t('automation.deletedFileNotice') }}
                </div>
                <div v-else-if="fileDetail.isBinary" class="py-10 text-center text-[var(--text-muted)]">
                  {{ t('automation.binaryFileNotice') }}
                </div>
                <template v-else-if="detailTab === 'diff'">
                  <pre v-if="fileDetail.diff" class="whitespace-pre-wrap break-all">{{ fileDetail.diff }}</pre>
                  <div v-else class="py-10 text-center text-[var(--text-muted)]">
                    {{ t('automation.noDiffContent') }}
                  </div>
                </template>
                <template v-else>
                  <div v-if="fileDetail.truncated" class="mb-2 text-[11px] text-[var(--standby-amber)]">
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
