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
  RefreshCw,
  Download,
  FolderInput,
  Wrench,
  X,
} from 'lucide-vue-next'
import MainCard from '../components/MainCard.vue'
import { callBackend, formatError } from '../api/client'
import type {
  BaseConfig,
  FilterProfileDTO,
  GitStatusSnapshot,
  KeywordGroupDTO,
  SourceGroupDTO,
  ToolchainSnapshot,
  ToolStatusItem,
  WebDAVStatus,
  WorkspaceRulesDocument,
  WorkspaceRulesPayload,
} from '../types'

const props = defineProps<{
  baseConfig: BaseConfig
  toolchain: ToolchainSnapshot
}>()

const emit = defineEmits<{
  (e: 'save-config', next: BaseConfig): Promise<void>
  (e: 'update:toolchain', next: ToolchainSnapshot): void
  (e: 'pick-path', kind: 'directory' | 'file', current: string, cb: (p: string) => void): void
  (e: 'rules-saved'): void
  (e: 'notify', ok: boolean, text: string): void
}>()

const { t } = useI18n()

type TabId = 'rules' | 'download' | 'sync' | 'toolchain'
const activeTab = ref<TabId>('rules')
type RulesSubTab = 'sources' | 'keywords' | 'profiles' | 'ytdlp'
const rulesSubTab = ref<RulesSubTab>('sources')

const busy = ref(false)
const detectedOriginUrl = ref('')

// Workspace Rules state
const sources = ref<SourceGroupDTO[]>([])
const groups = ref<KeywordGroupDTO[]>([])
const profiles = ref<FilterProfileDTO[]>([])
const ytDlpConf = ref('')
const sourceSearch = ref('')
const selectedGroupIdx = ref(0)
const selectedProfileIdx = ref(0)
const rulesDirty = ref(false)

function cloneConfig(src: BaseConfig): BaseConfig {
  return JSON.parse(JSON.stringify(src)) as BaseConfig
}

const sysDraft = reactive<BaseConfig>(cloneConfig(props.baseConfig))

watch(
  () => props.baseConfig,
  (next) => {
    Object.assign(sysDraft, cloneConfig(next))
  },
  { deep: true },
)

async function loadRules() {
  busy.value = true
  try {
    const [doc, gs] = await Promise.all([
      callBackend<WorkspaceRulesDocument>('GetWorkspaceRules'),
      callBackend<GitStatusSnapshot>('GetGitStatus').catch(() => null),
    ])
    sources.value = doc.sources
    groups.value = doc.groups
    profiles.value = doc.profiles
    ytDlpConf.value = doc.ytDlpConf
    if (gs?.remoteUrl) detectedOriginUrl.value = gs.remoteUrl
    selectedGroupIdx.value = 0
    selectedProfileIdx.value = 0
    rulesDirty.value = false
  } catch (err) {
    emit('notify', false, formatError(err))
  } finally {
    busy.value = false
  }
}

onMounted(() => {
  void loadRules()
})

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
  try {
    await callBackend('ValidateWorkspaceRules', buildPayload())
    emit('notify', true, t('settings.validatedNotice'))
  } catch (err) {
    emit('notify', false, formatError(err))
  } finally {
    busy.value = false
  }
}

async function saveRules() {
  busy.value = true
  try {
    const doc = await callBackend<WorkspaceRulesDocument>('SaveWorkspaceRules', buildPayload())
    sources.value = doc.sources
    groups.value = doc.groups
    profiles.value = doc.profiles
    ytDlpConf.value = doc.ytDlpConf
    rulesDirty.value = false
    emit('notify', true, t('settings.savedNotice'))
    emit('rules-saved')
  } catch (err) {
    emit('notify', false, formatError(err))
  } finally {
    busy.value = false
  }
}

async function saveSystem() {
  busy.value = true
  try {
    await emit('save-config', cloneConfig(sysDraft))
    await loadRules()
  } catch (err) {
    emit('notify', false, formatError(err))
  } finally {
    busy.value = false
  }
}

async function testProxy() {
  busy.value = true
  try {
    const msg = await callBackend<string>('TestProxy', sysDraft.proxy)
    emit('notify', true, msg)
  } catch (err) {
    emit('notify', false, formatError(err))
  } finally {
    busy.value = false
  }
}

async function testWebDAV() {
  busy.value = true
  try {
    const res = await callBackend<WebDAVStatus>('TestWebDAV', sysDraft.webdav)
    sysDraft.webdav.remote_path = res.remotePath
    emit('notify', res.online, res.online ? `WebDAV OK: ${res.remotePath} (${res.latencyMs} ms)` : res.message)
  } catch (err) {
    emit('notify', false, formatError(err))
  } finally {
    busy.value = false
  }
}

async function testGitDraft() {
  busy.value = true
  try {
    const msg = await callBackend<string>('TestGitConfig', sysDraft.git)
    emit('notify', true, msg)
  } catch (err) {
    emit('notify', false, formatError(err))
  } finally {
    busy.value = false
  }
}

// Rules helpers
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

