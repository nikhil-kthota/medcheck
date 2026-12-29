import type { Evidence, Finding, Medicine, Status } from './api'

/** What a link in the strip shows. "waiting" and "failed" are never shown as a result. */
export type PairState = Status | 'waiting' | 'failed'

export interface Pair {
  key: string
  /** Names as shown. */
  a: string
  b: string
  ids: [string, string]
  /** Positions in the strip. */
  i: number
  j: number
  state: PairState
  findings: Finding[]
}

// Most important first: a pair of products shows its most important finding.
const ORDER: Status[] = ['same_ingredient', 'mentioned', 'no_labels', 'incomplete', 'no_mention']

export const pairKey = (a: string, b: string) => `${a}\u0000${b}`

export function buildPairs(items: { id: string; name: string }[], findings: Finding[], failed: boolean): Pair[] {
  const byKey = Map.groupBy(findings, (f) => pairKey(f.productA, f.productB))
  return items.flatMap((a, i) =>
    items.slice(i + 1).map((b, k) => {
      const key = pairKey(a.id, b.id)
      const own = [...(byKey.get(key) ?? [])].sort((x, y) => ORDER.indexOf(x.status) - ORDER.indexOf(y.status))
      return { key, a: a.name, b: b.name, ids: [a.id, b.id], i, j: i + 1 + k, findings: own, state: own[0]?.status ?? (failed ? 'failed' : 'waiting') }
    }),
  )
}

export const isWarning = (s: PairState) => s === 'mentioned' || s === 'same_ingredient'

export const STATE_LABEL: Record<PairState, string> = {
  same_ingredient: 'Same ingredient twice',
  mentioned: 'Labels mention this pair',
  incomplete: "Couldn't check fully",
  no_labels: 'No labels to check',
  no_mention: 'No mention found',
  waiting: 'Checking',
  failed: 'Not checked',
}

export function firstToRead(pairs: Pair[]): Pair | undefined {
  // A label that advises against the pair opens first, then a doubled ingredient.
  const against = pairs.find((p) => p.findings.some((f) => f.points.some((x) => x.effect === 'avoid')))
  return against ?? pairs.find((p) => p.state === 'same_ingredient') ?? pairs.find((p) => p.state === 'mentioned') ?? pairs[0]
}

/** From label names to the ones on the pack in the person's hand, such as paracetamol. */
export function nameMap(medicines: Medicine[]): Map<string, string> {
  return new Map(medicines.flatMap((m) => m.parts.flatMap((p) => (p.knownAs ? [[p.knownAs, p.name] as const] : []))))
}

export interface Mark {
  text: string
  marked: boolean
}

/** Splits label text around the sentences a plain-language line rests on. */
export function highlight(text: string, sentences: string[]): Mark[] {
  const clean = text.replace(/\s+/g, ' ').trim()
  const spans = [...sentences]
    .map((s) => s.replace(/\s+/g, ' ').trim())
    .filter(Boolean)
    .map((s) => [clean.indexOf(s), clean.indexOf(s) + s.length] as [number, number])
    .filter(([start]) => start >= 0)
    .sort((x, y) => x[0] - y[0])
  const out: Mark[] = []
  let at = 0
  for (const [start, end] of spans) {
    if (end <= at) continue
    const from = Math.max(start, at)
    const gap = clean.slice(at, from)
    const last = out.at(-1)
    if (last?.marked && !gap.trim()) last.text += gap + clean.slice(from, end)
    else {
      if (gap) out.push({ text: gap, marked: false })
      out.push({ text: clean.slice(from, end), marked: true })
    }
    at = end
  }
  if (at < clean.length) out.push({ text: clean.slice(at), marked: false })
  return out
}

// Tables come through as one enormous sentence; marking all of it marks nothing.
const LONG = 320

/** Marks the sentence, or only the matched name when there is none or it is a long list. */
export function marksFor(f: Finding, ev: Evidence): Mark[] {
  const i = f.evidence.indexOf(ev)
  const own = f.points.filter((p) => p.evidence === i).map((p) => p.sentence)
  return highlight(ev.text, own.length ? own.map((s) => (s.length > LONG ? ev.matchedOn : s)) : [ev.matchedOn])
}

export function labelDate(d?: string): string {
  const m = d?.match(/^(\d{4})(\d{2})(\d{2})?$/)
  if (!m) return d ?? ''
  return new Date(Date.UTC(+m[1]!, +m[2]! - 1, +(m[3] ?? 1))).toLocaleDateString('en-IN', {
    day: m[3] ? 'numeric' : undefined,
    month: 'short',
    year: 'numeric',
    timeZone: 'UTC',
  })
}

/** The lists write everything in small letters, but it is vitamin B12, not b12. */
export const vitamins = (s: string) => s.replace(/\b(vitamin )([a-k]\d*)\b/gi, (_, v: string, x: string) => v + x.toUpperCase())
