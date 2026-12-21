import {act,cleanup,fireEvent,render,screen,waitFor,within} from '@testing-library/react';
import {afterEach,beforeEach,describe,expect,it,vi} from 'vitest';
const socket=vi.hoisted(()=>({listeners:new Set<(x:unknown)=>void>(),setActive:vi.fn()}));
vi.mock('@/lib/api',()=>({subscribeWebSocket:vi.fn((listener:(x:unknown)=>void)=>{socket.listeners.add(listener);return ()=>socket.listeners.delete(listener)})}));
vi.mock('@/components/chat/ChatMobileChromeContext',()=>({announceChatConversationActive:vi.fn(),useChatMobileChrome:()=>({setConversationActive:socket.setActive})}));
vi.mock('@/components/chat/DeviceSelector',()=>({default:({onDeviceChange}:{onDeviceChange:(ids:string[])=>void})=><><button onClick={()=>onDeviceChange(['a'])}>Filtro A</button><button onClick={()=>onDeviceChange(['b'])}>Filtro B</button></>}));
vi.mock('@/components/chat/NewChatModal',()=>({default:()=>null}));
vi.mock('@/components/chat/OwnStatusesCenter',()=>({default:()=>null}));
vi.mock('@/components/chat/ContactPanel',()=>({default:()=>null}));
vi.mock('@/components/chat/ChatPanel',()=>({default:({chatId,suspended,focusRequest}:{chatId:string;suspended?:boolean;focusRequest?:number})=><input data-testid="composer" data-chat={chatId} data-focus={focusRequest} disabled={suspended} />}));
vi.mock('@tanstack/react-virtual',()=>({useVirtualizer:({count,getItemKey}:{count:number;getItemKey:(index:number)=>string})=>({getTotalSize:()=>count*80,getVirtualItems:()=>Array.from({length:count},(_,index)=>({index,key:getItemKey(index),start:index*80,size:80,end:(index+1)*80})),measureElement:vi.fn()})}));
import ChatsPage from '@/app/dashboard/chats/page';
import {beginAuthIdentityChange, completeAuthIdentityChange, getAuthScope} from '@/lib/authScope';
import { ChatInboxSession } from './chatInboxSession'
const chat={id:'chat-audit',name:'Nombre filtro QA',contact_name:'Nombre filtro QA',jid:'51999990001@s.whatsapp.net',device_id:'device-audit',last_message:'Audit',last_message_at:'2026-10-07T00:00:00Z',unread_count:0,state_version:1,needs_reply:false};
function json(body:unknown){return {ok:true,status:200,json:()=>Promise.resolve(body)} as Response};
function emit(event:string,data:unknown){socket.listeners.forEach(l=>l({event,data}))};
describe('chat list search and selection', () => {
  const ana = { ...chat, id: 'ana', device_id: 'a', name: 'Ana', contact_name: 'Ana' }
  const bob = { ...chat, id: 'bob', device_id: 'b', name: 'Bob', contact_name: 'Bob' }
  type Read = { params: URLSearchParams; signal?: AbortSignal | null; finish: (rows: (typeof chat & { account_id?: string })[], account?: string) => void }
  const reads: Read[] = []
  const tick = async (ms: number) => { await act(async () => { await vi.advanceTimersByTimeAsync(ms) }) }
  const finish = async (index: number, rows: typeof chat[]) => { await act(async () => reads[index].finish(rows)) }
  const input = () => screen.getByRole('textbox', { name: 'Buscar chats' })
  const type = (value: string) => fireEvent.change(input(), { target: { value } })
  beforeEach(async () => {
    vi.useFakeTimers()
    localStorage.clear()
    completeAuthIdentityChange()
    reads.length = 0
    vi.stubGlobal('fetch', vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = new URL(String(input), 'http://test.invalid')
      if (url.pathname === '/api/me') return Promise.resolve(json({ success: true, user: { id: 'agent', account_id: 'local' } }))
      if (url.pathname !== '/api/chats') return Promise.resolve(json({ success: true, devices: [{id:'a'}, {id:'b'}] }))
      // Resolve even aborted reads to verify the stale-response guard.
      return new Promise<Response>(resolve => reads.push({
        params: url.searchParams, signal: init?.signal, finish: (rows, account_id) => resolve(json({success: true, account_id, chats: rows, total: rows.length})),
      }))
    }))
    await act(async () => { render(<ChatsPage />) })
  })
  afterEach(() => { cleanup(); socket.listeners.clear(); vi.unstubAllGlobals(); vi.useRealTimers() })

  it('reuses the verified owner without another /me and hides the inbox if that identity expires', async () => {
    cleanup()
    reads.length = 0
    vi.mocked(fetch).mockClear()
    const owner = { id: 'agent', account_id: 'local', scope: getAuthScope(), sessionScope: 'session-a' }
    const inbox = (value: typeof owner) => <ChatInboxSession.Provider value={value}><ChatsPage /></ChatInboxSession.Provider>
    const view = render(inbox(owner))
    await finish(0, [ana])
    fireEvent.click(screen.getByRole('button', {name: 'Conversación con Ana'}))
    expect(screen.getByTestId('composer')).toBeInTheDocument()
    type('Bo')
    fireEvent.keyDown(input(), { key: 'Enter' })
    await act(async () => { completeAuthIdentityChange() })
    expect(screen.getByText(/Cambió la sesión/)).toBeInTheDocument()
    expect(screen.queryByTestId('composer')).toBeNull()
    await finish(1, [bob])
    expect(screen.queryByText('Bob')).toBeNull()
    expect(reads).toHaveLength(2)
    view.rerender(inbox({...owner, account_id: 'other', scope: getAuthScope(), sessionScope: 'session-b'}))
    await act(async () => reads[2].finish([{ ...bob, account_id:'other' }], 'other'))
    expect(screen.getByText('Bob')).toBeInTheDocument()
    expect(screen.queryByText('Ana')).toBeNull()
    expect(input()).toHaveValue('')
    expect(vi.mocked(fetch).mock.calls.some(([url]) => String(url) === '/api/me')).toBe(false)
  })

  it.each(['envelope', 'row'])('rejects a different account in the %s before displaying or caching any list data', async source => {
    await finish(0, [ana])
    type('Bo')
    fireEvent.keyDown(input(), { key: 'Enter' })
    await act(async () => reads[1].finish(
      [{ ...bob, account_id: source === 'row' ? 'foreign' : 'local' }],
      source === 'envelope' ? 'foreign' : 'local',
    ))
    expect(screen.queryByText('Bob')).toBeNull()
    expect(screen.getByText('No pudimos cargar los chats')).toBeInTheDocument()
    type('')
    expect(screen.queryByText('Ana')).toBeNull()
    expect(screen.queryByText('Bob')).toBeNull()
  })

  it('rejects a line from another account and aborts the associated inbox load', async () => {
    cleanup()
    reads.length = 0
    const previous = vi.mocked(fetch).getMockImplementation()!
    vi.mocked(fetch).mockImplementation((url, init) => String(url) === '/api/devices'
      ? Promise.resolve(json({success: true, devices: [{id: 'a', account_id: 'foreign'}]}))
      : previous(url, init))
    await act(async () => { render(<ChatsPage />) })
    expect(reads[0].signal?.aborted).toBe(true)
    await finish(0, [ana])
    expect(screen.queryByText('Ana')).toBeNull()
    expect(screen.getByText('No pudimos cargar los chats')).toBeInTheDocument()
  })

  it('ignores contradictory socket account IDs at every level, including pins and deletion', async () => {
    await act(async () => reads[0].finish([{...ana, account_id: 'local'}], 'local'))
    const current = { account_id: 'local', chat_id: ana.id }
    const message = { ...current, id: 'm', body: 'Ajeno', timestamp: '2027-01-01T00:00:00Z' }
    await act(async () => {
      socket.listeners.forEach(listener => listener({ event: 'new_message', account_id: 'foreign', data: {...current, message} }))
      emit('new_message', { ...current, account_id: 'foreign', message: {...message, id: 'm2'} })
      emit('new_message', { ...current, message: {...message, id:'m3', account_id: 'foreign'} })
      emit('chat_pin_updated', { ...current, account_id: 'foreign', is_pinned: true, pin_version: 42 })
      emit('chat_deleted', { account_id:'foreign', all: true })
    })
    expect(screen.getByText('Ana')).toBeInTheDocument()
    expect(screen.queryByText('Ajeno')).toBeNull()
    expect(screen.queryByLabelText('Chat fijado para ti')).toBeNull()
    await act(async () => emit('new_message', { ...current, message: { ...message, body: 'Propio' } }))
    expect(screen.getByText('Propio')).toBeInTheDocument()
  })

  it.each([
    { event: 'new_message', ptt: true, once: false, body: '', preview: '🎙️ Nota de voz' },
    { event: 'message_sent', ptt: true, once: false, body: '', preview: '🎙️ Nota de voz' },
    { event: 'new_message', ptt: false, once: false, body: '', preview: '🎵 Audio' },
    { event: 'new_message', ptt: true, once: true, body: 'Privado', preview: '🎙️ Nota de voz' },
    { event: 'new_message', ptt: undefined, once: true, body: 'Privado', preview: '🎵 Audio' },
    { event: 'message_sent', ptt: false, once: false, body: 'Descripción', preview: 'Descripción' },
  ])('shows an audio preview on $event (PTT $ptt, listen once $once)', async ({ event, ptt, once, body, preview }) => {
    await act(async () => reads[0].finish([{ ...ana, account_id: 'local' }], 'local'))
    const current = { account_id: 'local', chat_id: ana.id }
    const message = {
      ...current, id: 'audio', message_type: 'audio', audio_ptt: ptt, is_view_once: once,
      is_from_me: event === 'message_sent', body, timestamp: '2027-01-01T00:00:00Z',
    }
    await act(async () => emit(event, { ...current, message }))
    expect(screen.getByText(preview)).toBeInTheDocument()
    expect(screen.queryByText('Privado')).toBeNull()
    expect(screen.queryByText('Sin mensajes')).toBeNull()
  })

  it('Enter during a changed query only searches and never opens an old result', async () => {
    await finish(0, [ana, bob])
    type('An')
    fireEvent.keyDown(input(), { key: 'Enter' })
    await finish(1, [ana])
    input().focus()
    type('Bo')
    fireEvent.keyDown(input(), { key: 'ArrowDown' })
    expect(input()).toHaveFocus()
    fireEvent.keyDown(input(), { key: 'Enter' })
    expect(reads[2].params.get('search')).toBe('Bo')
    expect(screen.queryByTestId('composer')).toBeNull()
    expect(screen.queryByText('Ana')).toBeNull()
  })

  it('preserves the initial request when the search is cleared before it resolves', async () => {
    type('An')
    await tick(310)
    fireEvent.click(screen.getByRole('button', {name: 'Limpiar búsqueda de chats'}))
    expect(reads[0].signal?.aborted).toBe(false)
    await finish(0, [ana, bob])
    await tick(1200)
    expect(reads).toHaveLength(1)
    expect(screen.getByText('Ana')).toBeInTheDocument()
    expect(screen.getByText('Bob')).toBeInTheDocument()
  })

  it('keeps the matching node between local and remote search and restores the list on Escape', async () => {
    await finish(0, [ana, bob])
    const row = screen.getByRole('button', {name: 'Conversación con Ana'})
    type('An')
    await tick(499)
    expect(screen.getByText('Bob')).toBeInTheDocument()
    await tick(1)
    expect(screen.queryByText('Bob')).toBeNull()
    expect(reads).toHaveLength(2)
    expect(reads[1].params.get('search')).toBe('An')
    expect(screen.getByRole('button', {name: 'Conversación con Ana'})).toBe(row)
    expect(document.querySelector('.animate-pulse')).toBeNull()
    await finish(1, [ana])
    expect(screen.getByRole('button', {name: 'Conversación con Ana'})).toBe(row)
    fireEvent.keyDown(input(), { key: 'Escape' })
    expect(screen.getByText('Bob')).toBeInTheDocument()
    expect(input()).toHaveValue('')
  })

  it('cancels stale reads across Enter, device changes and account transitions', async () => {
    await finish(0, [ana, bob])
    type('An')
    fireEvent.keyDown(input(), {key: 'Enter'})
    type('Bo')
    expect(reads[1].signal?.aborted).toBe(true)
    fireEvent.keyDown(input(), {key: 'Enter'})
    expect(reads[2].params.get('search')).toBe('Bo')
    await finish(1, [ana])
    expect(screen.queryByText('Ana')).toBeNull()
    fireEvent.click(screen.getByRole('button', {name: 'Filtro A'}))
    expect(reads[3].params.get('device_ids')).toBe('a')
    await finish(2, [bob])
    expect(screen.queryByText('Bob')).toBeNull()
    await act(async () => { beginAuthIdentityChange() })
    await act(async () => { completeAuthIdentityChange() })
    expect(input()).toHaveValue('')
    await finish(3, [ana])
    await finish(4, [])
    expect(screen.queryByText('Ana')).toBeNull()
    expect(screen.queryByText('Bob')).toBeNull()
  })

  it('moves the keyboard from the search to a visible row and requests composer focus only on open', async () => {
    await finish(0, [ana, bob])
    type('a')
    await tick(800)
    expect(reads).toHaveLength(1)
    fireEvent.keyDown(input(), {key: 'ArrowDown'})
    const row = screen.getByRole('button', {name: 'Conversación con Ana'})
    expect(row).toHaveFocus()
    fireEvent.keyDown(row, {key: 'Enter'})
    expect(screen.getByTestId('composer')).toHaveAttribute('data-focus', '1')
    fireEvent.click(row)
    expect(screen.getByTestId('composer')).toHaveAttribute('data-focus', '2')
    fireEvent.click(screen.getByRole('button', {name: 'Acciones para Ana'}))
    expect(screen.getByTestId('composer')).toHaveAttribute('data-focus', '2')
  })

  it('resets reaction criteria without changing the pending queue', async () => {
    await finish(0, [ana])
    fireEvent.click(screen.getByRole('button', {name: 'Pendientes'}))
    await finish(1, [])
    fireEvent.click(screen.getByRole('button', {name: 'Abrir filtros de chats'}))
    expect(screen.queryByText('Solo no leídos')).toBeNull()
    fireEvent.click(screen.getByRole('button', {name: 'Con reacción'}))
    fireEvent.click(screen.getByRole('button', {name: 'Hoy'}))
    fireEvent.click(screen.getByRole('button', {name: 'Aplicar'}))
    expect(reads[2].params.get('pending_only')).toBe('true')
    expect(reads[2].params.get('reaction_since')).toBe(new Date(new Date().setHours(0,0,0,0)).toISOString())
    await finish(2, [])
    fireEvent.click(screen.getByRole('button', {name: /Abrir filtros de chats/}))
    fireEvent.click(screen.getByRole('button', {name: 'Limpiar'}))
    fireEvent.click(screen.getByRole('button', {name: 'Aplicar'}))
    expect(reads[3].params.has('has_reaction')).toBe(false)
    expect(reads[3].params.get('pending_only')).toBe('true')
    expect(screen.getByRole('button', {name: 'Pendientes'})).toHaveAttribute('aria-pressed', 'true')
  })
})

