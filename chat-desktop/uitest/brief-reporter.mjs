const withoutColors = (text) => text.replace(/\u001b\[[0-9;]*m/g, '')
const clip = (text, width) => (text.length > width ? `${text.slice(0, width)}…` : text)

export default class BriefReporter {
  passed = 0
  skipped = 0
  failed = []

  onTestEnd(test, result) {
    if (result.status === 'skipped') this.skipped += 1
    else if (result.status === 'passed') this.passed += 1
    else this.failed.push({ test, result })
  }

  onEnd() {
    for (const { test, result } of this.failed) {
      const project = test.parent.project()?.name ?? ''
      console.log(`FAIL ${project}:${test.location.line} ${test.title}`)
      const lines = withoutColors(result.error?.message ?? 'без сообщения')
        .split('\n')
        .map((line) => line.trim())
        .filter((line) => line !== '')
        .slice(0, 4)
      for (const line of lines) console.log(`    ${clip(line, 190)}`)
      const where = withoutColors(result.error?.stack ?? '').split('\n').find((line) => line.includes('spec.ts:'))
      if (where) console.log(`    ${clip(where.trim(), 190)}`)
    }
    console.log(`passed ${this.passed}, failed ${this.failed.length}, skipped ${this.skipped}`)
  }
}
