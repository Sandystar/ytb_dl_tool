<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  Plus,
  Trash2,
  Save,
  ShieldCheck,
  FolderOpen,
  Search,
  PlugZap,
  GitBranch,
} from 'lucide-vue-next'
import { callBackend, formatError } from '../api/client'
import type {
  BaseConfig,
  FilterProfileDTO,
  GitStatusSnapshot,
  KeywordGroupDTO,
  SourceGroupDTO,
  WebDAVStatus,
  WorkspaceRulesDocument,
  WorkspaceRulesPayload,
} from '../types'

const props = defineProps<{
  baseConfig: BaseConfig
  initialSection?: 'sources' | 'git' | null
}>()

const emit = defineEmits<{
  (e: 'saveBaseConfig', next: BaseConfig): Promise<void>
  (e: 'pickPath', kind: 'directory' | 'file', current: string, cb: (p: string) => void): void
  (e: 'rulesSaved'): void
  (e: 'consumedInitialSection'): void
}>()

const { t } = useI18n()
type SectionId = 'sources' | 'keywords' | 'profiles' | 'ytdlp' | 'git' | 'system'
const activeSec = ref<SectionId>(props.initialSection ?? 'sources')

watch(
  () => props.initialSection,
  (sec) => {
    if (sec) {
      activeSec.value = sec
      emit('consumedInitialSection')
    }
  },
  { immediate: true },
)

const busy = ref(false)
const notice = ref('')
const errNotice = ref('')
const detectedOriginUrl = ref('')

// Workspace Business Rules state
const sources = ref<SourceGroupDTO[]>([])
const groups = ref<KeywordGroupDTO[]>([])
const profiles = ref<FilterProfileDTO[]>([])
const ytDlpConf = ref('')
const sourceSearch = ref('')
const selectedGroupIdx = ref(0)
const selectedProfileIdx = ref(0)
const rulesDirty = ref(false)

function cloneBaseConfigSafe(src: BaseConfig): BaseConfig {
  return {
    language: src.language ?? 'zh-CN',
    theme: src.theme ?? 'light',
    log_level: src.log_level ?? 'info',
    log_retention_days: src.log_retention_days ?? 7,
    server_port: src.server_port ?? 8080,
    work_dir: src.work_dir ?? '',
    cookie_file: src.cookie_file ?? 'cookies.txt',
    proxy: {
      enabled: Boolean(src.proxy?.enabled),
      url: src.proxy?.url ?? '',
    },
    download: {
      output_dir: src.download?.output_dir ?? 'video',
      archive_filename: src.download?.archive_filename ?? 'archive.txt',
      output_template: src.download?.output_template ?? '%(upload_date>%Y)s/%(upload_date)s/%(id)s.%(ext)s',
    },
    webdav: {
      enabled: Boolean(src.webdav?.enabled),
      url: src.webdav?.url ?? '',
      username: src.webdav?.username ?? '',
      password: src.webdav?.password ?? '',
      password_set: src.webdav?.password_set,
      remote_path: src.webdav?.remote_path ?? '/',
      full_sha256_verify: Boolean(src.webdav?.full_sha256_verify),
    },
    git: {
      enabled: Boolean(src.git?.enabled),
      remote_name: src.git?.remote_name ?? 'origin',
      remote_url: src.git?.remote_url ?? '',
      branch: src.git?.branch ?? 'main',
      auth_mode: src.git?.auth_mode ?? 'token',
      token: src.git?.token ?? '',
      token_set: src.git?.token_set,
      username: src.git?.username ?? '',
      password: src.git?.password ?? '',
      password_set: src.git?.password_set,
      ssh_key_path: src.git?.ssh_key_path ?? '',
      author_name: src.git?.author_name ?? '',
      author_email: src.git?.author_email ?? '',
      commit_template: src.git?.commit_template ?? '更新 {{date}}',
      max_file_size_mb: src.git?.max_file_size_mb ?? 50,
    },
    toolchain: {
      ytdlp_path: src.toolchain?.ytdlp_path ?? '',
      ffmpeg_path: src.toolchain?.ffmpeg_path ?? '',
      ffprobe_path: src.toolchain?.ffprobe_path ?? '',
      node_path: src.toolchain?.node_path ?? '',
      git_path: src.toolchain?.git_path ?? '',
      github_mirror: src.toolchain?.github_mirror ?? '',
    },
    schedule: {
      enabled: Boolean(src.schedule?.enabled),
      mode: src.schedule?.mode ?? 'daily',
      daily_time: src.schedule?.daily_time ?? '03:00',
      week_days: [...(src.schedule?.week_days ?? [0])],
      cron_expr: src.schedule?.cron_expr ?? '0 3 * * *',
      steps: {
        update_ytdlp: Boolean(src.schedule?.steps?.update_ytdlp),
        download: src.schedule?.steps?.download ?? true,
        clean_noise: src.schedule?.steps?.clean_noise ?? true,
        archive_webdav: src.schedule?.steps?.archive_webdav ?? true,
        git_sync: src.schedule?.steps?.git_sync ?? true,
      },
    },
  }
}

const sysDraft = reactive<BaseConfig>(cloneBaseConfigSafe(props.baseConfig))

watch(
  () => props.baseConfig,
  (next) => {
    const fresh = cloneBaseConfigSafe(next)
    Object.assign(sysDraft, fresh)
  },
  { deep: true },
)

async function loadRules() {
  busy.value = true
  errNotice.value = ''
  try {
    const [doc, gs] = await Promise.all([
      callBackend<WorkspaceRulesDocument>('GetWorkspaceRules'),
      callBackend<GitStatusSnapshot>('GetGitStatus').catch(() => null),
    ])
    sources.value = doc.sources
    groups.value = doc.groups
    profiles.value = doc.profiles
    ytDlpConf.value = doc.ytDlpConf
    if (gs?.remoteUrl) {
      detectedOriginUrl.value = gs.remoteUrl
    }
    selectedGroupIdx.value = 0
    selectedProfileIdx.value = 0
    rulesDirty.value = false
  } catch (err) {
    errNotice.value = formatError(err)
  } finally {
    busy.value = false
  }
}

