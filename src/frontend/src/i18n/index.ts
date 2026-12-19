import { createI18n } from 'vue-i18n'
import zhCN from '../locales/zh-CN.json'
import enUS from '../locales/en-US.json'

export type SupportedLocale = 'zh-CN' | 'en-US'
export type ThemeMode = 'light' | 'dark' | 'system'

export const i18n = createI18n({
  legacy: false,
  locale: 'zh-CN',
  fallbackLocale: 'en-US',
  messages: {
    'zh-CN': zhCN,
    'en-US': enUS,
  },
})

export function applyLocale(locale: SupportedLocale) {
  i18n.global.locale.value = locale
  document.documentElement.lang = locale
}

let currentThemeMode: ThemeMode = 'dark'
let mediaListenerBound = false

function resolveIsDark(theme: ThemeMode): boolean {
  if (theme === 'system') {
    return typeof window !== 'undefined' && window.matchMedia('(prefers-color-scheme: dark)').matches
  }
  return theme === 'dark'
}

export function applyTheme(theme: ThemeMode) {
  currentThemeMode = theme
  const isDark = resolveIsDark(theme)
  document.documentElement.classList.toggle('dark', isDark)
  document.documentElement.setAttribute('data-theme', isDark ? 'dark' : 'light')

  if (!mediaListenerBound && typeof window !== 'undefined' && window.matchMedia) {
    mediaListenerBound = true
    const mq = window.matchMedia('(prefers-color-scheme: dark)')
    mq.addEventListener?.('change', () => {
      if (currentThemeMode === 'system') {
        const nextDark = mq.matches
        document.documentElement.classList.toggle('dark', nextDark)
        document.documentElement.setAttribute('data-theme', nextDark ? 'dark' : 'light')
      }
    })
  }
}
