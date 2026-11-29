<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { RefreshCw, Download, FolderInput, Wrench, FolderOpen, X } from 'lucide-vue-next'
import ConsoleDrawer from '../components/ConsoleDrawer.vue'
import { callBackend, formatError } from '../api/client'
import type { ToolchainSnapshot, ToolStatusItem } from '../types'

defineProps<{
  snapshot: ToolchainSnapshot
}>()

const emit = defineEmits<{
  (e: 'update:snapshot', next: ToolchainSnapshot): void
  (e: 'pickDirectory', cb: (dir: string) => void): void
  (e: 'pickFile', current: string, cb: (file: string) => void): void
}>()

const { t } = useI18n()
const errMsg = ref('')
const feedback = ref('')

async function checkUpdates() {
  errMsg.value = ''
  try {
    const snap = await callBackend<ToolchainSnapshot>('CheckToolchainUpdates')
    emit('update:snapshot', snap)
  } catch (err) {
    errMsg.value = formatError(err)
  }
}

async function installOrUpdate(id: string) {
  errMsg.value = ''
  try {
    const snap = await callBackend<ToolchainSnapshot>('InstallOrUpdateTool', id)
    emit('update:snapshot', snap)
  } catch (err) {
    errMsg.value = formatError(err)
  }
}

async function installAll() {
  errMsg.value = ''
  try {
    const snap = await callBackend<ToolchainSnapshot>('InstallAllTools')
    emit('update:snapshot', snap)
  } catch (err) {
    errMsg.value = formatError(err)
  }
}

function specifyCustomPath(tool: ToolStatusItem) {
  emit('pickFile', tool.customPath || tool.resolvedPath, async (selectedFile) => {
    errMsg.value = ''
    try {
      const snap = await callBackend<ToolchainSnapshot>('SetToolCustomPath', {
        toolId: tool.id,
        path: selectedFile,
      })
      emit('update:snapshot', snap)
    } catch (err) {
      errMsg.value = formatError(err)
    }
  })
}

async function clearCustomPath(tool: ToolStatusItem) {
  errMsg.value = ''
  try {
    const snap = await callBackend<ToolchainSnapshot>('SetToolCustomPath', {
      toolId: tool.id,
      path: '',
    })
    emit('update:snapshot', snap)
  } catch (err) {
    errMsg.value = formatError(err)
  }
}

function importFromDir() {
  emit('pickDirectory', async (dir) => {
    try {
      const count = await callBackend<number>('ImportToolsFromDirectory', dir)
      feedback.value = t('toolchain.importedNotice', { count })
      const snap = await callBackend<ToolchainSnapshot>('GetToolchainSnapshot')
      emit('update:snapshot', snap)
    } catch (err) {
      errMsg.value = formatError(err)
    }
  })
}
</script>

