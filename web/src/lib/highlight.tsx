import type { ReactNode } from 'react'

/**
 * A small highlighter for the snippets the dashboard shows: shell commands, JSON, Markdown and
 * prose with `inline code`. Colours are the .syn-* classes (index.css); nothing is evaluated.
 */
export type Lang = 'shell' | 'json' | 'markdown' | 'prose'

const shellToken =
  /(\s+)|('[^']*'|"[^"]*")|(https?:\/\/[^\s'"`]+)|(\|\||&&|\||;|>|<)|(--?[A-Za-z][\w-]*(?:=\S+)?)|([A-Z_][A-Z0-9_]*=)|(\S+)/g

function shell(line: string, key: string): ReactNode[] {
  if (/^\s*#/.test(line)) return [<span key={key} className="syn-muted">{line}</span>]
  const out: ReactNode[] = []
  let commandNext = true
  let i = 0
  for (const m of line.matchAll(shellToken)) {
    const [text, space, str, url, op, flag, assign] = m
    const k = `${key}-${i++}`
    if (space) out.push(text)
    else if (str) out.push(<span key={k} className="syn-str">{text}</span>)
    else if (url) out.push(<span key={k} className="syn-url">{text}</span>)
    else if (op) {
      out.push(<span key={k} className="syn-muted">{text}</span>)
      commandNext = true
      continue
    } else if (flag) out.push(<span key={k} className="syn-flag">{text}</span>)
    else if (assign) {
      out.push(<span key={k} className="syn-key">{text}</span>)
      continue // the command comes after the assignment
    } else if (commandNext) {
      out.push(<span key={k} className="syn-cmd">{text}</span>)
      commandNext = text === 'export' || text === 'sudo'
      continue
    } else out.push(text)
    commandNext = false
  }
  return out
}

function json(line: string, key: string): ReactNode[] {
  const out: ReactNode[] = []
  let i = 0
  for (const m of line.matchAll(/("(?:[^"\\]|\\.)*")(\s*:)?|([{}[\],:])|([^"{}[\],:]+)/g)) {
    const [text, str, colon, punct] = m
    const k = `${key}-${i++}`
    if (str) {
      out.push(<span key={k} className={colon ? 'syn-key' : 'syn-str'}>{str}</span>)
      if (colon) out.push(<span key={`${k}c`} className="syn-muted">{colon}</span>)
    } else if (punct) out.push(<span key={k} className="syn-muted">{text}</span>)
    else out.push(text)
  }
  return out
}

/** Prose: `code` as a shell command, links in their colour. */
function prose(line: string, key: string): ReactNode[] {
  const out: ReactNode[] = []
  line.split(/(`[^`]+`)/).forEach((part, i) => {
    const k = `${key}-${i}`
    if (part.startsWith('`') && part.endsWith('`') && part.length > 1) {
      out.push(
        <span key={k} className="syn-muted">`</span>,
        ...shell(part.slice(1, -1), `${k}s`),
        <span key={`${k}e`} className="syn-muted">`</span>,
      )
      return
    }
    part.split(/(https?:\/\/[^\s'"`)]+)/).forEach((p, j) => {
      out.push(/^https?:\/\//.test(p) ? <span key={`${k}u${j}`} className="syn-url">{p}</span> : p)
    })
  })
  return out
}

function markdown(line: string, key: string): ReactNode[] {
  if (/^#{1,6}\s/.test(line)) return [<span key={key} className="syn-head">{line}</span>]
  const bullet = /^(\s*)([-*]|\d+\.)(\s)/.exec(line)
  if (bullet) {
    return [bullet[1], <span key={`${key}b`} className="syn-muted">{bullet[2]}</span>, bullet[3], ...prose(line.slice(bullet[0].length), key)]
  }
  return prose(line, key)
}

/** The code, highlighted line by line. */
export function Highlighted({ code, lang }: { code: string; lang: Lang }) {
  const fn = { shell, json, markdown, prose }[lang]
  return (
    <>
      {code.split('\n').map((line, i) => (
        <span key={i}>
          {i > 0 && '\n'}
          {fn(line, String(i))}
        </span>
      ))}
    </>
  )
}