describe('Chat list canonical membership',()=>{
 beforeEach(()=>{localStorage.clear();localStorage.setItem('token','synthetic-audit-token');socket.listeners.clear();vi.spyOn(HTMLElement.prototype,'getBoundingClientRect').mockReturnValue({width:1440,height:900,top:0,bottom:900,left:0,right:1440,x:0,y:0,toJSON(){}})});
 afterEach(()=>{cleanup();vi.unstubAllGlobals();socket.listeners.clear()});
 it('reconciles verified group aliases in place, keeping selection and rejecting an older continuity event',async()=>{
  const historic={...chat,id:'history-group',account_id:'account-audit',kind:'group',jid:'qa@g.us',name:'Grupo histórico',device_id:undefined,group:{subject:'Grupo histórico',participant_count:2,can_send:true,membership_status:'member',announce:false}};
  const duplicate={...historic,id:'duplicate-group',name:'Grupo duplicado',device_id:'device-new',group:{...historic.group,subject:'Grupo duplicado'}};
  const canonical={...historic,device_id:'device-new',canonical_chat_id:'history-group',alias_chat_ids:['duplicate-group'],binding_state:'verified_continuity',binding_revision:2};
  const connected={id:'device-new',name:'Canal reanudado',status:'connected',provider:'whatsapp_web',runtime_capabilities:{can_list_groups:true}};
  let reconciled=false;
  const fetcher=vi.fn((input:RequestInfo|URL)=>{
   const url=String(input);
   if(url==='/api/devices')return Promise.resolve(json({success:true,devices:[connected]}));
   if(url==='/api/chats/history-group'){reconciled=true;return Promise.resolve(json({success:true,chat:canonical,device:connected}))}
   if(url==='/api/me')return Promise.resolve(json({success:true,user:{id:'user-audit',account_id:'account-audit'}}));
   if(url.startsWith('/api/chats?'))return Promise.resolve(json({success:true,chats:reconciled?[canonical]:[historic,duplicate],total:reconciled?1:2}));
   return Promise.resolve(json({success:true}));
  });
  vi.stubGlobal('fetch',fetcher);render(<ChatsPage/>);
  fireEvent.click(await screen.findByRole('button',{name:'Conversación con Grupo duplicado'}));
  const scroll=document.querySelector<HTMLElement>('[data-chat-row-id="duplicate-group"]')!.closest<HTMLElement>('.overflow-y-auto')!;
  scroll.scrollTop=148;
  const payload={canonical_chat_id:'history-group',alias_chat_ids:['duplicate-group'],device_id:'device-new',binding_revision:2};
  await act(async()=>emit('chat_continuity_reconciled',payload));
  await waitFor(()=>expect(screen.queryByRole('button',{name:'Conversación con Grupo duplicado'})).not.toBeInTheDocument());
  expect(screen.getByRole('button',{name:'Conversación con Grupo histórico'})).toHaveAttribute('aria-current','true');
  expect(document.querySelectorAll('[data-chat-row-id="history-group"]')).toHaveLength(1);
  expect(scroll.scrollTop).toBe(148);
  fireEvent.click(screen.getByRole('button',{name:'Acciones para Grupo histórico'}));
  const remove=screen.getByRole('menuitem',{name:/Eliminar del CRM/});
  expect(remove).toBeDisabled();
  expect(remove).toHaveTextContent('La eliminación de este historial consolidado requiere revisión.');
  const reads=fetcher.mock.calls.filter(([url])=>String(url)==='/api/chats/history-group').length;
  await act(async()=>emit('chat_continuity_reconciled',{...payload,binding_revision:1}));
  expect(fetcher.mock.calls.filter(([url])=>String(url)==='/api/chats/history-group')).toHaveLength(reads);
 });
 it('keeps unread counts and inbox filters without repeated pending labels on rows',async()=>{
  const rows=[
   {...chat,id:'pending-read',name:'Pendiente ya leído',contact_name:'Pendiente ya leído',needs_reply:true,waiting_since:'2026-10-01T12:00:00Z'},
   {...chat,id:'pending-unread',name:'Pendiente sin leer',contact_name:'Pendiente sin leer',needs_reply:true,unread_count:3,waiting_since:'2026-10-02T12:00:00Z'},
   {...chat,id:'attended',name:'Conversación atendida',contact_name:'Conversación atendida'},
  ];
  const requests:URLSearchParams[]=[];
  vi.stubGlobal('fetch',vi.fn((input:RequestInfo|URL)=>{
   const url=String(input);
   if(url.startsWith('/api/chats?')){
    const params=new URL(url,'http://test.invalid').searchParams;requests.push(params);
    const visible=params.has('pending_only')?rows.filter(row=>row.needs_reply):params.has('unread_only')?rows.filter(row=>row.unread_count>0):rows;
    return Promise.resolve(json({success:true,chats:visible,total:visible.length}));
   }
   return Promise.resolve(json({success:true,devices:[]}));
  }));
  render(<ChatsPage/>);
  const unread=await screen.findByRole('button',{name:'Conversación con Pendiente sin leer'});
  expect(within(unread).getByText('3')).toBeInTheDocument();
  expect(screen.getByRole('button',{name:'Conversación con Pendiente ya leído'})).toBeInTheDocument();
  expect(screen.queryByText('Leído · pendiente')).not.toBeInTheDocument();
  expect(screen.queryByText('Pendiente de atención')).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole('button',{name:/^Pendientes$/}));
  await waitFor(()=>expect(requests.at(-1)?.get('pending_only')).toBe('true'));
  await waitFor(()=>expect(screen.queryByRole('button',{name:'Conversación con Conversación atendida'})).not.toBeInTheDocument());
  expect(screen.getByRole('button',{name:/^Pendientes$/})).toHaveAttribute('aria-pressed','true');
  expect(screen.getByRole('button',{name:'Conversación con Pendiente ya leído'})).toBeInTheDocument();
  expect(within(screen.getByRole('button',{name:'Conversación con Pendiente sin leer'})).getByText('3')).toBeInTheDocument();
  expect(screen.queryByText('Leído · pendiente')).not.toBeInTheDocument();
  expect(screen.queryByText('Pendiente de atención')).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole('button',{name:/^No leídos$/}));
  await waitFor(()=>expect(requests.at(-1)?.get('unread_only')).toBe('true'));
  expect(requests.at(-1)?.has('pending_only')).toBe(false);
  await waitFor(()=>expect(screen.queryByRole('button',{name:'Conversación con Pendiente ya leído'})).not.toBeInTheDocument());
  expect(within(screen.getByRole('button',{name:'Conversación con Pendiente sin leer'})).getByText('3')).toBeInTheDocument();
 });
 it('leaves pending mode for groups and keeps unread filtering available',async()=>{
  const requests:URLSearchParams[]=[];
  vi.stubGlobal('fetch',vi.fn((input:RequestInfo|URL)=>{
   const url=String(input);
   if(url.startsWith('/api/chats?')) {requests.push(new URL(url,'http://test.invalid').searchParams);return Promise.resolve(json({success:true,chats:[chat],total:1}))}
   return Promise.resolve(json({success:true,devices:[]}));
  }));
  render(<ChatsPage/>);
  await screen.findByText('Nombre filtro QA');
  const pending=screen.getByRole('button',{name:'Pendientes'});
  fireEvent.click(pending);
  await waitFor(()=>expect(requests.at(-1)?.get('pending_only')).toBe('true'));
  fireEvent.click(screen.getByRole('button',{name:/^Tipo de conversación:/}));
  fireEvent.click(screen.getByRole('menuitemradio',{name:'Grupos'}));
  await waitFor(()=>expect(requests.at(-1)?.get('kind')).toBe('group'));
  expect(requests.at(-1)?.has('pending_only')).toBe(false);
  expect(requests.some(params=>params.get('kind')==='group'&&params.has('pending_only'))).toBe(false);
  expect(pending).toBeDisabled();
  expect(pending).toHaveAccessibleDescription('Los grupos no generan pendientes.');
  const inbox=screen.getByRole('group',{name:'Vista de la bandeja'});
  expect(within(inbox).getByRole('button',{name:'Todos'})).toHaveAttribute('aria-pressed','true');
  fireEvent.click(within(inbox).getByRole('button',{name:'No leídos'}));
  await waitFor(()=>expect(requests.at(-1)?.get('unread_only')).toBe('true'));
  expect(requests.at(-1)?.get('kind')).toBe('group');
  fireEvent.click(screen.getByRole('button',{name:'Abrir filtros de chats'}));
  fireEvent.click(screen.getByTestId('mobile-filter-reaction-toggle'));
  expect(screen.getByRole('button',{name:'Otros'})).toBeInTheDocument();
  expect(screen.getByRole('button',{name:'Mi número'})).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button',{name:'Cancelar'}));
  fireEvent.click(screen.getByRole('button',{name:/^Tipo de conversación:/}));
  fireEvent.click(screen.getByRole('menuitemradio',{name:'Individuales'}));
  expect(pending).toBeEnabled();
  expect(screen.queryByText('Los grupos no generan pendientes.')).not.toBeInTheDocument();
 });
 it.each([false,true])('honors the group discovery capability in secondary actions: %s',async(capability)=>{
  const fetchMock=vi.fn((input:RequestInfo|URL)=>{
   const url=String(input);
   if(url==='/api/devices') return Promise.resolve(json({success:true,devices:[{id:'device-audit',name:'Canal QA',status:'connected',provider:'whatsapp_web',runtime_capabilities:{can_list_groups:capability}}]}));
   return Promise.resolve(json(url.startsWith('/api/chats?')?{success:true,chats:[chat],total:1}:{success:true,synced:1}));
  });
  vi.stubGlobal('fetch',fetchMock);render(<ChatsPage/>);await screen.findByText('Nombre filtro QA');
  expect(screen.queryByRole('menuitem',{name:/Actualizar grupos de WhatsApp/})).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole('button',{name:'Más acciones de chats'}));
  const sync=screen.getByRole('menuitem',{name:/Actualizar grupos de WhatsApp/});
  if(!capability){expect(sync).toBeDisabled();expect(sync).toHaveAccessibleDescription('La sincronización de grupos no está disponible para estos dispositivos.');return}
  expect(sync).toBeEnabled();fireEvent.click(sync);
  await waitFor(()=>expect(fetchMock.mock.calls.some(([input])=>String(input)==='/api/devices/device-audit/groups/sync')).toBe(true));
 });
 it('removes a chat after its last matching reaction is removed',async()=>{
  let matches=true;
  const fetchMock=vi.fn((input:RequestInfo|URL)=>{
   const url=String(input);
   if(url.startsWith('/api/chats?'))return Promise.resolve(json({success:true,chats:!url.includes('has_reaction')||matches?[chat]:[],total:!url.includes('has_reaction')||matches?1:0}));
   if(url==='/api/me')return Promise.resolve(json({success:true,user:{id:'user-audit',account_id:'account-audit'}}));
   return Promise.resolve(json({success:true,devices:[]}));
  });
  vi.stubGlobal('fetch',fetchMock);render(<ChatsPage/>);
  await screen.findByText('Nombre filtro QA');
  expect(screen.queryByText('Con reacción')).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole('button',{name:'Abrir filtros de chats'}));
  fireEvent.click(screen.getByTestId('mobile-filter-reaction-toggle'));
  fireEvent.click(screen.getByRole('button',{name:'Aplicar'}));
  await waitFor(()=>expect(fetchMock.mock.calls.some(([url])=>String(url).includes('has_reaction=true'))).toBe(true));
  const calls=fetchMock.mock.calls.length;matches=false;
  await act(async()=>{emit('chat_update',{chat_id:chat.id,unread_count:0,needs_reply:false,waiting_since:null,state_version:1});emit('message_reaction',{chat_id:chat.id,target_message_id:'provider-audit',removed:true,emoji:'',is_from_me:false,timestamp:'2026-10-08T00:00:00Z'});await new Promise(r=>setTimeout(r,450))});
  expect(screen.queryByText('Nombre filtro QA')).toBeNull();expect(fetchMock.mock.calls.length).toBeGreaterThan(calls);
 });
 it('removes a chat excluded by the canonical search snapshot',async()=>{
  let matches=true;let reconciliations=0;
  vi.stubGlobal('fetch',vi.fn((input:RequestInfo|URL)=>{
   const url=String(input);if(url.startsWith('/api/chats?')) {reconciliations++;return Promise.resolve(json({success:true,chats:matches?[chat]:[],total:matches?1:0}))}
   if(url==='/api/me')return Promise.resolve(json({success:true,user:{id:'user-audit',account_id:'account-audit'}}));
   return Promise.resolve(json({success:true,devices:[]}));
  }));
  render(<ChatsPage/>);await screen.findByText('Nombre filtro QA');
  fireEvent.change(screen.getByRole('textbox', {name:'Buscar chats'}),{target:{value:'Nombre filtro'}});
  await act(async()=>{await new Promise(r=>setTimeout(r,650))});
  const calls=reconciliations;matches=false;
  await act(async()=>{emit('contact_update',{contact_id:'contact-audit',name:'Nombre nuevo'});await new Promise(r=>setTimeout(r,450))});
  expect(reconciliations).toBe(calls+1);expect(screen.queryByText('Nombre filtro QA')).toBeNull();
 });
});

