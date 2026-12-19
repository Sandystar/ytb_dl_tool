<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  LayoutDashboard,
  Download,
  Archive,
  Clock,
  SlidersHorizontal,
  Settings2,
  ScrollText,
  Menu,
  PanelLeftClose,
  PanelLeftOpen,
  Sun,
  Moon,
  Monitor,
  Languages,
  X,
  CheckCircle2,
  AlertCircle,
} from 'lucide-vue-next'
import AppLogo from './components/AppLogo.vue'
import TaskProgressFab from './components/TaskProgressFab.vue'
import PathBrowserModal from './components/PathBrowserModal.vue'
import TaskOverviewView from './views/TaskOverviewView.vue'
import DownloadCenterView from './views/DownloadCenterView.vue'
import ArchiveBackupView from './views/ArchiveBackupView.vue'
import SchedulerView from './views/SchedulerView.vue'
import SettingsView from './views/SettingsView.vue'
import SystemView from './views/SystemView.vue'
import LogsView from './views/LogsView.vue'
import {
  callBackend,
  formatError,
  isDesktopRuntime,
  subscribeBackendEvent,
} from './api/client'
import { applyLocale, applyTheme } from './i18n'
import type {
  AppLogEntry,
  ArchiveSnapshot,
  AutomationSnapshot,
  BaseConfig,
  DownloadSnapshot,
  SystemInfo,
  TaskHistoryResponse,
  ToolchainSnapshot,
  WorkspaceRulesDocument,
} from './types'

const { t } = useI18n()

type NavKey = 'overview' | 'download' | 'archive' | 'scheduler' | 'settings' | 'system' | 'logs'
const activeNav = ref<NavKey>('overview')

const sidebarCollapsed = ref(false)
const mobileDrawerOpen = ref(false)

const systemInfo = ref<SystemInfo>({
  appName: 'ytb_dl_tool',
  displayName: 'Youtube DL',
  version: '2.0.0',
  mode: isDesktopRuntime() ? 'desktop' : 'server',
  os: '',
  arch: '',
  goVersion: '',
  paths: {
    appRootDir: '',
    dataDir: '',
    configsDir: '',
    configFile: '',
    logsDir: '',
    binDir: '',
    webViewDir: '',
  },
  workDir: '',
  serverPort: 8080,
})

const baseConfig = ref<BaseConfig>({
  language: 'zh-CN',
  theme: 'dark',
  log_level: 'info',
  log_retention_days: 7,
  task_history_limit: 200,
  server_port: 8080,
  work_dir: '',
  cookie_file: 'cookies.txt',
  proxy: { enabled: false, url: '' },
  download: {
    output_dir: 'video',
    archive_filename: 'archive.txt',
    output_template: '%(upload_date>%Y)s/%(upload_date)s/%(id)s.%(ext)s',
  },
  webdav: {
    enabled: false,
    url: '',
    username: '',
    password: '',
    remote_path: '/',
    full_sha256_verify: false,
  },
  git: {
    enabled: false,
    remote_name: 'origin',
    remote_url: '',
    branch: 'main',
    auth_mode: 'token',
    token: '',
    username: '',
    password: '',
    ssh_key_path: '',
    author_name: '',
    author_email: '',
    commit_template: 'update {{date}}',
    max_file_size_mb: 50,
  },
  toolchain: {
    ytdlp_path: '',
    ffmpeg_path: '',
    ffprobe_path: '',
    node_path: '',
    git_path: '',
    github_mirror: '',
  },
  schedule: {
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
  },
})

const downloadSnap = ref<DownloadSnapshot>({
  revision: 0,
  phase: 'ready',
  tasks: [],
  currentTaskId: null,
  media: null,
  elapsedSeconds: 0,
  logs: [],
  telemetry: [],
  configError: null,
})

