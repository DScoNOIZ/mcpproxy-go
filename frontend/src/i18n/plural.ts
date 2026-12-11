// Russian pluralization for vue-i18n.
//
// CLDR Russian categories: one (1, 21, 31, ...), few (2-4, 22-24, ...),
// many (0, 5-20, 25-30, ...), other (fractions such as 1.5).
//
// The Composition API `pluralRules` option is a locale map of functions
// `(choice, choicesLength) => number`, not an Intl.PluralRules instance: the
// return value is the zero-based index of the message form.

const RU_FORMS = ['one', 'few', 'many', 'other'] as const

const ruSelector = new Intl.PluralRules('ru')

export function ruPluralRule(choice: number, choicesLength: number): number {
  const category = ruSelector.select(choice)
  const index = RU_FORMS.indexOf(category as (typeof RU_FORMS)[number])
  const resolved = index === -1 ? RU_FORMS.length - 1 : index
  // Never point past the forms the message actually provides.
  return Math.min(resolved, Math.max(choicesLength - 1, 0))
}