describe('Chat list loaded window and remote deletion',()=>{
 beforeEach(()=>{localStorage.clear();socket.listeners.clear();vi.spyOn(HTMLElement.prototype,'getBoundingClientRect').mockReturnValue({width:1440,height:900,top:0,bottom:900,left:0,right:1440,x:0,y:0,toJSON(){}})});
 afterEach(()=>{cleanup();vi.unstubAllGlobals();socket.listeners.clear()});
 it('restores the selected line before revalidation, keeps its draft isolated and discards late rows',async()=>{
  const a={...chat,id:'a-direct',device_id:'a',contact_name:'Contacto A'};
  const b={...chat,id:'b-direct',device_id:'b',contact_name:'Contacto B'};
  const pending: Array<(response:Response)=>void>=[];
  let readsA=0;
  const fetcher=vi.fn((input:RequestInfo|URL)=>{
   const url=new URL(String(input),'http://test.invalid');
   if(url.pathname==='/api/devices')return Promise.resolve(json({success:true,devices:[{id:'a'},{id:'b'}]}));
   if(url.pathname!=='/api/chats')return Promise.resolve(json({success:true}));
   const device=url.searchParams.get('device_ids');
   if(!device)return Promise.resolve(json({success:true,chats:[],total:0}));
   if(device==='a' && readsA++===0)return Promise.resolve(json({success:true,chats:[a],total:1}));
   return new Promise<Response>(resolve=>pending.push(resolve));
  });
  vi.stubGlobal('fetch',fetcher);render(<ChatsPage/>);
  fireEvent.click(screen.getByRole('button',{name:'Filtro A'}));
  fireEvent.click(await screen.findByRole('button',{name:'Conversación con Contacto A'}));
  const editor=screen.getByTestId('composer');
  fireEvent.change(editor,{target:{value:'Borrador A'}});
  fireEvent.click(screen.getByRole('button',{name:'Filtro B'}));
  expect(editor).toBeDisabled();
  expect(screen.queryByRole('button',{name:'Conversación con Contacto A'})).toBeNull();
  await waitFor(()=>expect(pending).toHaveLength(1));
  fireEvent.click(screen.getByRole('button',{name:'Filtro A'}));
  const restored=screen.getByRole('button',{name:'Conversación con Contacto A'});
  await act(async()=>pending[0](json({success:true,chats:[b],total:1})));
  expect(screen.queryByRole('button',{name:'Conversación con Contacto B'})).toBeNull();
  fireEvent.click(restored);
  expect(screen.getByTestId('composer')).toHaveValue('Borrador A');
  expect(fetcher.mock.calls.filter(([url])=>String(url)==='/api/devices')).toHaveLength(1);
  await act(async()=>pending[1]({...json({success:false,error:'Forbidden'}),status:403,ok:false}));
  expect(screen.queryByRole('button',{name:'Conversación con Contacto A'})).toBeNull();
  expect(screen.queryByTestId('composer')).toBeNull();
 });
 it('recovers a cold page cancelled by a pin event and retries transient authorization only once',async()=>{
  let reads=0;
  vi.stubGlobal('fetch',vi.fn((input:RequestInfo|URL)=>{
   const url=new URL(String(input),'http://test.invalid');
   if(!url.searchParams.has('device_ids'))return Promise.resolve(json(url.pathname==='/api/chats'?{success:true,chats:[],total:0}:{success:true,devices:[{id:'a'}]}));
   if(++reads===1)return new Promise<Response>(()=>{});
   if(reads===2)return Promise.resolve({...json({success:false,code:'authorization_unavailable'}),status:503,ok:false});
   return Promise.resolve(json({success:true,chats:[{...chat,device_id:'a'}],total:1}));
  }));
  render(<ChatsPage/>);
  fireEvent.click(screen.getByRole('button',{name:'Filtro A'}));
  await waitFor(()=>expect(reads).toBe(1));
  await act(async()=>emit('chat_pin_updated',{chat_id:chat.id,is_pinned:true,pin_version:1}));
  expect(await screen.findByRole('button',{name:'Conversación con '+chat.name},{timeout:3500})).toBeInTheDocument();
  expect(reads).toBe(3);
 });
 it('does not paginate a new kind with the previous cursor while its first page is pending',async()=>{
  let finishGroup!:(response:Response)=>void;
  const group={...chat,id:'group-page',jid:'120001@g.us',kind:'group',name:'Grupo correcto',contact_name:'Grupo correcto'};
  const groupRequests:Array<{params:URLSearchParams;signal?:AbortSignal|null}>=[];
  vi.stubGlobal('fetch',vi.fn((input:RequestInfo|URL,init?:RequestInit)=>{
   const url=String(input);
   if(url.startsWith('/api/chats?')) {
    const params=new URL(url,'http://test.invalid').searchParams;
    if(params.get('kind')==='group') {
     groupRequests.push({params,signal:init?.signal});
     if(params.has('cursor')) return Promise.resolve({...json({success:false,error:'Bad Request'}),ok:false,status:400});
     return new Promise<Response>(resolve=>{finishGroup=resolve});
    }
    return Promise.resolve(json({success:true,chats:[chat],total:2,next_cursor:'all-only-cursor'}));
   }
   return Promise.resolve(json({success:true,devices:[]}));
  }));
  render(<ChatsPage/>);
  const scroller=(await screen.findByText(chat.name)).closest('.overflow-y-auto')!;
  fireEvent.click(screen.getByRole('button',{name:/^Tipo de conversación:/}));
  fireEvent.click(screen.getByRole('menuitemradio',{name:'Grupos'}));
  await waitFor(()=>expect(groupRequests).toHaveLength(1));
  fireEvent.scroll(scroller);
  expect(groupRequests).toHaveLength(1);
  expect(groupRequests[0].params.has('cursor')).toBe(false);
  expect(groupRequests[0].signal?.aborted).toBe(false);
  await act(async()=>finishGroup(json({success:true,chats:[group],total:1,next_cursor:''})));
  expect(await screen.findByText('Grupo correcto')).toBeInTheDocument();
  expect(screen.queryByText(chat.name)).not.toBeInTheDocument();
 });
 it('does not show individual rows under Groups if the first page fails',async()=>{
  vi.spyOn(console,'error').mockImplementation(()=>{});
  vi.stubGlobal('fetch',vi.fn((input:RequestInfo|URL)=>{
   const url=String(input);
   if(url.startsWith('/api/chats?')) return Promise.resolve(new URL(url,'http://test.invalid').searchParams.get('kind')==='group'
    ? {...json({success:false,error:'Bad Request'}),ok:false,status:400}
    : json({success:true,chats:[chat],total:1}));
   return Promise.resolve(json({success:true,devices:[]}));
  }));
  render(<ChatsPage/>);await screen.findByText(chat.name);
  fireEvent.click(screen.getByRole('button',{name:/^Tipo de conversación:/}));
  fireEvent.click(screen.getByRole('menuitemradio',{name:'Grupos'}));
  await waitFor(()=>expect(screen.getByRole('button',{name:'Reintentar'})).toBeInTheDocument());
  expect(screen.queryByText(chat.name)).not.toBeInTheDocument();
  expect(screen.queryByText('Bad Request')).not.toBeInTheDocument();
  expect(screen.getByText(/400/)).toBeInTheDocument();
 });
 it('aborts silent reconciliation from a previous kind and discards its late result',async()=>{
  let allRequests=0;
  let finishOld!:(response:Response)=>void;
  let oldSignal:AbortSignal|null|undefined;
  const group={...chat,id:'group-late',jid:'120002@g.us',kind:'group',name:'Grupo vigente',contact_name:'Grupo vigente'};
  vi.stubGlobal('fetch',vi.fn((input:RequestInfo|URL,init?:RequestInit)=>{
   const url=String(input);
   if(url.startsWith('/api/chats?')) {
    const params=new URL(url,'http://test.invalid').searchParams;
    if(params.get('kind')==='group') return Promise.resolve(json({success:true,chats:[group],total:1,next_cursor:''}));
    if(++allRequests===2) {oldSignal=init?.signal;return new Promise<Response>(resolve=>{finishOld=resolve})}
    return Promise.resolve(json({success:true,chats:[chat],total:1,next_cursor:''}));
   }
   return Promise.resolve(json({success:true,devices:[]}));
  }));
  render(<ChatsPage/>);await screen.findByText(chat.name);
  await act(async()=>{emit('contact_update',{contact_id:'synthetic'});await new Promise(resolve=>setTimeout(resolve,350))});
  expect(finishOld).toBeTypeOf('function');
  fireEvent.click(screen.getByRole('button',{name:/^Tipo de conversación:/}));
  fireEvent.click(screen.getByRole('menuitemradio',{name:'Grupos'}));
  const current=await screen.findByText(group.name);
  expect(oldSignal?.aborted).toBe(true);
  await act(async()=>finishOld(json({success:true,chats:[chat],total:1,next_cursor:'stale-all-cursor'})));
  expect(screen.getByText(group.name)).toBe(current);
  expect(screen.queryByText(chat.name)).not.toBeInTheDocument();
 });
 it('keeps the reaction date scope identical across cursor pages',async()=>{
  vi.useFakeTimers({toFake:['Date']});vi.setSystemTime(new Date('2026-10-18T12:00:00Z'));
  const tail={...chat,id:'reaction-tail',name:'Segunda página de reacciones',contact_name:'Segunda página de reacciones'};
  const reactionQueries:URLSearchParams[]=[];
  vi.stubGlobal('fetch',vi.fn((input:RequestInfo|URL)=>{
   const url=String(input);
   if(url.startsWith('/api/chats?')) {
    const params=new URL(url,'http://test.invalid').searchParams;
    if(!params.has('has_reaction')) return Promise.resolve(json({success:true,chats:[chat],total:1}));
    reactionQueries.push(params);
    if(!params.has('cursor')) return Promise.resolve(json({success:true,chats:[chat],total:2,next_cursor:'reaction-page-2'}));
    if(params.get('reaction_since')!==reactionQueries[0].get('reaction_since')) return Promise.resolve({...json({success:false,error:'Bad Request'}),ok:false,status:400});
    return Promise.resolve(json({success:true,chats:[tail],total:2,next_cursor:''}));
   }
   return Promise.resolve(json({success:true,devices:[]}));
  }));
  try {
   render(<ChatsPage/>);await screen.findByText(chat.name);
   fireEvent.click(screen.getByRole('button',{name:'Abrir filtros de chats'}));
   fireEvent.click(screen.getByTestId('mobile-filter-reaction-toggle'));
   fireEvent.click(screen.getByRole('button',{name:'Aplicar'}));
   await waitFor(()=>expect(reactionQueries).toHaveLength(1));
   await screen.findByText(chat.name);
   vi.setSystemTime(new Date('2026-10-18T12:01:00Z'));
   fireEvent.scroll(screen.getByText(chat.name).closest('.overflow-y-auto')!);
   await waitFor(()=>expect(reactionQueries).toHaveLength(2));
   expect(reactionQueries[1].get('reaction_since')).toBe(reactionQueries[0].get('reaction_since'));
   expect(await screen.findByText(tail.name)).toBeInTheDocument();
  } finally { vi.useRealTimers() }
 });
 it('revalidates all loaded pages in bounded requests and preserves retained row nodes',async()=>{
  const rows=Array.from({length:100},(_,index)=>({...chat,id:`chat-${index}`,name:`Nombre${String(index).padStart(3,'0')}`,contact_name:`Nombre${String(index).padStart(3,'0')}`}));
  let canonical=rows;const pages:string[]=[];
  vi.stubGlobal('fetch',vi.fn((input:RequestInfo|URL)=>{
   const url=String(input);if(url.startsWith('/api/chats?')) {const params=new URL(url,'http://test.invalid').searchParams;pages.push(url);const offset=Number(params.get('cursor')||0);return Promise.resolve(json({success:true,chats:canonical.slice(offset,offset+50),total:canonical.length,next_cursor:offset+50<canonical.length?String(offset+50):''}))}
   return Promise.resolve(json({success:true,devices:[]}));
  }));
  render(<ChatsPage/>);await screen.findByText('Nombre000');
  const scroller=screen.getByText('Nombre000').closest('.overflow-y-auto')!;fireEvent.scroll(scroller);
  const tail=await screen.findByText('Nombre099');canonical=rows.slice(1);
  await act(async()=>{emit('contact_update',{contact_id:'audit'});await new Promise(r=>setTimeout(r,450))});
  expect(screen.queryByText('Nombre000')).toBeNull();expect(screen.getByText('Nombre099')).toBe(tail);
  expect(pages.slice(-2).map(url=>new URL(url,'http://test.invalid').searchParams.get('cursor'))).toEqual([null,'50']);
  expect(pages.every(url=>new URL(url,'http://test.invalid').searchParams.get('limit')==='50')).toBe(true);
 }, 15000);
 it.each([{chat_ids:[chat.id]},{all:true}])('removes a remotely deleted chat and rejects a stale HTTP row: %j',async(payload)=>{
  vi.stubGlobal('fetch',vi.fn((input:RequestInfo|URL)=>Promise.resolve(json(String(input).startsWith('/api/chats?')?{success:true,chats:[chat],total:1}:{success:true,devices:[]}))));
  render(<ChatsPage/>);await screen.findByText('Nombre filtro QA');
  await act(async()=>{emit('chat_deleted',payload);emit('chat_deleted',payload);await new Promise(r=>setTimeout(r,450))});
  expect(screen.queryByText('Nombre filtro QA')).toBeNull();
 });
});
