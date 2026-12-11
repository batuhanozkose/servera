import type { ReactNode } from 'react'

/**
 * Colours a YAML document line by line, as an editor would: keys, strings, numbers, literals,
 * comments, anchors, and ${VAR}s (a value the import asks for). It reads YAML closely enough for a
 * Compose file; it never changes the text, so the layer it draws lines up with the textarea's.
 */
const C = {
  key: 'text-[var(--syntax-type)]',
  string: 'text-[var(--syntax-string)]',
  number: 'text-[var(--syntax-number)]',
  literal: 'text-[var(--syntax-literal)]',
  comment: 'text-fg-subtle italic',
  variable: 'text-warning',
  punct: 'text-fg-subtle',
}

const KEY = /^((?:"[^"]*"|'[^']*'|[^\s#'"\-[\]{},][^:#]*?|-(?=\S)[^:#]*?))(\s*)(:)(?=\s|$)/
const VALUE_TOKEN = /(\s#.*$)|("(?:[^"\\]|\\.)*"?)|('(?:[^']|'')*'?)|(\$\{[^}]*\}?)|([&*][\w.-]+)|(<<)|(?:^|(?<=[\s,[{]))(-?\d+(?:\.\d+)?(?=[\s,\]}]|$))|(?:^|(?<=[\s,[{]))(true|false|null|yes|no|on|off|~)(?=[\s,\]}]|$)|([[\]{},])/gi

/** The tokens of a value: strings keep their ${VAR}s coloured inside. */
function value(text: string, key: string): ReactNode[] {
  const out: ReactNode[] = []
  let last = 0
  let i = 0
  for (const m of text.matchAll(VALUE_TOKEN)) {
    const at = m.index ?? 0
    if (at > last) out.push(text.slice(last, at))
    const [whole, comment, dq, sq, variable, anchor, merge, num, lit, punct] = m
    const k = `${key}-${i++}`
    if (comment) out.push(<span key={k} className={C.comment}>{comment}</span>)
    else if (dq || sq) out.push(<span key={k} className={C.string}>{withVariables(dq ?? sq, k)}</span>)
    else if (variable) out.push(<span key={k} className={C.variable}>{variable}</span>)
    else if (anchor || merge) out.push(<span key={k} className={C.literal}>{anchor ?? merge}</span>)
    else if (num) out.push(<span key={k} className={C.number}>{num}</span>)
    else if (lit) out.push(<span key={k} className={C.literal}>{lit}</span>)
    else if (punct) out.push(<span key={k} className={C.punct}>{punct}</span>)
    else out.push(whole)
    last = at + whole.length
  }
  if (last < text.length) out.push(text.slice(last))
  return out
}

function withVariables(s: string, key: string): ReactNode[] {
  return s.split(/(\$\{[^}]*\}?)/).map((part, i) =>
    part.startsWith('${') ? (
      <span key={`${key}-v${i}`} className={C.variable}>
        {part}
      </span>
    ) : (
      part
    ),
  )
}

function line(text: string, n: number): ReactNode[] {
  const out: ReactNode[] = []
  const indent = /^\s*/.exec(text)?.[0] ?? ''
  let rest = text.slice(indent.length)
  out.push(indent)
  if (rest.startsWith('#')) return [...out, <span key={`${n}-c`} className={C.comment}>{rest}</span>]
  // list items: "- " (possibly nested "- - ")
  let d = 0
  while (/^-(\s|$)/.test(rest)) {
    const dash = /^-\s*/.exec(rest)![0]
    out.push(<span key={`${n}-d${d++}`} className={C.punct}>{dash}</span>)
    rest = rest.slice(dash.length)
  }
  const km = KEY.exec(rest)
  if (km) {
    out.push(<span key={`${n}-k`} className={C.key}>{km[1]}</span>, km[2], <span key={`${n}-colon`} className={C.punct}>:</span>)
    rest = rest.slice(km[0].length)
  }
  out.push(...value(rest, String(n)))
  return out
}

export function highlightYAML(src: string): ReactNode {
  return src.split('\n').map((l, i) => (
    <span key={i}>
      {line(l, i)}
      {'\n'}
    </span>
  ))
}
