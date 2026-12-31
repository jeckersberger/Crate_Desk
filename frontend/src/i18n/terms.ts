// i18n: aus
/**
 * Eigene Begriffe einer Firma für „Projekt“, „Crew“ und „Lager“. Ersetzt wird erst beim Anzeigen,
 * mitsamt Artikel und Endung, damit aus „Neues Projekt“ „Neue Baustelle“ wird.
 */
export interface ProjectTerm { id: string; one: string; many: string; gender: 'm' | 'f' | 'n'; genitive: string; dativeMany: string; joined: string; en: [one: string, many: string] }

const feminine = (id: string, one: string, joined: string, en: ProjectTerm['en'], many = `${one}en`): ProjectTerm => ({ id, one, many, gender: 'f', genitive: one, dativeMany: many, joined, en })

export const PROJECT_TERMS: ProjectTerm[] = [
  { id: 'projekt', one: 'Projekt', many: 'Projekte', gender: 'n', genitive: 'Projekts', dativeMany: 'Projekten', joined: 'Projekt', en: ['project', 'projects'] },
  { id: 'auftrag', one: 'Auftrag', many: 'Aufträge', gender: 'm', genitive: 'Auftrags', dativeMany: 'Aufträgen', joined: 'Auftrags', en: ['order', 'orders'] },
  { id: 'job', one: 'Job', many: 'Jobs', gender: 'm', genitive: 'Jobs', dativeMany: 'Jobs', joined: 'Job', en: ['job', 'jobs'] },
  { id: 'event', one: 'Event', many: 'Events', gender: 'n', genitive: 'Events', dativeMany: 'Events', joined: 'Event', en: ['event', 'events'] },
  feminine('baustelle', 'Baustelle', 'Baustellen', ['job site', 'job sites'], 'Baustellen'),
  feminine('messe', 'Messe', 'Messe', ['trade fair', 'trade fairs'], 'Messen'),
  feminine('produktion', 'Produktion', 'Produktions', ['production', 'productions']),
  feminine('veranstaltung', 'Veranstaltung', 'Veranstaltungs', ['event', 'events']),
  feminine('vermietung', 'Vermietung', 'Vermietungs', ['rental', 'rentals']),
]
export const CREW_TERMS = [{ id: 'crew', one: 'Crew' }, { id: 'team', one: 'Team' }, { id: 'kolonne', one: 'Kolonne' }]
export const WAREHOUSE_TERMS = [{ id: 'lager', one: 'Lager' }, { id: 'fundus', one: 'Fundus' }, { id: 'depot', one: 'Depot' }]

export interface Terms { project: string; crew: string; warehouse: string }
export const DEFAULT_TERMS: Terms = { project: 'projekt', crew: 'crew', warehouse: 'lager' }

const known = (list: { id: string }[], id: unknown, fallback: string) => list.some(term => term.id === id) ? id as string : fallback
/** Unbekannte oder fehlende Angaben bleiben beim üblichen Wort. */
export function readTerms(value: unknown): Terms {
  const given = (value && typeof value === 'object' ? value : {}) as Partial<Record<keyof Terms, unknown>>
  return { project: known(PROJECT_TERMS, given.project, 'projekt'), crew: known(CREW_TERMS, given.crew, 'crew'), warehouse: known(WAREHOUSE_TERMS, given.warehouse, 'lager') }
}

const FEMININE: Record<string, string> = { das: 'die', ein: 'eine', kein: 'keine', des: 'der', dem: 'der', einem: 'einer', eines: 'einer', diesem: 'dieser', welchem: 'welcher', im: 'in der', zum: 'zur', vom: 'von der' }
const NOMINATIVE: Record<string, string> = { das: 'der' }
const ACCUSATIVE: Record<string, string> = { das: 'den', ein: 'einen', kein: 'keinen' }
/** Danach steht der vierte Fall: „für den Auftrag“, „legt einen Auftrag an“. */
const TAKES_ACCUSATIVE = /(?:^|\s)(?:für|ohne|in|auf|um|sie|legen|legt|setzt|oben|zuerst|passende|klicke hier um|erstelle|wechseln|anderen anlass|\p{L}+st)$/iu

const capital = (like: string, word: string) => like[0] !== like[0].toLowerCase() ? word[0].toUpperCase() + word.slice(1) : word

