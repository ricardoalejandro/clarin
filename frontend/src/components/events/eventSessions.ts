import { eventDateTimePayload } from '@/app/dashboard/events/eventForm'

export type EventSession = { id: string; starts_at: string; ends_at?: string }
export type SessionDraft = { key: string; id?: string; start: string; end: string }
export const maxEventSessions = 8

const limaDate = new Intl.DateTimeFormat('sv-SE', {timeZone:'America/Lima', year:'numeric', month:'2-digit', day:'2-digit', hour:'2-digit', minute:'2-digit', hourCycle:'h23'})
const shortDate = new Intl.DateTimeFormat('es-PE', {timeZone:'America/Lima', day:'numeric', month:'short', year:'numeric', hour:'2-digit', minute:'2-digit'})
export function sessionInput(value?: string | null) {
  return value && Number.isFinite(Date.parse(value)) ? limaDate.format(new Date(value)).replace(' ', 'T') : ''
}
export function sessionDraft(row: EventSession): SessionDraft {
  return { key:row.id, id:row.id, start:sessionInput(row.starts_at), end:sessionInput(row.ends_at) }
}
export function firstSession(start: string, end: string) {
  return { key:'first', start:sessionInput(eventDateTimePayload(start)), end:sessionInput(eventDateTimePayload(end)) }
}
function timestamp(value: string) {
  const utc = value + ':00-05:00'
  if (!value || sessionInput(utc) !== value || value < '2000' || value >= '2151') throw new Error('Completa la fecha y la hora de cada inicio.')
  return utc
}
export function scheduledPayload(rows: SessionDraft[]) {
  if (!rows.length || rows.length > maxEventSessions) throw new Error('Elige entre una y ocho fechas.')
  const dates = rows.map(row => {
    if (row.end && row.end <= row.start) throw new Error('El fin debe ser posterior al inicio de cada fecha.')
    return { ...(row.id ? {id:row.id} : {}), starts_at: timestamp(row.start), ...(row.end ? {ends_at:timestamp(row.end)} : {}) }
  }).sort((a,b) => a.starts_at.localeCompare(b.starts_at))
  for (let i=1; i<dates.length; i++) {
    const prev = dates[i-1]
    if (prev.starts_at === dates[i].starts_at || prev.ends_at && prev.ends_at > dates[i].starts_at)
      throw new Error('Las fechas no pueden coincidir ni superponerse.')
  }
  return dates
}
export function sessionSummary(dates: EventSession[]) {
  return dates.map(d => shortDate.format(new Date(d.starts_at))).join(' · ')
}

export function compactSchedule(dates: EventSession[]) {
  if (dates.length < 2) return sessionSummary(dates)
  return shortDate.format(new Date(dates[0].starts_at)) + ' · +' + (dates.length - 1)
}