const archiveSnap = ref<ArchiveSnapshot>({
  revision: 0,
  phase: 'ready',
  sourceRoot: '',
  remoteRoot: '/',
  webdav: {
    configured: false,
    online: false,
    status: 'standby',
    url: '',
    remotePath: '/',
    pathNormalized: false,
    message: '',
    latencyMs: 0,
  },
  extensions: [],
  canStart: false,
  files: [],
  currentFileId: null,
  totalBytes: 0,
  uploadedBytes: 0,
  syncedAuthors: 0,
  recordMessage: '',
  logs: [],
  error: null,
})

const toolchainSnap = ref<ToolchainSnapshot>({
  revision: 0,
  managedDir: './data/bin',
  checking: false,
  updating: false,
  tools: [],
  logs: [],
})

const automationSnap = ref<AutomationSnapshot>({
  revision: 0,
  enabled: false,
  effectiveCron: '',
  nextRuns: [],
  running: false,
  currentRun: null,
  history: [],
})

const taskHistory = ref<TaskHistoryResponse>({
  records: [],
  summary: {
    totalRuns: 0,
    successRuns: 0,
    partialRuns: 0,
    failedRuns: 0,
    cancelledRuns: 0,
    totalDownloaded: 0,
    totalSkipped: 0,
    totalFailed: 0,
    lastRunAt: '',
    lastStatus: '',
  },
})

const appLogs = ref<AppLogEntry[]>([])
const profileOptions = ref<string[]>([])
const historyLoading = ref(false)
const savingConfig = ref(false)

const toast = ref<{ ok: boolean; text: string } | null>(null)
let toastTimer: number | null = null

// Dual-mode path browser state
const pathModalOpen = ref(false)
const pathModalKind = ref<'directory' | 'file'>('directory')
const pathModalInitial = ref('')
let pathModalCallback: ((p: string) => void) | null = null

const unsubscribers: Array<() => void> = []

const navItems = computed(() => [
  { key: 'overview' as NavKey, label: t('nav.overview'), icon: LayoutDashboard },
  { key: 'download' as NavKey, label: t('nav.download'), icon: Download },
  { key: 'archive' as NavKey, label: t('nav.archive'), icon: Archive },
  {
    key: 'scheduler' as NavKey,
    label: t('nav.scheduler'),
    icon: Clock,
    dot: automationSnap.value.enabled,
  },
  { key: 'settings' as NavKey, label: t('nav.settings'), icon: SlidersHorizontal },
  { key: 'system' as NavKey, label: t('nav.system'), icon: Settings2 },
  { key: 'logs' as NavKey, label: t('nav.logs'), icon: ScrollText },
])

const isDownloadRunning = computed(
  () => downloadSnap.value.phase === 'running' || downloadSnap.value.phase === 'cancelling',
)
const isArchiveRunning = computed(() =>
  ['inspecting', 'running', 'cancelling'].includes(archiveSnap.value.phase),
)
const isAnyRunning = computed(
  () => isDownloadRunning.value || isArchiveRunning.value || automationSnap.value.running,
)

const runningPillLabel = computed(() => {
  if (isDownloadRunning.value) {
    return downloadSnap.value.media?.title || t('topbar.runningDownload')
  }
  if (isArchiveRunning.value) return t('topbar.runningArchive')
  return t('topbar.runningPipeline')
})

function showToast(ok: boolean, text: string) {
  toast.value = { ok, text }
  if (toastTimer !== null) window.clearTimeout(toastTimer)
  toastTimer = window.setTimeout(() => {
    toast.value = null
  }, 3500)
}

function selectNav(key: NavKey) {
  activeNav.value = key
  mobileDrawerOpen.value = false
}

function onRunningPillClick() {
  if (isDownloadRunning.value) selectNav('download')
  else if (isArchiveRunning.value) selectNav('archive')
  else selectNav('scheduler')
}

async function fetchProfiles() {
  try {
    const doc = await callBackend<WorkspaceRulesDocument>('GetWorkspaceRules')
    profileOptions.value = doc.profiles.map((p) => p.id)
  } catch {
    // ignore if rules not yet configured
  }
}

