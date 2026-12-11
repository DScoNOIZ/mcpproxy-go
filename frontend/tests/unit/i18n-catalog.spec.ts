// Catalog invariants (Spec 147 FR-012, FR-017, FR-031, D9, D15).
//
// Runs without the guard script so CI catches the same problems: EN/RU parity,
// placeholder sets, RU plural form counts, message hygiene and per-message
// compilation. Locale detection and persistence are covered against jsdom.

import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { nextTick } from 'vue'
import { createPinia, setActivePinia } from 'pinia'
import { readFileSync, readdirSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { i18n, loadLocaleMessages } from '@/i18n'
import { LOCALE_STORAGE_KEY, detectLocale, resolveLocale } from '@/i18n/locale'
import { ruPluralRule } from '@/i18n/plural'
import { useSystemStore } from '@/stores/system'

const LOCALES_DIR = join(dirname(fileURLToPath(import.meta.url)), '..', '..', 'src', 'locales')

type CatalogTree = Record<string, Record<string, unknown>>

function readCatalog(locale: 'en' | 'ru'): CatalogTree {
  const dir = join(LOCALES_DIR, locale)
  const catalog: CatalogTree = {}
  for (const file of readdirSync(dir).filter((name) => name.endsWith('.json')).sort()) {
    catalog[file.slice(0, -'.json'.length)] = JSON.parse(readFileSync(join(dir, file), 'utf8'))
  }
  return catalog
}

function flatten(node: Record<string, unknown>, prefix = '', out = new Map<string, string>()): Map<string, string> {
  for (const [key, value] of Object.entries(node)) {
    const full = prefix ? `${prefix}.${key}` : key
    if (value && typeof value === 'object' && !Array.isArray(value)) {
      flatten(value as Record<string, unknown>, full, out)
    } else {
      out.set(full, String(value))
    }
  }
  return out
}

function placeholders(value: string): string[] {
  return [...new Set([...value.matchAll(/\{([a-zA-Z0-9_]+)\}/g)].map((match) => match[1]))].sort()
}

const forms = (value: string) => value.split(/(?<!\\)\|/)

const EN = flatten(readCatalog('en'))
const RU = flatten(readCatalog('ru'))

describe('catalog invariants', () => {
  it('keeps en and ru at key parity', () => {
    const missingInRu = [...EN.keys()].filter((key) => !RU.has(key)).sort()
    const missingInEn = [...RU.keys()].filter((key) => !EN.has(key)).sort()
    expect({ missingInRu, missingInEn }).toEqual({ missingInRu: [], missingInEn: [] })
  })

  it('keeps placeholder sets equal per key', () => {
    const mismatches: string[] = []
    for (const [key, enValue] of EN) {
      if (!RU.has(key)) continue
      const ruValue = RU.get(key) as string
      if (placeholders(enValue).join(',') !== placeholders(ruValue).join(',')) {
        mismatches.push(`${key}: en={${placeholders(enValue)}} ru={${placeholders(ruValue)}}`)
      }
    }
    expect(mismatches).toEqual([])
  })

  it('uses exactly four ru forms for every plural message', () => {
    const offenders = [...RU]
      .filter(([, value]) => value.includes('{count}') && forms(value).length !== 4)
      .map(([key, value]) => `${key}: ${forms(value).length}`)
    expect(offenders).toEqual([])
  })

  it('keeps catalog values free of HTML entities', () => {
    const offenders = [...EN, ...RU].filter(([, value]) => /&[a-z]+;/i.test(value)).map(([key]) => key)
    expect(offenders).toEqual([])
  })
})

describe('russian plural rule', () => {
  it.each([
    [1, 0],
    [2, 1],
    [5, 2],
    [1.5, 3],
    [11, 2],
    [21, 0],
    [22, 1],
    [25, 2],
  ])('maps count %s to form index %s', (count, index) => {
    expect(ruPluralRule(count, 4)).toBe(index)
  })

  it('clamps to the forms a message provides', () => {
    expect(ruPluralRule(2, 2)).toBe(1)
    expect(ruPluralRule(5, 1)).toBe(0)
  })
})

describe('locale detection', () => {
  const originalLanguages = navigator.languages

  function setLanguages(languages: string[]) {
    Object.defineProperty(navigator, 'languages', { value: languages, configurable: true })
  }

  afterEach(() => {
    Object.defineProperty(navigator, 'languages', { value: originalLanguages, configurable: true })
  })

  it('selects ru when any navigator language is ru*', () => {
    setLanguages(['de-DE', 'ru-RU'])
    expect(detectLocale()).toBe('ru')
    expect(resolveLocale('auto')).toBe('ru')
  })

  it('falls back to en for other languages', () => {
    setLanguages(['de-DE', 'en-US'])
    expect(detectLocale()).toBe('en')
  })

  it('honours an explicit preference over detection', () => {
    setLanguages(['ru-RU'])
    expect(resolveLocale('en')).toBe('en')
    expect(resolveLocale('ru')).toBe('ru')
  })
})

describe('locale persistence', () => {
  beforeEach(() => {
    localStorage.clear()
    setActivePinia(createPinia())
  })

  afterEach(() => {
    localStorage.clear()
    i18n.global.locale.value = 'en'
    document.documentElement.lang = 'en'
  })

  it('persists the choice and applies it immediately', async () => {
    const store = useSystemStore()
    expect(store.locale).toBe('auto')

    await store.setLocale('ru')
    await nextTick()
    expect(localStorage.getItem(LOCALE_STORAGE_KEY)).toBe('ru')
    expect(store.locale).toBe('ru')
    expect(store.resolvedLocale).toBe('ru')
    expect(i18n.global.locale.value).toBe('ru')
    expect(document.documentElement.lang).toBe('ru')

    await store.setLocale('en')
    await nextTick()
    expect(localStorage.getItem(LOCALE_STORAGE_KEY)).toBe('en')
    expect(i18n.global.locale.value).toBe('en')
    expect(document.documentElement.lang).toBe('en')
  })

  it('restores a stored preference on store creation', async () => {
    localStorage.setItem(LOCALE_STORAGE_KEY, 'ru')
    const store = useSystemStore()
    expect(store.locale).toBe('ru')
    expect(store.resolvedLocale).toBe('ru')
    // Let the pending RU application settle, then reset for the next test.
    await store.setLocale('en')
  })

  it('ignores an invalid stored value', () => {
    localStorage.setItem(LOCALE_STORAGE_KEY, 'klingon')
    const store = useSystemStore()
    expect(store.locale).toBe('auto')
  })
})

describe('message rendering', () => {
  it('throws on a missing key in tests and records the issue', () => {
    expect(() => i18n.global.t('common.no.such.key')).toThrow(/missing message/)
    const issues = window.__i18nIssues ?? []
    expect(issues.some((issue) => issue.key === 'common.no.such.key' && issue.kind === 'missing')).toBe(true)
    window.__i18nIssues = []
  })

  it('compiles every en and ru message with sample params', async () => {
    await loadLocaleMessages('ru')
    const problems: string[] = []
    for (const [locale, catalog] of [
      ['en', EN],
      ['ru', RU],
    ] as const) {
      for (const [key, value] of catalog) {
        const params = Object.fromEntries(
          placeholders(value).map((name) => [name, name === 'count' ? 3 : 'Sample']),
        )
        const rendered = i18n.global.t(key, params, { locale })
        if (rendered === key) problems.push(`${locale}:${key}: unresolved key`)
        if (/\{[a-zA-Z0-9_]+\}/.test(rendered)) problems.push(`${locale}:${key}: residual placeholder (${rendered})`)
        if (rendered.includes('|')) problems.push(`${locale}:${key}: residual plural separator (${rendered})`)
      }
    }
    expect(problems).toEqual([])
  })

  it('records no i18n issues during the suite', () => {
    expect(window.__i18nIssues ?? []).toEqual([])
  })
})
