<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  Activity,
  Video,
  Clock,
  CheckCircle2,
  XCircle,
  AlertTriangle,
  RefreshCw,
  Trash2,
  Search,
  ChevronDown,
  ChevronRight,
  ChevronLeft,
  ExternalLink,
  Play,
  Workflow,
  EyeOff,
} from 'lucide-vue-next'
import MainCard from '../components/MainCard.vue'
import type { AutomationSnapshot, TaskHistoryItem, TaskHistoryResponse } from '../types'

const props = defineProps<{
  history: TaskHistoryResponse
  loading: boolean
  automation: AutomationSnapshot
  running: boolean
}>()

const emit = defineEmits<{
  (e: 'refresh'): void
  (e: 'trigger-pipeline'): void
  (e: 'open-download'): void
  (e: 'delete-record', id: string): void
  (e: 'clear-history'): void
}>()

const { t } = useI18n()

const STORAGE_KEY_PAGE_SIZE = 'ytb_dl_overview_page_size'

const searchQuery = ref('')
const statusFilter = ref<'all' | 'succeeded' | 'partial' | 'failed' | 'cancelled'>('all')
const kindFilter = ref<'all' | 'download' | 'custom' | 'archive' | 'pipeline'>('all')
const newOnly = ref(false)
const hasSkipped = ref(false)
const failedOnly = ref(false)
const expandedIds = ref<Set<string>>(new Set())
const confirmClear = ref(false)

const pageSizeOptions = [10, 20, 50, 100]
const savedSize = Number(localStorage.getItem(STORAGE_KEY_PAGE_SIZE) || 20)
const pageSize = ref(pageSizeOptions.includes(savedSize) ? savedSize : 20)
const currentPage = ref(1)

watch(pageSize, (val) => {
  localStorage.setItem(STORAGE_KEY_PAGE_SIZE, String(val))
  currentPage.value = 1
})

const filteredRecords = computed<TaskHistoryItem[]>(() => {
  const q = searchQuery.value.trim().toLowerCase()
  return (props.history.records || []).filter((rec) => {
    if (statusFilter.value !== 'all' && rec.status !== statusFilter.value) return false
    if (kindFilter.value !== 'all' && rec.kind !== kindFilter.value) return false
    if (newOnly.value && (rec.newCount || 0) <= 0) return false
    if (hasSkipped.value && (rec.skippedCount || 0) <= 0) return false
    if (failedOnly.value && rec.status !== 'failed' && (rec.failedCount || 0) <= 0) return false
    if (q) {
      const hay = [
        rec.summary,
        rec.error || '',
        ...(rec.targets || []),
        ...(rec.downloadedVideos || []).map((v) => `${v.mediaId} ${v.title}`),
        ...(rec.skippedVideos || []).map((v) => `${v.mediaId} ${v.title} ${v.reason}`),
      ]
        .join(' ')
        .toLowerCase()
      if (!hay.includes(q)) return false
    }
    return true
  })
})

const totalPages = computed(() => Math.max(1, Math.ceil(filteredRecords.value.length / pageSize.value)))

watch(filteredRecords, () => {
  if (currentPage.value > totalPages.value) {
    currentPage.value = totalPages.value
  }
})

const pagedRecords = computed(() => {
  const start = (currentPage.value - 1) * pageSize.value
  return filteredRecords.value.slice(start, start + pageSize.value)
})

function toggleExpand(id: string) {
  const next = new Set(expandedIds.value)
  if (next.has(id)) next.delete(id)
  else next.add(id)
  expandedIds.value = next
}

function handleClearClick() {
  if (!confirmClear.value) {
    confirmClear.value = true
    window.setTimeout(() => {
      confirmClear.value = false
    }, 4000)
    return
  }
  confirmClear.value = false
  emit('clear-history')
}

