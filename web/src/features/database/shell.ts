// MongoDB values in the shell's notation (ObjectId("…"), ISODate("…")), from relaxed Extended JSON.

export function isObject(v: unknown): v is Record<string, unknown> {
  return typeof v === 'object' && v !== null && !Array.isArray(v)
}

/**
 * An Extended JSON wrapper ({"$oid": "…"}) as the shell writes it, in parts: ObjectId, "…"; or null
 * when the object is not one.
 */
export function wrapperParts(v: Record<string, unknown>): { name: string; arg: string; argKind: 'string' | 'number' | 'other' } | null {
  const keys = Object.keys(v)
  if (keys.length !== 1) return null
  const k = keys[0]
  const x = v[k]
  const str = (name: string, a: unknown) => ({ name, arg: JSON.stringify(a), argKind: 'string' as const })
  switch (k) {
    case '$oid':
      return str('ObjectId', x)
    case '$date':
      if (typeof x === 'string') return str('ISODate', x)
      if (isObject(x) && typeof x.$numberLong === 'string') return { name: 'new Date', arg: x.$numberLong, argKind: 'number' }
      return null
    case '$numberDecimal':
      return str('NumberDecimal', x)
    case '$numberLong':
      return str('NumberLong', x)
    case '$binary':
      return isObject(x) ? { name: 'BinData', arg: `${parseInt(String(x.subType), 16) || 0}, ${JSON.stringify(x.base64)}`, argKind: 'other' } : null
    case '$uuid':
      return str('UUID', x)
    case '$regularExpression':
      return isObject(x) ? { name: 'RegExp', arg: `${JSON.stringify(x.pattern)}, ${JSON.stringify(x.options ?? '')}`, argKind: 'other' } : null
    case '$timestamp':
      return isObject(x) ? { name: 'Timestamp', arg: `{ t: ${x.t}, i: ${x.i} }`, argKind: 'other' } : null
    case '$minKey':
      return { name: 'MinKey', arg: '', argKind: 'other' }
    case '$maxKey':
      return { name: 'MaxKey', arg: '', argKind: 'other' }
  }
  return null
}

/** An Extended JSON wrapper ({"$oid": "…"}) as the shell writes it (ObjectId("…")), or null. */
function wrapper(v: Record<string, unknown>): string | null {
  const w = wrapperParts(v)
  return w ? `${w.name}(${w.arg})` : null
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
