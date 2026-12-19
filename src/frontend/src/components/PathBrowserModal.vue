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
    class="fixed inset-0 z-50 flex items-center justify-center bg-black/55 p-4 backdrop-blur-[1px]"
    @click.self="emit('close')"
  >
    <div class="panel flex max-h-[80vh] w-full max-w-2xl flex-col overflow-hidden">
      <header
        class="flex min-h-[64px] shrink-0 items-center justify-between px-5 py-3"
        style="border-bottom: 1px solid var(--border-hairline)"
      >
        <div class="flex items-center gap-2.5">
          <Folder class="h-5 w-5" style="color: var(--primary)" />
          <span class="text-base font-semibold" style="color: var(--text-heading)">
            {{ kind === 'directory' ? t('fsModal.titleDirectory') : t('fsModal.titleFile') }}
          </span>
        </div>
        <button type="button" class="btn !min-h-[34px] !px-2.5 !py-1" @click="emit('close')">
          <X class="h-4 w-4" />
        </button>
      </header>

      <div
        class="flex flex-wrap items-center gap-2 px-5 py-2.5"
        style="
          background-color: var(--bg-surface-2);
          border-bottom: 1px solid var(--border-hairline);
        "
      >
        <button
          v-for="r in browseData.roots"
          :key="r"
          type="button"
          class="btn font-mono-num !min-h-[32px] !px-2.5 !py-1 !text-xs"
          @click="loadDir(r)"
        >
          {{ r }}
        </button>
        <button
          v-if="browseData.parentPath"
          type="button"
          class="btn btn-outlined ml-auto !min-h-[32px] !px-3 !py-1 !text-xs"
          @click="loadDir(browseData.parentPath)"
        >
          <ArrowUp class="h-3.5 w-3.5" />
          {{ t('fsModal.upLevel') }}
        </button>
      </div>

      <div
        class="font-mono-num truncate px-5 py-2 text-xs"
        style="
          border-bottom: 1px solid var(--border-hairline);
          color: var(--text-secondary);
        "
      >
        {{ browseData.currentPath || '—' }}
      </div>

      <div v-if="errorMsg" class="px-5 py-2 text-xs" style="color: var(--status-err)">
        {{ errorMsg }}
      </div>

      <div class="min-h-[260px] flex-1 overflow-y-auto p-3">
        <div v-if="loading" class="p-8 text-center text-sm" style="color: var(--text-muted)">
          {{ t('common.loading') }}
        </div>
        <div
          v-else-if="browseData.items.length === 0"
          class="p-8 text-center text-sm"
          style="color: var(--text-muted)"
        >
          {{ t('fsModal.emptyDir') }}
        </div>
        <div v-else class="space-y-1">
          <button
            v-for="item in browseData.items"
            :key="item.path"
            type="button"
            class="flex w-full items-center gap-2.5 rounded-lg px-3 py-2 text-left text-sm transition-colors hover:bg-[var(--bg-surface-3)]"
            :class="{ 'cursor-default opacity-45': !item.isDir && kind === 'directory' }"
            @click="onItemClick(item)"
          >
            <Folder
              v-if="item.isDir"
              class="h-4 w-4 shrink-0"
              style="color: var(--primary)"
            />
            <FileText
              v-else
              class="h-4 w-4 shrink-0"
              style="color: var(--text-muted)"
            />
            <span class="font-mono-num flex-1 truncate" style="color: var(--text-primary)">
              {{ item.name }}
            </span>
          </button>
        </div>
      </div>

      <footer
        class="flex shrink-0 items-center justify-end gap-2.5 px-5 py-3"
        style="border-top: 1px solid var(--border-hairline)"
      >
        <button type="button" class="btn btn-outlined" @click="emit('close')">
          {{ t('common.cancel') }}
        </button>
        <button
          v-if="kind === 'directory' && browseData.currentPath"
          type="button"
          class="btn btn-primary"
          @click="emit('select', browseData.currentPath)"
        >
          <Check class="h-4 w-4" />
          {{ t('fsModal.selectCurrentDir') }}
        </button>
      </footer>
    </div>
  </div>
</template>
