/** How long until a key expires, in words: "never", "45 s", "3 h", "85 days". */
export function ttlText(ms: number): string {
  if (ms < 0) return 'Never'
  const s = Math.round(ms / 1000)
  if (s < 90) return `${s} s`
  const m = Math.round(s / 60)
  if (m < 90) return `${m} min`
  const h = Math.round(m / 60)
  if (h < 48) return `${h} h`
  return `${Math.round(h / 24)} days`
}

export function count(n: number): string {
  return n.toLocaleString('en-US')
}

/** A compact count: 36.0M, 6.3K. */
export function compact(n: number): string {
  if (Math.abs(n) >= 1e9) return `${(n / 1e9).toFixed(1)}B`
  if (Math.abs(n) >= 1e6) return `${(n / 1e6).toFixed(1)}M`
  if (Math.abs(n) >= 1e4) return `${(n / 1e3).toFixed(1)}K`
  return count(n)
}

/** A value's JSON, indented, when the text is a JSON object or array. */
export function prettyJSON(text: string): string | null {
  const t = text.trim()
  if (!(t.startsWith('{') && t.endsWith('}')) && !(t.startsWith('[') && t.endsWith(']'))) return null
  try {
    return JSON.stringify(JSON.parse(t), null, 2)
  } catch {
    return null
  }
}

// Postgres's names and MySQL's (int(11), decimal(10,2), double, bigint unsigned).
const NUMERIC = /^(smallint|integer|bigint|numeric|real|double precision|decimal|money|int|tinyint|mediumint|float|double)\b/

export function isNumericType(type: string | undefined): boolean {
  return !!type && NUMERIC.test(type)
}

/** Queries run here, newest first, kept per database in this browser. */
export function queryHistory(key: string): string[] {
  try {
    const v = JSON.parse(localStorage.getItem(key) ?? '[]')
    return Array.isArray(v) ? v.filter((x) => typeof x === 'string') : []
  } catch {
    return []
  }
}

export function remember(key: string, query: string) {
  const list = [query, ...queryHistory(key).filter((q) => q !== query)].slice(0, 20)
  localStorage.setItem(key, JSON.stringify(list))
}
