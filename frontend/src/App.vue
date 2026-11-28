<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  Download,
  HardDriveUpload,
  Workflow,
  Wrench,
  SlidersHorizontal,
  Sun,
  Moon,
  Languages,
} from 'lucide-vue-next'
import DownloadView from './views/DownloadView.vue'
import ArchiveHygieneView from './views/ArchiveHygieneView.vue'
import AutomationGitView from './views/AutomationGitView.vue'
import ToolchainView from './views/ToolchainView.vue'
import SettingsView from './views/SettingsView.vue'
import PathBrowserModal from './components/PathBrowserModal.vue'
import { callBackend, subscribeBackendEvent } from './api/client'
import { applyLocale, applyTheme } from './i18n'
import type {
  ArchiveSnapshot,
  AutomationSnapshot,
  BaseConfig,
  DownloadSnapshot,
  SystemInfo,
  ToolchainSnapshot,
} from './types'

const { t } = useI18n()
type NavKey = 'download' | 'archive' | 'automation' | 'toolchain' | 'settings'
const activeNav = ref<NavKey>('download')
const settingsInitialTab = ref<'sources' | 'git' | null>(null)

const systemInfo = ref<SystemInfo | null>(null)
const baseConfig = ref<BaseConfig>({
  language: 'zh-CN',
  theme: 'light',
  log_level: 'info',
  log_retention_days: 7,
  server_port: 8080,
  work_dir: '',
  cookie_file: 'cookies.txt',
  proxy: { enabled: false, url: '' },
  download: { output_dir: 'video', archive_filename: 'archive.txt', output_template: '%(upload_date>%Y)s/%(upload_date)s/%(id)s.%(ext)s' },
  webdav: { enabled: false, url: '', username: '', password: '', remote_path: '/', full_sha256_verify: false },
  git: { enabled: false, remote_name: 'origin', remote_url: '', branch: 'main', auth_mode: 'token', token: '', username: '', password: '', ssh_key_path: '', author_name: '', author_email: '', commit_template: '更新 {{date}}', max_file_size_mb: 50 },
  toolchain: { ytdlp_path: '', ffmpeg_path: '', ffprobe_path: '', node_path: '', git_path: '', github_mirror: '' },
  schedule: { enabled: false, mode: 'daily', daily_time: '03:00', week_days: [0], cron_expr: '0 3 * * *', steps: { update_ytdlp: false, download: true, clean_noise: true, archive_webdav: true, git_sync: true } },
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
  remoteRoot: '',
  webdav: { configured: false, online: false, status: 'standby', url: '', remotePath: '/', pathNormalized: false, message: '', latencyMs: 0 },
  extensions: ['.mkv', '.mp4', '.webm'],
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
  managedDir: '',
  checking: false,
  updating: false,
  tools: [],
  logs: [],
})

const automationSnap = ref<AutomationSnapshot>({
  revision: 0,
  enabled: false,
  effectiveCron: '0 3 * * *',
  nextRuns: [],
  running: false,
  currentRun: null,
  history: [],
})

const fsModal = ref<{
  open: boolean
  kind: 'directory' | 'file'
  initialPath: string
  callback: ((p: string) => void) | null
}>({
  open: false,
  kind: 'directory',
  initialPath: '',
  callback: null,
})

const unsubscribers: Array<() => void> = []

async function bootstrap() {
  const [sys, cfg, dl, arc, tc, auto] = await Promise.all([
    callBackend<SystemInfo>('GetSystemInfo'),
    callBackend<BaseConfig>('GetConfig'),
    callBackend<DownloadSnapshot>('GetDownloadSnapshot'),
    callBackend<ArchiveSnapshot>('GetArchiveSnapshot'),
    callBackend<ToolchainSnapshot>('GetToolchainSnapshot'),
    callBackend<AutomationSnapshot>('GetAutomationSnapshot'),
  ])
  systemInfo.value = sys
  baseConfig.value = cfg
  downloadSnap.value = dl
  archiveSnap.value = arc
  toolchainSnap.value = tc
  automationSnap.value = auto

  applyLocale(cfg.language)
  applyTheme(cfg.theme)
}