// Toolchain actions
async function checkUpdates() {
  try {
    const snap = await callBackend<ToolchainSnapshot>('CheckToolchainUpdates')
    emit('update:toolchain', snap)
  } catch (err) {
    emit('notify', false, formatError(err))
  }
}

async function installOrUpdate(id: string) {
  try {
    const snap = await callBackend<ToolchainSnapshot>('InstallOrUpdateTool', id)
    emit('update:toolchain', snap)
  } catch (err) {
    emit('notify', false, formatError(err))
  }
}

async function installAll() {
  try {
    const snap = await callBackend<ToolchainSnapshot>('InstallAllTools')
    emit('update:toolchain', snap)
  } catch (err) {
    emit('notify', false, formatError(err))
  }
}

function specifyCustomPath(tool: ToolStatusItem) {
  emit('pick-path', 'file', tool.customPath || tool.resolvedPath, async (selectedFile) => {
    try {
      const snap = await callBackend<ToolchainSnapshot>('SetToolCustomPath', {
        toolId: tool.id,
        path: selectedFile,
      })
      emit('update:toolchain', snap)
    } catch (err) {
      emit('notify', false, formatError(err))
    }
  })
}

async function clearCustomPath(tool: ToolStatusItem) {
  try {
    const snap = await callBackend<ToolchainSnapshot>('SetToolCustomPath', {
      toolId: tool.id,
      path: '',
    })
    emit('update:toolchain', snap)
  } catch (err) {
    emit('notify', false, formatError(err))
  }
}

function importFromDir() {
  emit('pick-path', 'directory', '', async (dir) => {
    try {
      const count = await callBackend<number>('ImportToolsFromDirectory', dir)
      emit('notify', true, t('toolchain.importedNotice', { count }))
      const snap = await callBackend<ToolchainSnapshot>('GetToolchainSnapshot')
      emit('update:toolchain', snap)
    } catch (err) {
      emit('notify', false, formatError(err))
    }
  })
}

const mainTabs = [
  { id: 'rules' as TabId, key: 'tabRules' },
  { id: 'download' as TabId, key: 'tabDownload' },
  { id: 'sync' as TabId, key: 'tabSync' },
  { id: 'toolchain' as TabId, key: 'tabToolchain' },
]

const gitAuthOptions = ['token', 'basic', 'ssh', 'none'] as const
</script>

