// Parsing and serializing .env-style text for the raw variables editor.

export interface ParsedEnv {
  values: Record<string, string>
  errors: string[]
}

const KEY_RE = /^[A-Za-z_][A-Za-z0-9_]*$/

export function isValidKey(key: string): boolean {
  return KEY_RE.test(key) && key.length <= 256
}

/** Parses KEY=value lines. Supports comments, `export`, and single/double quoted values. */
export function parseDotenv(text: string): ParsedEnv {
  const values: Record<string, string> = {}
  const errors: string[] = []
  const lines = text.replace(/\r\n?/g, '\n').split('\n')
  for (let i = 0; i < lines.length; i++) {
    let line = lines[i].trim()
    if (!line || line.startsWith('#')) continue
    if (line.startsWith('export ')) line = line.slice(7).trim()
    const eq = line.indexOf('=')
    if (eq <= 0) {
      errors.push(`Line ${i + 1}: expected KEY=value`)
      continue
    }
    const key = line.slice(0, eq).trim()
    let value = line.slice(eq + 1).trim()
    if (!isValidKey(key)) {
      errors.push(`Line ${i + 1}: invalid variable name "${key}"`)
      continue
    }
    const q = value[0]
    if ((q === '"' || q === "'") && value.length >= 1) {
      // Multi-line quoted values continue until the closing quote.
      let body = value.slice(1)
      while (!body.endsWith(q) && i + 1 < lines.length) {
        i++
        body += '\n' + lines[i]
      }
      if (!body.endsWith(q)) {
        errors.push(`Line ${i + 1}: unterminated quote for ${key}`)
        continue
      }
      value = body.slice(0, -1)
      if (q === '"') value = value.replace(/\\n/g, '\n').replace(/\\"/g, '"').replace(/\\\\/g, '\\')
    } else {
      const hash = value.search(/\s#/)
      if (hash >= 0) value = value.slice(0, hash).trim()
    }
    values[key] = value
  }
  return { values, errors }
}

/** Serializes variables as KEY=value lines, quoting where needed so parseDotenv round-trips. */
export function toDotenv(vars: Record<string, string>): string {
  return Object.keys(vars)
    .sort()
    .map((k) => {
      const v = vars[k]
      const needsQuotes = /[\s#"'\\]/.test(v) || v.includes('\n')
      if (!needsQuotes) return `${k}=${v}`
      return `${k}="${v.replace(/\\/g, '\\\\').replace(/"/g, '\\"').replace(/\n/g, '\\n')}"`
    })
    .join('\n')
}