onMounted(() => {
  void bootstrap()

  unsubscribers.push(
    subscribeBackendEvent<DownloadSnapshot>('state:download', (next) => {
      if (next.revision >= downloadSnap.value.revision) downloadSnap.value = next
    }),
    subscribeBackendEvent<ArchiveSnapshot>('state:archive', (next) => {
      if (next.revision >= archiveSnap.value.revision) archiveSnap.value = next
    }),
    subscribeBackendEvent<ToolchainSnapshot>('state:toolchain', (next) => {
      if (next.revision >= toolchainSnap.value.revision) toolchainSnap.value = next
    }),
    subscribeBackendEvent<AutomationSnapshot>('state:automation', (next) => {
      if (next.revision >= automationSnap.value.revision) automationSnap.value = next
    }),
  )
})

onUnmounted(() => {
  unsubscribers.forEach((fn) => fn())
})

async function persistBaseConfig(next: BaseConfig) {
  const saved = await callBackend<BaseConfig>('UpdateConfig', next)
  baseConfig.value = saved
  applyLocale(saved.language)
  applyTheme(saved.theme)
  const [dl, tc] = await Promise.all([
    callBackend<DownloadSnapshot>('GetDownloadSnapshot'),
    callBackend<ToolchainSnapshot>('GetToolchainSnapshot'),
  ])
  downloadSnap.value = dl
  toolchainSnap.value = tc
}

async function toggleLanguage() {
  const nextLang = baseConfig.value.language === 'zh-CN' ? 'en-US' : 'zh-CN'
  await persistBaseConfig({ ...baseConfig.value, language: nextLang })
}

async function toggleTheme() {
  const nextTheme = baseConfig.value.theme === 'dark' ? 'light' : 'dark'
  await persistBaseConfig({ ...baseConfig.value, theme: nextTheme })
}

async function pickPathDualMode(
  kind: 'directory' | 'file',
  currentPath: string,
  cb: (p: string) => void,
) {
  if (systemInfo.value?.mode === 'desktop') {
    try {
      const selected = await callBackend<string>('ChooseNativePath', { kind, currentPath })
      if (selected) cb(selected)
      return
    } catch {
      // Fallback to server modal
    }
  }
  fsModal.value = {
    open: true,
    kind,
    initialPath: currentPath || baseConfig.value.work_dir,
    callback: cb,
  }
}

async function triggerFullPipeline() {
  activeNav.value = 'automation'
  automationSnap.value = await callBackend<AutomationSnapshot>('TriggerPipelineNow')
}

const navItems = [
  { id: 'download' as const, num: '01', icon: Download },
  { id: 'archive' as const, num: '02', icon: HardDriveUpload },
  { id: 'automation' as const, num: '03', icon: Workflow },
  { id: 'toolchain' as const, num: '04', icon: Wrench },
  { id: 'settings' as const, num: '05', icon: SlidersHorizontal },
]
</script>

