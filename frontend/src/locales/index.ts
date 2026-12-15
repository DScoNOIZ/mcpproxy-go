// Namespace fragment assembly.
//
// Each `src/locales/<locale>/<namespace>.json` file is one ownership unit.
// EN fragments are eager (the reference locale, always in the bundle); RU
// fragments are lazy chunks loaded on demand by `loadLocaleMessages`.

import type { AppLocale } from '@/i18n/locale'

export type MessageTree = { [key: string]: string | MessageTree }

type NamespaceModule = { default: MessageTree }
type NamespaceLoader = () => Promise<NamespaceModule>

const enModules = import.meta.glob('./en/*.json', { eager: true }) as Record<string, NamespaceModule>
const ruModules = import.meta.glob('./ru/*.json') as Record<string, NamespaceLoader>

function namespaceOf(path: string): string {
  return path.slice(path.lastIndexOf('/') + 1, -'.json'.length)
}

function assemble(modules: Record<string, NamespaceModule>): MessageTree {
  const tree: MessageTree = {}
  for (const [path, module] of Object.entries(modules)) {
    tree[namespaceOf(path)] = module.default
  }
  return tree
}

export const enMessages: MessageTree = assemble(enModules)

/**
 * Resolve one locale's fragments. EN is already in the bundle; every other
 * locale goes through its lazy glob.
 */
export async function loadLocale(locale: AppLocale): Promise<MessageTree> {
  if (locale === 'en') return enMessages
  const entries = await Promise.all(
    Object.entries(ruModules).map(async ([path, load]) => [namespaceOf(path), (await load()).default] as const),
  )
  return Object.fromEntries(entries)
}