function formatDateTime(iso: string): string {
  if (!iso) return '—'
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`
}

function formatDurationMs(ms: number): string {
  if (!ms || ms < 0) return '0s'
  const totalSec = Math.floor(ms / 1000)
  if (totalSec < 60) return `${totalSec}s`
  const m = Math.floor(totalSec / 60)
  const s = totalSec % 60
  if (m < 60) return `${m}m ${s}s`
  const h = Math.floor(m / 60)
  return `${h}h ${m % 60}m`
}

function statusStyle(status: string): Record<string, string> {
  if (status === 'succeeded') {
    return { backgroundColor: 'var(--status-ok-soft)', color: 'var(--status-ok)', borderColor: 'transparent' }
  }
  if (status === 'partial' || status === 'cancelled') {
    return { backgroundColor: 'var(--status-warn-soft)', color: 'var(--status-warn)', borderColor: 'transparent' }
  }
  if (status === 'failed') {
    return { backgroundColor: 'var(--status-err-soft)', color: 'var(--status-err)', borderColor: 'transparent' }
  }
  if (status === 'running') {
    return { backgroundColor: 'var(--primary-soft)', color: 'var(--primary)', borderColor: 'transparent' }
  }
  return { backgroundColor: 'var(--bg-surface-2)', color: 'var(--text-secondary)', borderColor: 'var(--border-hairline)' }
}

const nextRunDisplay = computed(() => {
  if (!props.automation.enabled) return t('common.disabled')
  return props.automation.nextRuns?.[0] || props.automation.effectiveCron || t('common.enabled')
})

const kindTabs = ['all', 'download', 'custom', 'archive', 'pipeline'] as const
</script>

<template>
  <div class="flex flex-col gap-5">
    <!-- Top KPI Row (4 equal-height cards) -->
    <div class="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-4 items-stretch">
      <div class="panel flex flex-col justify-between p-5">
        <div class="flex items-center justify-between gap-2">
          <span class="text-sm font-medium" style="color: var(--text-muted)">
            {{ t('overview.kpiTotalRuns') }}
          </span>
          <span
            class="flex h-9 w-9 shrink-0 items-center justify-center rounded-lg"
            style="background-color: var(--primary-soft); color: var(--primary)"
          >
            <Activity class="h-4 w-4" />
          </span>
        </div>
        <div class="font-mono-num mt-3 text-2xl font-bold" style="color: var(--text-heading)">
          {{ history.summary.totalRuns }}
        </div>
        <div class="mt-2 flex flex-wrap items-center gap-2 text-xs" style="color: var(--text-muted)">
          <span>{{ t('overview.kpiOkCount', { n: history.summary.successRuns }) }}</span>
          <span>·</span>
          <span>{{ t('overview.kpiFailCount', { n: history.summary.failedRuns }) }}</span>
        </div>
      </div>

      <div class="panel flex flex-col justify-between p-5">
        <div class="flex items-center justify-between gap-2">
          <span class="text-sm font-medium" style="color: var(--text-muted)">
            {{ t('overview.kpiNewVideos') }}
          </span>
          <span
            class="flex h-9 w-9 shrink-0 items-center justify-center rounded-lg"
            style="background-color: var(--status-ok-soft); color: var(--status-ok)"
          >
            <Video class="h-4 w-4" />
          </span>
        </div>
        <div class="font-mono-num mt-3 text-2xl font-bold" style="color: var(--text-heading)">
          {{ history.summary.totalDownloaded }}
        </div>
        <div class="mt-2 flex items-center gap-2 text-xs" style="color: var(--text-muted)">
          <span>{{ t('overview.kpiSkippedTotal', { n: history.summary.totalSkipped }) }}</span>
        </div>
      </div>

      <div class="panel flex flex-col justify-between p-5">
        <div class="flex items-center justify-between gap-2">
          <span class="text-sm font-medium" style="color: var(--text-muted)">
            {{ t('overview.kpiLatestRun') }}
          </span>
          <span
            class="flex h-9 w-9 shrink-0 items-center justify-center rounded-lg"
            style="background-color: var(--accent-soft); color: var(--accent-text)"
          >
            <CheckCircle2 v-if="history.summary.lastStatus === 'succeeded'" class="h-4 w-4" />
            <XCircle v-else-if="history.summary.lastStatus === 'failed'" class="h-4 w-4" />
            <AlertTriangle v-else class="h-4 w-4" />
          </span>
        </div>
        <div class="mt-3 flex items-center gap-2">
          <span
            v-if="history.summary.lastStatus"
            class="chip text-xs font-semibold"
            :style="statusStyle(history.summary.lastStatus)"
          >
            {{ t(`status.${history.summary.lastStatus}`) }}
          </span>
          <span v-else class="text-lg font-semibold" style="color: var(--text-heading)">—</span>
        </div>
        <div class="font-mono-num mt-2 truncate text-xs" style="color: var(--text-muted)">
          {{ formatDateTime(history.summary.lastRunAt) }}
        </div>
      </div>

      <div class="panel flex flex-col justify-between p-5">
        <div class="flex items-center justify-between gap-2">
          <span class="text-sm font-medium" style="color: var(--text-muted)">
            {{ t('overview.kpiScheduler') }}
          </span>
          <span
            class="flex h-9 w-9 shrink-0 items-center justify-center rounded-lg"
            :style="
              automation.enabled
                ? { backgroundColor: 'var(--status-ok-soft)', color: 'var(--status-ok)' }
                : { backgroundColor: 'var(--bg-surface-2)', color: 'var(--text-muted)' }
            "
          >
            <Clock class="h-4 w-4" />
          </span>
        </div>
        <div class="mt-3 flex items-center gap-2">
          <span
            class="h-2.5 w-2.5 shrink-0 rounded-full"
            :style="{ backgroundColor: automation.enabled ? 'var(--status-ok)' : 'var(--text-muted)' }"
          />
          <span class="text-lg font-semibold" style="color: var(--text-heading)">
            {{ automation.enabled ? t('common.enabled') : t('common.disabled') }}
          </span>
        </div>
        <div class="font-mono-num mt-2 truncate text-xs" style="color: var(--text-muted)">
          {{ nextRunDisplay }}
        </div>
      </div>
    </div>

    <!-- Main History Card -->
    <MainCard :title="t('overview.historyTitle')" no-padding>
      <template #secondary>
        <button
          type="button"
          class="btn btn-primary h-[38px]"
          :disabled="running"
          @click="emit('trigger-pipeline')"
        >
          <Workflow class="h-4 w-4" />
          <span>{{ t('overview.quickPipeline') }}</span>
        </button>
        <button type="button" class="btn btn-outlined h-[38px]" @click="emit('open-download')">
          <Play class="h-4 w-4" />
          <span>{{ t('overview.goDownload') }}</span>
        </button>
        <button
          type="button"
          class="btn btn-outlined h-[38px]"
          :disabled="loading"
          @click="emit('refresh')"
        >
          <RefreshCw class="h-4 w-4" :class="{ 'animate-spin': loading }" />
          <span>{{ t('common.refresh') }}</span>
        </button>
        <button
          type="button"
          class="btn btn-danger h-[38px]"
          :disabled="history.records.length === 0"
          @click="handleClearClick"
        >
          <Trash2 class="h-4 w-4" />
          <span>{{ confirmClear ? t('overview.confirmClear') : t('overview.clearHistory') }}</span>
        </button>
      </template>

      <!-- Filter Toolbar -->
      <div
        class="flex flex-col gap-3 px-5 py-4 md:px-6"
        style="border-bottom: 1px solid var(--border-hairline); background-color: var(--bg-surface-2)"
      >
        <div class="flex flex-wrap items-center gap-3">
          <div class="relative w-full md:w-[380px]">
            <Search
              class="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2"
              style="color: var(--text-muted)"
            />
            <input
              v-model="searchQuery"
              type="search"
              :placeholder="t('overview.searchPlaceholder')"
              class="input-base h-[38px] pl-9"
            />
          </div>

          <select v-model="statusFilter" class="input-base h-[38px] !w-auto min-w-[140px]">
            <option value="all">{{ t('overview.allStatuses') }}</option>
            <option value="succeeded">{{ t('status.succeeded') }}</option>
            <option value="partial">{{ t('status.partial') }}</option>
            <option value="failed">{{ t('status.failed') }}</option>
            <option value="cancelled">{{ t('status.cancelled') }}</option>
          </select>

          <button
            type="button"
            class="btn h-[38px] !text-xs"
            :class="newOnly ? 'btn-primary' : 'btn-outlined'"
            @click="newOnly = !newOnly"
          >
            {{ t('overview.filterNewOnly') }}
          </button>

          <button
            type="button"
            class="btn h-[38px] !text-xs"
            :class="hasSkipped ? 'btn-primary' : 'btn-outlined'"
            @click="hasSkipped = !hasSkipped"
          >
            {{ t('overview.filterHasSkipped') }}
          </button>

          <button
            type="button"
            class="btn h-[38px] !text-xs"
            :class="failedOnly ? 'btn-danger' : 'btn-outlined'"
            @click="failedOnly = !failedOnly"
          >
            {{ t('overview.filterFailedOnly') }}
          </button>
        </div>

        <div class="flex flex-wrap items-center gap-1.5">
          <button
            v-for="kind in kindTabs"
            :key="kind"
            type="button"
            class="btn !min-h-[32px] !px-3 !py-1 !text-xs"
            :class="kindFilter === kind ? 'btn-secondary' : 'btn-outlined'"
            @click="kindFilter = kind; currentPage = 1"
          >
            {{ kind === 'all' ? t('common.all') : t(`overview.kind_${kind}`) }}
          </button>
          <span class="font-mono-num ml-auto text-xs" style="color: var(--text-muted)">
            {{ t('overview.totalMatched', { n: filteredRecords.length }) }}
          </span>
        </div>
      </div>

      <!-- Empty State -->
      <div
        v-if="pagedRecords.length === 0"
        class="flex flex-col items-center justify-center px-6 py-16 text-center"
        style="color: var(--text-muted)"
      >
        <Activity class="mb-3 h-8 w-8 opacity-40" />
        <div class="text-sm font-medium">{{ t('overview.empty') }}</div>
      </div>

      <template v-else>
        <!-- Desktop Full-Width Expandable Table -->
        <div class="hidden overflow-x-auto md:block">
          <table class="w-full border-collapse text-left text-sm">
            <thead>
              <tr
                class="text-xs font-semibold uppercase tracking-wide"
                style="
                  color: var(--text-muted);
                  border-bottom: 1px solid var(--border-hairline);
                  background-color: var(--bg-surface-2);
                "
              >
                <th class="w-10 px-4 py-3" />
                <th class="px-4 py-3">{{ t('overview.colTime') }}</th>
                <th class="px-4 py-3">{{ t('overview.colKind') }}</th>
                <th class="px-4 py-3">{{ t('overview.colTargets') }}</th>
                <th class="px-4 py-3">{{ t('overview.colStatus') }}</th>
                <th class="px-4 py-3">{{ t('overview.colResult') }}</th>
                <th class="w-24 px-4 py-3 text-right">{{ t('overview.colActions') }}</th>
              </tr>
            </thead>
            <tbody class="divide-y" style="border-color: var(--border-hairline)">
              <template v-for="rec in pagedRecords" :key="rec.id">
                <tr
                  class="cursor-pointer transition-colors hover:bg-[var(--bg-surface-2)]"
                  style="border-bottom: 1px solid var(--border-hairline)"
                  @click="toggleExpand(rec.id)"
                >
                  <td class="px-4 py-3.5 text-center" style="color: var(--text-muted)">
                    <ChevronDown v-if="expandedIds.has(rec.id)" class="inline h-4 w-4" />
                    <ChevronRight v-else class="inline h-4 w-4" />
                  </td>
                  <td class="whitespace-nowrap px-4 py-3.5">
                    <div class="font-mono-num text-xs font-medium" style="color: var(--text-primary)">
                      {{ formatDateTime(rec.startedAt) }}
                    </div>
                    <div class="font-mono-num text-xs" style="color: var(--text-muted)">
                      {{ formatDurationMs(rec.durationMs) }}
                    </div>
                  </td>
                  <td class="px-4 py-3.5">
                    <div class="flex flex-wrap items-center gap-1.5">
                      <span class="chip">{{ t(`overview.kind_${rec.kind}`) }}</span>
                      <span class="chip text-[11px]">
                        {{ rec.trigger === 'scheduled' ? t('overview.triggerScheduled') : t('overview.triggerManual') }}
                      </span>
                    </div>
                  </td>
                  <td class="max-w-[300px] px-4 py-3.5">
                    <div class="truncate text-sm font-medium" style="color: var(--text-heading)" :title="(rec.targets || []).join(', ')">
                      {{ (rec.targets || []).length > 0 ? rec.targets.join(', ') : rec.summary || '—' }}
                    </div>
                  </td>
                  <td class="px-4 py-3.5">
                    <span class="chip font-semibold" :style="statusStyle(rec.status)">
                      {{ t(`status.${rec.status}`) }}
                    </span>
                  </td>
                  <td class="px-4 py-3.5">
                    <div class="flex flex-wrap items-center gap-1.5 font-mono-num">
                      <span
                        v-if="rec.newCount > 0"
                        class="chip"
                        style="background-color: var(--status-ok-soft); color: var(--status-ok); border-color: transparent"
                      >
                        {{ t('overview.deltaNew', { n: rec.newCount }) }}
                      </span>
                      <span
                        v-else
                        class="chip"
                      >
                        {{ t('overview.deltaNoNew') }}
                      </span>
                      <span
                        v-if="rec.skippedCount > 0"
                        class="chip"
                        style="background-color: var(--status-warn-soft); color: var(--status-warn); border-color: transparent"
                      >
                        <EyeOff class="h-3 w-3" />
                        {{ t('overview.deltaSkipped', { n: rec.skippedCount }) }}
                      </span>
                      <span
                        v-if="rec.failedCount > 0"
                        class="chip"
                        style="background-color: var(--status-err-soft); color: var(--status-err); border-color: transparent"
                      >
                        {{ t('overview.deltaFailed', { n: rec.failedCount }) }}
                      </span>
                    </div>
                  </td>
                  <td class="px-4 py-3.5 text-right" @click.stop>
                    <button
                      type="button"
                      class="btn btn-danger !min-h-[30px] !px-2 !py-1"
                      :title="t('common.delete')"
                      @click="emit('delete-record', rec.id)"
                    >
                      <Trash2 class="h-3.5 w-3.5" />
                    </button>
                  </td>
                </tr>

                <!-- Expanded Detail Row -->
                <tr v-if="expandedIds.has(rec.id)" style="background-color: var(--bg-surface-2)">
                  <td colspan="7" class="px-6 py-4">
                    <div class="space-y-4">
                      <!-- Error banner -->
                      <div
                        v-if="rec.error"
                        class="rounded-lg p-3 text-xs font-mono-num"
                        style="background-color: var(--status-err-soft); color: var(--status-err)"
                      >
                        {{ rec.error }}
                      </div>

                      <!-- Pipeline steps -->
                      <div v-if="rec.steps && rec.steps.length > 0" class="space-y-2">
                        <div class="text-xs font-semibold uppercase tracking-wide" style="color: var(--text-muted)">
                          {{ t('overview.detailSteps') }}
                        </div>
                        <div class="grid grid-cols-1 gap-2 sm:grid-cols-2 xl:grid-cols-5">
                          <div
                            v-for="st in rec.steps"
                            :key="st.step"
                            class="panel-sub flex flex-col gap-1 p-3 text-xs"
                          >
                            <div class="flex items-center justify-between gap-2">
                              <span class="font-medium" style="color: var(--text-heading)">
                                {{ t(`automation.step_${st.step}`) }}
                              </span>
                              <span class="chip !px-2 !py-0.5 !text-[10px]" :style="statusStyle(st.status)">
                                {{ t(`status.${st.status}`) }}
                              </span>
                            </div>
                            <div class="truncate font-mono-num" style="color: var(--text-muted)">
                              {{ st.summary || formatDurationMs(st.durationMs) }}
                            </div>
                          </div>
                        </div>
                      </div>

                      <!-- Newly Downloaded Videos -->
                      <div v-if="rec.downloadedVideos && rec.downloadedVideos.length > 0" class="space-y-2">
                        <div class="text-xs font-semibold uppercase tracking-wide" style="color: var(--status-ok)">
                          {{ t('overview.detailDownloaded', { n: rec.downloadedVideos.length }) }}
                        </div>
                        <div class="grid grid-cols-1 gap-2 lg:grid-cols-2">
                          <div
                            v-for="v in rec.downloadedVideos"
                            :key="`${rec.id}-dl-${v.mediaId}`"
                            class="panel-sub flex items-center justify-between gap-3 px-3 py-2 text-xs"
                          >
                            <div class="min-w-0">
                              <div class="truncate font-medium" style="color: var(--text-heading)">
                                {{ v.title || v.mediaId }}
                              </div>
                              <div class="font-mono-num truncate" style="color: var(--text-muted)">
                                {{ v.mediaId }} <span v-if="v.sourceName">· {{ v.sourceName }}</span>
                              </div>
                            </div>
                            <a
                              v-if="v.url"
                              :href="v.url"
                              target="_blank"
                              rel="noreferrer"
                              class="btn btn-outlined !min-h-[28px] !px-2 !py-0.5 !text-xs shrink-0"
                            >
                              <ExternalLink class="h-3 w-3" />
                            </a>
                          </div>
                        </div>
                      </div>

                      <!-- Skipped Inaccessible Videos -->
                      <div v-if="rec.skippedVideos && rec.skippedVideos.length > 0" class="space-y-2">
                        <div class="text-xs font-semibold uppercase tracking-wide" style="color: var(--status-warn)">
                          {{ t('overview.detailSkipped', { n: rec.skippedVideos.length }) }}
                        </div>
                        <div class="grid grid-cols-1 gap-2 lg:grid-cols-2">
                          <div
                            v-for="sv in rec.skippedVideos"
                            :key="`${rec.id}-sk-${sv.mediaId}`"
                            class="panel-sub flex items-start justify-between gap-3 px-3 py-2 text-xs"
                          >
                            <div class="min-w-0">
                              <div class="flex items-center gap-2">
                                <a
                                  :href="sv.url || `https://www.youtube.com/watch?v=${sv.mediaId}`"
                                  target="_blank"
                                  rel="noreferrer"
                                  class="font-mono-num font-semibold underline hover:opacity-80"
                                  style="color: var(--primary)"
                                >
                                  {{ sv.mediaId }}
                                </a>
                                <span v-if="sv.title" class="truncate font-medium" style="color: var(--text-heading)">
                                  {{ sv.title }}
                                </span>
                              </div>
                              <div class="mt-0.5 break-words" style="color: var(--text-secondary)">
                                {{ sv.reason }}
                              </div>
                            </div>
                            <a
                              :href="sv.url || `https://www.youtube.com/watch?v=${sv.mediaId}`"
                              target="_blank"
                              rel="noreferrer"
                              class="shrink-0"
                              style="color: var(--primary)"
                            >
                              <ExternalLink class="h-3.5 w-3.5" />
                            </a>
                          </div>
                        </div>
                      </div>

                      <!-- Failed Details -->
                      <div v-if="rec.failedDetails && rec.failedDetails.length > 0" class="space-y-2">
                        <div class="text-xs font-semibold uppercase tracking-wide" style="color: var(--status-err)">
                          {{ t('overview.detailFailed', { n: rec.failedDetails.length }) }}
                        </div>
                        <div class="space-y-1.5">
                          <pre
                            v-for="(fd, fIdx) in rec.failedDetails"
                            :key="`${rec.id}-fd-${fIdx}`"
                            class="font-mono-num whitespace-pre-wrap break-all rounded-lg p-2.5 text-xs"
                            style="background-color: var(--status-err-soft); color: var(--status-err)"
                          >{{ fd }}</pre>
                        </div>
                      </div>

                      <div
                        v-if="
                          !rec.error &&
                          (!rec.steps || rec.steps.length === 0) &&
                          (!rec.downloadedVideos || rec.downloadedVideos.length === 0) &&
                          (!rec.skippedVideos || rec.skippedVideos.length === 0) &&
                          (!rec.failedDetails || rec.failedDetails.length === 0)
                        "
                        class="text-xs"
                        style="color: var(--text-muted)"
                      >
                        {{ rec.summary || t('overview.noExtraDetail') }}
                      </div>
                    </div>
                  </td>
                </tr>
              </template>
            </tbody>
          </table>
        </div>

        <!-- Mobile Stacked Cards -->
        <div class="divide-y md:hidden" style="border-color: var(--border-hairline)">
          <div
            v-for="rec in pagedRecords"
            :key="`mob-${rec.id}`"
            class="space-y-2.5 p-4"
            style="border-bottom: 1px solid var(--border-hairline)"
          >
            <div class="flex items-start justify-between gap-2" @click="toggleExpand(rec.id)">
              <div class="min-w-0">
                <div class="font-mono-num text-xs" style="color: var(--text-muted)">
                  {{ formatDateTime(rec.startedAt) }} · {{ formatDurationMs(rec.durationMs) }}
                </div>
                <div class="mt-1 truncate text-sm font-semibold" style="color: var(--text-heading)">
                  {{ (rec.targets || []).length > 0 ? rec.targets.join(', ') : rec.summary || '—' }}
                </div>
              </div>
              <span class="chip shrink-0 font-semibold" :style="statusStyle(rec.status)">
                {{ t(`status.${rec.status}`) }}
              </span>
            </div>

            <div class="flex flex-wrap items-center gap-1.5 font-mono-num">
              <span class="chip">{{ t(`overview.kind_${rec.kind}`) }}</span>
              <span
                v-if="rec.newCount > 0"
                class="chip"
                style="background-color: var(--status-ok-soft); color: var(--status-ok); border-color: transparent"
              >
                {{ t('overview.deltaNew', { n: rec.newCount }) }}
              </span>
              <span
                v-if="rec.skippedCount > 0"
                class="chip"
                style="background-color: var(--status-warn-soft); color: var(--status-warn); border-color: transparent"
              >
                {{ t('overview.deltaSkipped', { n: rec.skippedCount }) }}
              </span>
              <span
                v-if="rec.failedCount > 0"
                class="chip"
                style="background-color: var(--status-err-soft); color: var(--status-err); border-color: transparent"
              >
                {{ t('overview.deltaFailed', { n: rec.failedCount }) }}
              </span>
              <button
                type="button"
                class="btn btn-danger ml-auto !min-h-[28px] !px-2 !py-0.5"
                @click="emit('delete-record', rec.id)"
              >
                <Trash2 class="h-3 w-3" />
              </button>
            </div>

            <div v-if="expandedIds.has(rec.id)" class="panel-sub space-y-2 p-3 text-xs">
              <div v-if="rec.error" style="color: var(--status-err)">{{ rec.error }}</div>
              <div v-for="sv in rec.skippedVideos" :key="sv.mediaId" class="truncate">
                <a
                  :href="sv.url || `https://www.youtube.com/watch?v=${sv.mediaId}`"
                  target="_blank"
                  rel="noreferrer"
                  class="font-mono-num underline"
                  style="color: var(--primary)"
                >
                  {{ sv.mediaId }}
                </a>
                <span style="color: var(--text-secondary)"> — {{ sv.reason }}</span>
              </div>
              <div v-if="rec.summary" style="color: var(--text-secondary)">{{ rec.summary }}</div>
            </div>
          </div>
        </div>
      </template>

      <!-- Pagination Footer -->
      <div
        class="flex flex-wrap items-center justify-between gap-3 px-5 py-3.5 md:px-6"
        style="border-top: 1px solid var(--border-hairline)"
      >
        <div class="flex items-center gap-2 text-xs" style="color: var(--text-muted)">
          <span>{{ t('overview.rowsPerPage') }}</span>
          <select v-model.number="pageSize" class="input-base !min-h-[32px] !w-auto !px-2.5 !py-1 !text-xs">
            <option v-for="opt in pageSizeOptions" :key="opt" :value="opt">{{ opt }}</option>
          </select>
        </div>

        <div class="flex items-center gap-2">
          <span class="font-mono-num text-xs" style="color: var(--text-secondary)">
            {{ currentPage }} / {{ totalPages }}
          </span>
          <button
            type="button"
            class="btn btn-outlined !min-h-[32px] !px-2.5 !py-1"
            :disabled="currentPage <= 1"
            @click="currentPage--"
          >
            <ChevronLeft class="h-4 w-4" />
          </button>
          <button
            type="button"
            class="btn btn-outlined !min-h-[32px] !px-2.5 !py-1"
            :disabled="currentPage >= totalPages"
            @click="currentPage++"
          >
            <ChevronRight class="h-4 w-4" />
          </button>
        </div>
      </div>
    </MainCard>
  </div>
</template>