onMounted(() => {
  void loadRules()
})

const isBaseTomlSec = computed(() => activeSec.value === 'git' || activeSec.value === 'system')

const filteredSources = computed(() => {
  const q = sourceSearch.value.trim().toLowerCase()
  if (!q) return sources.value
  return sources.value.filter(
    (s) =>
      s.name.toLowerCase().includes(q) ||
      s.targets.some((tg) => `${tg.url} ${tg.outputDirectory} ${tg.profile}`.toLowerCase().includes(q)),
  )
})

const activeGroup = computed<KeywordGroupDTO | null>(() => groups.value[selectedGroupIdx.value] ?? null)
const activeProfile = computed<FilterProfileDTO | null>(() => profiles.value[selectedProfileIdx.value] ?? null)

function buildPayload(): WorkspaceRulesPayload {
  return {
    sources: sources.value,
    groups: groups.value,
    profiles: profiles.value,
    ytDlpConf: ytDlpConf.value,
  }
}

async function validateRules() {
  busy.value = true
  errNotice.value = ''
  notice.value = ''
  try {
    await callBackend('ValidateWorkspaceRules', buildPayload())
    notice.value = t('settings.validatedNotice')
  } catch (err) {
    errNotice.value = formatError(err)
  } finally {
    busy.value = false
  }
}

async function saveRules() {
  busy.value = true
  errNotice.value = ''
  notice.value = ''
  try {
    const doc = await callBackend<WorkspaceRulesDocument>('SaveWorkspaceRules', buildPayload())
    sources.value = doc.sources
    groups.value = doc.groups
    profiles.value = doc.profiles
    ytDlpConf.value = doc.ytDlpConf
    rulesDirty.value = false
    notice.value = t('settings.savedNotice')
    emit('rulesSaved')
  } catch (err) {
    errNotice.value = formatError(err)
  } finally {
    busy.value = false
  }
}

async function saveSystem() {
  busy.value = true
  errNotice.value = ''
  notice.value = ''
  try {
    await emit('saveBaseConfig', cloneBaseConfigSafe(sysDraft))
    notice.value = t('settings.savedNotice')
    await loadRules()
  } catch (err) {
    errNotice.value = formatError(err)
  } finally {
    busy.value = false
  }
}

async function testWebDAV() {
  busy.value = true
  errNotice.value = ''
  notice.value = ''
  try {
    const res = await callBackend<WebDAVStatus>('TestWebDAV', sysDraft.webdav)
    sysDraft.webdav.remote_path = res.remotePath
    if (res.online) {
      notice.value = `WebDAV OK: ${res.remotePath} (${res.latencyMs} ms)`
    } else {
      errNotice.value = res.message
    }
  } catch (err) {
    errNotice.value = formatError(err)
  } finally {
    busy.value = false
  }
}

async function testProxy() {
  busy.value = true
  errNotice.value = ''
  notice.value = ''
  try {
    notice.value = await callBackend<string>('TestProxy', sysDraft.proxy)
  } catch (err) {
    errNotice.value = formatError(err)
  } finally {
    busy.value = false
  }
}

async function testGitDraft() {
  busy.value = true
  errNotice.value = ''
  notice.value = ''
  try {
    notice.value = await callBackend<string>('TestGitConfig', sysDraft.git)
  } catch (err) {
    errNotice.value = formatError(err)
  } finally {
    busy.value = false
  }
}

function addSource() {
  sources.value.unshift({
    id: `src-${Date.now()}`,
    name: '',
    targets: [
      {
        id: `tgt-${Date.now()}`,
        url: 'https://www.youtube.com/',
        outputDirectory: '',
        profile: profiles.value[0]?.id ?? '',
        incremental: true,
      },
    ],
  })
  rulesDirty.value = true
}

function addTarget(s: SourceGroupDTO) {
  const prev = s.targets[s.targets.length - 1]
  s.targets.push({
    id: `tgt-${Date.now()}`,
    url: 'https://www.youtube.com/',
    outputDirectory: prev?.outputDirectory ?? '',
    profile: prev?.profile ?? '',
    incremental: prev?.incremental ?? true,
  })
  rulesDirty.value = true
}

function addKeywordGroup() {
  groups.value.push({
    id: `group_${groups.value.length + 1}`,
    terms: ['keyword'],
    caseSensitive: false,
    referencedBy: [],
    file: 'groups.toml',
  })
  selectedGroupIdx.value = groups.value.length - 1
  rulesDirty.value = true
}

function addFilterProfile() {
  profiles.value.push({
    id: `profile_${profiles.value.length + 1}`,
    extends: [],
    downloadConditions: '',
    includeGroups: [],
    excludeGroups: [],
    matchFilter: '',
    file: 'profiles.toml',
  })
  selectedProfileIdx.value = profiles.value.length - 1
  rulesDirty.value = true
}

function toggleExtend(prof: FilterProfileDTO, parentId: string) {
  const i = prof.extends.indexOf(parentId)
  if (i >= 0) prof.extends.splice(i, 1)
  else prof.extends.push(parentId)
  rulesDirty.value = true
}

function getGroupMode(prof: FilterProfileDTO, gid: string): 'none' | 'include' | 'exclude' {
  if (prof.includeGroups.includes(gid)) return 'include'
  if (prof.excludeGroups.includes(gid)) return 'exclude'
  return 'none'
}

function setGroupMode(prof: FilterProfileDTO, gid: string, mode: 'none' | 'include' | 'exclude') {
  prof.includeGroups = prof.includeGroups.filter((x) => x !== gid)
  prof.excludeGroups = prof.excludeGroups.filter((x) => x !== gid)
  if (mode === 'include') prof.includeGroups.push(gid)
  if (mode === 'exclude') prof.excludeGroups.push(gid)
  rulesDirty.value = true
}

