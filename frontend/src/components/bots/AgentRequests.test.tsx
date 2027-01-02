import { useState } from 'react'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ChannelFields } from './BotFields'
import { ReservationNotice, SessionAgenda, sessionIssue, toLimaInput } from './SessionAgenda'
import { TrialChat } from './TrialChat'
import { nextTrialExample, type TrialParticipant } from './TrialParticipants'
import {
  blankProfile, editorFor, effectiveRequestPolicy, prepareActivation, profileDiffers, starterProfiles, validSnapshot,
  type Assistant, type ChannelDraft, type Line, type Profile, type Snapshot,
} from './botStudio'

afterEach(cleanup)
const slots = [
  { id: 'a', activity_id: 'one', title: 'Filosofía práctica', starts_at: '2032-02-29T23:30:00-05:00', location: 'Aula' },
  { id: 'b', activity_id: 'one', title: 'Filosofía práctica', starts_at: '2032-03-05T13:00:00-05:00' },
]
const profile: Profile = {
  ...blankProfile, ...starterProfiles[0].profile, name: 'Atenea', knowledge: 'Entrada libre', sessions: slots,
  instructions: ['base','options','group'].map(id => ({id, text: id})),
  request_policy: {enabled:true, purpose:'event_interest',required:['full_name','email','participation_date'], optional:['age','mobile'],
    allow_companions:true, shared_when_explicit:['email','participation_date'],instruction_ids:['base'],optional_instruction_id:'options',companion_instruction_id:'group'},
}
const qr: Line = { device_id: 'qr', name: 'Secretaría', phone: '51900000001', provider: 'whatsapp_web', ready: true }
const cloud: Line = { device_id: 'api', name: 'Oficina', phone: '51900000002', provider: 'whatsapp_cloud_api', ready: true }
const bot: Assistant = {id:'bot', revision:1, tested:true, publication:null,profile,usage:{ requests:0,sent:0,handoffs:0,incidents:0,last_state:'',last_at:null }}
const snapshot: Snapshot = {
  account_id:'account',model:'gpt-6-luna',encryption_ready:true,account_limit:1000,max_bots:20,trial_limit:1000,
  state:{key_revision:1,configured:true,requests:0,trials:0,lines:[qr,cloud],bots:[bot]},
}

