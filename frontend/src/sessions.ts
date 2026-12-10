import type { SessionRow } from './types'

export const copilotModes = ['interview', 'daily', 'coding', 'coaching']

// A session is offered to continue for a day; older ones are still in the
// sidebar, just not pushed forward.
const resumeWindowMs = 24 * 60 * 60 * 1000

// The newest session worth continuing among rows (newest first): one with
// content, of the wanted kind, started within the last day, not excluded.
export function resumeCandidate(
  rows: SessionRow[],
  kind: 'meeting' | 'copilot',
  exclude: string[] = [],
): SessionRow | undefined {
  const now = Date.now()
  return rows.find((row) => {
    const isKind = kind === 'meeting' ? row.mode === 'meeting' : copilotModes.includes(row.mode)
    const started = new Date(row.startedAt).getTime()
    return (
      isKind &&
      row.messages > 0 &&
      !exclude.includes(row.id) &&
      !Number.isNaN(started) &&
      now - started < resumeWindowMs
    )
  })
}

// "hoy 12:13", "ayer 18:40", or "08/12 12:13".
export function whenStarted(startedAt: string): string {
  const when = new Date(startedAt)
  if (Number.isNaN(when.getTime())) return ''
  const time = when.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })
  const day = new Date(when)
  day.setHours(0, 0, 0, 0)
  const today = new Date()
  today.setHours(0, 0, 0, 0)
  const days = Math.round((today.getTime() - day.getTime()) / 86_400_000)
  if (days === 0) return `hoy ${time}`
  if (days === 1) return `ayer ${time}`
  return `${when.toLocaleDateString([], { day: '2-digit', month: '2-digit' })} ${time}`
}
