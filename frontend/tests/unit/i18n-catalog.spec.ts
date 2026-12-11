// Catalog invariants (Spec 147 FR-012, FR-017, FR-031, D9, D15).
//
// Runs without the guard script so CI catches the same problems: EN/RU parity,
// placeholder sets, RU plural form counts, message hygiene and per-message
// compilation. Locale detection and persistence are covered against jsdom.

import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { nextTick } from 'vue'
import { createPinia, setActivePinia } from 'pinia'
import ts from 'typescript'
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

// ---------------------------------------------------------------------------
// Helper return literals (guard extension, Spec 147 R1).
//
// scripts/i18n-check.mjs sees template text and addToast/property literals but
// NOT the strings a .ts helper RETURNS — exactly how English copy survived in
// utils/telemetryState.ts and utils/reviewQueue.ts after their surfaces were
// extracted (found by RU OCR 2026-12: the strings rendered inside the localized
// UI). Files listed here have their helper copy in the catalog: every
// copy-looking string literal reachable from a return statement or arrow body
// must be a catalog key. Add a file here when its helper copy moves into a
// catalog; mark an intentional data literal with `// i18n-ignore`.
// ---------------------------------------------------------------------------

const HELPER_FILES = [
  'src/utils/telemetryState.ts',
  'src/utils/reviewQueue.ts',
  'src/utils/health.ts',
  'src/utils/healthTone.ts',
]

const hasLetters = (value: string) => /\p{L}/u.test(value)
const looksLikeCopy = (value: string) => {
  if (!hasLetters(value)) return false
  return /\s/.test(value.trim()) || (/^[A-Z]/.test(value) && /[a-z]/.test(value))
}

function helperReturnLiteralFindings(relPath: string, sourceOverride?: string): string[] {
  const source = sourceOverride ?? readFileSync(join(dirname(fileURLToPath(import.meta.url)), '..', '..', relPath), 'utf8')
  const sf = ts.createSourceFile(relPath, source, ts.ScriptTarget.Latest, true, ts.ScriptKind.TS)
  const lines = source.split('\n')
  const ignored = (node: ts.Node) => {
    const { line } = sf.getLineAndCharacterOfPosition(node.getStart(sf))
    return (lines[line] ?? '').includes('i18n-ignore')
  }
  const report = (node: ts.Node, text: string): void => {
    if (!looksLikeCopy(text) || ignored(node)) return
    const { line } = sf.getLineAndCharacterOfPosition(node.getStart(sf))
    findings.push(`${relPath}:${line + 1} "${text.trim().slice(0, 80)}"`)
  }
  const findings: string[] = []
  // Walk once; template expressions flag their literal parts and recurse into
  // the interpolations, so nested object properties and conditionals inside a
  // returned value are covered too.
  const visit = (node: ts.Node): void => {
    if (ts.isTemplateExpression(node)) {
      for (const piece of [node.head, ...node.templateSpans.map((span) => span.literal)]) report(piece, piece.text)
      for (const span of node.templateSpans) visit(span.expression)
      return
    }
    if (ts.isStringLiteral(node) || ts.isNoSubstitutionTemplateLiteral(node)) {
      report(node, node.text)
      return
    }
    if (ts.isParenthesizedExpression(node)) {
      visit(node.expression)
      return
    }
    ts.forEachChild(node, visit)
  }
  const scanBody = (node: ts.ReturnStatement | ts.ArrowFunction): void => {
    const body = ts.isReturnStatement(node) ? node.expression : node.body && !ts.isBlock(node.body) ? node.body : undefined
    if (body) visit(body)
  }
  const walk = (node: ts.Node): void => {
    if (ts.isReturnStatement(node) || ts.isArrowFunction(node)) scanBody(node)
    ts.forEachChild(node, walk)
  }
  walk(sf)
  return findings
}

describe('extracted helper files keep UI copy in the catalog', () => {
  it('returns no copy-looking literals from helper functions', () => {
    expect(HELPER_FILES.flatMap((relPath) => helperReturnLiteralFindings(relPath))).toEqual([])
  })

  it('catches a re-introduced helper literal (self-test of the guard)', () => {
    const seeded = 'export const f = (s: string): string => `Hello ${s} world`\n'
    expect(helperReturnLiteralFindings('probe.ts', seeded)).toEqual(['probe.ts:1 "Hello"'])
    const ignored = 'export const f = (): string => "Only data" // i18n-ignore\n'
    expect(helperReturnLiteralFindings('probe.ts', ignored)).toEqual([])
  })
})
