<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { CalendarClock, History, Play, Square, Save, Check } from 'lucide-vue-next'
import MainCard from '../components/MainCard.vue'
import { callBackend, formatError } from '../api/client'
import type { AutomationSnapshot, BaseConfig, PipelineStepsConfig, ScheduleConfig } from '../types'

const props = defineProps<{
  automation: AutomationSnapshot
  baseConfig: BaseConfig
}>()

const emit = defineEmits<{
  (e: 'update:automation', next: AutomationSnapshot): void
  (e: 'save-config', next: BaseConfig): Promise<void>
  (e: 'notify', ok: boolean, text: string): void
}>()

const { t, tm } = useI18n()

const busy = ref(false)
const stepKeys = ['update_ytdlp', 'download', 'clean_noise', 'archive_webdav', 'git_sync'] as const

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
    schedDraft.week_days = [...(s.week_days || [0])]
    schedDraft.cron_expr = s.cron_expr
    schedDraft.steps = { ...s.steps }
  },
  { immediate: true, deep: true },
)

const allStepsSelected = computed(() => stepKeys.every((k) => schedDraft.steps[k]))

function toggleAllSteps() {
  const nextVal = !allStepsSelected.value
  const nextSteps: PipelineStepsConfig = { ...schedDraft.steps }
  for (const k of stepKeys) {
    nextSteps[k] = nextVal
  }
  schedDraft.steps = nextSteps
}

function toggleStep(k: (typeof stepKeys)[number]) {
  schedDraft.steps[k] = !schedDraft.steps[k]
}

function toggleWeekDay(day: number) {
  const idx = schedDraft.week_days.indexOf(day)
  if (idx >= 0) {
    if (schedDraft.week_days.length > 1) schedDraft.week_days.splice(idx, 1)
  } else {
    schedDraft.week_days.push(day)
  }
}

const lastRun = computed(() => props.automation.history?.[0] ?? null)

function liveStepStatus(stepKey: string): string | null {
  const run = props.automation.currentRun
  if (!run) return null
  const found = run.steps?.find((s) => s.step === stepKey)
  return found ? found.status : null
}

function statusChipStyle(status: string): Record<string, string> {
  if (status === 'succeeded') {
    return { backgroundColor: 'var(--status-ok-soft)', color: 'var(--status-ok)', borderColor: 'transparent' }
  }
  if (status === 'running') {
    return { backgroundColor: 'var(--primary-soft)', color: 'var(--primary)', borderColor: 'transparent' }
  }
  if (status === 'failed') {
    return { backgroundColor: 'var(--status-err-soft)', color: 'var(--status-err)', borderColor: 'transparent' }
  }
  if (status === 'partial' || status === 'cancelled' || status === 'skipped') {
    return { backgroundColor: 'var(--status-warn-soft)', color: 'var(--status-warn)', borderColor: 'transparent' }
  }
  return { backgroundColor: 'var(--bg-surface-3)', color: 'var(--text-secondary)', borderColor: 'transparent' }
}

async function saveSchedule() {
  busy.value = true
  try {
    const nextCfg: BaseConfig = {
      ...props.baseConfig,
      schedule: {
        ...schedDraft,
        week_days: [...schedDraft.week_days],
        steps: { ...schedDraft.steps },
      },
    }
    await emit('save-config', nextCfg)
    const snap = await callBackend<AutomationSnapshot>('GetAutomationSnapshot')
    emit('update:automation', snap)
  } catch (err) {
    emit('notify', false, formatError(err))
  } finally {
    busy.value = false
  }
}

async function triggerPipeline() {
  busy.value = true
  try {
    const snap = await callBackend<AutomationSnapshot>('TriggerPipelineNow')
    emit('update:automation', snap)
  } catch (err) {
    emit('notify', false, formatError(err))
  } finally {
    busy.value = false
  }
}

async function cancelPipeline() {
  try {
    const snap = await callBackend<AutomationSnapshot>('CancelPipeline')
    emit('update:automation', snap)
  } catch (err) {
    emit('notify', false, formatError(err))
  }
}
</script>