function decline(word: string, term: ProjectTerm, genitive: boolean, accusative: boolean): string {
  const low = word.toLowerCase()
  if (term.gender === 'f') return capital(word, FEMININE[low] ?? (low === 'dein' ? 'deine' : low.endsWith('es') ? low.slice(0, -2) + (genitive ? 'er' : 'e') : low))
  if (genitive) return word
  const direct = (accusative ? ACCUSATIVE : NOMINATIVE)[low]
  return capital(word, direct ?? (low === 'dein' && accusative ? 'deinen' : low.endsWith('es') ? low.slice(0, -2) + (accusative ? 'en' : 'er') : accusative && /[^e]e$/.test(low) ? `${low}n` : low))
}

const MODIFIER = /^(?:das|ein|kein|dein|des|dem|einem|eines|diese[sm]|welche[sm]|im|zum|vom|\p{L}+(?:es|en|e))$/iu
const DETERMINER = /^(?:das|ein|kein|dein|des|dem|einem|eines|diese[sm]|welche[sm]|im|zum|vom)$/i
const NOUN = /((?:\p{L}+ ){0,3})Projekt(s|en|e)?(?![\p{L}])/gu

/** Sätze, in denen später mit „es“ auf das Projekt verwiesen wird. */
const PRONOUN = [/, um es im Kalender/]

function project(text: string, term: ProjectTerm): string {
  if (term.id === 'projekt' || !text.includes('Projekt')) return text
  const hyphen = text.replace(/Projekt-(?=\p{Lu})/gu, `${term.joined}-`)
  let result = hyphen.replace(NOUN, (match: string, before: string, ending: string | undefined, offset: number, whole: string) => {
    if (ending === 'e') return before + term.many
    if (ending === 'en') return before + term.dativeMany
    const words = before.split(' ').slice(0, -1), genitive = ending === 's'
    let first = words.length
    while (first > 0 && MODIFIER.test(words[first - 1])) { first--; if (DETERMINER.test(words[first])) break }
    const lead = whole.slice(0, offset) + words.slice(0, first).join(' ')
    const rest = whole.slice(offset + match.length)
    const accusative = TAKES_ACCUSATIVE.test(lead) || /^ (?:\p{Ll}+en)(?:$|[.:])/u.test(rest) || /^(?: mit den Reservierungen)? an(?:$|[.,])/.test(rest)
    return [...words.slice(0, first), ...words.slice(first).map(word => decline(word, term, genitive, accusative)), genitive ? term.genitive : term.one].join(' ')
  }).replace(/Projekt(?=\p{Ll})/gu, term.joined)
  if (term.gender !== 'n') for (const pattern of PRONOUN) result = result.replace(pattern, found => found.replace(' es ', term.gender === 'f' ? ' sie ' : ' ihn '))
  return result
}

function crew(text: string, id: string): string {
  if (id === 'crew' || !text.includes('Crew')) return text
  if (id === 'kolonne') return text.replace(/Crew-/g, 'Kolonnen-').replace(/Crew/g, 'Kolonne')
  return text.replace(/([Ii])n der Crew(?!-)/g, '$1m Team').replace(/([Zz])ur Crew(?!-)/g, '$1um Team').replace(/der Crew(?!-)/g, 'des Teams').replace(/Crew/g, 'Team')
}

function english(text: string, term: ProjectTerm): string {
  if (term.id === 'projekt') return text
  const [one, many] = term.en
  return text.replace(/\b([Aa])n? (?=(?:\p{L}+ )?project\b)/gu, (match, a: string, offset: number, whole: string) => /^project\b/.test(whole.slice(offset + match.length)) ? `${a}${/^[aeiou]/.test(one) ? 'n' : ''} ` : match)
    .replace(/\bproject(s?)\b/gi, (match, plural: string) => capital(match, plural ? many : one))
}

/** Liefert die Ersetzung für eine Sprache; null, wenn alles beim üblichen Wort bleibt. */
export function wording(terms: Terms, language: string): ((text: string) => string) | null {
  const noun = PROJECT_TERMS.find(term => term.id === terms.project) ?? PROJECT_TERMS[0]
  const place = WAREHOUSE_TERMS.find(term => term.id === terms.warehouse) ?? WAREHOUSE_TERMS[0]
  if (noun.id === 'projekt' && terms.crew === 'crew' && place.id === 'lager') return null
  if (language === 'de') return text => text === 'Lager' ? place.one : crew(project(text, noun), terms.crew)
  if (language === 'en') return text => english(text, noun)
  return null
}