async function fetchHistory() {
  historyLoading.value = true
  try {
    taskHistory.value = await callBackend<TaskHistoryResponse>('GetTaskHistory')
  } catch (err) {
    showToast(false, formatError(err))
  } finally {
    historyLoading.value = false
  }
}

async function bootstrap() {
  historyLoading.value = true
  try {
    const [info, cfg, dl, arc, tc, auto, hist, logs] = await Promise.all([
      callBackend<SystemInfo>('GetSystemInfo'),
      callBackend<BaseConfig>('GetConfig'),
      callBackend<DownloadSnapshot>('GetDownloadSnapshot'),
      callBackend<ArchiveSnapshot>('GetArchiveSnapshot'),
      callBackend<ToolchainSnapshot>('GetToolchainSnapshot'),
      callBackend<AutomationSnapshot>('GetAutomationSnapshot'),
      callBackend<TaskHistoryResponse>('GetTaskHistory').catch(() => taskHistory.value),
      callBackend<AppLogEntry[]>('GetAppLogs').catch(() => []),
    ])
    systemInfo.value = info
    baseConfig.value = cfg
    downloadSnap.value = dl
    archiveSnap.value = arc
    toolchainSnap.value = tc
    automationSnap.value = auto
    taskHistory.value = hist
    appLogs.value = logs || []
    applyLocale(cfg.language || 'zh-CN')
    applyTheme(cfg.theme || 'dark')
    void fetchProfiles()
  } catch (err) {
    showToast(false, formatError(err))
  } finally {
    historyLoading.value = false
  }
}

async function handleSaveConfig(next: BaseConfig) {
  savingConfig.value = true
  try {
    const saved = await callBackend<BaseConfig>('UpdateConfig', next)
    baseConfig.value = saved
    applyLocale(saved.language)
    applyTheme(saved.theme)
    showToast(true, t('settings.savedNotice'))
  } catch (err) {
    showToast(false, formatError(err))
    throw err
  } finally {
    savingConfig.value = false
  }
}

async function toggleLanguage() {
  const nextLang = baseConfig.value.language === 'en-US' ? 'zh-CN' : 'en-US'
  applyLocale(nextLang)
  const nextCfg: BaseConfig = { ...baseConfig.value, language: nextLang }
  baseConfig.value = nextCfg
  try {
    const saved = await callBackend<BaseConfig>('UpdateConfig', nextCfg)
    baseConfig.value = saved
  } catch (err) {
    showToast(false, formatError(err))
  }
}

async function setThemeQuick(nextTheme: BaseConfig['theme']) {
  if (baseConfig.value.theme === nextTheme) return
  applyTheme(nextTheme)
  const nextCfg: BaseConfig = { ...baseConfig.value, theme: nextTheme }
  baseConfig.value = nextCfg
  try {
    const saved = await callBackend<BaseConfig>('UpdateConfig', nextCfg)
    baseConfig.value = saved
  } catch (err) {
    showToast(false, formatError(err))
  }
}

async function handleDeleteHistory(id: string) {
  try {
    await callBackend('DeleteTaskHistory', id)
    await fetchHistory()
    showToast(true, t('overview.recordDeleted'))
  } catch (err) {
    showToast(false, formatError(err))
  }
}

async function handleClearHistory() {
  try {
    await callBackend('ClearTaskHistory')
    await fetchHistory()
    showToast(true, t('overview.historyCleared'))
  } catch (err) {
    showToast(false, formatError(err))
  }
}

async function handleTriggerPipeline() {
  try {
    automationSnap.value = await callBackend<AutomationSnapshot>('TriggerPipelineNow')
    selectNav('scheduler')
  } catch (err) {
    showToast(false, formatError(err))
  }
}

async function handleStopDownload() {
  try {
    downloadSnap.value = await callBackend<DownloadSnapshot>('CancelDownload')
  } catch (err) {
    showToast(false, formatError(err))
  }
}

async function handleStopArchive() {
  try {
    archiveSnap.value = await callBackend<ArchiveSnapshot>('CancelArchive')
  } catch (err) {
    showToast(false, formatError(err))
  }
}