<template>
  <div class="flex flex-col gap-5">
    <!-- Top 2 Equal-Baseline Status Cards -->
    <div class="grid grid-cols-1 gap-5 md:grid-cols-2 items-stretch">
      <div class="panel flex h-full flex-col justify-between">
        <div
          class="flex h-[56px] items-center justify-between px-5"
          style="border-bottom: 1px solid var(--border-hairline)"
        >
          <div class="flex items-center gap-2">
            <CalendarClock class="h-4 w-4" style="color: var(--primary)" />
            <span class="text-sm font-semibold" style="color: var(--text-heading)">
              {{ t('scheduler.nextRun') }}
            </span>
          </div>
          <span
            class="chip text-xs font-semibold"
            :style="
              automation.enabled
                ? { backgroundColor: 'var(--status-ok-soft)', color: 'var(--status-ok)', borderColor: 'transparent' }
                : { backgroundColor: 'var(--bg-surface-3)', color: 'var(--text-muted)', borderColor: 'transparent' }
            "
          >
            {{ automation.enabled ? t('common.enabled') : t('common.disabled') }}
          </span>
        </div>

        <div class="flex flex-1 items-center px-5 py-5">
          <span class="font-mono-num truncate text-xl font-bold" style="color: var(--text-heading)">
            {{ automation.enabled && automation.nextRuns?.[0] ? automation.nextRuns[0] : '—' }}
          </span>
        </div>

        <div
          class="flex h-10 items-center justify-between px-5 text-xs"
          style="border-top: 1px solid var(--border-hairline); color: var(--text-muted)"
        >
          <span>{{ t('automation.effectiveCron') }}</span>
          <code class="font-mono-num font-medium" style="color: var(--text-secondary)">
            {{ automation.effectiveCron || '—' }}
          </code>
        </div>
      </div>

      <div class="panel flex h-full flex-col justify-between">
        <div
          class="flex h-[56px] items-center justify-between px-5"
          style="border-bottom: 1px solid var(--border-hairline)"
        >
          <div class="flex items-center gap-2">
            <History class="h-4 w-4" style="color: var(--accent)" />
            <span class="text-sm font-semibold" style="color: var(--text-heading)">
              {{ t('scheduler.lastRun') }}
            </span>
          </div>
          <span
            class="chip text-xs font-semibold"
            :style="lastRun ? statusChipStyle(lastRun.status) : { backgroundColor: 'var(--bg-surface-3)', color: 'var(--text-muted)', borderColor: 'transparent' }"
          >
            {{ lastRun ? t(`status.${lastRun.status}`) : '—' }}
          </span>
        </div>

        <div class="flex flex-1 items-center px-5 py-5">
          <span class="font-mono-num truncate text-xl font-bold" style="color: var(--text-heading)">
            {{ lastRun?.startedAt || '—' }}
          </span>
        </div>

        <div
          class="flex h-10 items-center justify-between px-5 text-xs"
          style="border-top: 1px solid var(--border-hairline); color: var(--text-muted)"
        >
          <span>{{ t('scheduler.lastTrigger') }}</span>
          <span class="font-mono-num font-medium" style="color: var(--text-secondary)">
            {{
              lastRun
                ? lastRun.trigger === 'scheduled'
                  ? t('automation.triggerScheduled')
                  : t('automation.triggerManual')
                : '—'
            }}
          </span>
        </div>
      </div>
    </div>

    <!-- Bottom 50/50 Horizontal Split -->
    <div class="grid grid-cols-1 gap-5 xl:grid-cols-2 items-stretch">
      <!-- Left: Schedule Config -->
      <MainCard :title="t('scheduler.configTitle')">
        <template #secondary>
          <button
            type="button"
            class="btn btn-outlined h-[38px]"
            :disabled="busy"
            @click="saveSchedule"
          >
            <Save class="h-4 w-4" />
            <span>{{ t('common.save') }}</span>
          </button>
          <button
            v-if="automation.running"
            type="button"
            class="btn btn-danger h-[38px]"
            @click="cancelPipeline"
          >
            <Square class="h-4 w-4" />
            <span>{{ t('common.stop') }}</span>
          </button>
          <button
            v-else
            type="button"
            class="btn btn-primary h-[38px]"
            :disabled="busy"
            @click="triggerPipeline"
          >
            <Play class="h-4 w-4" />
            <span>{{ t('scheduler.triggerNow') }}</span>
          </button>
        </template>

        <div class="flex flex-col gap-4">
          <!-- Enable Toggle -->
          <label class="panel-sub flex h-12 cursor-pointer items-center justify-between px-4">
            <span class="text-sm font-medium" style="color: var(--text-primary)">
              {{ t('automation.enableSchedule') }}
            </span>
            <input v-model="schedDraft.enabled" type="checkbox" class="h-4 w-4 accent-[var(--accent)]" />
          </label>

          <!-- Mode Segmented Buttons -->
          <div class="flex min-h-[42px] items-center gap-3">
            <label class="w-32 shrink-0 text-sm font-medium" style="color: var(--text-secondary)">
              {{ t('automation.modeLabel') }}
            </label>
            <div class="grid min-w-0 flex-1 grid-cols-3 gap-2">
              <button
                v-for="m in (['daily', 'weekly', 'cron'] as const)"
                :key="m"
                type="button"
                class="btn h-[38px] text-sm"
                :class="schedDraft.mode === m ? 'btn-primary' : 'btn-outlined'"
                @click="schedDraft.mode = m"
              >
                {{ t(`automation.mode${m.charAt(0).toUpperCase() + m.slice(1)}`) }}
              </button>
            </div>
          </div>

          <!-- Mode-Specific Single-Row Input -->
          <div v-if="schedDraft.mode === 'daily'" class="flex min-h-[42px] items-center gap-3">
            <label class="w-32 shrink-0 text-sm font-medium" style="color: var(--text-secondary)">
              {{ t('automation.executionTime') }}
            </label>
            <input
              v-model="schedDraft.daily_time"
              type="time"
              class="input-base font-mono-num h-[38px] min-w-0 flex-1"
            />
          </div>

          <template v-else-if="schedDraft.mode === 'weekly'">
            <div class="flex min-h-[42px] items-center gap-3">
              <label class="w-32 shrink-0 text-sm font-medium" style="color: var(--text-secondary)">
                {{ t('automation.executionTime') }}
              </label>
              <input
                v-model="schedDraft.daily_time"
                type="time"
                class="input-base font-mono-num h-[38px] min-w-0 flex-1"
              />
            </div>
            <div class="flex min-h-[42px] items-center gap-3">
              <label class="w-32 shrink-0 text-sm font-medium" style="color: var(--text-secondary)">
                {{ t('automation.weekDays') }}
              </label>
              <div class="grid min-w-0 flex-1 grid-cols-4 gap-1.5 sm:grid-cols-7">
                <button
                  v-for="(label, idx) in (tm('automation.days') as string[])"
                  :key="idx"
                  type="button"
                  class="btn h-[38px] !px-2 !text-xs"
                  :class="schedDraft.week_days.includes(idx) ? 'btn-primary' : 'btn-outlined'"
                  @click="toggleWeekDay(idx)"
                >
                  {{ label }}
                </button>
              </div>
            </div>
          </template>

          <div v-else class="flex min-h-[42px] items-center gap-3">
            <label class="w-32 shrink-0 text-sm font-medium" style="color: var(--text-secondary)">
              {{ t('automation.cronExpr') }}
            </label>
            <input
              v-model="schedDraft.cron_expr"
              type="text"
              placeholder="0 3 * * *"
              class="input-base font-mono-num h-[38px] min-w-0 flex-1"
            />
          </div>
        </div>
      </MainCard>

      <!-- Right: Pipeline Steps -->
      <MainCard :title="t('automation.taskStepsTitle')">
        <template #secondary>
          <button
            type="button"
            class="btn btn-outlined h-[38px] !px-3.5 !text-xs"
            @click="toggleAllSteps"
          >
            {{ allStepsSelected ? t('common.deselectAll') : t('common.selectAll') }}
          </button>
        </template>

        <div class="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
          <button
            v-for="stepKey in stepKeys"
            :key="stepKey"
            type="button"
            class="panel-sub flex h-14 cursor-pointer items-center justify-between gap-3 px-4 text-left transition-all"
            :style="
              schedDraft.steps[stepKey]
                ? { borderColor: 'var(--accent)', backgroundColor: 'var(--accent-soft)' }
                : {}
            "
            @click="toggleStep(stepKey)"
          >
            <span class="truncate text-sm font-medium" style="color: var(--text-heading)">
              {{ t(`automation.step_${stepKey}`) }}
            </span>
            <div class="flex shrink-0 items-center gap-2">
              <span
                v-if="liveStepStatus(stepKey)"
                class="chip !px-2 !py-0.5 !text-[10px] font-semibold"
                :style="statusChipStyle(liveStepStatus(stepKey)!)"
              >
                {{ t(`status.${liveStepStatus(stepKey)}`) }}
              </span>
              <span
                class="flex h-5 w-5 items-center justify-center rounded-md border transition-colors"
                :style="
                  schedDraft.steps[stepKey]
                    ? { backgroundColor: 'var(--accent)', borderColor: 'var(--accent)', color: '#fff' }
                    : { borderColor: 'var(--border-strong)', color: 'transparent' }
                "
              >
                <Check class="h-3.5 w-3.5" />
              </span>
            </div>
          </button>
        </div>
      </MainCard>
    </div>
  </div>
</template>