<template>
  <div class="flex h-full min-h-0 flex-col gap-3">
    <!-- Pinned Header -->
    <header class="flex shrink-0 flex-wrap items-center justify-between gap-3">
      <div>
        <h1 class="text-lg font-medium tracking-tight">{{ t('toolchain.title') }}</h1>
        <p class="mt-0.5 text-xs text-[var(--text-secondary)]">{{ t('toolchain.subtitle') }}</p>
      </div>

      <div class="flex flex-wrap items-center gap-2">
        <button type="button" class="deck-btn" :disabled="snapshot.updating" @click="importFromDir">
          <FolderInput :size="14" :stroke-width="1.6" />
          {{ t('toolchain.importDirBtn') }}
        </button>
        <button
          type="button"
          class="deck-btn"
          :disabled="snapshot.checking || snapshot.updating"
          @click="checkUpdates"
        >
          <RefreshCw :size="14" :stroke-width="1.6" :class="{ 'animate-spin': snapshot.checking }" />
          {{ t('toolchain.checkUpdatesBtn') }}
        </button>
        <button
          type="button"
          class="deck-btn deck-btn-primary"
          :disabled="snapshot.checking || snapshot.updating"
          @click="installAll"
        >
          <Download :size="14" :stroke-width="1.6" />
          {{ t('toolchain.installAllBtn') }}
        </button>
      </div>
    </header>

    <!-- Managed Dir Bar -->
    <div class="deck-panel flex shrink-0 items-center justify-between px-3.5 py-2 text-xs">
      <span class="text-[var(--text-secondary)]">{{ t('toolchain.managedDirLabel') }}</span>
      <code class="font-mono-num">{{ snapshot.managedDir }}</code>
    </div>

    <div
      v-if="errMsg"
      class="deck-panel shrink-0 border-[var(--fault-red)] bg-[var(--fault-red-soft)] px-3.5 py-2 text-xs text-[var(--fault-red)]"
    >
      {{ errMsg }}
    </div>
    <div
      v-if="feedback"
      class="deck-panel shrink-0 border-[var(--telemetry-green)] bg-[var(--telemetry-green-soft)] px-3.5 py-2 text-xs text-[var(--telemetry-green)]"
    >
      {{ feedback }}
    </div>

    <!-- Vertically Adapted Full-Width Tool List -->
    <div class="min-h-0 flex-1 space-y-2.5 overflow-y-auto pr-1">
      <section
        v-for="tool in snapshot.tools"
        :key="tool.id"
        class="deck-panel flex flex-col gap-2.5 p-3.5"
      >
        <!-- Top Row: Tool Title + Source Badge + Actions -->
        <div class="flex flex-wrap items-center justify-between gap-2">
          <div class="flex items-center gap-2.5">
            <Wrench :size="15" :stroke-width="1.6" class="text-[var(--text-secondary)]" />
            <h2 class="font-mono-num text-sm font-medium">{{ tool.name }}</h2>
            <span class="deck-slot inline-flex items-center gap-1.5 px-2 py-0.5 text-[11px]">
              <span
                class="led-dot"
                :class="tool.busy ? 'led-running' : tool.installed ? 'led-ready' : 'led-standby'"
              />
              {{ t(`toolchain.src_${tool.source}`) }}
            </span>
          </div>

          <div class="flex flex-wrap items-center gap-2">
            <button
              type="button"
              class="deck-btn !px-2.5 !py-1 !text-xs"
              :disabled="snapshot.updating"
              @click="specifyCustomPath(tool)"
            >
              <FolderOpen :size="13" :stroke-width="1.6" />
              {{ t('toolchain.specifyPathBtn') }}
            </button>

            <button
              v-if="tool.customPath"
              type="button"
              class="deck-btn !px-2 !py-1 !text-xs"
              :disabled="snapshot.updating"
              @click="clearCustomPath(tool)"
            >
              <X :size="13" :stroke-width="1.6" />
              {{ t('toolchain.clearCustomBtn') }}
            </button>

            <button
              v-if="tool.canDownload"
              type="button"
              class="deck-btn !py-1 !text-xs"
              :class="{ 'deck-btn-primary': !tool.installed || tool.updateAvailable }"
              :disabled="snapshot.updating"
              @click="installOrUpdate(tool.id)"
            >
              <Download :size="13" :stroke-width="1.6" />
              {{
                !tool.installed
                  ? t('toolchain.installBtn')
                  : tool.updateAvailable
                    ? t('toolchain.updateBtn')
                    : t('toolchain.reinstallBtn')
              }}
            </button>
          </div>
        </div>

        <!-- Middle Spec Strip: Installed Version | Official Latest | Active Binary Path -->
        <div class="grid grid-cols-1 gap-2 font-mono-num text-xs md:grid-cols-[180px_200px_minmax(0,1fr)]">
          <div class="deck-slot px-2.5 py-1.5">
            <div class="text-[10px] uppercase text-[var(--text-muted)]">{{ t('toolchain.currentVersion') }}</div>
            <div class="mt-0.5 truncate">{{ tool.currentVersion || '—' }}</div>
          </div>
          <div class="deck-slot px-2.5 py-1.5">
            <div class="text-[10px] uppercase text-[var(--text-muted)]">{{ t('toolchain.latestVersion') }}</div>
            <div class="mt-0.5 truncate">{{ tool.latestVersion || '—' }}</div>
          </div>
          <div class="deck-slot px-2.5 py-1.5">
            <div class="text-[10px] uppercase text-[var(--text-muted)]">{{ t('toolchain.resolvedPath') }}</div>
            <div class="mt-0.5 truncate text-[11.5px]" :title="tool.resolvedPath">{{ tool.resolvedPath || '—' }}</div>
          </div>
        </div>

        <!-- Hints / Progress / Status -->
        <div v-if="tool.id === 'node' && !tool.installed && !tool.busy" class="text-[11px] text-[var(--text-secondary)]">
          {{ t('toolchain.nodeInternalHint') }}
        </div>
        <div v-if="tool.id === 'git' && !tool.installed && !tool.busy" class="text-[11px] text-[var(--text-secondary)]">
          {{ t('toolchain.gitInternalHint') }}
        </div>

        <div v-if="tool.busy" class="space-y-1">
          <div class="flex justify-between font-mono-num text-[11px] text-[var(--signal-orange)]">
            <span>{{ tool.stage }}</span>
            <span>{{ tool.progressPercent !== undefined ? `${tool.progressPercent.toFixed(0)}%` : '' }}</span>
          </div>
          <div class="h-1.5 w-full overflow-hidden rounded-[2px] bg-[var(--bg-surface-2)]">
            <div
              class="h-full bg-[var(--signal-orange)] transition-all duration-100"
              :style="{ width: `${tool.progressPercent ?? 0}%` }"
            />
          </div>
        </div>

        <div v-else-if="tool.message" class="text-[11px] text-[var(--text-secondary)]">
          {{ tool.message }}
        </div>
      </section>
    </div>

    <!-- Pinned Bottom Console -->
    <div class="shrink-0">
      <ConsoleDrawer :logs="snapshot.logs" />
    </div>
  </div>
</template>
