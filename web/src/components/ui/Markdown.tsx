import type { ReactNode } from 'react'

/**
 * The small part of Markdown release notes use: headings, bullet lists, paragraphs, `code`,
 * **bold** and [links](https://…). Built from React elements, never HTML, so notes cannot inject
 * markup; links open only http(s) addresses.
 */
export function Markdown({ text }: { text: string }) {
  const blocks: ReactNode[] = []
  let list: string[] = []
  let para: string[] = []
  const flush = () => {
    if (para.length) {
      blocks.push(<p key={blocks.length}>{inline(para.join(' '))}</p>)
      para = []
    }
    if (list.length) {
      blocks.push(
        <ul key={blocks.length} className="flex list-disc flex-col gap-1 pl-5 marker:text-fg-subtle">
          {list.map((li, i) => (
            <li key={i}>{inline(li)}</li>
          ))}
        </ul>,
      )
      list = []
    }
  }
  for (const raw of text.replace(/\r\n/g, '\n').split('\n')) {
    const line = raw.trimEnd()
    const heading = /^(#{1,4})\s+(.*)$/.exec(line)
    const bullet = /^\s*[-*]\s+(.*)$/.exec(line)
    if (heading) {
      flush()
      blocks.push(
        <h4 key={blocks.length} className="pt-1 text-[13.5px] font-semibold text-fg">
          {inline(heading[2])}
        </h4>,
      )
    } else if (bullet) {
      if (para.length) flush()
      list.push(bullet[1])
    } else if (line.trim() === '') {
      flush()
    } else if (list.length && /^\s{2,}\S/.test(raw)) {
      list[list.length - 1] += ` ${line.trim()}` // a wrapped list item
    } else {
      if (list.length) flush()
      para.push(line.trim())
    }
  }
  flush()
  return <div className="flex flex-col gap-2.5 text-[13px] leading-relaxed text-fg-muted">{blocks}</div>
}

function inline(text: string): ReactNode[] {
  const out: ReactNode[] = []
  const re = /(`[^`]+`)|(\*\*[^*]+\*\*)|\[([^\]]+)\]\(([^)\s]+)\)/g
  let last = 0
  for (let m = re.exec(text); m; m = re.exec(text)) {
    if (m.index > last) out.push(text.slice(last, m.index))
    const key = out.length
    if (m[1]) {
      out.push(
        <code key={key} className="rounded-[5px] bg-surface-3 px-1 py-px font-mono text-[12px] text-fg">
          {m[1].slice(1, -1)}
        </code>,
      )
    } else if (m[2]) {
      out.push(
        <strong key={key} className="font-semibold text-fg">
          {m[2].slice(2, -2)}
        </strong>,
      )
    } else if (/^https?:\/\//.test(m[4])) {
      out.push(
        <a key={key} href={m[4]} target="_blank" rel="noreferrer noopener" className="text-fg underline underline-offset-2">
          {m[3]}
        </a>,
      )
    } else {
      out.push(m[3])
    }
    last = m.index + m[0].length
  }
  if (last < text.length) out.push(text.slice(last))
  return out
}
