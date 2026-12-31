import { describe, expect, it } from 'vitest'
import { eventConfigurationDataPayload, eventDataDraft } from './eventConfiguration'
import { scheduledPayload, sessionInput } from './eventSessions'

const first = { key:'a', id:'saved', start:'2031-01-04T19:30', end:'2031-01-04T21:00' }
describe('event dates', () => {
  it('uses Lima timestamps, sorts the schedule and sends IDs only for saved rows', () => {
    expect(sessionInput('2031-01-05T00:30:00Z')).toBe(first.start)
    const next = { key:'b', start:'2031-01-06T20:00', end:'' }
    expect(scheduledPayload([next,first])).toEqual([
      { id:'saved', starts_at:'2031-01-04T19:30:00-05:00', ends_at:'2031-01-04T21:00:00-05:00' },
      { starts_at:'2031-01-06T20:00:00-05:00' },
    ])
  })

  it('rejects blank, invalid, duplicate, overlapping and reversed dates', () => {
    expect(() => scheduledPayload([])).toThrow()
    for (const start of ['', '2031-02-29T18:30',first.start,'2031-01-04T20:00']) {
      expect(() => scheduledPayload([first,{key:'b',start,end:''}])).toThrow()
    }
    expect(() => scheduledPayload([{...first,end:first.start}])).toThrow()
    expect(scheduledPayload([first,{key:'b',start:first.end,end:''}])).toHaveLength(2)
  })

  it('does not rewrite interval dates or create new IDs when editing details', () => {
    const original = {id:'event',name:'Prueba',color:'#224466',status:'active',event_date:'2031-01-05T00:30:00Z'}
    expect(eventConfigurationDataPayload(eventDataDraft(original),original)).not.toHaveProperty('session_dates')
    const multi = { ...original,session_dates:[{ id:'saved',starts_at:original.event_date }] }
    const draft = eventDataDraft(multi)
    expect(eventConfigurationDataPayload(draft,multi)).toMatchObject({session_dates:[{id:'saved', starts_at:'2031-01-04T19:30:00-05:00'}]})
    expect(eventConfigurationDataPayload({...draft,specific:false},multi)).toMatchObject({session_dates:[]})
  })
})
