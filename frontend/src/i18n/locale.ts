// Locale preference: detection, persistence and <html lang> synchronization.
// Kept free of vue-i18n imports so stores and the i18n instance can share it
// without a cycle.

export type AppLocale = 'en' | 'ru'
export type LocalePreference = 'auto' | AppLocale

export const LOCALE_STORAGE_KEY = 'mcpproxy-locale'
export const DEFAULT_LOCALE_PREFERENCE: LocalePreference = 'auto'
export const LOCALE_PREFERENCES: readonly LocalePreference[] = ['auto', 'en', 'ru']

export function isLocalePreference(value: unknown): value is LocalePreference {
  return typeof value === 'string' && (LOCALE_PREFERENCES as readonly string[]).includes(value)
}

/** `auto` follows the browser: any `ru*` entry in `navigator.languages` wins. */
export function detectLocale(): AppLocale {
  if (typeof navigator === 'undefined') return 'en'
  const languages = navigator.languages?.length ? navigator.languages : [navigator.language]
  return languages.some((language) => typeof language === 'string' && /^ru/i.test(language)) ? 'ru' : 'en'
}

export function resolveLocale(preference: LocalePreference): AppLocale {
  if (preference === 'en' || preference === 'ru') return preference
  return detectLocale()
}

export function readStoredLocalePreference(): LocalePreference {
  if (typeof localStorage === 'undefined') return DEFAULT_LOCALE_PREFERENCE
  try {
    const stored = localStorage.getItem(LOCALE_STORAGE_KEY)
    return isLocalePreference(stored) ? stored : DEFAULT_LOCALE_PREFERENCE
  } catch {
    // localStorage unavailable (private browsing, etc.)
    return DEFAULT_LOCALE_PREFERENCE
  }
}

export function persistLocalePreference(preference: LocalePreference): void {
  if (typeof localStorage === 'undefined') return
  try {
    localStorage.setItem(LOCALE_STORAGE_KEY, preference)
  } catch {
    // localStorage unavailable (private browsing, etc.) - keep in memory
  }
}

export function applyDocumentLang(locale: AppLocale): void {
  if (typeof document !== 'undefined') document.documentElement.lang = locale
}
