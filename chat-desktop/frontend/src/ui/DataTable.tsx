interface DataTableProps {
  head: string[]
  rows: string[][]
  total?: string[]
}

const numeric = /^[\d\s.,:+\-–—%]+\s?[^\s\d]{0,5}$/

function numericColumns(columns: number, rows: string[][]): boolean[] {
  return Array.from({ length: columns }, (_, i) => i > 0 && rows.every((r) => !r[i] || numeric.test(r[i])))
}

function Wide({ head, rows, total, columns }: DataTableProps & { columns: number }) {
  const right = numericColumns(columns, rows)
  const template = { gridTemplateColumns: `minmax(0,1.6fr) repeat(${columns - 1}, minmax(0,1fr))` }
  const line = (cells: string[], key: string, strong: boolean) => (
    <div key={key} style={template} className={`grid gap-x-3 border-t border-line py-2 text-sub ${strong ? 'font-semibold' : ''}`}>
      {Array.from({ length: columns }, (_, i) => (
        <span key={i} className={`min-w-0 break-words ${right[i] ? 'text-right' : ''}`}>
          {cells[i] ?? ''}
        </span>
      ))}
    </div>
  )
  return (
    <div role="table" className="tabular-nums">
      {head.length > 0 && (
        <div style={template} className="grid gap-x-3 pb-1 text-cap text-muted">
          {Array.from({ length: columns }, (_, i) => (
            <span key={i} className={`min-w-0 break-words ${right[i] ? 'text-right' : ''}`}>
              {head[i] ?? ''}
            </span>
          ))}
        </div>
      )}
      {rows.map((row, r) => line(row, `r${r}`, false))}
      {total && line(total, 'total', true)}
    </div>
  )
}

function Stacked({ head, rows, total, columns }: DataTableProps & { columns: number }) {
  const template = { gridTemplateColumns: `repeat(${columns - 1}, minmax(0,1fr))` }
  const line = (cells: string[], key: string, strong: boolean) => (
    <div key={key} className={`border-t border-line py-2 text-sub ${strong ? 'font-semibold' : ''}`}>
      <div className="break-words font-medium">{cells[0]}</div>
      <div style={template} className="grid gap-x-2 text-right">
        {Array.from({ length: columns - 1 }, (_, i) => (
          <span key={i} className="min-w-0 truncate">
            {cells[i + 1] ?? ''}
          </span>
        ))}
      </div>
    </div>
  )
  return (
    <div role="table" className="tabular-nums">
      {head.length > 0 && (
        <div style={template} className="grid gap-x-2 pb-1 text-right text-cap text-muted">
          {Array.from({ length: columns - 1 }, (_, i) => (
            <span key={i}>{head[i + 1] ?? ''}</span>
          ))}
        </div>
      )}
      {rows.map((row, r) => line(row, `r${r}`, false))}
      {total && line(total, 'total', true)}
    </div>
  )
}

export default function DataTable(props: DataTableProps) {
  const columns = Math.max(props.head.length, props.total?.length ?? 0, ...props.rows.map((r) => r.length))
  if (columns <= 1) return null
  return columns > 4 ? <Stacked {...props} columns={columns} /> : <Wide {...props} columns={columns} />
}