describe('Agenda de solicitudes y acceso por línea', () => {
  it('sugiere solo datos ficticios que faltan y usa la sesión real de Lima', () => {
    const draft: TrialParticipant = {activity:'Taller', role:'primary', state:'draft', kind:'registration',
      fields:{full_name:'Nombre que no debe copiarse'}, sample_slot:'2099-03-01T04:30:00Z'}
    const sample = nextTrialExample([draft],profile.request_policy)
    expect(sample?.text).toBe('elena@example.invalid, el 28/02/2099 a las 23:30.')
    const ready: TrialParticipant = { ...draft, state:'pending', fields:{email:'oculto@example.invalid',participation_date:'2099-02-28'} }
    const companion = nextTrialExample([ready],profile.request_policy)
    expect(companion?.text).toMatch(/Diego Prado.*mismo correo/)
    expect(companion?.text).not.toContain('oculto')
    expect(nextTrialExample([ready],{...profile.request_policy!,allow_companions:false})).toBeUndefined()
    expect(nextTrialExample([draft,draft],profile.request_policy)).toBeUndefined()
    expect(nextTrialExample([{...draft,fields:{...draft.fields,email:'privado'},sample_slot:'2001-01-01T05:00:00Z'}],profile.request_policy)?.note).toMatch(/Agenda/)
  })
  it('muestra la fecha real de Lima, también de madrugada UTC y en año bisiesto', () => {
    expect(toLimaInput('2032-03-01T04:30:00Z')).toBe('2032-02-29T23:30')
    expect(toLimaInput('')).toBe('')
    expect(sessionIssue(slots)).toBe('')
    expect(sessionIssue([...slots, {...slots[1],id:'c',starts_at:'2032-03-01T04:30:00Z'}])).toMatch(/misma hora/)
    expect(sessionIssue([...slots, {...slots[1],id:'c',activity_id:'two'}])).toBe('')
    expect(sessionIssue([{...slots[0],title:'  '}])).toMatch(/nombre/)
    expect(sessionIssue([{...slots[0],starts_at:''}])).toMatch(/fecha y hora/)
  })

  it('cambia el título en todas sus sesiones, pausa una y mantiene el lugar de las demás', () => {
    let latest = profile
    function Form() {
      const [value, set] = useState(profile)
      return <SessionAgenda profile={value} onChange={patch => { latest={...value,...patch}; set(latest) }}/>
    }
    render(<Form />)
    fireEvent.click(screen.getByRole('button',{name:/Filosofía práctica/}))
    fireEvent.change(screen.getByLabelText('Nombre de la actividad'),{target:{value:'Historia'}})
    expect(latest.sessions?.map(s=>s.title)).toEqual(['Historia','Historia'])
    fireEvent.click(screen.getByRole('button',{name:'Pausar sesión 2 de Historia'}))
    expect(latest.sessions?.map(s=>s.disabled)).toEqual([undefined,true])
    expect(latest.sessions?.[0].location).toBe('Aula')
    expect(profileDiffers(latest,profile)).toBe(true)
    fireEvent.click(screen.getByRole('button',{name:'Añadir otra fecha'}))
    expect(latest.sessions?.[2].activity_id).toBe('one')
    expect(latest.sessions?.[2].starts_at).toBe('')
    expect(screen.getByText(/Completa la fecha y hora/)).toBeVisible()
    fireEvent.click(screen.getByRole('button',{name:'Añadir actividad'}))
    expect(latest.sessions?.[3].activity_id).not.toBe('one')
    expect(latest.sessions?.[3].title).toBe('')
  })

  it('desactiva capacidades al pausar las instrucciones de las que dependen', () => {
    const paused = (id:string) => effectiveRequestPolicy({...profile,instructions:profile.instructions!.map(row=>({...row,disabled:row.id===id}))})
    expect(paused('base')).toBeUndefined()
    expect(paused('options')?.optional).toEqual([])
    expect(paused('group')?.allow_companions).toBe(false)
    expect(paused('group')?.shared_when_explicit).toEqual([])
    expect(effectiveRequestPolicy(profile)?.optional).toEqual(['age','mobile'])
  })

  it('gestiona las reservas de una actividad completa y distingue el compromiso del equipo', () => {
    let latest = profile
    const configure = vi.fn()
    function Form() {
      const [value, set] = useState(profile)
      return <SessionAgenda profile={value} onConfigure={configure} onChange={patch => { latest = { ...value, ...patch }; set(latest) }} />
    }
    render(<Form />)
    fireEvent.click(screen.getByRole('button', { name: /Filosofía práctica/ }))
    const toggle = screen.getByRole('switch', { name: 'Confirmar reservas automáticamente' })
    expect(toggle).not.toBeChecked()
    expect(screen.queryByText('Cómo responder al confirmar')).toBeNull()
    fireEvent.click(toggle)
    expect(screen.getByText(/La IA redacta el mensaje según tus instrucciones y ejemplos/)).toBeVisible()
    expect(screen.getByText(/Evita pedir una revisión previa/)).toBeVisible()
    expect(screen.queryByText(/Ejemplo de confirmación/)).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'Ir a Instrucciones' }))
    fireEvent.click(screen.getByRole('button', { name: 'Ir a Ejemplos' }))
    expect(configure.mock.calls).toEqual([['instructions'], ['examples']])
    expect(latest.sessions?.map(row => row.auto_reserve)).toEqual([true, true])
    expect(profileDiffers(latest, profile)).toBe(true)
    const confirmed = latest
    fireEvent.click(screen.getByRole('checkbox', { name: /El equipo enviará/ }))
    expect(screen.getByText(/El envío queda a cargo de tu equipo/)).toBeVisible()
    expect(profileDiffers(latest, confirmed)).toBe(true)
    expect(latest.sessions?.map(row => row.manual_reminder)).toEqual([true, true])
    fireEvent.click(screen.getByRole('button', { name: 'Añadir otra fecha' }))
    expect(latest.sessions?.[2]).toMatchObject({ activity_id: 'one', auto_reserve: true, manual_reminder: true })
    fireEvent.click(toggle)
    expect(latest.sessions?.every(row => !row.auto_reserve && !row.manual_reminder)).toBe(true)
    expect(profileDiffers({ ...latest, sessions: latest.sessions?.slice(0, 2) }, profile)).toBe(false)
    fireEvent.click(toggle)
    fireEvent.click(screen.getByRole('button', { name: 'Añadir actividad' }))
    expect(latest.sessions?.[3].auto_reserve).toBeFalsy()
  })

  it('solo activa reservas con fecha obligatoria y conserva el ajuste en pausa', () => {
    const patch = vi.fn()
    const renderPanel = (value: Profile) => <SessionAgenda profile={value} onChange={patch} />
    const view = render(renderPanel({ ...profile, request_policy: undefined }))
    fireEvent.click(screen.getByRole('button', { name: /Filosofía práctica/ }))
    expect(screen.getByRole('switch')).toBeDisabled()
    view.rerender(renderPanel({ ...profile, request_policy: { ...profile.request_policy!, purpose: 'inquiry' } }))
    expect(screen.getByRole('switch')).toBeDisabled()
    view.rerender(renderPanel({ ...profile, request_policy: { ...profile.request_policy!, required: ['full_name'] } }))
    expect(screen.getByRole('switch')).toBeDisabled()
    view.rerender(renderPanel({ ...profile, request_policy: { ...profile.request_policy!, purpose: 'reservation' } }))
    expect(screen.getByRole('switch')).toBeEnabled()
    const sessions = slots.map(row => ({ ...row, auto_reserve: true, manual_reminder: true }))
    const paused = { ...profile, sessions, instructions: [] }
    view.rerender(renderPanel(paused))
    expect(screen.getByText('Confirmación en pausa.')).toBeVisible()
    expect(screen.queryByText('Cómo responder al confirmar')).toBeNull()
    expect(patch).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('switch'))
    expect(patch).toHaveBeenCalledWith({ sessions: slots.map(row => ({ ...row, auto_reserve: false, manual_reminder: false })) })
    view.rerender(<ReservationNotice profile={paused} />)
    expect(screen.getByText(/reservas automáticas están en pausa/)).toBeVisible()
    view.rerender(<ReservationNotice profile={{ ...profile, sessions }} />)
    expect(screen.getAllByText('Filosofía práctica')).toHaveLength(1)
    expect(screen.getByText(/equipo se compromete/)).toBeVisible()
    expect(screen.getByText(/La IA redacta la confirmación/)).toBeVisible()
  })

  it('guía a Solicitudes si faltan permisos y avisa si la última sesión está en pausa', () => {
    const configure = vi.fn()
    const panel = (value: Profile) => <SessionAgenda profile={value} onConfigure={configure} onChange={vi.fn()} />
    const view = render(panel({ ...profile, instructions: [] }))
    fireEvent.click(screen.getByRole('button', { name: /Filosofía práctica/ }))
    expect(screen.getByRole('switch')).toHaveAccessibleDescription(/fecha de participación/)
    fireEvent.click(screen.getByRole('button', { name: 'Ir a Instrucciones' }))
    expect(configure).toHaveBeenCalledWith('instructions')
    view.rerender(panel({ ...profile, sessions: slots.map(row => ({ ...row, disabled: true, auto_reserve: true })) }))
    expect(screen.getByRole('status')).toHaveTextContent(/activa una fecha futura/)
  })

  it('conserva las opciones en la lectura y rechaza modalidades mezcladas o incoherentes', () => {
    const id = 'cfc89469-aa9e-4ac0-ba6a-123456789001'
    const linked = { ...profile, instructions: [{ id, text: 'Recibe nombre, correo y fecha.' }],
      request_policy: { ...profile.request_policy!, instruction_ids: [id], optional_instruction_id: undefined, companion_instruction_id: undefined } }
    const load = (sessions: Profile['sessions']) => validSnapshot({
      ...snapshot, state: { ...snapshot.state, bots: [{ ...bot, profile: { ...linked, sessions } }] },
    }, 'account')
    const auto = slots.map(s => ({ ...s, auto_reserve: true, manual_reminder: true }))
    expect(load(slots)).toBe(true)
    expect(load(auto)).toBe(true)
    expect(load([{ ...slots[0], manual_reminder: true }])).toBe(false)
    expect(load([auto[0], slots[1]])).toBe(false)
    expect(load([auto[0], { ...auto[1], manual_reminder: false }])).toBe(false)
    expect(load([auto[0], { ...slots[1], activity_id: 'other' }])).toBe(true)
  })

  it('el permiso de identidad privada se concede por línea QR y se pierde al cambiar de audiencia o dispositivo', () => {
    const draft:ChannelDraft={device:'qr',audience:'all',limit:'100',recipients:'51900000003'}
    function Form() {
      const [value,set]=useState(draft)
      return <ChannelFields snapshot={snapshot} bot={bot} draft={value} onChange={patch=>set({...value,...patch})}
        onDevices={vi.fn()} onRefresh={vi.fn()} exclusions={null}/>
    }
    render(<Form/>)
    const box=()=>screen.getByRole('checkbox',{name:/Incluir chats/})
    expect(box()).not.toBeChecked()
    fireEvent.click(box())
    expect(box()).toBeChecked()
    fireEvent.click(screen.getByRole('button',{name:/Solo pruebas/}))
    expect(screen.queryByRole('checkbox')).toBeNull()
    fireEvent.click(screen.getByRole('button',{name:/Todos/}))
    expect(box()).not.toBeChecked()
    fireEvent.click(box())
    fireEvent.click(screen.getByRole('radio',{name:/Oficina/}))
    expect(screen.queryByRole('checkbox')).toBeNull()
    fireEvent.click(screen.getByRole('radio',{name:/Secretaría/}))
    expect(box()).not.toBeChecked()
    const prepare=(patch:Partial<ChannelDraft>)=>prepareActivation({...editorFor(bot),channel:{...draft,privateIDs:true,...patch}},bot,snapshot).settings
    expect(prepare({})).toHaveProperty('allow_private_ids',true)
    expect(prepare({device:'api'})).not.toHaveProperty('allow_private_ids')
    expect(prepare({audience:'pilot'})).not.toHaveProperty('allow_private_ids')
  })
})

