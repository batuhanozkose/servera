// MongoDB values in the shell's notation (ObjectId("…"), ISODate("…")), from relaxed Extended JSON.

function isObject(v: unknown): v is Record<string, unknown> {
  return typeof v === 'object' && v !== null && !Array.isArray(v)
}

/** An Extended JSON wrapper ({"$oid": "…"}) as the shell writes it (ObjectId("…")), or null. */
function wrapper(v: Record<string, unknown>): string | null {
  const keys = Object.keys(v)
  if (keys.length !== 1) return null
  const k = keys[0]
  const x = v[k]
  switch (k) {
    case '$oid':
      return `ObjectId(${JSON.stringify(x)})`
    case '$date':
      if (typeof x === 'string') return `ISODate(${JSON.stringify(x)})`
      if (isObject(x) && typeof x.$numberLong === 'string') return `new Date(${x.$numberLong})`
      return null
    case '$numberDecimal':
      return `NumberDecimal(${JSON.stringify(x)})`
    case '$numberLong':
      return `NumberLong(${JSON.stringify(x)})`
    case '$binary':
      return isObject(x) ? `BinData(${parseInt(String(x.subType), 16) || 0}, ${JSON.stringify(x.base64)})` : null
    case '$uuid':
      return `UUID(${JSON.stringify(x)})`
    case '$regularExpression':
      return isObject(x) ? `/${String(x.pattern)}/${String(x.options ?? '')}` : null
    case '$timestamp':
      return isObject(x) ? `Timestamp({ t: ${x.t}, i: ${x.i} })` : null
    case '$minKey':
      return 'MinKey()'
    case '$maxKey':
      return 'MaxKey()'
  }
  return null
}

const BARE_KEY = /^[A-Za-z_$][\w$]*$/

/** A value in the shell's notation, indented two spaces a level. */
export function shellText(v: unknown, depth = 0): string {
  const pad = '  '.repeat(depth + 1)
  const end = '  '.repeat(depth)
  if (Array.isArray(v)) {
    if (v.length === 0) return '[]'
    const short = v.every((x) => !isObject(x) && !Array.isArray(x))
    const items = v.map((x) => shellText(x, depth + 1))
    if (short && items.join(', ').length < 60) return `[ ${items.join(', ')} ]`
    return `[\n${items.map((x) => pad + x).join(',\n')}\n${end}]`
  }
  if (isObject(v)) {
    const w = wrapper(v)
    if (w) return w
    const keys = Object.keys(v)
    if (keys.length === 0) return '{}'
    return `{\n${keys.map((k) => `${pad}${BARE_KEY.test(k) ? k : JSON.stringify(k)}: ${shellText(v[k], depth + 1)}`).join(',\n')}\n${end}}`
  }
  return JSON.stringify(v) ?? 'undefined'
}
