<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Folder, FileText, ArrowUp, Check, X } from 'lucide-vue-next'
import { callBackend, formatError } from '../api/client'
import type { FSBrowseResult, FSItem } from '../types'

const props = defineProps<{
  open: boolean
  kind: 'directory' | 'file'
  initialPath: string
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'select', path: string): void
}>()

const { t } = useI18n()
const loading = ref(false)
const errorMsg = ref('')
const browseData = ref<FSBrowseResult>({
  currentPath: '',
  parentPath: '',
  roots: [],
  items: [],
})

async function loadDir(target: string) {
  loading.value = true
  errorMsg.value = ''
  try {
    browseData.value = await callBackend<FSBrowseResult>('BrowseServerFS', target)
  } catch (err) {
    errorMsg.value = formatError(err)
  } finally {
    loading.value = false
  }
}

watch(
  () => props.open,
  (isOpen) => {
    if (isOpen) {
      void loadDir(props.initialPath)
    }
  },
)

function onItemClick(item: FSItem) {
  if (item.isDir) {
    void loadDir(item.path)
  } else if (props.kind === 'file') {
    emit('select', item.path)
  }
}
</script>

<template>
  <div
    v-if="open"
    class="fixed inset-0 z-50 flex items-center justify-center bg-black/55 p-4"
    @click.self="emit('close')"
  >
    <div class="deck-panel flex max-h-[80vh] w-full max-w-2xl flex-col overflow-hidden">
      <header class="flex items-center justify-between border-b border-[var(--border-hairline)] px-4 py-3">
        <div class="flex items-center gap-2">
          <Folder :size="16" :stroke-width="1.6" />
          <span class="font-medium">
            {{ kind === 'directory' ? t('fsModal.titleDirectory') : t('fsModal.titleFile') }}
          </span>
        </div>
        <button class="deck-btn !px-2 !py-1" type="button" @click="emit('close')">
          <X :size="14" :stroke-width="1.6" />
        </button>
      </header>

      <div class="flex flex-wrap items-center gap-1.5 border-b border-[var(--border-hairline)] bg-[var(--bg-surface-2)] px-4 py-2">
        <button
          v-for="r in browseData.roots"
          :key="r"
          type="button"
          class="deck-btn font-mono-num !px-2 !py-0.5 !text-xs"
          @click="loadDir(r)"
        >
          {{ r }}
        </button>
        <button
          v-if="browseData.parentPath"
          type="button"
          class="deck-btn ml-auto !px-2.5 !py-0.5 !text-xs"
          @click="loadDir(browseData.parentPath)"
        >
          <ArrowUp :size="13" :stroke-width="1.6" />
          {{ t('fsModal.upLevel') }}
        </button>
      </div>

      <div class="border-b border-[var(--border-hairline)] px-4 py-2 font-mono-num text-xs text-[var(--text-secondary)]">
        {{ browseData.currentPath }}
      </div>

      <div v-if="errorMsg" class="px-4 py-2 text-xs text-[var(--fault-red)]">
        {{ errorMsg }}
      </div>

      <div class="min-h-[260px] flex-1 overflow-y-auto p-2">
        <div v-if="loading" class="p-6 text-center text-xs text-[var(--text-muted)]">
          {{ t('common.loading') }}
        </div>
        <div v-else-if="browseData.items.length === 0" class="p-6 text-center text-xs text-[var(--text-muted)]">
          {{ t('fsModal.emptyDir') }}
        </div>
        <div v-else class="space-y-0.5">
          <button
            v-for="item in browseData.items"
            :key="item.path"
            type="button"
            class="flex w-full items-center gap-2.5 rounded-[3px] px-3 py-1.5 text-left text-xs hover:bg-[var(--bg-surface-hover)]"
            :class="{ 'opacity-45 cursor-default': !item.isDir && kind === 'directory' }"
            @click="onItemClick(item)"
          >
            <Folder v-if="item.isDir" :size="15" :stroke-width="1.6" class="text-[var(--signal-orange)] shrink-0" />
            <FileText v-else :size="15" :stroke-width="1.6" class="text-[var(--text-muted)] shrink-0" />
            <span class="truncate font-mono-num flex-1">{{ item.name }}</span>
          </button>
        </div>
      </div>

      <footer class="flex items-center justify-end gap-2 border-t border-[var(--border-hairline)] px-4 py-2.5">
        <button type="button" class="deck-btn" @click="emit('close')">
          {{ t('common.cancel') }}
        </button>
        <button
          v-if="kind === 'directory' && browseData.currentPath"
          type="button"
          class="deck-btn deck-btn-primary"
          @click="emit('select', browseData.currentPath)"
        >
          <Check :size="14" :stroke-width="1.6" />
          {{ t('fsModal.selectCurrentDir') }}
        </button>
      </footer>
    </div>
  </div>
</template>
