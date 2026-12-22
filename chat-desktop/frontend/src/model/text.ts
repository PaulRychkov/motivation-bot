export interface Span {
  kind: 'text' | 'bold' | 'code' | 'link'
  text: string
  href?: string
}

export type Block =
  | { kind: 'paragraph'; spans: Span[] }
  | { kind: 'heading'; spans: Span[] }
  | { kind: 'list'; ordered: boolean; items: Span[][] }
  | { kind: 'table'; head: string[]; rows: string[][] }
  | { kind: 'code'; text: string }

const inline = /\*\*([^*\n]+)\*\*|`([^`\n]+)`|\[([^\]\n]+)\]\((https?:\/\/[^)\s]+)\)|(https?:\/\/[^\s)<]+[^\s).,;:!?<])/g

export function parseSpans(text: string): Span[] {
  const spans: Span[] = []
  let last = 0
  for (const found of text.matchAll(inline)) {
    const at = found.index ?? 0
    if (at > last) spans.push({ kind: 'text', text: text.slice(last, at) })
    if (found[1] !== undefined) spans.push({ kind: 'bold', text: found[1] })
    else if (found[2] !== undefined) spans.push({ kind: 'code', text: found[2] })
    else if (found[3] !== undefined) spans.push({ kind: 'link', text: found[3], href: found[4] })
    else spans.push({ kind: 'link', text: found[5], href: found[5] })
    last = at + found[0].length
  }
  if (last < text.length) spans.push({ kind: 'text', text: text.slice(last) })
  return spans
}

const heading = /^#{1,3}\s+(.+)$/
const bullet = /^\s*[-*•]\s+(.*)$/
const numbered = /^\s*\d+[.)]\s+(.*)$/
const tableRow = /^\s*\|.*\|\s*$/
const tableRule = /^\s*\|?[\s:|-]*-[\s:|-]*\|?\s*$/
const fence = /^\s*```/

const cells = (line: string) =>
  line
    .trim()
    .replace(/^\|/, '')
    .replace(/\|$/, '')
    .split('|')
    .map((cell) => cell.trim())

export function parseBlocks(text: string): Block[] {
  const blocks: Block[] = []
  let paragraph: string[] = []
  let list: { ordered: boolean; items: Span[][] } | null = null
  let table: string[][] = []
  let ruled = false
  let code: string[] | null = null

  const flush = () => {
    if (paragraph.length > 0) blocks.push({ kind: 'paragraph', spans: parseSpans(paragraph.join('\n')) })
    if (list) blocks.push({ kind: 'list', ...list })
    if (table.length > 0) blocks.push({ kind: 'table', head: ruled ? table[0] : [], rows: ruled ? table.slice(1) : table })
    paragraph = []
    list = null
    table = []
    ruled = false
  }
  const addItem = (ordered: boolean, body: string) => {
    if (list && list.ordered !== ordered) flush()
    list = list ?? { ordered, items: [] }
    list.items.push(parseSpans(body))
  }

  for (const line of text.replace(/\r\n?/g, '\n').split('\n')) {
    if (code) {
      if (fence.test(line)) {
        blocks.push({ kind: 'code', text: code.join('\n') })
        code = null
      } else code.push(line)
      continue
    }
    if (fence.test(line)) {
      flush()
      code = []
    } else if (line.trim() === '') flush()
    else if (heading.test(line)) {
      flush()
      blocks.push({ kind: 'heading', spans: parseSpans((heading.exec(line) as RegExpExecArray)[1]) })
    } else if (tableRow.test(line)) {
      if (paragraph.length > 0 || list) flush()
      if (tableRule.test(line) && table.length === 1) ruled = true
      else table.push(cells(line))
    } else if (bullet.test(line)) {
      if (paragraph.length > 0 || table.length > 0) flush()
      addItem(false, (bullet.exec(line) as RegExpExecArray)[1])
    } else if (numbered.test(line)) {
      if (paragraph.length > 0 || table.length > 0) flush()
      addItem(true, (numbered.exec(line) as RegExpExecArray)[1])
    } else {
      if (list || table.length > 0) flush()
      paragraph.push(line)
    }
  }
  if (code) blocks.push({ kind: 'code', text: code.join('\n') })
  flush()
  return blocks
}

const linesFor = (length: number, perLine: number) => Math.max(1, Math.ceil(length / perLine))
const spanLength = (spans: Span[]) => spans.reduce((sum, s) => sum + s.text.length, 0)

function blockLines(block: Block, perLine: number): number {
  switch (block.kind) {
    case 'paragraph':
    case 'heading':
      return spanLength(block.spans) === 0 ? 1 : linesFor(spanLength(block.spans), perLine)
    case 'list':
      return block.items.reduce((sum, item) => sum + linesFor(spanLength(item), perLine - 4), 0)
    case 'table':
      return block.rows.length + (block.head.length > 0 ? 1 : 0)
    default:
      return block.text.split('\n').length
  }
}

function cutSpans(spans: Span[], limit: number): Span[] {
  const out: Span[] = []
  let left = limit
  for (const span of spans) {
    if (left <= 0) break
    if (span.text.length <= left) {
      out.push(span)
      left -= span.text.length
    } else {
      const head = span.text.slice(0, left)
      const space = head.lastIndexOf(' ')
      out.push({ ...span, text: `${(space > left / 2 ? head.slice(0, space) : head).trimEnd()}…` })
      break
    }
  }
  return out
}

export function clampBlocks(blocks: Block[], maxLines: number, perLine = 40): { blocks: Block[]; clipped: boolean } {
  const total = blocks.reduce((sum, b) => sum + blockLines(b, perLine), 0)
  if (total <= maxLines) return { blocks, clipped: false }
  const shown: Block[] = []
  let used = 0
  for (const block of blocks) {
    const need = blockLines(block, perLine)
    if (used + need <= maxLines) {
      shown.push(block)
      used += need
      continue
    }
    const room = maxLines - used
    if (block.kind === 'paragraph' && room >= 1) shown.push({ kind: 'paragraph', spans: cutSpans(block.spans, room * perLine) })
    else if (block.kind === 'list' && room >= 1) shown.push({ kind: 'list', ordered: block.ordered, items: block.items.slice(0, room) })
    else if (block.kind === 'table' && room >= 2) shown.push({ ...block, rows: block.rows.slice(0, room - 1) })
    else if (shown.length === 0) shown.push(block)
    break
  }
  return { blocks: shown, clipped: true }
}

const unitGap = /(\d) (?=(?:кг|ккал|мин|мс|шт|раз|г|ч|с|час|сек|подход|шаг|задач|помидор|порци)[а-яё]*(?![а-яё]))/g

export const glueUnits = (text: string): string => text.replace(unitGap, '$1\u00a0')

export function plainText(text: string): string {
  return text
    .replace(/\r\n?/g, '\n')
    .split('\n')
    .map((line) =>
      line
        .trim()
        .replace(/^#{1,3}\s+/, '')
        .replace(/^[-*•]\s+/, '')
        .replace(/\[([^\]]+)\]\(https?:[^)]+\)/g, '$1')
        .replace(/\*\*([^*]+)\*\*/g, '$1')
        .replace(/`([^`]+)`/g, '$1'),
    )
    .filter((line) => line !== '' && !tableRule.test(line))
    .join('\n')
}
