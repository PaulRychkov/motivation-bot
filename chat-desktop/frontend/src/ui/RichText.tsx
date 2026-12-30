import { useMemo, useState, type ReactNode } from 'react'
import { openLink } from '../api'
import { clampBlocks, glueUnits, parseBlocks, type Block, type Span } from '../model/text'
import Button from './Button'
import DataTable from './DataTable'

function Spans({ spans }: { spans: Span[] }) {
  return (
    <>
      {spans.map((span, i): ReactNode => {
        if (span.kind === 'bold') return <strong key={i} className="font-semibold">{span.text}</strong>
        if (span.kind === 'code') return <code key={i} className="rounded-ctl bg-fill px-1 font-mono text-mono">{span.text}</code>
        if (span.kind === 'link') {
          return (
            <button key={i} type="button" onClick={() => openLink(span.href ?? span.text)} className="break-all text-left text-accent underline underline-offset-2">
              {span.text}
            </button>
          )
        }
        return glueUnits(span.text)
      })}
    </>
  )
}

const holdsTail = (block: Block | undefined) => block?.kind === 'paragraph' || block?.kind === 'heading' || block?.kind === 'list'

function BlockView({ block, tail }: { block: Block; tail?: ReactNode }) {
  if (block.kind === 'heading') {
    return (
      <p className="flow-root whitespace-pre-line break-words font-semibold">
        <Spans spans={block.spans} />
        {tail}
      </p>
    )
  }
  if (block.kind === 'list') {
    const List = block.ordered ? 'ol' : 'ul'
    return (
      <List className={`space-y-1 pl-5 ${block.ordered ? 'list-decimal' : 'list-disc'}`}>
        {block.items.map((item, i) => (
          <li key={i} className="break-words pl-1">
            <Spans spans={item} />
            {i === block.items.length - 1 && tail}
          </li>
        ))}
      </List>
    )
  }
  if (block.kind === 'table') return <DataTable head={block.head} rows={block.rows} />
  if (block.kind === 'code') return <pre className="whitespace-pre-wrap break-words rounded-ctl bg-fill p-3 font-mono text-mono">{block.text}</pre>
  return (
    <p className="flow-root whitespace-pre-line break-words">
      <Spans spans={block.spans} />
      {tail}
    </p>
  )
}

interface RichTextProps {
  text: string
  lines?: number
  perLine?: number
  className?: string
  tail?: ReactNode
}

export default function RichText({ text, lines, perLine, className = '', tail }: RichTextProps) {
  const blocks = useMemo(() => parseBlocks(text), [text])
  const [full, setFull] = useState(false)
  const cut = useMemo(() => (lines ? clampBlocks(blocks, lines, perLine) : { blocks, clipped: false }), [blocks, lines, perLine])
  const shown = full ? blocks : cut.blocks
  const inline = !cut.clipped && holdsTail(shown[shown.length - 1])
  return (
    <div className={`space-y-2 ${className}`}>
      {shown.map((block, i) => (
        <BlockView key={i} block={block} tail={inline && i === shown.length - 1 ? tail : undefined} />
      ))}
      {cut.clipped && (
        <div className="flex flex-wrap items-center justify-between gap-x-3">
          <Button className="-ml-4" onClick={() => setFull(!full)}>
            {full ? 'Свернуть' : 'Показать полностью'}
          </Button>
          {tail}
        </div>
      )}
      {!cut.clipped && !inline && tail && <div className="flex justify-end">{tail}</div>}
    </div>
  )
}