<template>
  <div class="flex h-screen w-screen flex-col overflow-hidden md:flex-row">
    <!-- Left Mechanical Navigation Rail -->
    <aside class="flex shrink-0 flex-col justify-between border-b border-[var(--border-hairline)] bg-[var(--bg-surface-1)] md:w-56 md:border-b-0 md:border-r">
      <div>
        <div class="flex items-center justify-between border-b border-[var(--border-hairline)] px-4 py-3.5">
          <div>
            <div class="flex items-center gap-2 font-mono-num text-xs font-medium tracking-widest">
              <span class="led-dot bg-[var(--signal-orange)]" />
              {{ t('app.brand') }}
            </div>
            <div class="mt-0.5 text-[11px] text-[var(--text-muted)]">{{ t('app.subtitle') }}</div>
          </div>
        </div>

        <nav class="flex flex-row gap-1 overflow-x-auto p-2 md:flex-col">
          <button
            v-for="item in navItems"
            :key="item.id"
            type="button"
            class="flex items-center gap-2.5 rounded-[3px] px-3 py-2 text-left text-xs transition-colors"
            :class="
              activeNav === item.id
                ? 'bg-[var(--bg-surface-2)] font-medium text-[var(--text-primary)] border border-[var(--border-hairline)]'
                : 'text-[var(--text-secondary)] hover:bg-[var(--bg-surface-hover)] hover:text-[var(--text-primary)]'
            "
            @click="activeNav = item.id"
          >
            <span class="font-mono-num text-[10px] text-[var(--text-muted)]">{{ item.num }}</span>
            <component :is="item.icon" :size="15" :stroke-width="1.6" />
            <span class="flex-1 truncate">{{ t(`nav.${item.id}`) }}</span>
            <span
              v-if="
                (item.id === 'download' && downloadSnap.phase === 'running') ||
                (item.id === 'archive' && ['inspecting', 'running'].includes(archiveSnap.phase)) ||
                (item.id === 'automation' && automationSnap.running) ||
                (item.id === 'toolchain' && toolchainSnap.updating)
              "
              class="led-dot led-running"
            />
          </button>
        </nav>
      </div>

      <div class="hidden space-y-2 border-t border-[var(--border-hairline)] p-3 md:block">
        <div
          v-if="systemInfo"
          class="deck-slot flex items-center justify-between px-2.5 py-1.5 font-mono-num text-[10px] text-[var(--text-secondary)]"
          :title="systemInfo.paths.dataDir"
        >
          <span>
            {{ systemInfo.mode === 'desktop' ? t('app.modeDesktop') : t('app.modeServer') }}
            · {{ systemInfo.version }}
          </span>
          <span class="led-dot led-ready" />
        </div>

        <div class="grid grid-cols-2 gap-1.5">
          <button type="button" class="deck-btn !px-2 !py-1 !text-xs" @click="toggleLanguage">
            <Languages :size="13" :stroke-width="1.6" />
            {{ baseConfig.language === 'zh-CN' ? '中文' : 'EN' }}
          </button>
          <button type="button" class="deck-btn !px-2 !py-1 !text-xs" @click="toggleTheme">
            <Sun v-if="baseConfig.theme !== 'dark'" :size="13" :stroke-width="1.6" />
            <Moon v-else :size="13" :stroke-width="1.6" />
            {{ baseConfig.theme === 'dark' ? 'DARK' : 'LIGHT' }}
          </button>
        </div>
      </div>
    </aside>

    <!-- Main Canvas: Unified 100% viewport vertical adaptation across all 5 views -->
    <main class="flex min-h-0 flex-1 flex-col overflow-hidden p-4 md:p-5">
      <div class="mx-auto flex h-full min-h-0 w-full max-w-7xl flex-col">
        <DownloadView
          v-if="activeNav === 'download'"
          :snapshot="downloadSnap"
          :pipeline-running="automationSnap.running"
          @update:snapshot="downloadSnap = $event"
          @open-settings="settingsInitialTab = 'sources'; activeNav = 'settings'"
          @trigger-pipeline="triggerFullPipeline"
        />

        <ArchiveHygieneView
          v-else-if="activeNav === 'archive'"
          :snapshot="archiveSnap"
          :download-running="downloadSnap.phase === 'running'"
          @update:snapshot="archiveSnap = $event"
        />

        <AutomationGitView
          v-else-if="activeNav === 'automation'"
          :automation="automationSnap"
          :base-config="baseConfig"
          @update:automation="automationSnap = $event"
          @save-base-config="persistBaseConfig"
          @open-git-settings="settingsInitialTab = 'git'; activeNav = 'settings'"
        />

        <ToolchainView
          v-else-if="activeNav === 'toolchain'"
          :snapshot="toolchainSnap"
          @update:snapshot="toolchainSnap = $event"
          @pick-directory="(cb) => pickPathDualMode('directory', '', cb)"
          @pick-file="(cur, cb) => pickPathDualMode('file', cur, cb)"
        />

        <SettingsView
          v-else
          :base-config="baseConfig"
          :initial-section="settingsInitialTab"
          @save-base-config="persistBaseConfig"
          @pick-path="pickPathDualMode"
          @rules-saved="bootstrap"
          @consumed-initial-section="settingsInitialTab = null"
        />
      </div>
    </main>

    <PathBrowserModal
      :open="fsModal.open"
      :kind="fsModal.kind"
      :initial-path="fsModal.initialPath"
      @close="fsModal.open = false"
      @select="(p) => { fsModal.open = false; fsModal.callback?.(p) }"
    />
  </div>
</template>