async function handleStopPipeline() {
  try {
    automationSnap.value = await callBackend<AutomationSnapshot>('CancelPipeline')
  } catch (err) {
    showToast(false, formatError(err))
  }
}

async function handleClearLogs() {
  try {
    await callBackend('ClearAppLogs')
    appLogs.value = []
  } catch (err) {
    showToast(false, formatError(err))
  }
}

async function handleRulesSaved() {
  await fetchProfiles()
  try {
    downloadSnap.value = await callBackend<DownloadSnapshot>('ReloadDownloads')
  } catch {
    // ignore
  }
}

async function handlePickPath(
  kind: 'directory' | 'file',
  currentPath: string,
  cb: (p: string) => void,
) {
  if (isDesktopRuntime()) {
    try {
      const selected = await callBackend<string>('ChooseNativePath', { kind, defaultPath: currentPath })
      if (selected) cb(selected)
    } catch (err) {
      showToast(false, formatError(err))
    }
    return
  }
  pathModalKind.value = kind
  pathModalInitial.value = currentPath
  pathModalCallback = cb
  pathModalOpen.value = true
}

function onPathSelected(p: string) {
  pathModalOpen.value = false
  if (pathModalCallback) {
    pathModalCallback(p)
    pathModalCallback = null
  }
}

onMounted(() => {
  void bootstrap()
  unsubscribers.push(
    subscribeBackendEvent<DownloadSnapshot>('state:download', (snap) => {
      downloadSnap.value = snap
    }),
    subscribeBackendEvent<ArchiveSnapshot>('state:archive', (snap) => {
      archiveSnap.value = snap
    }),
    subscribeBackendEvent<ToolchainSnapshot>('state:toolchain', (snap) => {
      toolchainSnap.value = snap
    }),
    subscribeBackendEvent<AutomationSnapshot>('state:automation', (snap) => {
      automationSnap.value = snap
    }),
    subscribeBackendEvent<TaskHistoryResponse>('state:history', (hist) => {
      taskHistory.value = hist
    }),
    subscribeBackendEvent<AppLogEntry>('log:entry', (entry) => {
      appLogs.value.push(entry)
      if (appLogs.value.length > 2000) {
        appLogs.value.splice(0, appLogs.value.length - 2000)
      }
    }),
  )
})

onUnmounted(() => {
  unsubscribers.forEach((off) => off())
})
</script>

