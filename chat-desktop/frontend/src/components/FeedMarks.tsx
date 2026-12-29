export function Divider({ children }: { children: string }) {
  return (
    <div role="separator" className="mt-4 flex items-center gap-3 py-1 text-cap font-medium text-accent">
      <span className="h-px flex-1 bg-bright/40" />
      {children}
      <span className="h-px flex-1 bg-bright/40" />
    </div>
  )
}

export function DayMark({ children }: { children: string }) {
  return (
    <h3 className="flex justify-center pb-1 pt-3">
      <span className="rounded-full bg-line px-3 py-1 text-cap font-medium text-soft first-letter:uppercase">{children}</span>
    </h3>
  )
}
