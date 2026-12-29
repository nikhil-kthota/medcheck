export type Status = 'mentioned' | 'no_mention' | 'incomplete' | 'no_labels' | 'same_ingredient'

export interface Content {
  name: string
  strength?: string
}

/** One medicine in the search list. */
export interface Item {
  id: string
  name: string
  maker?: string
  country: string // empty for a plain ingredient
  contents?: Content[] // missing when the list only has a brand name
  partial?: boolean // the list left some ingredients out
  discontinued?: boolean
}

export interface SearchResult {
  items: Item[]
  total: number
  close: boolean // nothing matched as typed; these are similar names
}

export interface Uses {
  text: string
  works?: string
  source: string
  title?: string
  url: string
  isSummary?: boolean
}

export interface Part extends Content {
  knownAs?: string // its name on US labels, when that differs
  uses?: Uses
  unavailable?: boolean // a source could not be read
  group?: string
}

export interface Medicine extends Item {
  source: string
  sourceUrl?: string
  official: boolean
  uses?: Uses
  parts: Part[]
}

export interface Source {
  labelTitle: string
  country: string
  labelDate?: string
  section: string
  text: string
  isSummary: boolean
  url: string
}

export interface Evidence extends Source {
  labelOf: string
  matchedOn: string
  viaClass?: string
  saysNoIssue: boolean
}

export interface Point {
  effect: string
  text: string
  evidence: number
  sentence: string
}

export interface Finding {
  productA: string
  productB: string
  ingredientA: string
  ingredientB: string
  status: Status
  missingLabels?: string[]
  unknownGroups?: string[]
  partialLists?: string[]
  points: Point[]
  evidence: Evidence[]
}

export interface Answer extends Source {
  medicine: string
}

export interface CheckReport {
  findings: Finding[]
}

export interface AskReport {
  urgent?: string
  answers: Answer[]
  missingLabels?: string[]
}

/** Carries the server's own message, plus any urgent note sent with a failure. */
export class ApiError extends Error {
  urgent?: string
  constructor(message: string, urgent?: string) {
    super(message)
    this.urgent = urgent
  }
}

async function post<T>(path: string, body: unknown, signal: AbortSignal): Promise<T> {
  let res: Response
  try {
    res = await fetch(path, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
      signal,
    })
  } catch (e) {
    if (signal.aborted) throw e
    throw new ApiError("Can't reach the medicine checker. Make sure its server is running, then try again.")
  }
  const data = await res.json().catch(() => null)
  if (!res.ok || !data) {
    throw new ApiError(
      data?.error ?? "Can't reach the medicine checker. Make sure its server is running, then try again.",
      data?.urgent,
    )
  }
  return data
}

export const search = (query: string, country: string, limit: number, signal: AbortSignal) =>
  post<SearchResult>('/api/search', { query, country, limit }, signal)

export const medicine = (id: string, signal: AbortSignal) => post<Medicine>('/api/medicine', { id }, signal)

export const check = (medicines: string[], signal: AbortSignal) =>
  post<CheckReport>('/api/check', { medicines }, signal)

export const ask = (medicines: string[], question: string, signal: AbortSignal) =>
  post<AskReport>('/api/ask', { medicines, question }, signal)

export const urgent = (question: string, signal: AbortSignal) =>
  post<{ urgent: string }>('/api/urgent', { question }, signal)

/** What stands on the shelf before anyone searches. Not worth an error if it fails. */
export const shelf = (): Promise<Item[]> =>
  fetch('/api/shelf')
    .then((r) => (r.ok ? r.json() : []))
    .catch(() => [])