<template>
  <div class="flex h-full flex-col overflow-hidden">
    <!-- Sticky Top AppBar (h-16 / 64px) -->
    <header
      class="sticky top-0 z-30 flex h-16 shrink-0 items-center justify-between gap-3 px-4 md:px-6"
      style="
        background-color: var(--bg-surface-1);
        border-bottom: 1px solid var(--border-hairline);
      "
    >
      <!-- Left: Sidebar Toggle & Brand Lockup -->
      <div class="flex min-w-0 items-center gap-3">
        <button
          type="button"
          class="flex h-10 w-10 items-center justify-center rounded-lg transition-colors md:hidden"
          style="background-color: var(--bg-surface-2); color: var(--text-primary)"
          :title="t('topbar.toggleSidebar')"
          @click="mobileDrawerOpen = !mobileDrawerOpen"
        >
          <Menu class="h-5 w-5" />
        </button>

        <button
          type="button"
          class="hidden h-10 w-10 cursor-pointer items-center justify-center rounded-lg transition-colors md:flex"
          style="background-color: var(--bg-surface-2); color: var(--text-primary)"
          :title="t('topbar.toggleSidebar')"
          @click="sidebarCollapsed = !sidebarCollapsed"
        >
          <PanelLeftOpen v-if="sidebarCollapsed" class="h-5 w-5" />
          <PanelLeftClose v-else class="h-5 w-5" />
        </button>

        <div
          class="flex min-w-0 cursor-pointer items-center gap-2.5"
          @click="selectNav('overview')"
        >
          <AppLogo :size="36" />
          <div class="flex min-w-0 items-center gap-2">
            <span
              class="truncate text-lg font-bold tracking-tight"
              style="color: var(--text-heading)"
            >
              Youtube
            </span>
            <span
              class="rounded-md px-1.5 py-0.5 text-xs font-bold tracking-wide text-white"
              style="background-color: var(--accent)"
            >
              DL
            </span>
            <span
              class="font-mono-num hidden rounded-md px-2 py-0.5 text-xs font-medium sm:inline-block"
              style="background-color: var(--bg-surface-2); color: var(--text-muted)"
            >
              v{{ systemInfo.version }}
            </span>
          </div>
        </div>
      </div>

      <!-- Right: Live Running Pill + Lang | Theme Pill -->
      <div class="flex shrink-0 items-center gap-2.5">
        <button
          v-if="isAnyRunning"
          type="button"
          class="hidden cursor-pointer items-center gap-2 rounded-full px-3.5 py-1.5 text-xs font-medium transition-colors sm:inline-flex"
          style="
            background-color: var(--primary-soft);
            color: var(--primary);
            border: 1px solid rgba(33, 150, 243, 0.28);
          "
          @click="onRunningPillClick"
        >
          <span class="h-2 w-2 animate-pulse rounded-full" style="background-color: var(--status-ok)" />
          <span class="max-w-[160px] truncate">{{ runningPillLabel }}</span>
        </button>

        <div
          class="flex items-center gap-1 rounded-full p-1"
          style="
            background-color: var(--bg-surface-2);
            border: 1px solid var(--border-hairline);
          "
        >
          <button
            type="button"
            class="flex h-8 cursor-pointer items-center gap-1.5 rounded-full px-3 text-xs font-semibold transition-colors"
            style="color: var(--text-primary)"
            :title="t('topbar.langSwitch')"
            @click="toggleLanguage"
          >
            <Languages class="h-3.5 w-3.5" style="color: var(--primary)" />
            <span>{{ baseConfig.language === 'en-US' ? 'EN' : t('topbar.langZh') }}</span>
          </button>

          <span class="h-4 w-px" style="background-color: var(--border-hairline)" />

          <div class="flex items-center gap-0.5">
            <button
              type="button"
              class="flex h-8 cursor-pointer items-center gap-1 rounded-full px-2.5 text-xs font-medium transition-colors"
              :style="
                baseConfig.theme === 'light'
                  ? { backgroundColor: 'var(--accent)', color: '#ffffff' }
                  : { color: 'var(--text-secondary)' }
              "
              :title="t('topbar.themeLight')"
              @click="setThemeQuick('light')"
            >
              <Sun class="h-3.5 w-3.5" />
              <span class="hidden lg:inline">{{ t('topbar.themeLight') }}</span>
            </button>
            <button
              type="button"
              class="flex h-8 cursor-pointer items-center gap-1 rounded-full px-2.5 text-xs font-medium transition-colors"
              :style="
                baseConfig.theme === 'dark'
                  ? { backgroundColor: 'var(--accent)', color: '#ffffff' }
                  : { color: 'var(--text-secondary)' }
              "
              :title="t('topbar.themeDark')"
              @click="setThemeQuick('dark')"
            >
              <Moon class="h-3.5 w-3.5" />
              <span class="hidden lg:inline">{{ t('topbar.themeDark') }}</span>
            </button>
            <button
              type="button"
              class="flex h-8 cursor-pointer items-center gap-1 rounded-full px-2.5 text-xs font-medium transition-colors"
              :style="
                baseConfig.theme === 'system'
                  ? { backgroundColor: 'var(--accent)', color: '#ffffff' }
                  : { color: 'var(--text-secondary)' }
              "
              :title="t('topbar.themeSystem')"
              @click="setThemeQuick('system')"
            >
              <Monitor class="h-3.5 w-3.5" />
              <span class="hidden xl:inline">{{ t('topbar.themeSystem') }}</span>
            </button>
          </div>
        </div>
      </div>
    </header>

    <!-- Body Shell -->
    <div class="relative flex min-h-0 flex-1 overflow-hidden">
      <!-- Mobile Drawer Backdrop -->
      <div
        v-if="mobileDrawerOpen"
        class="fixed inset-0 z-40 bg-black/50 backdrop-blur-[1px] md:hidden"
        @click="mobileDrawerOpen = false"
      />

      <!-- Mobile Slide-Over Sidebar -->
      <aside
        v-if="mobileDrawerOpen"
        class="fixed inset-y-0 left-0 z-50 flex w-[260px] flex-col p-4 md:hidden"
        style="
          background-color: var(--bg-surface-1);
          border-right: 1px solid var(--border-hairline);
          box-shadow: var(--shadow-card);
        "
      >
        <div class="mb-4 flex items-center justify-between px-1">
          <div class="flex items-center gap-2">
            <AppLogo :size="32" />
            <span class="text-base font-bold" style="color: var(--text-heading)">
              Youtube DL
            </span>
          </div>
          <button
            type="button"
            class="flex h-8 w-8 items-center justify-center rounded-lg"
            style="color: var(--text-muted)"
            @click="mobileDrawerOpen = false"
          >
            <X class="h-5 w-5" />
          </button>
        </div>

        <nav class="flex flex-1 flex-col gap-1.5">
          <button
            v-for="item in navItems"
            :key="`mob-nav-${item.key}`"
            type="button"
            class="flex w-full items-center gap-3 rounded-xl px-3.5 py-2.5 text-sm font-medium transition-colors"
            :style="
              activeNav === item.key
                ? { backgroundColor: 'var(--accent-soft)', color: 'var(--accent-text)', fontWeight: '600' }
                : { color: 'var(--text-secondary)' }
            "
            @click="selectNav(item.key)"
          >
            <component
              :is="item.icon"
              class="h-5 w-5 shrink-0"
              :style="{ color: activeNav === item.key ? 'var(--accent)' : '' }"
            />
            <span class="truncate">{{ item.label }}</span>
            <span
              v-if="item.dot"
              class="ml-auto h-2 w-2 rounded-full"
              style="background-color: var(--status-ok)"
            />
          </button>
        </nav>
      </aside>

      <!-- Desktop Collapsible Sidebar (260px / 72px) -->
      <aside
        class="hidden shrink-0 flex-col py-4 transition-all duration-200 md:flex"
        :class="sidebarCollapsed ? 'w-[72px] px-2.5' : 'w-[260px] px-4'"
        style="
          background-color: var(--bg-surface-1);
          border-right: 1px solid var(--border-hairline);
        "
      >
        <nav class="flex flex-1 flex-col gap-1.5">
          <button
            v-for="item in navItems"
            :key="item.key"
            type="button"
            class="relative flex w-full cursor-pointer items-center rounded-xl py-2.5 text-sm font-medium transition-colors"
            :class="sidebarCollapsed ? 'justify-center px-2' : 'gap-3 px-3.5'"
            :style="
              activeNav === item.key
                ? { backgroundColor: 'var(--accent-soft)', color: 'var(--accent-text)', fontWeight: '600' }
                : { color: 'var(--text-secondary)' }
            "
            :title="sidebarCollapsed ? item.label : ''"
            @click="selectNav(item.key)"
          >
            <component
              :is="item.icon"
              class="h-5 w-5 shrink-0"
              :style="{ color: activeNav === item.key ? 'var(--accent)' : '' }"
            />
            <span v-if="!sidebarCollapsed" class="truncate">{{ item.label }}</span>
            <span
              v-if="item.dot"
              class="h-2 w-2 rounded-full"
              :class="sidebarCollapsed ? 'absolute right-2 top-2' : 'ml-auto'"
              style="background-color: var(--status-ok)"
            />
          </button>
        </nav>

        <div
          v-if="!sidebarCollapsed"
          class="font-mono-num mt-4 flex items-center justify-between rounded-xl px-3.5 py-2.5 text-xs"
          style="background-color: var(--bg-surface-2); color: var(--text-muted)"
        >
          <span>{{ systemInfo.mode === 'desktop' ? 'DESKTOP' : 'SERVER' }}</span>
          <span>v{{ systemInfo.version }}</span>
        </div>
      </aside>

      <!-- Full-Width Main Workspace (NO max-w-* cap) -->
      <main class="min-w-0 w-full flex-1 overflow-y-auto p-4 md:p-6">
        <TaskOverviewView
          v-if="activeNav === 'overview'"
          :history="taskHistory"
          :loading="historyLoading"
          :automation="automationSnap"
          :running="isAnyRunning"
          @refresh="fetchHistory"
          @trigger-pipeline="handleTriggerPipeline"
          @open-download="selectNav('download')"
          @delete-record="handleDeleteHistory"
          @clear-history="handleClearHistory"
        />
        <DownloadCenterView
          v-else-if="activeNav === 'download'"
          v-model:snapshot="downloadSnap"
          :pipeline-running="automationSnap.running"
          :profile-options="profileOptions"
          @open-settings="selectNav('settings')"
          @notify="showToast"
        />
        <ArchiveBackupView
          v-else-if="activeNav === 'archive'"
          v-model:snapshot="archiveSnap"
          :download-running="isDownloadRunning"
          @notify="showToast"
        />
        <SchedulerView
          v-else-if="activeNav === 'scheduler'"
          v-model:automation="automationSnap"
          :base-config="baseConfig"
          @save-config="handleSaveConfig"
          @notify="showToast"
        />
        <SettingsView
          v-else-if="activeNav === 'settings'"
          v-model:toolchain="toolchainSnap"
          :base-config="baseConfig"
          @save-config="handleSaveConfig"
          @pick-path="handlePickPath"
          @rules-saved="handleRulesSaved"
          @notify="showToast"
        />
        <SystemView
          v-else-if="activeNav === 'system'"
          :base-config="baseConfig"
          :saving="savingConfig"
          @save-config="handleSaveConfig"
        />
        <LogsView
          v-else
          :logs="appLogs"
          @clear-logs="handleClearLogs"
        />
      </main>
    </div>

    <!-- Cross-Page Floating Task Progress Card -->
    <TaskProgressFab
      :download="downloadSnap"
      :archive="archiveSnap"
      :automation="automationSnap"
      :active-nav="activeNav"
      @navigate="selectNav"
      @stop-download="handleStopDownload"
      @stop-archive="handleStopArchive"
      @stop-pipeline="handleStopPipeline"
    />

    <!-- Dual-Mode Path Browser Modal -->
    <PathBrowserModal
      :open="pathModalOpen"
      :kind="pathModalKind"
      :initial-path="pathModalInitial"
      @close="pathModalOpen = false"
      @select="onPathSelected"
    />

    <!-- Toast Notification -->
    <Transition
      enter-active-class="transition duration-200 ease-out"
      enter-from-class="-translate-y-3 opacity-0"
      enter-to-class="translate-y-0 opacity-100"
      leave-active-class="transition duration-150 ease-in"
      leave-from-class="translate-y-0 opacity-100"
      leave-to-class="-translate-y-3 opacity-0"
    >
      <div
        v-if="toast"
        class="panel fixed left-1/2 top-20 z-50 flex max-w-lg -translate-x-1/2 items-center gap-2.5 px-4 py-2.5 text-sm font-medium"
        :style="{
          borderColor: toast.ok ? 'var(--status-ok)' : 'var(--status-err)',
          color: toast.ok ? 'var(--status-ok)' : 'var(--status-err)',
        }"
      >
        <CheckCircle2 v-if="toast.ok" class="h-4 w-4 shrink-0" />
        <AlertCircle v-else class="h-4 w-4 shrink-0" />
        <span class="truncate">{{ toast.text }}</span>
      </div>
    </Transition>
  </div>
</template>
