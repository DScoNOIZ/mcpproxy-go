# Improvements backlog

Follow-ups from Spec 147 (Web UI i18n). None of them blocks the initial
English/Russian localization; they are recorded here so the decisions are not
lost.

## Backend prose localization (Go + tray + CLI)

- Backend free-form prose stays English in this iteration (R3):
  `health.summary`, attention `Summary`/`Detail`, `err.message` payloads,
  `Diagnostic.UserMessage`, `UpdateInfo.BehindSummary`.
- Next step: localize the Go messages, the tray (`internal/tray`, `native/macos`)
  and CLI output. This spans several surfaces, so it needs one shared locale
  source and a decision on how the locale reaches the backend (config,
  `Accept-Language`, or both).
- The Web UI already maps enum-like status tokens to localized labels; only
  free-form prose is affected.

## Script-side extraction automation

- Extraction of script-side UI literals is currently manual, backed by the
  guard's script pass (D11).
- Next step: a codemod that moves `addToast` first arguments and
  `label`/`message`/`title`/`placeholder`/`help`/`description`/`error`/`hint`/`text`
  properties into the owning namespace automatically. The Intlify CLI has no
  `extract` command (2026), so this would be our own script.

## ESLint plugin when lint is revived

- `@intlify/eslint-plugin-vue-i18n` was deferred (D12) because `npm run lint` is a
  stub in this repository.
- When ESLint is migrated to flat config, add the plugin with at least
  `no-raw-text`, `no-missing-keys` and `no-unused-keys`.

## Additional locales

- Russian is the only non-English locale. Adding another one is not just a new
  fragment directory:
  - `src/i18n/locale.ts`: `AppLocale`, `LOCALE_PREFERENCES`, detection, storage.
  - `src/locales/index.ts`: the lazy loader is currently RU-specific.
  - `src/i18n/index.ts`: the `messages` placeholder and a `pluralRules` entry if
    the language's CLDR categories differ from English.
  - `src/components/SidebarNav.vue`: the switcher option.
  - `scripts/i18n-check.mjs` and `tests/unit/i18n-catalog.spec.ts`: both compare
    `en` against `ru` explicitly today.
  - A Playwright sweep for the new locale if it gets screen verification.

## Guard: usage-to-catalog existence check

- `npm run i18n:check` verifies catalogs and sources, but it does not check that
  every `$t()` / `t()` key actually exists in a catalog.
- Today the catalog spec plus the test-mode `missing` handler catch this (a
  missing key throws in tests), but a production-only typo would fall back to
  the key.
- Next step: add a static pass that collects literal `t('...')` keys and compares
  them with the flattened EN catalog, and report unused catalog keys at the same
  time.

## Russian terminology review

- `Locked` / `Switchable` (the client binding mode) is rendered
  «Заблокирован / Переключаемый» in the clients dialogs and
  «Закреплено / Переключаемый» in the profiles surfaces. Pick one term pair in
  the next RU review - «Заблокирован» collides with the real blocked state in the
  same screens, so «Закреплено» is the proposed winner.
- `upstream-сервер` is mandated by FR-023 but reads awkwardly as a heading
  («Upstream-серверы»); keep it for recognizability unless the terminology is
  reopened.