const quickFlags = [
  { flag: '--no-write-playlist-metafiles', key: 'flag_no_playlist_meta' },
  { flag: '--embed-metadata', key: 'flag_embed_meta' },
  { flag: '--embed-thumbnail', key: 'flag_embed_thumb' },
  { flag: '--write-info-json', key: 'flag_write_info' },
  { flag: '--write-description', key: 'flag_write_desc' },
  { flag: '--write-thumbnail', key: 'flag_write_thumb' },
] as const

function hasFlag(flag: string): boolean {
  return ytDlpConf.value.split('\n').some((l) => l.trim() === flag)
}

function toggleQuickFlag(flag: string, checked: boolean) {
  const lines = ytDlpConf.value.split('\n').filter((l) => l.trim() !== flag)
  if (checked) lines.push(flag)
  ytDlpConf.value = lines.join('\n')
  rulesDirty.value = true
}

const gitAuthOptions = [
  { id: 'token' as const, key: 'authToken' },
  { id: 'basic' as const, key: 'authBasic' },
  { id: 'ssh' as const, key: 'authSsh' },
  { id: 'none' as const, key: 'authNone' },
]
</script>

<template>
  <div class="flex h-full min-h-0 flex-col gap-3">
    <!-- Pinned Header -->
    <header class="flex shrink-0 flex-wrap items-center justify-between gap-3">
      <div>
        <h1 class="text-lg font-medium tracking-tight">{{ t('settings.title') }}</h1>
        <p class="mt-0.5 text-xs text-[var(--text-secondary)]">{{ t('settings.subtitle') }}</p>
      </div>

      <div v-if="!isBaseTomlSec" class="flex items-center gap-2">
        <button type="button" class="deck-btn" :disabled="busy" @click="validateRules">
          <ShieldCheck :size="14" :stroke-width="1.6" />
          {{ t('settings.validateRulesBtn') }}
        </button>
        <button type="button" class="deck-btn deck-btn-primary" :disabled="busy" @click="saveRules">
          <Save :size="14" :stroke-width="1.6" />
          {{ t('settings.saveRulesBtn') }}
        </button>
      </div>

      <div v-else class="flex items-center gap-2">
        <button
          v-if="activeSec === 'git'"
          type="button"
          class="deck-btn"
          :disabled="busy"
          @click="testGitDraft"
        >
          <ShieldCheck :size="14" :stroke-width="1.6" />
          {{ t('settings.testGitBtn') }}
        </button>
        <button type="button" class="deck-btn deck-btn-primary" :disabled="busy" @click="saveSystem">
          <Save :size="14" :stroke-width="1.6" />
          {{ t('settings.saveSystemBtn') }}
        </button>
      </div>
    </header>

    <div v-if="errNotice" class="deck-panel shrink-0 border-[var(--fault-red)] bg-[var(--fault-red-soft)] px-3.5 py-2 text-xs text-[var(--fault-red)]">
      {{ errNotice }}
    </div>
    <div v-if="notice" class="deck-panel shrink-0 border-[var(--telemetry-green)] bg-[var(--telemetry-green-soft)] px-3.5 py-2 text-xs text-[var(--telemetry-green)]">
      {{ notice }}
    </div>

    <!-- Full-Viewport Adaptive Split Grid -->
    <div class="grid min-h-0 flex-1 grid-cols-1 gap-3 overflow-hidden lg:grid-cols-12">
      <!-- Secondary Nav -->
      <nav class="deck-panel flex shrink-0 flex-row gap-1 overflow-x-auto p-2 lg:col-span-3 lg:min-h-0 lg:flex-col lg:overflow-y-auto">
        <button
          v-for="item in ([
            ['sources', 'secSources'],
            ['keywords', 'secKeywords'],
            ['profiles', 'secProfiles'],
            ['ytdlp', 'secYtdlp'],
            ['git', 'secGit'],
            ['system', 'secSystem'],
          ] as const)"
          :key="item[0]"
          type="button"
          class="flex items-center justify-between rounded-[3px] px-3 py-2 text-left text-xs transition-colors"
          :class="
            activeSec === item[0]
              ? 'bg-[var(--signal-orange-soft)] font-medium text-[var(--signal-orange)]'
              : 'hover:bg-[var(--bg-surface-hover)] text-[var(--text-primary)]'
          "
          @click="notice = ''; errNotice = ''; activeSec = item[0]"
        >
          <span>{{ t(`settings.${item[1]}`) }}</span>
          <span v-if="!['git', 'system'].includes(item[0]) && rulesDirty" class="led-dot led-running" />
        </button>
      </nav>

      <!-- Editor Pane -->
      <section class="deck-panel flex min-h-0 flex-col overflow-hidden p-4 lg:col-span-9">
        <!-- 1. SOURCES EDITOR (sources.toml) -->
        <div v-if="activeSec === 'sources'" class="flex min-h-0 flex-1 flex-col gap-3">
          <div class="flex shrink-0 flex-wrap items-center justify-between gap-2">
            <div class="relative min-w-[200px] flex-1">
              <Search :size="14" :stroke-width="1.6" class="pointer-events-none absolute left-2.5 top-2 text-[var(--text-muted)]" />
              <input v-model="sourceSearch" type="search" :placeholder="t('common.search')" class="deck-input !py-1 !pl-8 !text-xs" />
            </div>
            <button type="button" class="deck-btn" @click="addSource">
              <Plus :size="14" :stroke-width="1.6" />
              {{ t('settings.addSourceBtn') }}
            </button>
          </div>
          <p class="shrink-0 text-[11px] text-[var(--text-muted)]">{{ t('settings.sourcesHint') }}</p>

          <div class="min-h-0 flex-1 space-y-3 overflow-y-auto pr-1">
            <div v-for="src in filteredSources" :key="src.id" class="deck-slot space-y-2 p-3">
              <div class="flex items-center gap-2">
                <input
                  v-model="src.name"
                  type="text"
                  :placeholder="t('settings.sourceName')"
                  class="deck-input !bg-[var(--bg-surface-1)] !py-1 font-medium"
                  @input="rulesDirty = true"
                />
                <button type="button" class="deck-btn !py-1 !text-xs" @click="addTarget(src)">
                  <Plus :size="13" :stroke-width="1.6" />
                  {{ t('settings.addTargetBtn') }}
                </button>
                <button
                  type="button"
                  class="deck-btn deck-btn-danger !px-2 !py-1"
                  @click="sources.splice(sources.indexOf(src), 1); rulesDirty = true"
                >
                  <Trash2 :size="13" :stroke-width="1.6" />
                </button>
              </div>

              <div class="space-y-1.5">
                <div
                  v-for="(tgt, tIdx) in src.targets"
                  :key="tgt.id"
                  class="grid grid-cols-1 gap-1.5 md:grid-cols-[1.5fr_1fr_130px_100px_32px]"
                >
                  <input
                    v-model="tgt.url"
                    type="text"
                    :placeholder="t('settings.targetUrl')"
                    class="deck-input !bg-[var(--bg-surface-1)] !py-1 font-mono-num !text-xs"
                    @input="rulesDirty = true"
                  />
                  <input
                    v-model="tgt.outputDirectory"
                    type="text"
                    :placeholder="t('settings.outputDir')"
                    class="deck-input !bg-[var(--bg-surface-1)] !py-1 font-mono-num !text-xs"
                    @input="rulesDirty = true"
                  />
                  <select
                    v-model="tgt.profile"
                    class="deck-input !bg-[var(--bg-surface-1)] !py-1 !text-xs"
                    @change="rulesDirty = true"
                  >
                    <option value="">{{ t('settings.noProfile') }}</option>
                    <option v-for="pf in profiles" :key="pf.id" :value="pf.id">{{ pf.id }}</option>
                  </select>
                  <select
                    :value="tgt.incremental ? 'inc' : 'full'"
                    class="deck-input !bg-[var(--bg-surface-1)] !py-1 !text-xs"
                    @change="tgt.incremental = ($event.target as HTMLSelectElement).value === 'inc'; rulesDirty = true"
                  >
                    <option value="inc">{{ t('download.modeIncremental') }}</option>
                    <option value="full">{{ t('download.modeFull') }}</option>
                  </select>
                  <button
                    type="button"
                    class="deck-btn !px-1.5 !py-1"
                    :disabled="src.targets.length <= 1"
                    @click="src.targets.splice(tIdx, 1); rulesDirty = true"
                  >
                    <Trash2 :size="12" :stroke-width="1.6" />
                  </button>
                </div>
              </div>
            </div>
          </div>
        </div>

        <!-- 2. KEYWORD GROUPS EDITOR (groups.toml) -->
        <div v-else-if="activeSec === 'keywords'" class="grid min-h-0 flex-1 grid-cols-1 gap-4 overflow-hidden md:grid-cols-12">
          <div class="flex min-h-0 flex-col gap-2 md:col-span-4">
            <button type="button" class="deck-btn w-full shrink-0" @click="addKeywordGroup">
              <Plus :size="14" :stroke-width="1.6" />
              {{ t('settings.addGroupBtn') }}
            </button>
            <div class="min-h-0 flex-1 space-y-1 overflow-y-auto pr-1">
              <button
                v-for="(g, idx) in groups"
                :key="idx"
                type="button"
                class="flex w-full items-center justify-between rounded-[3px] px-3 py-2 text-left font-mono-num text-xs"
                :class="selectedGroupIdx === idx ? 'deck-slot font-medium text-[var(--signal-orange)]' : 'hover:bg-[var(--bg-surface-hover)]'"
                @click="selectedGroupIdx = idx"
              >
                <span>{{ g.id }}</span>
                <span class="text-[11px] text-[var(--text-muted)]">{{ g.terms.length }}</span>
              </button>
            </div>
          </div>

          <div v-if="activeGroup" class="flex min-h-0 flex-col gap-3 overflow-y-auto pr-1 md:col-span-8">
            <div class="flex shrink-0 items-end gap-2">
              <div class="flex-1">
                <label class="block text-xs text-[var(--text-secondary)]">{{ t('settings.groupId') }}</label>
                <input v-model="activeGroup.id" type="text" class="deck-input mt-1 font-mono-num" @input="rulesDirty = true" />
              </div>
              <button
                type="button"
                class="deck-btn deck-btn-danger"
                @click="groups.splice(selectedGroupIdx, 1); selectedGroupIdx = 0; rulesDirty = true"
              >
                <Trash2 :size="14" :stroke-width="1.6" />
              </button>
            </div>

            <div class="flex min-h-[180px] flex-1 flex-col">
              <label class="block shrink-0 text-xs text-[var(--text-secondary)]">{{ t('settings.termsLabel') }}</label>
              <textarea
                :value="activeGroup.terms.join('\n')"
                class="deck-input mt-1 min-h-[160px] flex-1 resize-none font-mono-num text-xs"
                @input="activeGroup.terms = ($event.target as HTMLTextAreaElement).value.split('\n'); rulesDirty = true"
              />
            </div>

            <label class="inline-flex shrink-0 cursor-pointer items-center gap-2 text-xs">
              <input v-model="activeGroup.caseSensitive" type="checkbox" @change="rulesDirty = true" />
              <span>{{ t('settings.caseSensitive') }}</span>
            </label>

            <div class="deck-slot shrink-0 p-2.5 text-xs">
              <div class="text-[11px] text-[var(--text-muted)]">{{ t('settings.referencedBy') }}</div>
              <div class="mt-1 font-mono-num">
                {{ activeGroup.referencedBy.length ? activeGroup.referencedBy.join(', ') : t('settings.noRefs') }}
              </div>
            </div>
          </div>
        </div>

        <!-- 3. FILTER PROFILES EDITOR (profiles.toml) -->
        <div v-else-if="activeSec === 'profiles'" class="grid min-h-0 flex-1 grid-cols-1 gap-4 overflow-hidden md:grid-cols-12">
          <div class="flex min-h-0 flex-col gap-2 md:col-span-4">
            <button type="button" class="deck-btn w-full shrink-0" @click="addFilterProfile">
              <Plus :size="14" :stroke-width="1.6" />
              {{ t('settings.addProfileBtn') }}
            </button>
            <div class="min-h-0 flex-1 space-y-1 overflow-y-auto pr-1">
              <button
                v-for="(pf, idx) in profiles"
                :key="idx"
                type="button"
                class="flex w-full items-center justify-between rounded-[3px] px-3 py-2 text-left font-mono-num text-xs"
                :class="selectedProfileIdx === idx ? 'deck-slot font-medium text-[var(--signal-orange)]' : 'hover:bg-[var(--bg-surface-hover)]'"
                @click="selectedProfileIdx = idx"
              >
                <span>{{ pf.id }}</span>
              </button>
            </div>
          </div>

          <div v-if="activeProfile" class="min-h-0 space-y-3 overflow-y-auto pr-1 md:col-span-8">
            <div class="flex items-end gap-2">
              <div class="flex-1">
                <label class="block text-xs text-[var(--text-secondary)]">{{ t('settings.profileId') }}</label>
                <input v-model="activeProfile.id" type="text" class="deck-input mt-1 font-mono-num" @input="rulesDirty = true" />
              </div>
              <button
                type="button"
                class="deck-btn deck-btn-danger"
                @click="profiles.splice(selectedProfileIdx, 1); selectedProfileIdx = 0; rulesDirty = true"
              >
                <Trash2 :size="14" :stroke-width="1.6" />
              </button>
            </div>

            <div>
              <div class="mb-1 text-xs text-[var(--text-secondary)]">{{ t('settings.extendsLabel') }}</div>
              <div class="flex flex-wrap gap-1.5">
                <template v-for="cand in profiles" :key="cand.id">
                  <button
                    v-if="cand.id !== activeProfile.id"
                    type="button"
                    class="deck-btn font-mono-num !px-2.5 !py-0.5 !text-xs"
                    :class="{ 'deck-btn-primary': activeProfile.extends.includes(cand.id) }"
                    @click="toggleExtend(activeProfile, cand.id)"
                  >
                    {{ cand.id }}
                  </button>
                </template>
              </div>
            </div>

            <div>
              <label class="block text-xs text-[var(--text-secondary)]">{{ t('settings.conditionsLabel') }}</label>
              <input
                v-model="activeProfile.downloadConditions"
                type="text"
                placeholder="!is_live&live_status!=is_upcoming"
                class="deck-input mt-1 font-mono-num text-xs"
                @input="rulesDirty = true"
              />
            </div>

            <div>
              <div class="mb-1 text-xs text-[var(--text-secondary)]">{{ t('settings.keywordMatrix') }}</div>
              <div class="deck-slot divide-y divide-[var(--border-hairline)]">
                <div v-for="g in groups" :key="g.id" class="flex items-center justify-between px-3 py-1.5 text-xs">
                  <span class="font-mono-num">{{ g.id }}</span>
                  <div class="inline-flex gap-1">
                    <button
                      v-for="m in (['none', 'include', 'exclude'] as const)"
                      :key="m"
                      type="button"
                      class="deck-btn !px-2 !py-0.5 !text-[11px]"
                      :class="{ 'deck-btn-primary': getGroupMode(activeProfile, g.id) === m }"
                      @click="setGroupMode(activeProfile, g.id, m)"
                    >
                      {{ t(`settings.mode${m.charAt(0).toUpperCase() + m.slice(1)}`) }}
                    </button>
                  </div>
                </div>
              </div>
            </div>

            <div v-if="activeProfile.matchFilter" class="deck-slot p-2.5 text-xs">
              <div class="text-[11px] text-[var(--text-muted)]">{{ t('settings.compiledPreview') }}</div>
              <code class="mt-1 block break-all font-mono-num text-[11px]">{{ activeProfile.matchFilter }}</code>
            </div>
          </div>
        </div>

        <!-- 4. YT-DLP.CONF EDITOR -->
        <div v-else-if="activeSec === 'ytdlp'" class="flex min-h-0 flex-1 flex-col gap-3">
          <div class="shrink-0">
            <div class="mb-1.5 text-xs font-medium text-[var(--text-secondary)]">{{ t('settings.quickFlags') }}</div>
            <div class="grid grid-cols-1 gap-2 sm:grid-cols-2">
              <label
                v-for="item in quickFlags"
                :key="item.flag"
                class="deck-slot flex cursor-pointer items-center justify-between px-3 py-2 text-xs"
              >
                <span>{{ t(`settings.${item.key}`) }}</span>
                <input
                  type="checkbox"
                  :checked="hasFlag(item.flag)"
                  @change="toggleQuickFlag(item.flag, ($event.target as HTMLInputElement).checked)"
                />
              </label>
            </div>
          </div>

          <div class="flex min-h-0 flex-1 flex-col">
            <label class="block shrink-0 text-xs font-medium text-[var(--text-secondary)]">{{ t('settings.rawYtDlpConf') }}</label>
            <textarea
              v-model="ytDlpConf"
              spellcheck="false"
              class="deck-input mt-1.5 min-h-[180px] flex-1 resize-none font-mono-num text-xs"
              @input="rulesDirty = true"
            />
          </div>
        </div>

        <!-- 5. DEDICATED GIT REPO & AUTHENTICATION TAB (base.toml) -->
        <div v-else-if="activeSec === 'git'" class="min-h-0 flex-1 space-y-5 overflow-y-auto pr-2 text-xs">
          <div class="flex flex-wrap items-start justify-between gap-3 border-b border-[var(--border-hairline)] pb-3">
            <div>
              <div class="flex items-center gap-2 text-sm font-medium">
                <GitBranch :size="16" :stroke-width="1.6" />
                <span>{{ t('settings.gitTitle') }}</span>
              </div>
              <p class="mt-1 text-[11px] text-[var(--text-secondary)]">{{ t('settings.gitSubtitle') }}</p>
            </div>

            <label class="deck-slot inline-flex cursor-pointer items-center gap-2 px-3 py-1.5">
              <input v-model="sysDraft.git.enabled" type="checkbox" />
              <span class="font-medium">{{ t('settings.gitEnable') }}</span>
            </label>
          </div>

          <!-- Remote & Branch -->
          <div class="space-y-3">
            <div class="font-medium text-[var(--text-primary)]">{{ t('settings.gitRepoSection') }}</div>

            <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div>
                <label class="block text-[var(--text-secondary)]">{{ t('settings.gitRemote') }}</label>
                <input v-model="sysDraft.git.remote_name" type="text" placeholder="origin" class="deck-input mt-1 font-mono-num" />
              </div>
              <div>
                <label class="block text-[var(--text-secondary)]">{{ t('settings.gitBranch') }}</label>
                <input v-model="sysDraft.git.branch" type="text" placeholder="main" class="deck-input mt-1 font-mono-num" />
              </div>
            </div>

            <div>
              <label class="block text-[var(--text-secondary)]">{{ t('settings.gitRemoteUrl') }}</label>
              <input
                v-model="sysDraft.git.remote_url"
                type="text"
                :placeholder="detectedOriginUrl || 'https://github.com/owner/repo.git'"
                class="deck-input mt-1 font-mono-num"
              />
            </div>
          </div>

          <!-- Auth Mode Selector + Mode-Specific Credentials -->
          <div class="space-y-3 border-t border-[var(--border-hairline)] pt-4">
            <div class="font-medium text-[var(--text-primary)]">{{ t('settings.gitAuthMode') }}</div>

            <div class="grid grid-cols-1 gap-2 sm:grid-cols-2">
              <label
                v-for="opt in gitAuthOptions"
                :key="opt.id"
                class="deck-slot flex cursor-pointer items-center gap-2.5 px-3 py-2.5 transition-colors"
                :class="
                  sysDraft.git.auth_mode === opt.id
                    ? 'border-[var(--signal-orange)] bg-[var(--signal-orange-soft)] font-medium text-[var(--signal-orange)]'
                    : 'hover:bg-[var(--bg-surface-hover)]'
                "
              >
                <input
                  v-model="sysDraft.git.auth_mode"
                  type="radio"
                  name="git_auth_mode"
                  :value="opt.id"
                />
                <span>{{ t(`settings.${opt.key}`) }}</span>
              </label>
            </div>

            <!-- Mode 1: HTTPS Token -->
            <div v-if="sysDraft.git.auth_mode === 'token'" class="deck-slot space-y-1.5 p-3">
              <label class="block text-[var(--text-secondary)]">{{ t('settings.gitToken') }}</label>
              <input
                v-model="sysDraft.git.token"
                type="password"
                placeholder="github_pat_... / ghp_..."
                class="deck-input !bg-[var(--bg-surface-1)] font-mono-num"
              />
              <div v-if="sysDraft.git.token_set" class="text-[11px] text-[var(--text-muted)]">
                {{ t('settings.secretSavedHint') }}
              </div>
            </div>

            <!-- Mode 2: HTTPS Username & Password -->
            <div v-else-if="sysDraft.git.auth_mode === 'basic'" class="deck-slot grid grid-cols-1 gap-3 p-3 sm:grid-cols-2">
              <div>
                <label class="block text-[var(--text-secondary)]">{{ t('settings.gitBasicUser') }}</label>
                <input
                  v-model="sysDraft.git.username"
                  type="text"
                  class="deck-input mt-1 !bg-[var(--bg-surface-1)] font-mono-num"
                />
              </div>
              <div>
                <label class="block text-[var(--text-secondary)]">{{ t('settings.gitBasicPass') }}</label>
                <input
                  v-model="sysDraft.git.password"
                  type="password"
                  class="deck-input mt-1 !bg-[var(--bg-surface-1)] font-mono-num"
                />
                <div v-if="sysDraft.git.password_set" class="mt-1 text-[11px] text-[var(--text-muted)]">
                  {{ t('settings.secretSavedHint') }}
                </div>
              </div>
            </div>

            <!-- Mode 3: SSH Private Key -->
            <div v-else-if="sysDraft.git.auth_mode === 'ssh'" class="deck-slot space-y-1.5 p-3">
              <label class="block text-[var(--text-secondary)]">{{ t('settings.gitSshKey') }}</label>
              <div class="flex gap-2">
                <input
                  v-model="sysDraft.git.ssh_key_path"
                  type="text"
                  placeholder="D:/Keys/id_ed25519"
                  class="deck-input !bg-[var(--bg-surface-1)] font-mono-num"
                />
                <button
                  type="button"
                  class="deck-btn shrink-0"
                  @click="emit('pickPath', 'file', sysDraft.git.ssh_key_path, (p) => (sysDraft.git.ssh_key_path = p))"
                >
                  <FolderOpen :size="14" :stroke-width="1.6" />
                  {{ t('common.browse') }}
                </button>
              </div>
            </div>
          </div>

          <!-- Commit Identity, Circuit Breaker & Proxy -->
          <div class="space-y-3 border-t border-[var(--border-hairline)] pt-4">
            <div class="font-medium text-[var(--text-primary)]">{{ t('settings.gitCommitSection') }}</div>

            <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div>
                <label class="block text-[var(--text-secondary)]">{{ t('settings.gitAuthorName') }}</label>
                <input v-model="sysDraft.git.author_name" type="text" class="deck-input mt-1" />
              </div>
              <div>
                <label class="block text-[var(--text-secondary)]">{{ t('settings.gitAuthorEmail') }}</label>
                <input v-model="sysDraft.git.author_email" type="text" class="deck-input mt-1 font-mono-num" />
              </div>
            </div>

            <div class="grid grid-cols-1 gap-3 sm:grid-cols-3">
              <div class="sm:col-span-2">
                <label class="block text-[var(--text-secondary)]">{{ t('settings.gitCommitTemplate') }}</label>
                <input
                  v-model="sysDraft.git.commit_template"
                  type="text"
                  placeholder="更新 {{date}} ({{count}} files)"
                  class="deck-input mt-1 font-mono-num"
                />
              </div>
              <div>
                <label class="block text-[var(--text-secondary)]">{{ t('settings.gitMaxSize') }}</label>
                <input v-model.number="sysDraft.git.max_file_size_mb" type="number" min="1" class="deck-input mt-1 font-mono-num" />
              </div>
            </div>
          </div>
        </div>

        <!-- 6. SYSTEM, WEBDAV & PATHS (base.toml) -->
        <div v-else class="min-h-0 flex-1 space-y-5 overflow-y-auto pr-2 text-xs">
          <!-- Workspace & Cookie -->
          <div class="space-y-2.5">
            <div>
              <label class="block text-[var(--text-secondary)]">{{ t('settings.workDirLabel') }}</label>
              <div class="mt-1 flex gap-2">
                <input v-model="sysDraft.work_dir" type="text" class="deck-input font-mono-num" />
                <button
                  type="button"
                  class="deck-btn shrink-0"
                  @click="emit('pickPath', 'directory', sysDraft.work_dir, (p) => (sysDraft.work_dir = p))"
                >
                  <FolderOpen :size="14" :stroke-width="1.6" />
                  {{ t('common.browse') }}
                </button>
              </div>
            </div>

            <div>
              <label class="block text-[var(--text-secondary)]">{{ t('settings.cookieFileLabel') }}</label>
              <div class="mt-1 flex gap-2">
                <input v-model="sysDraft.cookie_file" type="text" class="deck-input font-mono-num" />
                <button
                  type="button"
                  class="deck-btn shrink-0"
                  @click="emit('pickPath', 'file', sysDraft.cookie_file, (p) => (sysDraft.cookie_file = p))"
                >
                  <FolderOpen :size="14" :stroke-width="1.6" />
                  {{ t('common.browse') }}
                </button>
              </div>
            </div>

            <div class="grid grid-cols-1 gap-2 sm:grid-cols-3">
              <div>
                <label class="block text-[var(--text-secondary)]">{{ t('settings.outputSubdirLabel') }}</label>
                <input v-model="sysDraft.download.output_dir" type="text" class="deck-input mt-1 font-mono-num" />
              </div>
              <div>
                <label class="block text-[var(--text-secondary)]">{{ t('settings.archiveFilenameLabel') }}</label>
                <input v-model="sysDraft.download.archive_filename" type="text" class="deck-input mt-1 font-mono-num" />
              </div>
              <div>
                <label class="block text-[var(--text-secondary)]">{{ t('settings.outputTemplateLabel') }}</label>
                <input v-model="sysDraft.download.output_template" type="text" class="deck-input mt-1 font-mono-num" />
              </div>
            </div>
          </div>

          <!-- Unified Global Proxy -->
          <div class="space-y-2.5 border-t border-[var(--border-hairline)] pt-4">
            <div class="flex flex-wrap items-center justify-between gap-2">
              <span class="font-medium">{{ t('settings.proxyTitle') }}</span>
              <div class="flex items-center gap-3">
                <label class="inline-flex cursor-pointer items-center gap-1.5">
                  <input v-model="sysDraft.proxy.enabled" type="checkbox" />
                  <span>{{ t('settings.proxyEnable') }}</span>
                </label>
                <button type="button" class="deck-btn !py-1 !text-xs" :disabled="busy" @click="testProxy">
                  <PlugZap :size="13" :stroke-width="1.6" />
                  {{ t('settings.testProxyBtn') }}
                </button>
              </div>
            </div>

            <div>
              <label class="block text-[var(--text-secondary)]">{{ t('settings.proxyUrl') }}</label>
              <input
                v-model="sysDraft.proxy.url"
                type="text"
                placeholder="http://127.0.0.1:7890"
                class="deck-input mt-1 font-mono-num"
              />
              <p class="mt-1 text-[11px] text-[var(--text-muted)]">{{ t('settings.proxyHint') }}</p>
              <div
                v-if="sysDraft.proxy.url.trim() && !sysDraft.proxy.enabled"
                class="mt-1.5 rounded-[3px] border border-[var(--standby-amber)] bg-[var(--standby-amber-soft)] px-2.5 py-1.5 text-[11px]"
              >
                {{ t('settings.proxyDisabledWarn') }}
              </div>
            </div>
          </div>

          <!-- WebDAV Connection -->
          <div class="space-y-2.5 border-t border-[var(--border-hairline)] pt-4">
            <div class="flex items-center justify-between">
              <span class="font-medium">{{ t('settings.webdavTitle') }}</span>
              <div class="flex items-center gap-3">
                <label class="inline-flex cursor-pointer items-center gap-1.5">
                  <input v-model="sysDraft.webdav.enabled" type="checkbox" />
                  <span>{{ t('settings.webdavEnable') }}</span>
                </label>
                <button type="button" class="deck-btn !py-1 !text-xs" :disabled="busy" @click="testWebDAV">
                  <PlugZap :size="13" :stroke-width="1.6" />
                  {{ t('settings.testWebdavBtn') }}
                </button>
              </div>
            </div>

            <div class="grid grid-cols-1 gap-2 sm:grid-cols-3">
              <div>
                <label class="block text-[var(--text-secondary)]">{{ t('settings.webdavUrl') }}</label>
                <input v-model="sysDraft.webdav.url" type="text" placeholder="http://192.168.1.100:5005" class="deck-input mt-1 font-mono-num" />
              </div>
              <div>
                <label class="block text-[var(--text-secondary)]">{{ t('settings.webdavUser') }}</label>
                <input v-model="sysDraft.webdav.username" type="text" class="deck-input mt-1 font-mono-num" />
              </div>
              <div>
                <label class="block text-[var(--text-secondary)]">{{ t('settings.webdavPass') }}</label>
                <input v-model="sysDraft.webdav.password" type="password" class="deck-input mt-1 font-mono-num" />
              </div>
            </div>

            <div>
              <label class="block text-[var(--text-secondary)]">{{ t('settings.webdavRemotePath') }}</label>
              <input v-model="sysDraft.webdav.remote_path" type="text" class="deck-input mt-1 font-mono-num" />
            </div>

            <label class="inline-flex cursor-pointer items-center gap-2">
              <input v-model="sysDraft.webdav.full_sha256_verify" type="checkbox" />
              <span>{{ t('settings.webdavFullSha') }}</span>
            </label>
          </div>

          <!-- Toolchain Custom Paths & Logging -->
          <div class="space-y-2.5 border-t border-[var(--border-hairline)] pt-4">
            <div class="font-medium">{{ t('settings.toolchainPathsTitle') }}</div>
            <div class="grid grid-cols-1 gap-2 sm:grid-cols-2">
              <div>
                <label class="block text-[var(--text-secondary)]">{{ t('settings.customYtdlp') }}</label>
                <div class="mt-1 flex gap-1.5">
                  <input v-model="sysDraft.toolchain.ytdlp_path" type="text" class="deck-input font-mono-num" />
                  <button
                    type="button"
                    class="deck-btn shrink-0"
                    @click="emit('pickPath', 'file', sysDraft.toolchain.ytdlp_path, (p) => (sysDraft.toolchain.ytdlp_path = p))"
                  >
                    {{ t('common.browse') }}
                  </button>
                </div>
              </div>
              <div>
                <label class="block text-[var(--text-secondary)]">{{ t('settings.customNode') }}</label>
                <div class="mt-1 flex gap-1.5">
                  <input v-model="sysDraft.toolchain.node_path" type="text" class="deck-input font-mono-num" />
                  <button
                    type="button"
                    class="deck-btn shrink-0"
                    @click="emit('pickPath', 'file', sysDraft.toolchain.node_path, (p) => (sysDraft.toolchain.node_path = p))"
                  >
                    {{ t('common.browse') }}
                  </button>
                </div>
              </div>
              <div>
                <label class="block text-[var(--text-secondary)]">{{ t('settings.customGit') }}</label>
                <div class="mt-1 flex gap-1.5">
                  <input v-model="sysDraft.toolchain.git_path" type="text" class="deck-input font-mono-num" />
                  <button
                    type="button"
                    class="deck-btn shrink-0"
                    @click="emit('pickPath', 'file', sysDraft.toolchain.git_path, (p) => (sysDraft.toolchain.git_path = p))"
                  >
                    {{ t('common.browse') }}
                  </button>
                </div>
              </div>
              <div>
                <label class="block text-[var(--text-secondary)]">{{ t('settings.customFfmpeg') }}</label>
                <div class="mt-1 flex gap-1.5">
                  <input v-model="sysDraft.toolchain.ffmpeg_path" type="text" class="deck-input font-mono-num" />
                  <button
                    type="button"
                    class="deck-btn shrink-0"
                    @click="emit('pickPath', 'file', sysDraft.toolchain.ffmpeg_path, (p) => (sysDraft.toolchain.ffmpeg_path = p))"
                  >
                    {{ t('common.browse') }}
                  </button>
                </div>
              </div>
              <div>
                <label class="block text-[var(--text-secondary)]">{{ t('settings.customFfprobe') }}</label>
                <div class="mt-1 flex gap-1.5">
                  <input v-model="sysDraft.toolchain.ffprobe_path" type="text" class="deck-input font-mono-num" />
                  <button
                    type="button"
                    class="deck-btn shrink-0"
                    @click="emit('pickPath', 'file', sysDraft.toolchain.ffprobe_path, (p) => (sysDraft.toolchain.ffprobe_path = p))"
                  >
                    {{ t('common.browse') }}
                  </button>
                </div>
              </div>
              <div>
                <label class="block text-[var(--text-secondary)]">{{ t('settings.ghMirror') }}</label>
                <input v-model="sysDraft.toolchain.github_mirror" type="text" placeholder="https://ghfast.top/" class="deck-input mt-1 font-mono-num" />
              </div>
            </div>

            <div class="grid grid-cols-1 gap-2 pt-2 sm:grid-cols-3">
              <div>
                <label class="block text-[var(--text-secondary)]">{{ t('settings.logLevel') }}</label>
                <select v-model="sysDraft.log_level" class="deck-input mt-1">
                  <option value="debug">debug</option>
                  <option value="info">info</option>
                  <option value="warn">warn</option>
                  <option value="error">error</option>
                </select>
              </div>
              <div>
                <label class="block text-[var(--text-secondary)]">{{ t('settings.logRetention') }}</label>
                <input v-model.number="sysDraft.log_retention_days" type="number" min="1" class="deck-input mt-1 font-mono-num" />
              </div>
              <div>
                <label class="block text-[var(--text-secondary)]">{{ t('settings.serverPort') }}</label>
                <input v-model.number="sysDraft.server_port" type="number" min="1" max="65535" class="deck-input mt-1 font-mono-num" />
              </div>
            </div>
          </div>
        </div>
      </section>
    </div>
  </div>
</template>