it('ensaya sin número, muestra dos fichas privadas y no reenvía datos previos como historial', async () => {
  const ask=vi.fn().mockResolvedValueOnce({result:{
    reply:{text:'¿Qué día deseas asistir?',handoff:false},conversation_token:'protected',knowledge_version:'v1',exclude_from_history:true,
    simulated_requests:[
      {role:'primary',activity:'Historia',state:'pending',kind:'registration',reserved:true,manual_reminder:true,fields:{full_name:'Ada Prueba',email:'ada@example.invalid'}},
      {role:'companion',activity:'Historia',state:'draft',kind:'registration',fields:{}},
    ],
  }}).mockResolvedValue({result:{reply:{text:'Gracias',handoff:false}}})
  render(<TrialChat bot={bot} profile={profile} snapshot={snapshot} busy={false} dirty={false} sending={false} visible stale={false} onKey={vi.fn()} onAsk={ask}/>)
  fireEvent.click(screen.getByRole('radio',{name:'Solo usuario'}))
  const send=(value:string)=>{
    fireEvent.change(screen.getByRole('textbox',{name:'Pregunta de prueba'}),{target:{value}})
    fireEvent.click(screen.getByRole('button',{name:'Enviar prueba a OpenAI'}))
  }
  send('Ada Prueba, ada@example.invalid')
  fireEvent.click(await screen.findByText('Solicitudes simuladas'))
  expect(screen.getByText(/1 de 2 para revisión interna/)).toBeVisible()
  expect(screen.getByText('1 reserva confirmada')).toBeVisible()
  expect(screen.getByText('Reserva confirmada')).toBeVisible()
  expect(screen.getByText('Recordatorio manual')).toBeVisible()
  expect(screen.getByText('Faltan datos')).toBeVisible()
  expect(screen.getByText('ada@example.invalid')).toBeVisible()
  expect(ask).toHaveBeenNthCalledWith(1,'Ada Prueba, ada@example.invalid',[],{phone_state:'absent'})
  fireEvent.click(screen.getByRole('button',{name:'Completar con datos ficticios'}))
  expect(screen.getByRole('textbox',{name:'Pregunta de prueba'})).toHaveValue('Para mi acompañante, Diego Prado, diego@example.invalid.')
  expect(ask).toHaveBeenCalledTimes(1)
  send('El viernes')
  await screen.findByText('Gracias')
  expect(ask).toHaveBeenLastCalledWith('El viernes',[],{phone_state:'absent',knowledge_version:'v1',conversation_token:'protected'})
  fireEvent.click(screen.getByRole('button',{name:'Reiniciar prueba'}))
  expect(screen.queryByText('Solicitudes simuladas')).toBeNull()
  fireEvent.click(screen.getByRole('radio',{name:'Sin verificar'}))
  send('Otra pregunta')
  await screen.findByText('Gracias')
  expect(ask).toHaveBeenLastCalledWith('Otra pregunta',[],{phone_state:'unknown'})
})
