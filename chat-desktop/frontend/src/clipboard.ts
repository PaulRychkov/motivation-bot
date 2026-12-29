function copyThroughField(text: string): void {
  const before = document.activeElement as HTMLElement | null
  const field = document.createElement('textarea')
  field.value = text
  field.readOnly = true
  field.style.position = 'fixed'
  field.style.opacity = '0'
  document.body.append(field)
  field.select()
  document.execCommand('copy')
  field.remove()
  before?.focus({ preventScroll: true })
}

export async function copyText(text: string): Promise<void> {
  try {
    await navigator.clipboard.writeText(text)
  } catch {
    copyThroughField(text)
  }
}

export function selectionWithin(element: Element | null): string {
  const selection = window.getSelection()
  if (!element || !selection || !selection.anchorNode || !element.contains(selection.anchorNode)) return ''
  return selection.toString()
}
