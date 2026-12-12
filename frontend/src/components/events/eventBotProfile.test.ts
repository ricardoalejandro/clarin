import { describe, expect, it } from 'vitest'
import { botProfileDraft, botProfilePayload, changeBotSchedule, eventScheduleText, isPublicImageURL, syncBotDates, visibleSessions, type EventBotProfile } from './eventBotProfile'

const event = { id: 'event', color: '#206040', name: 'Encuentro', status: 'active' }
const profile: EventBotProfile = {
  revision: 5, enabled: true, registration_open: true, description: '  Encuentro de música  ', location: '', price: '', image_url: '', faq: '', requirements: '', timezone: 'America/Lima',
  schedule_mode: 'choice', stage_map: {},
  sessions: [
    { id: 'one', starts_at: '2027-03-08T13:00:50.100Z', ends_at: '2027-03-08T14:00:00Z', label: '  Grupo A ', capacity: 10 },
    { id: 'two', starts_at: '2027-03-15T15:00:00Z', label: 'Grupo B', capacity: 0 },
  ],
}
const stages = [{ id: 's1', color: '#206040', position: 0, name: 'Personas inscritas', participant_count: 2 }]
const draft = botProfileDraft(profile)
const toPayload = (options: Partial<typeof draft>) => botProfilePayload({ ...draft, ...options }, profile, event, stages)

describe('public event agenda', () => {
  it('preserves the instant, precision and ids across edits in the browser time zone', () => {
    const result = toPayload({ stage_map: { confirmed: 's1' } })
    expect(result.sessions).toEqual([{ ...profile.sessions[0], label: 'Grupo A' }, { ...profile.sessions[1], ends_at: null }])
    expect(result.description).toBe('Encuentro de música')
    expect(result.stage_map).toEqual({ confirmed: 's1' })
    expect(eventScheduleText(result.sessions[0].starts_at, undefined, 'America/Lima')).toContain('08:00')
    expect(eventScheduleText(result.sessions[0].starts_at, undefined, 'UTC')).toContain('13:00')
    expect(eventScheduleText(null, null, 'America/Lima')).toBe('Fecha por definir')
  })
  it('preserves hidden sessions in the draft but only submits the chosen mode', () => {
    const single = changeBotSchedule(draft, 'single', event)
    expect(visibleSessions(single)).toHaveLength(1)
    expect(toPayload(single).sessions.map(row => row.id)).toEqual(['one'])
    expect(toPayload(changeBotSchedule(single, 'series', event)).sessions).toHaveLength(2)
    expect(toPayload({ ...changeBotSchedule(single, 'legacy', event), enabled: false }).sessions).toEqual([])
    const newSeries = changeBotSchedule({ ...draft, sessions: [] }, 'series', event)
    expect(newSeries.sessions).toHaveLength(2)
    expect(newSeries.sessions[0].key).not.toBe(newSeries.sessions[1].key)
  })
  it('rejects invalid public data before sending it', () => {
    expect(() => toPayload({ description: ' ' })).toThrow('descripción')
    expect(() => toPayload({ stage_map: { confirmed: 'other' } })).toThrow('etapa')
    expect(() => toPayload({ schedule_mode: 'legacy' })).toThrow('inicio en Datos')
    const noEnd = syncBotDates(draft, (key, fallback) => key === 'one-end' ? '' : fallback)
    expect(() => toPayload({ ...noEnd, schedule_mode: 'range' })).toThrow('intervalo')
    const duplicate = syncBotDates(draft, (key, fallback) => key === 'one-start' ? draft.sessions[1].start : fallback)
    expect(() => toPayload({ ...duplicate, sessions: duplicate.sessions.map(session => ({ ...session, end: '' })) })).toThrow('mismo inicio')
    const overlap = syncBotDates(draft, (key, fallback) => key === 'one-end' ? '2027-03-20T08:00' : fallback)
    expect(() => toPayload({ ...overlap, schedule_mode: 'series' })).toThrow('superponerse')
    expect(() => toPayload({ ...overlap, schedule_mode: 'single' })).toThrow('Intervalo continuo')
    expect(() => toPayload({ sessions: [{ ...draft.sessions[0], capacity: '-1' }], schedule_mode: 'single' })).toThrow('cupos')
  })
  it('only accepts public HTTPS addresses for the poster link', () => {
    expect(isPublicImageURL('https://example.org/afiche.jpg')).toBe(true)
    for (const url of ['http://example.org/a.jpg', 'https://user@example.org/f', 'https://example.org/a?token=test', 'https://example.org/z#frag', 'javascript:alert(0)', 'https://localhost/x', 'https://127.0.0.1/abc']) {
      expect(isPublicImageURL(url)).toBe(false)
    }
  })
})