<template>
  <MainCard :title="t('settings.title')">
    <template #secondary>
      <div class="flex flex-wrap items-center gap-2">
        <template v-if="activeTab === 'rules'">
          <button type="button" class="btn btn-outlined h-[38px]" :disabled="busy" @click="validateRules">
            <ShieldCheck class="h-4 w-4" />
            <span>{{ t('settings.validateRulesBtn') }}</span>
          </button>
          <button type="button" class="btn btn-primary h-[38px]" :disabled="busy" @click="saveRules">
            <Save class="h-4 w-4" />
            <span>{{ t('settings.saveRulesBtn') }}</span>
          </button>
        </template>

        <template v-else-if="activeTab === 'toolchain'">
          <button type="button" class="btn btn-outlined h-[38px]" :disabled="toolchain.updating" @click="importFromDir">
            <FolderInput class="h-4 w-4" />
            <span>{{ t('toolchain.importDirBtn') }}</span>
          </button>
          <button
            type="button"
            class="btn btn-outlined h-[38px]"
            :disabled="toolchain.checking || toolchain.updating"
            @click="checkUpdates"
          >
            <RefreshCw class="h-4 w-4" :class="{ 'animate-spin': toolchain.checking }" />
            <span>{{ t('toolchain.checkUpdatesBtn') }}</span>
          </button>
          <button
            type="button"
            class="btn btn-primary h-[38px]"
            :disabled="toolchain.checking || toolchain.updating"
            @click="installAll"
          >
            <Download class="h-4 w-4" />
            <span>{{ t('toolchain.installAllBtn') }}</span>
          </button>
        </template>

        <template v-else>
          <button type="button" class="btn btn-primary h-[38px]" :disabled="busy" @click="saveSystem">
            <Save class="h-4 w-4" />
            <span>{{ t('settings.saveSystemBtn') }}</span>
          </button>
        </template>
      </div>
    </template>

    <!-- 4 Cohesive Tabs -->
    <div class="mb-5 flex flex-wrap items-center gap-2 border-b pb-4" style="border-color: var(--border-hairline)">
      <button
        v-for="tab in mainTabs"
        :key="tab.id"
        type="button"
        class="btn h-[38px] px-4"
        :class="activeTab === tab.id ? 'btn-primary' : 'btn-outlined'"
        @click="activeTab = tab.id"
      >
        <span>{{ t(`settings.${tab.key}`) }}</span>
        <span
          v-if="tab.id === 'rules' && rulesDirty"
          class="h-2 w-2 rounded-full"
          style="background-color: var(--status-warn)"
        />
      </button>
    </div>

    <!-- TAB 1: RULES (Sources / Keyword Groups / Filter Profiles / yt-dlp.conf) -->
    <div v-if="activeTab === 'rules'" class="space-y-4">
      <div class="flex flex-wrap items-center gap-2">
        <button
          v-for="st in ([
            ['sources', 'secSources'],
            ['keywords', 'secKeywords'],
            ['profiles', 'secProfiles'],
            ['ytdlp', 'secYtdlp'],
          ] as const)"
          :key="st[0]"
          type="button"
          class="btn !min-h-[34px] !px-3.5 !py-1 !text-xs"
          :class="rulesSubTab === st[0] ? 'btn-secondary' : 'btn-outlined'"
          @click="rulesSubTab = st[0]"
        >
          {{ t(`settings.${st[1]}`) }}
        </button>
      </div>

      <!-- Sources -->
      <div v-if="rulesSubTab === 'sources'" class="space-y-3">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <div class="relative min-w-[220px] flex-1 md:max-w-md">
            <Search
              class="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2"
              style="color: var(--text-muted)"
            />
            <input v-model="sourceSearch" type="search" :placeholder="t('common.search')" class="input-base h-[38px] pl-9" />
          </div>
          <button type="button" class="btn btn-outlined h-[38px]" @click="addSource">
            <Plus class="h-4 w-4" />
            <span>{{ t('settings.addSourceBtn') }}</span>
          </button>
        </div>

        <div class="space-y-3">
          <div v-for="src in filteredSources" :key="src.id" class="panel-sub space-y-2.5 p-4">
            <div class="flex items-center gap-2">
              <input
                v-model="src.name"
                type="text"
                :placeholder="t('settings.sourceName')"
                class="input-base h-[38px] flex-1 font-medium"
                @input="rulesDirty = true"
              />
              <button type="button" class="btn btn-outlined h-[38px] shrink-0 !text-xs" @click="addTarget(src)">
                <Plus class="h-3.5 w-3.5" />
                <span>{{ t('settings.addTargetBtn') }}</span>
              </button>
              <button
                type="button"
                class="btn btn-danger h-[38px] shrink-0 !px-2.5"
                @click="sources.splice(sources.indexOf(src), 1); rulesDirty = true"
              >
                <Trash2 class="h-4 w-4" />
              </button>
            </div>

            <div class="space-y-2">
              <div
                v-for="(tgt, tIdx) in src.targets"
                :key="tgt.id"
                class="grid grid-cols-1 gap-2 md:grid-cols-[1.6fr_1fr_140px_110px_40px]"
              >
                <input
                  v-model="tgt.url"
                  type="text"
                  :placeholder="t('settings.targetUrl')"
                  class="input-base font-mono-num h-[38px] !text-xs"
                  @input="rulesDirty = true"
                />
                <input
                  v-model="tgt.outputDirectory"
                  type="text"
                  :placeholder="t('settings.outputDir')"
                  class="input-base font-mono-num h-[38px] !text-xs"
                  @input="rulesDirty = true"
                />
                <select
                  v-model="tgt.profile"
                  class="input-base h-[38px] !text-xs"
                  @change="rulesDirty = true"
                >
                  <option value="">{{ t('settings.noProfile') }}</option>
                  <option v-for="pf in profiles" :key="pf.id" :value="pf.id">{{ pf.id }}</option>
                </select>
                <select
                  :value="tgt.incremental ? 'inc' : 'full'"
                  class="input-base h-[38px] !text-xs"
                  @change="tgt.incremental = ($event.target as HTMLSelectElement).value === 'inc'; rulesDirty = true"
                >
                  <option value="inc">{{ t('download.modeIncremental') }}</option>
                  <option value="full">{{ t('download.modeFull') }}</option>
                </select>
                <button
                  type="button"
                  class="btn btn-outlined h-[38px] !px-2"
                  :disabled="src.targets.length <= 1"
                  @click="src.targets.splice(tIdx, 1); rulesDirty = true"
                >
                  <Trash2 class="h-3.5 w-3.5" />
                </button>
              </div>
            </div>
          </div>
        </div>
      </div>

      <!-- Keyword Groups -->
      <div v-else-if="rulesSubTab === 'keywords'" class="grid grid-cols-1 gap-4 md:grid-cols-12">
        <div class="space-y-2 md:col-span-4">
          <button type="button" class="btn btn-outlined h-[38px] w-full" @click="addKeywordGroup">
            <Plus class="h-4 w-4" />
            <span>{{ t('settings.addGroupBtn') }}</span>
          </button>
          <div class="space-y-1">
            <button
              v-for="(g, idx) in groups"
              :key="idx"
              type="button"
              class="flex w-full items-center justify-between rounded-lg px-3.5 py-2.5 text-left font-mono-num text-xs transition-colors"
              :style="
                selectedGroupIdx === idx
                  ? { backgroundColor: 'var(--accent-soft)', color: 'var(--accent-text)', fontWeight: '600' }
                  : { backgroundColor: 'var(--bg-surface-2)', color: 'var(--text-primary)' }
              "
              @click="selectedGroupIdx = idx"
            >
              <span>{{ g.id }}</span>
              <span class="chip !px-1.5 !py-0 !text-[10px]">{{ g.terms.length }}</span>
            </button>
          </div>
        </div>

        <div v-if="activeGroup" class="space-y-3 md:col-span-8">
          <div class="flex min-h-[42px] items-center gap-3">
            <label class="w-28 shrink-0 text-sm font-medium" style="color: var(--text-secondary)">
              {{ t('settings.groupId') }}
            </label>
            <input v-model="activeGroup.id" type="text" class="input-base font-mono-num h-[38px] flex-1" @input="rulesDirty = true" />
            <button
              type="button"
              class="btn btn-danger h-[38px] shrink-0 !px-3"
              @click="groups.splice(selectedGroupIdx, 1); selectedGroupIdx = 0; rulesDirty = true"
            >
              <Trash2 class="h-4 w-4" />
            </button>
          </div>

          <label class="panel-sub flex h-12 cursor-pointer items-center justify-between px-4 text-sm">
            <span>{{ t('settings.caseSensitive') }}</span>
            <input v-model="activeGroup.caseSensitive" type="checkbox" class="h-4 w-4 accent-[var(--accent)]" @change="rulesDirty = true" />
          </label>

          <textarea
            :value="activeGroup.terms.join('\n')"
            :placeholder="t('settings.termsLabel')"
            class="input-base font-mono-num min-h-[220px] resize-y text-xs"
            @input="activeGroup.terms = ($event.target as HTMLTextAreaElement).value.split('\n'); rulesDirty = true"
          />

          <div class="panel-sub px-4 py-2.5 text-xs">
            <span style="color: var(--text-muted)">{{ t('settings.referencedBy') }}: </span>
            <span class="font-mono-num">{{ activeGroup.referencedBy.length ? activeGroup.referencedBy.join(', ') : t('settings.noRefs') }}</span>
          </div>
        </div>
      </div>

      <!-- Filter Profiles -->
      <div v-else-if="rulesSubTab === 'profiles'" class="grid grid-cols-1 gap-4 md:grid-cols-12">
        <div class="space-y-2 md:col-span-4">
          <button type="button" class="btn btn-outlined h-[38px] w-full" @click="addFilterProfile">
            <Plus class="h-4 w-4" />
            <span>{{ t('settings.addProfileBtn') }}</span>
          </button>
          <div class="space-y-1">
            <button
              v-for="(pf, idx) in profiles"
              :key="idx"
              type="button"
              class="flex w-full items-center justify-between rounded-lg px-3.5 py-2.5 text-left font-mono-num text-xs transition-colors"
              :style="
                selectedProfileIdx === idx
                  ? { backgroundColor: 'var(--accent-soft)', color: 'var(--accent-text)', fontWeight: '600' }
                  : { backgroundColor: 'var(--bg-surface-2)', color: 'var(--text-primary)' }
              "
              @click="selectedProfileIdx = idx"
            >
              <span>{{ pf.id }}</span>
            </button>
          </div>
        </div>

        <div v-if="activeProfile" class="space-y-3 md:col-span-8">
          <div class="flex min-h-[42px] items-center gap-3">
            <label class="w-32 shrink-0 text-sm font-medium" style="color: var(--text-secondary)">
              {{ t('settings.profileId') }}
            </label>
            <input v-model="activeProfile.id" type="text" class="input-base font-mono-num h-[38px] flex-1" @input="rulesDirty = true" />
            <button
              type="button"
              class="btn btn-danger h-[38px] shrink-0 !px-3"
              @click="profiles.splice(selectedProfileIdx, 1); selectedProfileIdx = 0; rulesDirty = true"
            >
              <Trash2 class="h-4 w-4" />
            </button>
          </div>

          <div class="flex min-h-[42px] items-center gap-3">
            <label class="w-32 shrink-0 text-sm font-medium" style="color: var(--text-secondary)">
              {{ t('settings.conditionsLabel') }}
            </label>
            <input
              v-model="activeProfile.downloadConditions"
              type="text"
              placeholder="!is_live&live_status!=is_upcoming"
              class="input-base font-mono-num h-[38px] flex-1 !text-xs"
              @input="rulesDirty = true"
            />
          </div>

          <div class="flex flex-wrap items-center gap-2">
            <span class="w-32 shrink-0 text-sm font-medium" style="color: var(--text-secondary)">
              {{ t('settings.extendsLabel') }}
            </span>
            <template v-for="cand in profiles" :key="cand.id">
              <button
                v-if="cand.id !== activeProfile.id"
                type="button"
                class="btn font-mono-num !min-h-[32px] !px-2.5 !py-0.5 !text-xs"
                :class="activeProfile.extends.includes(cand.id) ? 'btn-primary' : 'btn-outlined'"
                @click="toggleExtend(activeProfile, cand.id)"
              >
                {{ cand.id }}
              </button>
            </template>
          </div>

          <div class="panel-sub divide-y" style="border-color: var(--border-hairline)">
            <div v-for="g in groups" :key="g.id" class="flex items-center justify-between gap-2 px-4 py-2 text-xs">
              <span class="font-mono-num font-medium">{{ g.id }}</span>
              <div class="flex gap-1.5">
                <button
                  v-for="m in (['none', 'include', 'exclude'] as const)"
                  :key="m"
                  type="button"
                  class="btn !min-h-[30px] !px-2.5 !py-0.5 !text-xs"
                  :class="getGroupMode(activeProfile, g.id) === m ? 'btn-primary' : 'btn-outlined'"
                  @click="setGroupMode(activeProfile, g.id, m)"
                >
                  {{ t(`settings.mode${m.charAt(0).toUpperCase() + m.slice(1)}`) }}
                </button>
              </div>
            </div>
          </div>

          <div v-if="activeProfile.matchFilter" class="panel-sub p-3 text-xs">
            <div class="mb-1" style="color: var(--text-muted)">{{ t('settings.compiledPreview') }}</div>
            <code class="font-mono-num block break-all">{{ activeProfile.matchFilter }}</code>
          </div>
        </div>
      </div>

      <!-- yt-dlp.conf -->
      <div v-else class="space-y-4">
        <div class="grid grid-cols-1 gap-3 md:grid-cols-2 xl:grid-cols-3">
          <label
            v-for="item in quickFlags"
            :key="item.flag"
            class="panel-sub flex h-12 cursor-pointer items-center justify-between gap-2 px-4 text-xs"
          >
            <span class="truncate">{{ t(`settings.${item.key}`) }}</span>
            <input
              type="checkbox"
              class="h-4 w-4 shrink-0 accent-[var(--accent)]"
              :checked="hasFlag(item.flag)"
              @change="toggleQuickFlag(item.flag, ($event.target as HTMLInputElement).checked)"
            />
          </label>
        </div>
        <textarea
          v-model="ytDlpConf"
          spellcheck="false"
          class="input-base font-mono-num min-h-[280px] resize-y text-xs"
          @input="rulesDirty = true"
        />
      </div>
    </div>

    <!-- TAB 2: DOWNLOAD & PROXY -->
    <div v-else-if="activeTab === 'download'" class="space-y-5">
      <div class="grid grid-cols-1 gap-x-8 gap-y-4 xl:grid-cols-2">
        <div class="flex min-h-[42px] items-center gap-3">
          <label class="w-40 shrink-0 text-sm font-medium" style="color: var(--text-secondary)">
            {{ t('settings.workDirLabel') }}
          </label>
          <input v-model="sysDraft.work_dir" type="text" class="input-base font-mono-num h-[38px] min-w-0 flex-1" />
          <button
            type="button"
            class="btn btn-outlined h-[38px] shrink-0"
            @click="emit('pick-path', 'directory', sysDraft.work_dir, (p) => (sysDraft.work_dir = p))"
          >
            <FolderOpen class="h-4 w-4" />
            <span>{{ t('common.browse') }}</span>
          </button>
        </div>

        <div class="flex min-h-[42px] items-center gap-3">
          <label class="w-40 shrink-0 text-sm font-medium" style="color: var(--text-secondary)">
            {{ t('settings.cookieFileLabel') }}
          </label>
          <input v-model="sysDraft.cookie_file" type="text" class="input-base font-mono-num h-[38px] min-w-0 flex-1" />
          <button
            type="button"
            class="btn btn-outlined h-[38px] shrink-0"
            @click="emit('pick-path', 'file', sysDraft.cookie_file, (p) => (sysDraft.cookie_file = p))"
          >
            <FolderOpen class="h-4 w-4" />
            <span>{{ t('common.browse') }}</span>
          </button>
        </div>

        <div class="flex min-h-[42px] items-center gap-3">
          <label class="w-40 shrink-0 text-sm font-medium" style="color: var(--text-secondary)">
            {{ t('settings.outputSubdirLabel') }}
          </label>
          <input v-model="sysDraft.download.output_dir" type="text" class="input-base font-mono-num h-[38px] min-w-0 flex-1" />
        </div>

        <div class="flex min-h-[42px] items-center gap-3">
          <label class="w-40 shrink-0 text-sm font-medium" style="color: var(--text-secondary)">
            {{ t('settings.archiveFilenameLabel') }}
          </label>
          <input v-model="sysDraft.download.archive_filename" type="text" class="input-base font-mono-num h-[38px] min-w-0 flex-1" />
        </div>

        <div class="flex min-h-[42px] items-center gap-3 xl:col-span-2">
          <label class="w-40 shrink-0 text-sm font-medium" style="color: var(--text-secondary)">
            {{ t('settings.outputTemplateLabel') }}
          </label>
          <input v-model="sysDraft.download.output_template" type="text" class="input-base font-mono-num h-[38px] min-w-0 flex-1" />
        </div>
      </div>

      <div class="border-t pt-5 space-y-4" style="border-color: var(--border-hairline)">
        <div class="grid grid-cols-1 gap-x-8 gap-y-4 xl:grid-cols-2">
          <label class="panel-sub flex h-12 cursor-pointer items-center justify-between px-4">
            <span class="text-sm font-medium">{{ t('settings.proxyEnable') }}</span>
            <input v-model="sysDraft.proxy.enabled" type="checkbox" class="h-4 w-4 accent-[var(--accent)]" />
          </label>

          <div class="flex min-h-[42px] items-center gap-3">
            <label class="w-40 shrink-0 text-sm font-medium" style="color: var(--text-secondary)">
              {{ t('settings.proxyUrl') }}
            </label>
            <input
              v-model="sysDraft.proxy.url"
              type="text"
              placeholder="http://127.0.0.1:7890"
              class="input-base font-mono-num h-[38px] min-w-0 flex-1"
            />
            <button type="button" class="btn btn-outlined h-[38px] shrink-0" :disabled="busy" @click="testProxy">
              <PlugZap class="h-4 w-4" />
              <span>{{ t('settings.testProxyBtn') }}</span>
            </button>
          </div>
        </div>
      </div>
    </div>

    <!-- TAB 3: ARCHIVE & GIT SYNC -->
    <div v-else-if="activeTab === 'sync'" class="space-y-6">
      <!-- WebDAV Section -->
      <div class="space-y-4">
        <div class="flex items-center justify-between">
          <h3 class="text-base font-semibold" style="color: var(--text-heading)">{{ t('settings.webdavTitle') }}</h3>
          <button type="button" class="btn btn-outlined h-[38px]" :disabled="busy" @click="testWebDAV">
            <PlugZap class="h-4 w-4" />
            <span>{{ t('settings.testWebdavBtn') }}</span>
          </button>
        </div>

        <div class="grid grid-cols-1 gap-x-8 gap-y-4 xl:grid-cols-2">
          <label class="panel-sub flex h-12 cursor-pointer items-center justify-between px-4">
            <span class="text-sm font-medium">{{ t('settings.webdavEnable') }}</span>
            <input v-model="sysDraft.webdav.enabled" type="checkbox" class="h-4 w-4 accent-[var(--accent)]" />
          </label>
          <label class="panel-sub flex h-12 cursor-pointer items-center justify-between px-4">
            <span class="text-sm font-medium">{{ t('settings.webdavFullSha') }}</span>
            <input v-model="sysDraft.webdav.full_sha256_verify" type="checkbox" class="h-4 w-4 accent-[var(--accent)]" />
          </label>

          <div class="flex min-h-[42px] items-center gap-3">
            <label class="w-40 shrink-0 text-sm font-medium" style="color: var(--text-secondary)">{{ t('settings.webdavUrl') }}</label>
            <input v-model="sysDraft.webdav.url" type="text" placeholder="http://192.168.1.100:5005" class="input-base font-mono-num h-[38px] min-w-0 flex-1" />
          </div>
          <div class="flex min-h-[42px] items-center gap-3">
            <label class="w-40 shrink-0 text-sm font-medium" style="color: var(--text-secondary)">{{ t('settings.webdavRemotePath') }}</label>
            <input v-model="sysDraft.webdav.remote_path" type="text" placeholder="/" class="input-base font-mono-num h-[38px] min-w-0 flex-1" />
          </div>
          <div class="flex min-h-[42px] items-center gap-3">
            <label class="w-40 shrink-0 text-sm font-medium" style="color: var(--text-secondary)">{{ t('settings.webdavUser') }}</label>
            <input v-model="sysDraft.webdav.username" type="text" class="input-base font-mono-num h-[38px] min-w-0 flex-1" />
          </div>
          <div class="flex min-h-[42px] items-center gap-3">
            <label class="w-40 shrink-0 text-sm font-medium" style="color: var(--text-secondary)">{{ t('settings.webdavPass') }}</label>
            <input v-model="sysDraft.webdav.password" type="password" class="input-base font-mono-num h-[38px] min-w-0 flex-1" />
          </div>
        </div>
      </div>

      <!-- Git Section -->
      <div class="border-t pt-5 space-y-4" style="border-color: var(--border-hairline)">
        <div class="flex items-center justify-between">
          <h3 class="text-base font-semibold" style="color: var(--text-heading)">{{ t('settings.gitTitle') }}</h3>
          <button type="button" class="btn btn-outlined h-[38px]" :disabled="busy" @click="testGitDraft">
            <ShieldCheck class="h-4 w-4" />
            <span>{{ t('settings.testGitBtn') }}</span>
          </button>
        </div>

        <div class="grid grid-cols-1 gap-x-8 gap-y-4 xl:grid-cols-2">
          <label class="panel-sub flex h-12 cursor-pointer items-center justify-between px-4">
            <span class="text-sm font-medium">{{ t('settings.gitEnable') }}</span>
            <input v-model="sysDraft.git.enabled" type="checkbox" class="h-4 w-4 accent-[var(--accent)]" />
          </label>

          <div class="flex min-h-[42px] items-center gap-3">
            <label class="w-40 shrink-0 text-sm font-medium" style="color: var(--text-secondary)">{{ t('settings.gitAuthMode') }}</label>
            <div class="grid min-w-0 flex-1 grid-cols-4 gap-2">
              <button
                v-for="mode in gitAuthOptions"
                :key="mode"
                type="button"
                class="btn h-[38px] !px-2 !text-xs uppercase"
                :class="sysDraft.git.auth_mode === mode ? 'btn-primary' : 'btn-outlined'"
                @click="sysDraft.git.auth_mode = mode"
              >
                {{ mode }}
              </button>
            </div>
          </div>

          <div class="flex min-h-[42px] items-center gap-3">
            <label class="w-40 shrink-0 text-sm font-medium" style="color: var(--text-secondary)">{{ t('settings.gitRemote') }}</label>
            <input v-model="sysDraft.git.remote_name" type="text" placeholder="origin" class="input-base font-mono-num h-[38px] min-w-0 flex-1" />
          </div>
          <div class="flex min-h-[42px] items-center gap-3">
            <label class="w-40 shrink-0 text-sm font-medium" style="color: var(--text-secondary)">{{ t('settings.gitBranch') }}</label>
            <input v-model="sysDraft.git.branch" type="text" placeholder="main" class="input-base font-mono-num h-[38px] min-w-0 flex-1" />
          </div>

          <div class="flex min-h-[42px] items-center gap-3 xl:col-span-2">
            <label class="w-40 shrink-0 text-sm font-medium" style="color: var(--text-secondary)">{{ t('settings.gitRemoteUrl') }}</label>
            <input
              v-model="sysDraft.git.remote_url"
              type="text"
              :placeholder="detectedOriginUrl || 'https://github.com/owner/repo.git'"
              class="input-base font-mono-num h-[38px] min-w-0 flex-1"
            />
          </div>

          <div v-if="sysDraft.git.auth_mode === 'token'" class="flex min-h-[42px] items-center gap-3 xl:col-span-2">
            <label class="w-40 shrink-0 text-sm font-medium" style="color: var(--text-secondary)">{{ t('settings.gitToken') }}</label>
            <input v-model="sysDraft.git.token" type="password" placeholder="github_pat_..." class="input-base font-mono-num h-[38px] min-w-0 flex-1" />
          </div>

          <template v-else-if="sysDraft.git.auth_mode === 'basic'">
            <div class="flex min-h-[42px] items-center gap-3">
              <label class="w-40 shrink-0 text-sm font-medium" style="color: var(--text-secondary)">{{ t('settings.gitBasicUser') }}</label>
              <input v-model="sysDraft.git.username" type="text" class="input-base font-mono-num h-[38px] min-w-0 flex-1" />
            </div>
            <div class="flex min-h-[42px] items-center gap-3">
              <label class="w-40 shrink-0 text-sm font-medium" style="color: var(--text-secondary)">{{ t('settings.gitBasicPass') }}</label>
              <input v-model="sysDraft.git.password" type="password" class="input-base font-mono-num h-[38px] min-w-0 flex-1" />
            </div>
          </template>

          <div v-else-if="sysDraft.git.auth_mode === 'ssh'" class="flex min-h-[42px] items-center gap-3 xl:col-span-2">
            <label class="w-40 shrink-0 text-sm font-medium" style="color: var(--text-secondary)">{{ t('settings.gitSshKey') }}</label>
            <input v-model="sysDraft.git.ssh_key_path" type="text" placeholder="/path/to/id_ed25519" class="input-base font-mono-num h-[38px] min-w-0 flex-1" />
            <button
              type="button"
              class="btn btn-outlined h-[38px] shrink-0"
              @click="emit('pick-path', 'file', sysDraft.git.ssh_key_path, (p) => (sysDraft.git.ssh_key_path = p))"
            >
              <FolderOpen class="h-4 w-4" />
              <span>{{ t('common.browse') }}</span>
            </button>
          </div>

          <div class="flex min-h-[42px] items-center gap-3">
            <label class="w-40 shrink-0 text-sm font-medium" style="color: var(--text-secondary)">{{ t('settings.gitAuthorName') }}</label>
            <input v-model="sysDraft.git.author_name" type="text" class="input-base h-[38px] min-w-0 flex-1" />
          </div>
          <div class="flex min-h-[42px] items-center gap-3">
            <label class="w-40 shrink-0 text-sm font-medium" style="color: var(--text-secondary)">{{ t('settings.gitAuthorEmail') }}</label>
            <input v-model="sysDraft.git.author_email" type="text" class="input-base font-mono-num h-[38px] min-w-0 flex-1" />
          </div>
          <div class="flex min-h-[42px] items-center gap-3">
            <label class="w-40 shrink-0 text-sm font-medium" style="color: var(--text-secondary)">{{ t('settings.gitCommitTemplate') }}</label>
            <input v-model="sysDraft.git.commit_template" type="text" placeholder="update {{date}}" class="input-base font-mono-num h-[38px] min-w-0 flex-1" />
          </div>
          <div class="flex min-h-[42px] items-center gap-3">
            <label class="w-40 shrink-0 text-sm font-medium" style="color: var(--text-secondary)">{{ t('settings.gitMaxSize') }}</label>
            <input v-model.number="sysDraft.git.max_file_size_mb" type="number" min="1" class="input-base font-mono-num h-[38px] min-w-0 flex-1" />
          </div>
        </div>
      </div>
    </div>

    <!-- TAB 4: TOOLCHAIN -->
    <div v-else class="space-y-4">
      <div class="flex min-h-[42px] flex-wrap items-center gap-3">
        <label class="w-40 shrink-0 text-sm font-medium" style="color: var(--text-secondary)">
          {{ t('settings.ghMirror') }}
        </label>
        <input
          v-model="sysDraft.toolchain.github_mirror"
          type="text"
          placeholder="https://ghfast.top/"
          class="input-base font-mono-num h-[38px] min-w-0 flex-1"
        />
        <button type="button" class="btn btn-outlined h-[38px] shrink-0" :disabled="busy" @click="saveSystem">
          <Save class="h-4 w-4" />
          <span>{{ t('common.save') }}</span>
        </button>
      </div>

      <div class="panel-sub flex items-center justify-between px-4 py-2.5 text-xs">
        <span style="color: var(--text-muted)">{{ t('toolchain.managedDirLabel') }}</span>
        <code class="font-mono-num">{{ toolchain.managedDir }}</code>
      </div>

      <div class="grid grid-cols-1 gap-3 xl:grid-cols-2">
        <div
          v-for="tool in toolchain.tools"
          :key="tool.id"
          class="panel-sub flex flex-col gap-3 p-4"
        >
          <div class="flex flex-wrap items-center justify-between gap-2">
            <div class="flex items-center gap-2">
              <Wrench class="h-4 w-4" style="color: var(--primary)" />
              <span class="font-mono-num text-sm font-semibold" style="color: var(--text-heading)">
                {{ tool.name }}
              </span>
              <span
                class="chip !px-2 !py-0.5 !text-[11px]"
                :style="
                  tool.installed
                    ? { backgroundColor: 'var(--status-ok-soft)', color: 'var(--status-ok)', borderColor: 'transparent' }
                    : { backgroundColor: 'var(--status-warn-soft)', color: 'var(--status-warn)', borderColor: 'transparent' }
                "
              >
                {{ t(`toolchain.src_${tool.source}`) }}
              </span>
            </div>

            <div class="flex flex-wrap items-center gap-1.5">
              <button
                type="button"
                class="btn btn-outlined !min-h-[32px] !px-2.5 !py-1 !text-xs"
                :disabled="toolchain.updating"
                @click="specifyCustomPath(tool)"
              >
                <FolderOpen class="h-3.5 w-3.5" />
                <span>{{ t('toolchain.specifyPathBtn') }}</span>
              </button>
              <button
                v-if="tool.customPath"
                type="button"
                class="btn btn-outlined !min-h-[32px] !px-2 !py-1 !text-xs"
                :disabled="toolchain.updating"
                @click="clearCustomPath(tool)"
              >
                <X class="h-3.5 w-3.5" />
              </button>
              <button
                v-if="tool.canDownload"
                type="button"
                class="btn !min-h-[32px] !px-2.5 !py-1 !text-xs"
                :class="!tool.installed || tool.updateAvailable ? 'btn-primary' : 'btn-outlined'"
                :disabled="toolchain.updating"
                @click="installOrUpdate(tool.id)"
              >
                <Download class="h-3.5 w-3.5" />
                <span>
                  {{
                    !tool.installed
                      ? t('toolchain.installBtn')
                      : tool.updateAvailable
                        ? t('toolchain.updateBtn')
                        : t('toolchain.reinstallBtn')
                  }}
                </span>
              </button>
            </div>
          </div>

          <div class="font-mono-num grid grid-cols-2 gap-2 text-xs">
            <div>
              <span style="color: var(--text-muted)">{{ t('toolchain.currentVersion') }}: </span>
              <span>{{ tool.currentVersion || '—' }}</span>
            </div>
            <div>
              <span style="color: var(--text-muted)">{{ t('toolchain.latestVersion') }}: </span>
              <span>{{ tool.latestVersion || '—' }}</span>
            </div>
            <div class="col-span-2 truncate" :title="tool.resolvedPath" style="color: var(--text-secondary)">
              {{ tool.resolvedPath || '—' }}
            </div>
          </div>

          <div v-if="tool.busy" class="space-y-1">
            <div class="font-mono-num flex justify-between text-[11px]" style="color: var(--primary)">
              <span>{{ tool.stage }}</span>
              <span>{{ tool.progressPercent !== undefined ? `${tool.progressPercent.toFixed(0)}%` : '' }}</span>
            </div>
            <div class="h-1.5 w-full overflow-hidden rounded-full" style="background-color: var(--bg-surface-3)">
              <div
                class="h-full rounded-full transition-all duration-150"
                :style="{ width: `${tool.progressPercent ?? 0}%`, backgroundColor: 'var(--primary)' }"
              />
            </div>
          </div>
        </div>
      </div>
    </div>
  </MainCard>
</template>
