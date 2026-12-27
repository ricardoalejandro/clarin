import { expect, test, type Locator, type Page, type WebSocketRoute } from '@playwright/test'

const baseURL = process.env.PLAYWRIGHT_BASE_URL || 'http://127.0.0.1:3001'
const username = process.env.CLARIN_E2E_USERNAME
const password = process.env.CLARIN_E2E_PASSWORD
const accountName = process.env.CLARIN_E2E_ACCOUNT
const useMockSession = process.env.CLARIN_E2E_MOCK_AUTH === '1'
const captureVisuals = process.env.CLARIN_E2E_CAPTURE === '1'

function buildMockPdf(): Buffer {
  const pageOne = 'BT /F1 24 Tf 72 720 Td (Pagina 1) Tj ET'
  const pageTwo = 'BT /F1 24 Tf 72 720 Td (Pagina 2) Tj ET'
  const objects = [
    '<< /Type /Catalog /Pages 2 0 R >>',
    '<< /Type /Pages /Kids [3 0 R 5 0 R] /Count 2 >>',
    '<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 7 0 R >> >> /Contents 4 0 R >>',
    `<< /Length ${pageOne.length} >>\nstream\n${pageOne}\nendstream`,
    '<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 7 0 R >> >> /Contents 6 0 R >>',
    `<< /Length ${pageTwo.length} >>\nstream\n${pageTwo}\nendstream`,
    '<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>',
  ]
  let pdf = '%PDF-1.4\n% Clarin responsive fixture\n'
  const offsets = [0]
  objects.forEach((object, index) => {
    offsets.push(Buffer.byteLength(pdf, 'ascii'))
    pdf += `${index + 1} 0 obj\n${object}\nendobj\n`
  })
  const xrefOffset = Buffer.byteLength(pdf, 'ascii')
  pdf += `xref\n0 ${objects.length + 1}\n0000000000 65535 f \n`
  pdf += offsets.slice(1).map(offset => `${String(offset).padStart(10, '0')} 00000 n \n`).join('')
  pdf += `trailer\n<< /Size ${objects.length + 1} /Root 1 0 R >>\nstartxref\n${xrefOffset}\n%%EOF\n`
  return Buffer.from(pdf, 'ascii')
}

const mockPdf = buildMockPdf()

const priorityRoutes = [
  '/dashboard',
  '/dashboard/chats',
  '/dashboard/programs',
]

const secondaryRoutes = [
  '/dashboard/contacts',
  '/dashboard/settings?tab=devices',
  '/dashboard/broadcasts',
  '/dashboard/leads',
  '/dashboard/events',
]

const priorityMatrix = [
  { name: 'phone-320', width: 320, height: 568 },
  { name: 'phone-375-short', width: 375, height: 667 },
  { name: 'phone-375-tall', width: 375, height: 812 },
  { name: 'phone-landscape', width: 568, height: 320 },
  { name: 'tablet-portrait', width: 768, height: 1024 },
  { name: 'tablet-landscape', width: 1024, height: 768 },
  { name: 'laptop', width: 1366, height: 768 },
  { name: 'desktop', width: 1440, height: 900 },
] as const

const mockNow = '2026-07-17T12:00:00.000Z'
const mockWhatsAppRuntimeCapabilities = {
  can_start_chat: true,
  can_check_whatsapp: true,
  can_send_sticker: true,
  can_send_animated_sticker: true,
  can_send_reaction: true,
  can_publish_status: true,
  can_publish_status_link: false,
  can_sync_own_status: true,
}
const mockCanonicalContact = {
  id: 'contact-1',
  account_id: 'account-responsive',
  jid: '51999999999@s.whatsapp.net',
  phone: '51999999999',
  name: 'Contacto móvil',
  custom_name: 'Contacto móvil',
  last_name: 'Responsive',
  short_name: 'Contacto QA',
  email: 'movil@example.test',
  company: 'Clarin QA',
  age: 31,
  dni: '70000001',
  birth_date: '1995-04-03',
  address: 'Jr. Pruebas 123',
  distrito: 'Iquitos',
  ocupacion: 'Facilitador',
  notes: 'Ficha canónica compartida',
  tags: ['Comunidad'],
  structured_tags: [{ id: 'tag-community', name: 'Comunidad', color: '#10b981' }],
  extra_phones: [{ id: 'phone-extra-1', contact_id: 'contact-1', phone: '51911111111', label: 'Trabajo' }],
  custom_field_values: [
    { id: 'custom-value-1', contact_id: 'contact-1', field_id: 'custom-field-1', field_name: 'Nivel', field_slug: 'nivel', field_type: 'select', value_text: 'intermedio', value_number: null, value_date: null, value_bool: null, value_json: null },
    { id: 'custom-value-2', contact_id: 'contact-1', field_id: 'custom-field-date', field_name: 'Renovación', field_slug: 'renovacion', field_type: 'date', value_text: null, value_number: null, value_date: '2026-06-15', value_bool: null, value_json: null },
  ],
  avatar_url: null,
  created_at: mockNow,
  updated_at: mockNow,
}

const mockLeadSnapshot = {
  id: 'lead-1',
  jid: '51999999999@s.whatsapp.net',
  contact_id: 'contact-1',
  title: 'Matrícula del programa QA',
  name: 'Snapshot de lead desactualizado',
  last_name: null,
  short_name: null,
  phone: '51900000001',
  email: 'snapshot-lead@example.test',
  company: 'Snapshot comercial',
  age: null,
  dni: null,
  birth_date: null,
  address: null,
  distrito: null,
  ocupacion: null,
  status: 'open',
  pipeline_id: 'pipeline-1',
  pipeline_name: 'Ventas QA',
  stage_id: 'stage-1',
  stage_name: 'Interesado',
  stage_color: '#10b981',
  stage_position: 0,
  notes: 'Contexto comercial independiente',
  tags: [],
  structured_tags: [],
  kommo_id: null,
  is_archived: false,
  archived_at: null,
  is_blocked: false,
  blocked_at: null,
  block_reason: '',
  kommo_deleted_at: null,
  assigned_to: '',
  created_at: mockNow,
  updated_at: mockNow,
}

const mockEventParticipant = {
  id: 'event-participant-1',
  event_id: 'event-1',
  contact_id: 'contact-1',
  name: 'Snapshot de evento desactualizado',
  phone: '51900000002',
  email: 'snapshot-evento@example.test',
  status: 'confirmed',
  stage_id: 'event-stage-invited',
  stage_name: 'Invitados',
  stage_color: '#3b82f6',
  notes: 'Datos exclusivos de la inscripción',
  tags: [],
  membership_state: 'active',
  membership_source: 'manual',
  membership_reason: '',
  membership_changed_at: mockNow,
  auto_tag_sync: false,
  related_leads: [{
    id: 'lead-1',
    title: 'Matrícula del programa QA',
    status: 'open',
    pipeline_id: 'pipeline-1',
    pipeline_name: 'Ventas QA',
    stage_id: 'stage-1',
    stage_name: 'Interesado',
    stage_color: '#10b981',
    is_archived: false,
    updated_at: mockNow,
  }],
}
const mockProgramParticipants = Array.from({ length: 6 }, (_, index) => ({
  id: `program-participant-${index + 1}`,
  program_id: 'program-1',
  contact_id: `program-contact-${index + 1}`,
  status: 'active',
  enrolled_at: mockNow,
  contact_name: index === 0 ? 'Álexis Tarillo Mejio' : `Participante Móvil ${index + 1}`,
  contact_phone: `5192300${String(100 + index)}`,
  avatar_url: null,
}))

const mockCoursePlan = {
  id: 'course-1',
  account_id: 'account-responsive',
  name: 'Formación inicial',
  description: 'Plan de clases para nuevos participantes',
  status: 'active',
  position: 0,
  usage_count: 1,
  topic_count: 2,
  active_topic_count: 2,
  topic_preview: ['Bienvenida', 'Principios básicos'],
  created_at: mockNow,
  updated_at: mockNow,
  topics: [
    { id: 'topic-1', account_id: 'account-responsive', course_id: 'course-1', title: 'Bienvenida', description: 'Presentación del grupo', status: 'active', position: 0, usage_count: 1, created_at: mockNow, updated_at: mockNow },
    { id: 'topic-2', account_id: 'account-responsive', course_id: 'course-1', title: 'Principios básicos', description: 'Conceptos fundamentales', status: 'active', position: 1, usage_count: 0, created_at: mockNow, updated_at: mockNow },
  ],
}

const mockSecondCoursePlan = {
  ...mockCoursePlan,
  id: 'course-2',
  name: 'Habilidades prácticas',
  position: 1,
  topics: [
    { ...mockCoursePlan.topics[0], id: 'topic-3', course_id: 'course-2', title: 'Preparación', usage_count: 1 },
    { ...mockCoursePlan.topics[1], id: 'topic-4', course_id: 'course-2', title: 'Práctica guiada' },
  ],
  topic_preview: ['Preparación', 'Práctica guiada'],
}

const mockThirdCoursePlan = {
  ...mockCoursePlan,
  id: 'course-3',
  name: 'Comunicación efectiva',
  description: 'Plan de clases para conversaciones claras y respetuosas',
  position: 2,
  usage_count: 0,
  topics: [
    { ...mockCoursePlan.topics[0], id: 'topic-5', course_id: 'course-3', title: 'Escucha activa', usage_count: 0 },
    { ...mockCoursePlan.topics[1], id: 'topic-6', course_id: 'course-3', title: 'Acuerdos claros' },
  ],
  topic_preview: ['Escucha activa', 'Acuerdos claros'],
}

const mockPreviousSession = {
  id: 'session-previous',
  program_id: 'program-1',
  title: 'Sesión de apertura',
  date: '2026-07-20',
  topic: 'Bienvenida',
  course_topic_id: 'topic-1',
  session_type: 'regular',
  start_time: '09:00',
  end_time: '10:00',
  location: 'Aula QA',
  created_at: '2026-07-20T09:00:00.000Z',
  updated_at: '2026-07-20T09:00:00.000Z',
  topics: [
    { id: 'session-topic-1', session_id: 'session-previous', kind: 'course', course_id: 'course-1', course_topic_id: 'topic-1', course_name: 'Formación inicial', title: 'Bienvenida', position: 0, created_at: mockNow },
    { id: 'session-topic-2', session_id: 'session-previous', kind: 'course', course_id: 'course-2', course_topic_id: 'topic-3', course_name: 'Habilidades prácticas', title: 'Preparación', position: 1, created_at: mockNow },
  ],
  attendance_stats: { absent: 1 },
}

function mockAcademicConfig() {
  return {
    program_id: 'program-1',
    updated_at: mockNow,
    courses: [mockCoursePlan],
    instructors: [{ contact_id: 'instructor-contact-1', contact_name: 'Instructora Responsive', contact_phone: '51988888888', avatar_url: null, avatar_revision: 0, position: 0 }],
  }
}

function mockApiPayload(url: URL, method = 'GET', requestBody?: any, currentContactId = 'contact-1') {
  const path = url.pathname
  if (path === '/api/settings/lead-policy') {
    return { success: true, policy: { account_id: 'account-responsive', leads_enabled: true, lead_automation_enabled: true, leads_policy_version: 1 } }
  }
  if (path === '/api/me') {
    return {
      success: true,
      user: {
        id: 'user-responsive', username: 'responsive_qa', display_name: 'Responsive QA',
        is_admin: true, is_super_admin: false, role: 'admin', account_id: 'account-responsive',
        account_name: 'Cuenta Responsive', plan: 'pro', subscription_status: 'active',
        subscription_active: true, permissions: ['chats', 'contacts', 'programs', 'surveys', 'devices', 'broadcasts', 'leads', 'events', 'tasks', 'tags'],
        kommo_enabled: false,
      },
      accounts: [{ account_id: 'account-responsive', account_name: 'Cuenta Responsive', account_slug: 'responsive', role: 'admin', is_default: true }],
    }
  }
  if (path === '/api/dashboard/summary') {
    return {
      success: true,
      dashboard: {
        generated_at: mockNow,
        timezone: 'America/Lima',
        period: { preset: '30d', from: '2026-06-18', to: '2026-07-17', previous_from: '2026-05-19', previous_to: '2026-06-17' },
        sections: { leads: true, chats: true, tasks: true, events: true, devices: true },
        leads: {
          open: 12,
          new: { current: 8, previous: 6, change_percent: 33.3 },
          won: { current: 3, previous: 2, change_percent: 50 },
          conversion: { current_percent: 25, previous_percent: 20, change_points: 5 },
          trend: [
            { date: '2026-06-18', new: 1, won: 0, lost: 0 },
            { date: '2026-07-02', new: 4, won: 1, lost: 1 },
            { date: '2026-07-17', new: 3, won: 2, lost: 0 },
          ],
          pipeline: { id: 'pipeline-1', name: 'Ventas', unassigned_count: 1, stages: [{ id: 'stage-1', name: 'Nuevo', color: '#10b981', count: 5 }] },
        },
        chats: { total: 7, unread_total: 2, awaiting_reply: 1, items: [{ id: 'chat-1', display_name: 'Contacto móvil', last_message: 'Mensaje de prueba responsiva', last_message_at: mockNow, last_inbound_at: mockNow, unread_count: 2 }] },
        tasks: { overdue: 1, due_today: 2, items: [{ id: 'task-1', title: 'Seguimiento desde móvil', due_at: mockNow, status: 'pending', type: 'follow_up' }] },
        events: { overdue_followups: 1, due_next_7_days: 2, items: [{ participant_id: 'participant-1', event_id: 'event-1', event_name: 'Evento QA', participant_name: 'Persona QA', next_action: 'Llamar', next_action_date: mockNow }] },
        devices: { total: 1, connected: 0, connecting: 0, disconnected: 1, issues: [{ id: 'device-1', name: 'Canal QA', phone: '51999999999', status: 'disconnected' }] },
      },
    }
  }
  if (path === '/api/programs/dashboard') {
    return { success: true, dashboard: { attendance_goal_percent: 80, transfer_goal_percent: 70, program_count: 1, active_program_count: 1, participant_count: 8, completed_count: 2, dropped_count: 1, transferred_count: 1, attendance_rate: 88, transfer_rate: 75, groups_below_goal: 0, critical_participants: 0, groups: [] } }
  }
  if (path === '/api/programs/folders') return { success: true, folders: [] }
  if (path === '/api/programs/courses/course-1') {
    if (method === 'DELETE') return { deleted: false, archived: true, course: { ...mockCoursePlan, status: 'archived' } }
    if (method === 'PUT') return { course: { ...mockCoursePlan, ...requestBody, topics: (requestBody?.topics || mockCoursePlan.topics).map((topic: any, index: number) => ({ ...mockCoursePlan.topics[index], ...topic, id: topic.id || `topic-saved-${index + 1}`, account_id: 'account-responsive', course_id: 'course-1', position: index, usage_count: mockCoursePlan.topics[index]?.usage_count || 0, created_at: mockNow, updated_at: mockNow })) } }
    return { course: mockCoursePlan }
  }
  if (path === '/api/programs/courses') {
    if (method === 'POST') return { course: { ...mockCoursePlan, ...requestBody, id: 'course-created', usage_count: 0, topics: (requestBody?.topics || []).map((topic: any, index: number) => ({ ...topic, id: `topic-created-${index + 1}`, account_id: 'account-responsive', course_id: 'course-created', position: index, usage_count: 0, created_at: mockNow, updated_at: mockNow })) } }
    return { courses: [mockCoursePlan], total: 1, page: 1, page_size: 10 }
  }
  if (path === '/api/programs/program-1/academic-config') {
    return mockAcademicConfig()
  }
  if (path === '/api/programs/program-1/courses' || path === '/api/programs/program-1/instructors') return mockAcademicConfig()
  if (path === '/api/survey-templates/survey-template-1/instance-name') {
    return { available: true, suggested_name: 'Satisfacción del programa · Programa sin sesiones' }
  }
  if (path === '/api/survey-templates') {
    return [{
      id: 'survey-template-1', account_id: 'account-responsive', name: 'Satisfacción del programa',
      description: 'Plantilla reutilizable', status: 'active', welcome_title: '', welcome_description: '',
      thank_you_title: '', thank_you_message: '', thank_you_redirect_url: '', branding: {}, revision: 3,
      created_at: mockNow, updated_at: mockNow, question_count: 4, instance_count: 2, response_count: 5,
    }]
  }
  if (path === '/api/programs/program-1/surveys') {
    if (method === 'POST') return {
      id: 'survey-instance-created', account_id: 'account-responsive', template_id: requestBody?.template_id,
      template_revision: 3, program_id: 'program-1', origin_type: 'program', origin_label: 'Programa sin sesiones',
      name: requestBody?.name || 'Satisfacción del programa · Programa sin sesiones', slug: 'satisfaccion-programa-qa',
      status: requestBody?.status || 'active', audience_mode: 'program_participants', legacy_instance: false,
      question_count: 4, recipient_count: 6, response_count: 0, created_at: mockNow, updated_at: mockNow,
    }
    return [{
      id: 'survey-instance-1', account_id: 'account-responsive', template_id: 'survey-template-1',
      template_revision: 2, program_id: 'program-1', origin_type: 'program', origin_label: 'Programa sin sesiones',
      name: 'Encuesta inicial', slug: 'encuesta-inicial-qa', status: 'active', audience_mode: 'program_participants',
      legacy_instance: false, question_count: 4, recipient_count: 6, response_count: 2,
      created_at: mockNow, updated_at: mockNow,
    }]
  }
  if (/^\/api\/programs\/program-1\/surveys\/[^/]+\/recipients$/.test(path)) {
    return {
      recipients: mockProgramParticipants.map((participant, index) => ({
        id: `survey-recipient-${index + 1}`, contact_id: participant.contact_id,
        program_participant_id: participant.id, contact_name: participant.contact_name,
        status: index === 0 ? 'completed' : 'pending', recipient_token: `recipient-token-${index + 1}`,
      })),
      total: mockProgramParticipants.length,
    }
  }
  if (path === '/api/programs/program-1/participants') return mockProgramParticipants
  if (/^\/api\/programs\/program-1\/participants\/program-participant-\d+\/enrollment$/.test(path) && method === 'PATCH') {
    return { success: true, enrolled_at: requestBody?.enrolled_at }
  }
  if (/^\/api\/programs\/program-1\/participants\/program-participant-\d+\/attendance-history$/.test(path)) {
    const participantNumber = Number(path.match(/program-participant-(\d+)/)?.[1] || '1')
    return {
      summary: {
        goal_percent: 80,
        eligible_sessions: participantNumber === 1 ? 4 : 0,
        marked_sessions: participantNumber === 1 ? 3 : 0,
        pending: participantNumber === 1 ? 1 : 0,
        present: participantNumber === 1 ? 1 : 0,
        absent: participantNumber === 1 ? 1 : 0,
        late: participantNumber === 1 ? 1 : 0,
        attendance_rate: participantNumber === 1 ? 66.67 : null,
        punctuality_rate: participantNumber === 1 ? 33.33 : null,
        health: participantNumber === 1 ? 'red' : 'no_data',
      },
      sessions: participantNumber === 1 ? [
        {
          session_id: 'session-history-4', ordinal: 4, title: 'Ética aplicada', date: '2026-07-17', start_time: '18:00', end_time: '19:30', session_type: 'regular', status: null,
          topics: [{ id: 'history-topic-4', kind: 'course', course_name: 'Ética', title: 'Ética aplicada', position: 0 }], observation_count: 0, observation_preview: null,
        },
        {
          session_id: 'session-history-3', ordinal: 3, title: 'Debate y ciudadanía', date: '2026-07-15', start_time: '18:00', end_time: '19:30', session_type: 'regular', status: 'late',
          topics: [{ id: 'history-topic-3', kind: 'course', course_name: 'Sociopolítica', title: 'Ciudadanía', position: 0 }], observation_count: 2,
          observation_preview: { id: 'attendance-history-observation-2', notes: 'Llegó quince minutos tarde por movilidad.', created_by_name: 'Responsive QA', created_at: mockNow, source_label: 'Asistencia' },
        },
        {
          session_id: 'session-history-2', ordinal: 2, title: 'Dharma y Karma', date: '2026-07-12', start_time: '18:00', end_time: '19:30', session_type: 'regular', status: 'absent',
          topics: [{ id: 'history-topic-2', kind: 'course', course_name: 'Ética', title: 'Dharma y Karma', position: 0 }], observation_count: 0, observation_preview: null,
        },
        {
          session_id: 'session-history-1', ordinal: 1, title: 'Ética y Moral', date: '2026-07-10', start_time: '18:00', end_time: '19:30', session_type: 'regular', status: 'present',
          topics: [{ id: 'history-topic-1', kind: 'course', course_name: 'Ética', title: 'Ética y Moral', position: 0 }], observation_count: 1,
          observation_preview: { id: 'attendance-history-observation-1', notes: 'Participó activamente en la sesión.', created_by_name: 'Responsive QA', created_at: mockNow, source_label: 'Asistencia' },
        },
      ] : [],
      historical_sessions: participantNumber === 2 ? [{
        session_id: 'session-history-before-enrollment', ordinal: 1, title: 'Sesión anterior a la incorporación', date: '2026-07-15', start_time: '18:00', end_time: '19:30', session_type: 'regular', status: 'present',
        topics: [{ id: 'history-topic-before', kind: 'free', title: 'Introducción', position: 0 }], observation_count: 0, observation_preview: null, outside_enrollment_period: true,
      }] : [],
      next_cursor: null,
    }
  }
  if (/^\/api\/programs\/program-1\/sessions\/session-history-\d+\/participants\/program-participant-\d+\/attendance-observations$/.test(path)) {
    if (method === 'POST') {
      return {
        success: true,
        observation: {
          id: 'attendance-history-observation-created',
          notes: requestBody?.notes || 'Nueva observación de asistencia',
          created_by_name: 'Responsive QA',
          created_at: mockNow,
          source_label: 'Asistencia',
        },
      }
    }
    return {
      success: true,
      observations: [
        { id: 'attendance-history-observation-2', notes: 'Llegó quince minutos tarde por movilidad.', created_by_name: 'Responsive QA', created_at: mockNow, source_label: 'Asistencia' },
        { id: 'attendance-history-observation-older', notes: 'Avisó previamente que tendría una demora.', created_by_name: 'Responsive QA', created_at: '2026-07-17T12:00:00.000Z', source_label: 'Asistencia' },
      ],
    }
  }
  if (path === '/api/programs/program-1/sessions') {
    if (method === 'POST') return { id: 'session-created', program_id: 'program-1', ...requestBody, created_at: mockNow, updated_at: mockNow }
    return null
  }
  if (path === '/api/programs/program-1/sessions/generate') return { success: true, sessions: [], count: 0, assigned_topic_count: 0, fallback_count: 0 }
  if (path === '/api/programs/program-1/health') {
    return { success: true, health: { program_id: 'program-1', as_of_date: '2026-07-17', attendance_goal_percent: 80, transfer_goal_percent: 70, participant_count: 6, active_count: 6, completed_count: 0, dropped_count: 0, transferred_count: 0, session_count: 0, recovery_session_count: 0, attendance_rate: 72, transfer_rate: 0, health: 'watch', reasons: ['asistencia bajo meta'], participants: mockProgramParticipants.map((participant, index) => ({ participant_id: participant.id, contact_id: participant.contact_id, name: participant.contact_name, phone: participant.contact_phone, avatar_url: null, status: participant.status, enrolled_at: `2026-07-${String(10 + index).padStart(2, '0')}`, health: index === 0 ? 'watch' : 'healthy', attendance_rate: 70 + index, present: 2, late: 0, absent: 1, excused: 0, recovery_sessions: 0, notes_count: index === 0 ? 1 : 0, reasons: index === 0 ? ['asistencia bajo meta'] : [] })) } }
  }
  if (path === '/api/programs/program-1/goals') return { success: true, goals: { attendance_goal_percent: 80, transfer_goal_percent: 70 } }
  if (path === '/api/programs/program-1') {
    return { id: 'program-1', account_id: 'account-responsive', name: 'Programa sin sesiones', description: '', status: 'active', color: '#10b981', created_by: 'user-responsive', created_at: mockNow, updated_at: mockNow, participant_count: 6, session_count: 0, type: 'course', health_view_columns: ['health', 'attendance', 'signals'], ...(method === 'PUT' ? requestBody : {}) }
  }
  if (path === '/api/programs') {
    return [{ id: 'program-1', account_id: 'account-responsive', name: 'Programa móvil QA', description: 'Programa visible en tarjetas responsivas', status: 'active', color: '#10b981', created_by: 'user-responsive', created_at: mockNow, updated_at: mockNow, participant_count: 8, session_count: 3, type: 'course' }]
  }
  if (path === '/api/events/pipelines') return { success: true, pipelines: [] }
  if (path === '/api/chats/chat-1') {
    return {
      success: true,
      chat: { id: 'chat-1', contact_id: currentContactId, jid: '51999999999@s.whatsapp.net', name: 'Contacto móvil', device_id: 'device-1', device_name: 'Canal QA', contact_phone: '51999999999', last_message: 'Mensaje de prueba responsiva', last_message_at: mockNow, unread_count: 2 },
      contact: { ...mockCanonicalContact, id: currentContactId, is_group: false },
      device: { id: 'device-1', name: 'Canal QA', phone: '51999999999', status: 'connected', provider: 'whatsapp_web', runtime_capabilities: mockWhatsAppRuntimeCapabilities },
      opportunities: [mockLeadSnapshot],
      lead: mockLeadSnapshot,
      active_opportunity_id: mockLeadSnapshot.id,
    }
  }
  if (path === '/api/chats/chat-1/messages') return { success: true, messages: [
    { id: 'message-in-1', account_id: 'account-responsive', device_id: 'device-1', chat_id: 'chat-1', message_id: 'wa-in-1', from_jid: '51999999999@s.whatsapp.net', from_name: 'Contacto móvil', body: 'Mensaje recibido para seleccionar', message_type: 'text', is_from_me: false, is_read: true, status: 'read', timestamp: new Date(Date.now() - 120_000).toISOString(), created_at: new Date(Date.now() - 120_000).toISOString() },
    { id: 'message-out-1', account_id: 'account-responsive', device_id: 'device-1', chat_id: 'chat-1', message_id: 'wa-out-1', from_jid: '51911111111@s.whatsapp.net', from_name: 'Me', body: 'Mensaje enviado para acciones', message_type: 'text', is_from_me: true, is_read: true, status: 'read', delivered_at: new Date(Date.now() - 45_000).toISOString(), read_at: new Date(Date.now() - 20_000).toISOString(), timestamp: new Date(Date.now() - 60_000).toISOString(), created_at: new Date(Date.now() - 60_000).toISOString() },
    { id: 'message-image-1', account_id: 'account-responsive', device_id: 'device-1', chat_id: 'chat-1', message_id: 'wa-image-1', from_jid: '51999999999@s.whatsapp.net', from_name: 'Contacto móvil', body: '', message_type: 'image', media_url: '/api/media/test-image', media_mimetype: 'image/png', is_from_me: false, is_read: true, status: 'read', timestamp: new Date(Date.now() - 30_000).toISOString(), created_at: new Date(Date.now() - 30_000).toISOString(), reactions: [{ id: 'reaction-contact-image', target_message_id: 'wa-image-1', sender_jid: '51999999999@s.whatsapp.net', sender_name: 'Contacto móvil', emoji: '🙏', is_from_me: false, timestamp: new Date(Date.now() - 20_000).toISOString(), provider: 'whatsapp_web' }] },
    { id: 'message-sticker-1', account_id: 'account-responsive', device_id: 'device-1', chat_id: 'chat-1', message_id: 'wa-sticker-1', from_jid: '51999999999@s.whatsapp.net', from_name: 'Contacto móvil', body: '', message_type: 'sticker', media_url: '/api/media/test-image', media_mimetype: 'image/webp', is_from_me: false, is_read: true, status: 'read', timestamp: new Date(Date.now() - 20_000).toISOString(), created_at: new Date(Date.now() - 20_000).toISOString() },
    { id: 'message-document-1', account_id: 'account-responsive', device_id: 'device-1', chat_id: 'chat-1', message_id: 'wa-document-1', from_jid: '51999999999@s.whatsapp.net', from_name: 'Contacto móvil', body: '', message_type: 'document', media_url: '/api/media/test-document.pdf', media_mimetype: 'application/pdf', media_filename: 'Contrato de seguimiento con nombre largo.pdf', media_size: mockPdf.length, is_from_me: false, is_read: true, status: 'read', timestamp: new Date(Date.now() - 15_000).toISOString(), created_at: new Date(Date.now() - 15_000).toISOString() },
    { id: 'message-document-retry', account_id: 'account-responsive', device_id: 'device-1', chat_id: 'chat-1', message_id: 'wa-document-retry', from_jid: '51999999999@s.whatsapp.net', from_name: 'Contacto móvil', body: '', message_type: 'document', media_url: '/api/media/test-document-retry.pdf', media_mimetype: 'application/pdf', media_filename: 'Documento para reintentar.pdf', media_size: mockPdf.length, is_from_me: false, is_read: true, status: 'read', timestamp: new Date(Date.now() - 12_000).toISOString(), created_at: new Date(Date.now() - 12_000).toISOString() },
    { id: 'message-emoji-1', account_id: 'account-responsive', device_id: 'device-1', chat_id: 'chat-1', message_id: 'wa-emoji-1', from_jid: '51999999999@s.whatsapp.net', from_name: 'Contacto móvil', body: '👨‍👩‍👧‍👦', message_type: 'text', is_from_me: false, is_read: true, status: 'read', timestamp: new Date(Date.now() - 10_000).toISOString(), created_at: new Date(Date.now() - 10_000).toISOString() },
  ] }
  if (path === '/api/chats/chat-1/read' && method === 'POST') {
    return {
      success: true, chat_id: 'chat-1', unread_count: 0, read_through: requestBody?.through_message_id || '',
      chat_state: { chat_id: 'chat-1', unread_count: 0, state_version: 2, needs_reply: true, waiting_since: mockNow },
    }
  }
  if (path.startsWith('/api/chats/resolve-whatsapp/')) {
    const phone = path.split('/').pop() || '5192300100'
    return { success: true, phone, jid: `${phone}@s.whatsapp.net`, chat: null, historical_phone: '', devices: [{ id: 'device-1', name: 'Canal QA', phone: '51999999999', status: 'connected', provider: 'whatsapp_web', runtime_capabilities: mockWhatsAppRuntimeCapabilities, historical_relation: 'new_chat' }], mode: 'open_direct' }
  }
  if (path === '/api/chats/new') {
    return { success: true, chat: { id: 'chat-1', contact_id: currentContactId, jid: '51999999999@s.whatsapp.net', name: 'Contacto móvil', device_id: 'device-1', device_name: 'Canal QA', contact_phone: '51999999999', last_message: 'Mensaje de prueba responsiva', last_message_at: mockNow, unread_count: 0 } }
  }
  if (path === '/api/leads/lead-1/interactions') {
    return { success: true, interactions: [{ id: 'lead-note-1', contact_id: 'contact-1', lead_id: 'lead-1', type: 'note', notes: 'Seguimiento exclusivo de la oportunidad', created_by_name: 'Asesora QA', created_at: mockNow }] }
  }
  if (path === '/api/interactions' && method === 'GET' && url.searchParams.get('participant_id') === 'event-participant-1') {
    return { success: true, interactions: [
      { id: 'event-call-1', contact_id: 'contact-1', event_id: 'event-1', participant_id: 'event-participant-1', type: 'call', notes: 'Llamada de confirmación del evento', created_by_name: 'Coordinadora QA', created_at: mockNow },
      { id: 'event-note-1', contact_id: 'contact-1', event_id: 'event-1', participant_id: 'event-participant-1', type: 'note', notes: 'Nota directa de la participación', created_by_name: 'Responsive QA', created_at: mockNow },
    ] }
  }
  if (path === '/api/interactions' && method === 'POST') {
    return { success: true, interaction: { id: 'interaction-created', ...requestBody, created_by_name: 'Responsive QA', created_at: mockNow } }
  }
  if (path === '/api/tasks') return { success: true, tasks: [], total: 0, next_cursor: '' }
  if (path === '/api/survey-templates') return { success: true, data: [] }
  if (path === '/api/chats') {
    return { success: true, total: 1, chats: [{ id: 'chat-1', jid: '51999999999@s.whatsapp.net', name: 'Contacto móvil', device_id: 'device-1', device_name: 'Canal QA', contact_phone: '51999999999', last_message: 'Mensaje de prueba responsiva', last_message_at: mockNow, unread_count: 2 }] }
  }
  if (path === '/api/devices') {
    return { success: true, devices: [{ id: 'device-1', name: 'Canal QA', phone: '51999999999', status: 'connected', provider: 'whatsapp_web', receive_messages: true, runtime_capabilities: mockWhatsAppRuntimeCapabilities }] }
  }
  if (path === '/api/contacts') {
    return { success: true, total: 1, contacts: [{ id: 'contact-1', jid: '51999999999@s.whatsapp.net', phone: '51999999999', name: 'Contacto móvil', custom_name: 'Contacto móvil', email: 'movil@example.test', tags: [], structured_tags: [], created_at: mockNow, updated_at: mockNow }] }
  }
  if (path === '/api/contact-profiles/contact-1/observations') {
    return {
      success: true,
      total: 1,
      observations: [{ id: 'contact-note-1', contact_id: 'contact-1', lead_id: null, type: 'note', direction: null, outcome: null, notes: 'Observación canónica visible', created_by_name: 'Responsive QA', created_at: mockNow }],
    }
  }
  if (path === '/api/tags/search') {
    const options = [{ id: 'tag-priority', name: 'Prioridad', color: '#f59e0b' }, { id: 'tag-community', name: 'Comunidad', color: '#10b981' }]
    const q = (url.searchParams.get('q') || '').toLocaleLowerCase('es')
    const ids = (url.searchParams.get('ids') || '').split(',')
    const tags = options.filter(tag => ids.includes(tag.id) || (q && tag.name.toLocaleLowerCase('es').includes(q)))
    return { success: true, tags, total: tags.length, can_create: false }
  }
  if (path === '/api/contact-profiles/contact-1/tags') {
    return { success: true, total: 1, tags: [{ id: 'tag-priority', name: 'Prioridad', color: '#f59e0b' }] }
  }
  if (path === '/api/contact-profiles/contact-1') {
    const patch = requestBody && typeof requestBody === 'object' ? requestBody as Record<string, any> : {}
    const contextType = url.searchParams.get('context_type') || 'contact'
    const contextId = url.searchParams.get('context_id') || 'contact-1'
    const selectedTags = Array.isArray(patch.tag_ids)
      ? patch.tag_ids.map((id: string) => id === 'tag-priority'
        ? { id, name: 'Prioridad', color: '#f59e0b' }
        : id === 'tag-created'
          ? { id, name: 'Etiqueta móvil QA', color: '#6366f1' }
          : { id, name: 'Comunidad', color: '#10b981' })
      : mockCanonicalContact.structured_tags
    return {
      success: true,
      contact: {
        ...mockCanonicalContact,
        ...patch,
        structured_tags: selectedTags,
        tags: selectedTags.map((tag: { name: string }) => tag.name),
        extra_phones: Array.isArray(patch.extra_phones)
          ? patch.extra_phones.map((phone: any, index: number) => ({ ...phone, id: phone.id || `phone-extra-${index + 2}`, contact_id: 'contact-1' }))
          : mockCanonicalContact.extra_phones,
        custom_field_values: Array.isArray(patch.custom_field_values)
          ? patch.custom_field_values.map((value: any, index: number) => ({
            ...value,
            id: `custom-value-${index + 1}`,
            contact_id: 'contact-1',
            field_name: value.field_id === 'custom-field-date' ? 'Renovación' : 'Nivel',
            field_slug: value.field_id === 'custom-field-date' ? 'renovacion' : 'nivel',
            field_type: value.field_id === 'custom-field-date' ? 'date' : 'select',
          }))
          : mockCanonicalContact.custom_field_values,
        updated_at: mockNow,
      },
      context: { type: contextType, id: contextId },
      capabilities: { can_view: true, can_edit: true, can_manage_avatar: true, can_manage_observations: true, can_create_tags: true },
      observation_count: 1,
      available_tags: [],
      custom_field_definitions: [{
        id: 'custom-field-1', name: 'Nivel', slug: 'nivel', field_type: 'select', is_required: false, position: 0,
        options: [{ label: 'Inicial', value: 'inicial' }, { label: 'Intermedio', value: 'intermedio' }, { label: 'Avanzado', value: 'avanzado' }],
      }, {
        id: 'custom-field-date', name: 'Renovación', slug: 'renovacion', field_type: 'date', is_required: false, position: 1,
      }],
    }
  }
  if (/^\/api\/contact-profiles\/program-contact-\d+\/observations$/.test(path)) {
    const contactId = path.split('/')[3]
    return { success: true, total: 1, observations: [{ id: 'observation-1', contact_id: contactId, lead_id: null, type: 'note', direction: null, outcome: null, notes: 'Observación móvil existente', created_by_name: 'Responsive QA', created_at: mockNow, program_id: 'program-1', program_participant_id: 'program-participant-1' }] }
  }
  if (/^\/api\/contact-profiles\/program-contact-\d+\/tags$/.test(path)) {
    return { success: true, total: 1, tags: [{ id: 'tag-priority', name: 'Prioridad', color: '#f59e0b' }] }
  }
  if (/^\/api\/contact-profiles\/program-contact-\d+$/.test(path)) {
    const contactNumber = Number(path.split('-').pop() || '1')
    const participant = mockProgramParticipants[contactNumber - 1] || mockProgramParticipants[0]
    return {
      success: true,
      contact: { id: participant.contact_id, account_id: 'account-responsive', jid: `${participant.contact_phone}@s.whatsapp.net`, phone: participant.contact_phone, name: participant.contact_name, custom_name: participant.contact_name, email: `participante${contactNumber}@example.test`, company: 'Clarin QA', distrito: 'Lima', ocupacion: 'Estudiante', notes: 'Nota general del contacto', tags: ['Comunidad'], structured_tags: [{ id: 'tag-program-1', name: 'Comunidad', color: '#6366f1' }], avatar_url: null, created_at: mockNow, updated_at: mockNow, custom_field_values: [], extra_phones: [] },
      capabilities: { can_view: true, can_edit: true, can_manage_avatar: true, can_manage_observations: true, can_create_tags: true },
      observation_count: 1,
    }
  }
  if (/^\/api\/contacts\/program-contact-\d+\/interactions$/.test(path)) {
    return { success: true, interactions: [{ id: 'observation-1', contact_id: path.split('/')[3], lead_id: null, type: 'note', direction: null, outcome: null, notes: 'Observación móvil existente', created_by_name: 'Responsive QA', created_at: mockNow, program_id: 'program-1', program_participant_id: 'program-participant-1' }] }
  }
  if (/^\/api\/contacts\/program-contact-\d+$/.test(path)) {
    const contactNumber = Number(path.split('-').pop() || '1')
    const participant = mockProgramParticipants[contactNumber - 1] || mockProgramParticipants[0]
    return { success: true, contact: { id: participant.contact_id, account_id: 'account-responsive', jid: `${participant.contact_phone}@s.whatsapp.net`, phone: participant.contact_phone, name: participant.contact_name, custom_name: participant.contact_name, email: `participante${contactNumber}@example.test`, company: 'Clarin QA', distrito: 'Lima', ocupacion: 'Estudiante', notes: 'Nota general del contacto', tags: ['Comunidad'], structured_tags: [{ id: 'tag-program-1', name: 'Comunidad', color: '#6366f1' }], avatar_url: null, created_at: mockNow, updated_at: mockNow } }
  }
  if (path === '/api/campaigns/campaign-1/recipients') {
    return { success: true, recipients: [{ id: 'recipient-tags-1', campaign_id: 'campaign-1', lead_id: 'lead-1', contact_id: 'contact-1', jid: '51999999999@s.whatsapp.net', name: 'Destinatario QA', phone: '51999999999', status: 'pending', metadata: {}, created_at: mockNow }] }
  }
  if (path === '/api/campaigns') {
    return { success: true, campaigns: [{ id: 'campaign-1', account_id: 'account-responsive', device_id: 'device-1', name: 'Difusión móvil QA', message_template: 'Mensaje responsivo', media_url: null, media_type: null, status: 'draft', scheduled_at: null, started_at: null, completed_at: null, total_recipients: 1, sent_count: 0, failed_count: 0, settings: {}, created_at: mockNow, updated_at: mockNow, device_name: 'Canal QA' }] }
  }
  if (path === '/api/events/folders') return { success: true, folders: [] }
  if (path === '/api/events/event-1/participants/event-participant-1') {
    return { success: true, participant: mockEventParticipant }
  }
  if (path === '/api/events/event-1/participants/event-participant-1/stage' && method === 'PATCH') {
    return { success: true, operation_id: requestBody?.operation_id, participant: { ...mockEventParticipant, stage_id: requestBody?.stage_id, stage_name: requestBody?.stage_id === 'event-stage-confirmed' ? 'Confirmados' : 'Invitados', stage_color: requestBody?.stage_id === 'event-stage-confirmed' ? '#10b981' : '#3b82f6' } }
  }
  if (path === '/api/events/event-1/participants/paginated') {
    return {
      success: true,
      stages: [
        { id: 'event-stage-invited', pipeline_id: 'event-pipeline-1', name: 'Invitados', color: '#3b82f6', position: 0, total_count: 1, participants: [mockEventParticipant], has_more: false },
        { id: 'event-stage-confirmed', pipeline_id: 'event-pipeline-1', name: 'Confirmados', color: '#10b981', position: 1, total_count: 0, participants: [], has_more: false },
      ],
      unassigned: { total_count: 0, participants: [], has_more: false },
      all_tags: [],
    }
  }
  if (path === '/api/events/contact/contact-1/memberships') {
    return { success: true, has_more: false, memberships: [{
      event_id: 'event-1', name: 'Evento móvil QA', status: 'active', participant_id: 'event-participant-1',
      stage_id: 'event-stage-invited', stages: [
        { id: 'event-stage-invited', name: 'Invitados', color: '#3b82f6' },
        { id: 'event-stage-confirmed', name: 'Confirmados', color: '#10b981' },
      ],
    }] }
  }
  if (path === '/api/events/event-1/stages/layout') return { success: true, pipeline_id: 'event-pipeline-1', revision: 1, stages: [
    { id: 'event-stage-invited', name: 'Invitados', color: '#3b82f6', position: 0, participant_count: 1 },
    { id: 'event-stage-confirmed', name: 'Confirmados', color: '#10b981', position: 1, participant_count: 0 },
  ] }
  if (path === '/api/events/event-1/tags') return { success: true, tags: [], formula_mode: 'OR', tag_formula_type: 'simple' }
  if (path === '/api/events/event-1/participants') {
    return { success: true, participants: [mockEventParticipant], total: 1 }
  }
  if (path === '/api/events/event-1/participants/observations/batch') {
    return { success: true, observations: { 'event-participant-1': [] } }
  }
  if (path === '/api/events/event-1') {
    return {
      success: true,
      event: {
        id: 'event-1', name: 'Evento móvil QA', description: 'Contexto propio del evento',
        event_date: mockNow, location: 'Lima', status: 'active', color: '#10b981', pipeline_id: 'event-pipeline-1',
        total_participants: 1, participant_counts: { confirmed: 1 },
      },
    }
  }
  if (path === '/api/events') {
    return {
      success: true,
      events: [{
        id: 'event-1',
        name: 'Evento móvil QA',
        description: 'Evento visible después del estado de carga',
        event_date: mockNow,
        location: 'Lima',
        status: 'active',
        color: '#10b981',
        folder_id: null,
        created_at: mockNow,
        total_participants: 3,
        participant_counts: { confirmed: 2, invited: 1 },
        stage_counts: {},
        tags: [],
      }],
      total: 1,
      has_more: false,
    }
  }
  if (path === '/api/leads/counts') return { success: true, open: 1, won: 0, lost: 0, archived: 0, blocked: 0, trash: 0 }
  if (path === '/api/leads/paginated') {
    return {
      success: true,
      stages: [
        { id: 'stage-1', pipeline_id: 'pipeline-1', name: 'Interesado', color: '#10b981', position: 0, total_count: 1, leads: [mockLeadSnapshot], has_more: false },
        { id: 'stage-2', pipeline_id: 'pipeline-1', name: 'Contactado', color: '#3b82f6', position: 1, total_count: 0, leads: [], has_more: false },
      ],
      unassigned: { total_count: 0, leads: [], has_more: false },
      all_tags: [],
      hidden_by_status: 0,
    }
  }
  if (path === '/api/leads/list-paginated') return { success: true, leads: [mockLeadSnapshot], total: 1, has_more: false }
  if (path === '/api/leads/observations/batch') return { success: true, observations: { 'lead-1': [] } }
  if (path === '/api/leads/lead-1') return { success: true, lead: mockLeadSnapshot }
  if (path.startsWith('/api/leads/')) return { success: true, leads: [], total: 0, counts: {} }
  if (path === '/api/leads') return method === 'POST' ? { success: true, lead: mockLeadSnapshot } : { success: true, leads: [mockLeadSnapshot], total: 1, counts: {} }
  if (path === '/api/pipelines') {
    return {
      success: true,
      pipelines: [{
        id: 'pipeline-1', account_id: 'account-responsive', name: 'Ventas QA', is_default: true,
        stages: [
          { id: 'stage-1', pipeline_id: 'pipeline-1', name: 'Interesado', color: '#10b981', position: 0, stage_type: 'active', lead_count: 1 },
          { id: 'stage-2', pipeline_id: 'pipeline-1', name: 'Contactado', color: '#3b82f6', position: 1, stage_type: 'active', lead_count: 0 },
        ],
      }],
    }
  }
  if (path === '/api/tags') return method === 'POST'
    ? { success: true, tag: { id: 'tag-created', name: requestBody?.name || 'Nueva etiqueta', color: requestBody?.color || '#6366f1' } }
    : { success: true, tags: [] }
  if (path === '/api/custom-fields') return { success: true, definitions: [] }
  if (path === '/api/google/status') return { success: true, connected: false }
  if (path === '/api/eros/status') return { success: true, available: false }
  if (path === '/api/public/security-config') return { success: true, login_enabled: true, login_turnstile_required: false, turnstile_site_key: '' }
  if (path.startsWith('/api/programs')) {
    throw new Error(`Mock faltante para Programas: ${method} ${path}`)
  }
  return { success: true }
}

type MockWebSocketControl = {
  clientMessages: string[]
  send: (payload: unknown) => void
}

async function installMockSession(page: Page): Promise<MockWebSocketControl> {
  let activeSocket: WebSocketRoute | null = null
  let currentContactId = 'contact-1'
  const clientMessages: string[] = []
  await page.routeWebSocket('**/ws**', socket => {
    activeSocket = socket
    socket.onMessage(message => clientMessages.push(message.toString()))
  })
  await page.route('**/api/**', async route => {
    const requestPath = new URL(route.request().url()).pathname
    if (requestPath === '/api/media/test-image') {
      await route.fulfill({
        status: 200,
        contentType: 'image/png',
        body: Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAEAAAAAwCAIAAAAuKetIAAAAC0lEQVR4nO3PQQ0AIBDAsAP/nuGNAvZoFSzZOjNnyNiBNwNvBt4MvBl4M/Bm4M3Am4E3A28G3gy8GXgz8GbgzcCbgTcDbwbeDLwZeDPwZuDNwJuBNwNvBt4MvBl4M/Bm4M3Am4E3A28G3gy8GXgz8GbgzcCbgTcDbwbeDLwZeDPwZuDNwJuBNwNvBt4MvBl4M/Bm4M3Am4E3A28G3gy8GXgz8GbgzcCbgTcDbwbeDLwZeDPwZuDNwJuBNwNvBt4MvBl4M/Bm4M3Am4E3A28G3gy8GXgz8GbgzcCbgTcDbwbeDLwZeDPwZuDNwJuBNwNvBt4MvBl4M/Bm4M3Am4E3A28G3gy8GXgz8GbgzcCbgTcDbwbeDLwZeDPwZuDNwJuBNwNvBt4MvBl4M/Bm4M3Am4E3A28G3gy8GXgz8GbgzcCbgTcDbwbeDLwZeDPwZuDNwJuBNwNvBt4MvBl4M/Bm4G3gB4x8BfU3pFQAAAABJRU5ErkJggg==', 'base64'),
      })
      return
    }
    if (requestPath === '/api/media/test-document.pdf' || requestPath === '/api/media/test-document-retry.pdf') {
      // Keep the resource offline until the test restores connectivity.
      if (requestPath.endsWith('test-document-retry.pdf')) {
        await route.fulfill({ status: 503, contentType: 'application/json', body: JSON.stringify({ error: 'Fallo de red simulado' }) })
        return
      }
      await route.fulfill({ status: 200, contentType: 'application/pdf', body: mockPdf })
      return
    }
    let requestBody: unknown
    try { requestBody = route.request().postDataJSON() } catch { requestBody = undefined }
    try {
      if (requestPath === '/api/chats/new' && requestBody && typeof requestBody === 'object'
        && 'contact_id' in requestBody && typeof requestBody.contact_id === 'string') {
        currentContactId = requestBody.contact_id
      }
      const payload = mockApiPayload(new URL(route.request().url()), route.request().method(), requestBody, currentContactId)
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(payload) })
    } catch (error) {
      await route.fulfill({
        status: 500,
        contentType: 'application/json',
        body: JSON.stringify({ error: error instanceof Error ? error.message : 'Mock faltante para Programas' }),
      })
    }
  })
  await page.context().addCookies([{ name: 'auth-token', value: 'responsive-ui-session', url: baseURL, httpOnly: true, sameSite: 'Lax' }])
  await page.addInitScript(() => {
    localStorage.setItem('token', 'responsive-ui-session')
    localStorage.setItem('clarin:last_activity_at', String(Date.now()))
    localStorage.setItem('clarin:pwa-install-dismissed-until', String(Date.now() + 24 * 60 * 60 * 1000))
  })
  return {
    clientMessages,
    send(payload: unknown) {
      if (!activeSocket) throw new Error('El WebSocket simulado todavía no está conectado')
      activeSocket.send(JSON.stringify(payload))
    },
  }
}

async function emulateInstalledMobileApp(page: Page) {
  await page.addInitScript(() => {
    const nativeMatchMedia = window.matchMedia.bind(window)
    window.matchMedia = (query: string) => {
      if (query !== '(display-mode: standalone)') return nativeMatchMedia(query)
      return {
        matches: true,
        media: query,
        onchange: null,
        addListener: () => undefined,
        removeListener: () => undefined,
        addEventListener: () => undefined,
        removeEventListener: () => undefined,
        dispatchEvent: () => true,
      } as MediaQueryList
    }
    Object.defineProperty(navigator, 'userAgent', { configurable: true, value: 'Mozilla/5.0 (Linux; Android 14; Mobile) AppleWebKit/537.36 Chrome/130 Safari/537.36' })
    Object.defineProperty(navigator, 'platform', { configurable: true, value: 'Linux armv8l' })
    Object.defineProperty(navigator, 'maxTouchPoints', { configurable: true, value: 5 })
  })
}

async function installProgramIdentityMock(page: Page) {
  let canonical: any = { id: 'program-1', account_id: 'account-responsive', name: 'Programa sin sesiones', description: '', status: 'active', color: '#10b981', created_by: 'user-responsive', created_at: mockNow, updated_at: mockNow, participant_count: 6, session_count: 0, type: 'course', health_view_columns: ['health', 'attendance', 'signals'], avatar_url: null, avatar_revision: 0 }
  let version = 0
  let failPhoto = 0
  let photoBytes: Buffer | null = null
  const avatarWrites: Array<{ method: string; revision: number; bytes?: Buffer }> = []
  const pendingUploads: Array<{ revision: number; bytes: number[]; type: string }> = []
  await page.exposeBinding('__captureProgramAvatarUpload', (_source, upload: { revision: number; bytes: number[]; type: string }) => { pendingUploads.push(upload) })
  await page.addInitScript(() => {
    const originalFetch = window.fetch
    window.fetch = async (input, init) => {
      const url = new URL(typeof input === 'string' ? input : input instanceof URL ? input.href : input.url, window.location.href)
      if (url.pathname === '/api/programs/program-1/avatar' && init?.method?.toUpperCase() === 'POST' && init.body instanceof FormData) {
        const file = init.body.get('file')
        if (file instanceof Blob) {
          // WebKit's request inspection may omit binary multipart file data.
          // Inspect the actual File submitted, then execute the original fetch unchanged.
          await (window as unknown as { __captureProgramAvatarUpload: (upload: { revision: number; bytes: number[]; type: string }) => Promise<void> }).__captureProgramAvatarUpload({
            revision: Number(init.body.get('expected_revision')), bytes: Array.from(new Uint8Array(await file.arrayBuffer())), type: file.type,
          })
        }
      }
      return originalFetch(input, init)
    }
  })
  const programWrites: any[] = []
  const nextVersion = () => new Date(Date.parse(mockNow) + ++version * 1000).toISOString()
  await page.route('**/api/programs/program-1', async route => {
    if (route.request().method() === 'PUT') {
      const body = route.request().postDataJSON(); programWrites.push(body)
      const previousStatus = canonical.status
      canonical = { ...canonical, ...body, updated_at: nextVersion() }
      if (body.status === 'archived' && previousStatus !== 'archived') canonical.archived_from_status = previousStatus
      else if (previousStatus === 'archived') canonical.archived_from_status = null
    }
    await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(canonical) })
  })
  await page.route('**/api/programs/program-1/avatar/content*', route => route.fulfill({ status: photoBytes ? 200 : 404, contentType: photoBytes ? 'image/jpeg' : 'application/json', body: photoBytes || JSON.stringify({ error: 'Sin foto' }) }))
  await page.route('**/api/programs/program-1/avatar', async route => {
    const request = route.request()
    if (request.method() === 'DELETE') {
      avatarWrites.push({ method: 'DELETE', revision: request.postDataJSON().expected_revision })
      canonical = { ...canonical, avatar_url: null, avatar_revision: canonical.avatar_revision + 1, updated_at: nextVersion() }
      photoBytes = null
    } else {
      expect(request.headers()['content-type']).toMatch(/^multipart\/form-data; boundary=/)
      const upload = pendingUploads.shift()!
      expect(upload).toBeDefined()
      expect(upload.type).toBe('image/jpeg')
      const revision = upload.revision
      const bytes = Buffer.from(upload.bytes)
      avatarWrites.push({ method: 'POST', revision, bytes })
      if (failPhoto) {
        const status = failPhoto; failPhoto = 0
        if (status === 409) canonical = { ...canonical, description: 'Descripción actualizada en otra ventana', avatar_revision: canonical.avatar_revision + 1, updated_at: nextVersion() }
        await route.fulfill({ status, contentType: 'application/json', body: JSON.stringify({ code: status === 409 ? 'PROGRAM_AVATAR_CONFLICT' : 'UPLOAD_UNAVAILABLE', error: status === 409 ? 'La foto cambió' : 'No se pudo guardar la foto. Reintenta.', program: canonical }) })
        return
      }
      photoBytes = bytes
      canonical = { ...canonical, avatar_revision: canonical.avatar_revision + 1, avatar_url: `/api/programs/program-1/avatar/content?v=${canonical.avatar_revision + 1}`, updated_at: nextVersion() }
    }
    await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(canonical) })
  })
  return { avatarWrites, programWrites, failNextPhoto(status: number) { failPhoto = status }, current: () => canonical }
}

async function programPhotoFixture(page: Page) {
  const dataURL = await page.evaluate(() => {
    const canvas = document.createElement('canvas'); canvas.width = 1200; canvas.height = 800
    const context = canvas.getContext('2d')!
    context.fillStyle = '#10b981'; context.fillRect(0, 0, 1200, 800)
    context.fillStyle = '#0f172a'; context.fillRect(100, 100, 400, 400)
    context.fillStyle = '#fbbf24'; context.fillRect(700, 100, 400, 600)
    return canvas.toDataURL('image/png')
  })
  return { name: 'programa-qa.png', mimeType: 'image/png', buffer: Buffer.from(dataURL.split(',')[1], 'base64') }
}

type GoogleStatusMockMode = 'connected' | 'disconnected' | 'forbidden' | 'error'

async function installGoogleContactSyncMock(page: Page) {
  let statusMode: GoogleStatusMockMode = 'connected'
  let nextMutationFailure: { status: number; error: string } | null = null
  const queuedStatuses: Array<{ mode: GoogleStatusMockMode; delayMs: number }> = []
  const mutations: Array<{ method: string; contactId: string }> = []

  await page.route('**/api/google/status', async route => {
    const queued = queuedStatuses.shift()
    const mode = queued?.mode || statusMode
    if (queued?.delayMs) await new Promise(resolve => setTimeout(resolve, queued.delayMs))
    if (mode === 'forbidden') {
      await route.fulfill({ status: 403, contentType: 'application/json', body: JSON.stringify({ success: false, error: 'Sin permiso de integraciones' }) }).catch(() => undefined)
      return
    }
    if (mode === 'error') {
      await route.fulfill({ status: 503, contentType: 'application/json', body: JSON.stringify({ success: false, error: 'Google Contacts no está disponible temporalmente' }) }).catch(() => undefined)
      return
    }
    await route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({ success: true, connected: mode === 'connected', configured: true, token_valid: true }),
    }).catch(() => undefined)
  })

  await page.route(/\/api\/google\/contacts\/[^/]+\/sync$/, async route => {
    const request = route.request()
    const match = new URL(request.url()).pathname.match(/^\/api\/google\/contacts\/([^/]+)\/sync$/)
    mutations.push({ method: request.method(), contactId: match?.[1] || '' })
    if (nextMutationFailure) {
      const failure = nextMutationFailure
      nextMutationFailure = null
      await route.fulfill({ status: failure.status, contentType: 'application/json', body: JSON.stringify({ success: false, error: failure.error }) })
      return
    }
    await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ success: true }) })
  })

  return {
    mutations,
    setStatusMode(mode: GoogleStatusMockMode) { statusMode = mode },
    queueStatus(mode: GoogleStatusMockMode, delayMs = 0) { queuedStatuses.push({ mode, delayMs }) },
    failNextMutation(status: number, error: string) { nextMutationFailure = { status, error } },
  }
}

async function authenticate(page: Page): Promise<MockWebSocketControl | null> {
  if (useMockSession) {
    const webSocket = await installMockSession(page)
    const sessionRequest = page.waitForResponse(response => new URL(response.url()).pathname === '/api/me' && response.ok())
    await page.goto(`${baseURL}/dashboard`, { waitUntil: 'domcontentloaded' })
    await page.waitForURL(/\/dashboard/, { timeout: 20_000 })
    // Wait until DashboardLayout finishes /api/me. Navigating away while that
    // request is still pending can make its unmount/abort path race with the
    // next page.goto and spuriously redirect the test to /login.
    await sessionRequest
    await page.locator('main').waitFor({ state: 'visible', timeout: 20_000 })
    await page.getByText('Cuenta Responsive', { exact: true }).or(page.getByTestId('mobile-app-header')).first().waitFor({ state: 'visible', timeout: 20_000 })
    return webSocket
  }
  await page.goto(`${baseURL}/login`, { waitUntil: 'domcontentloaded' })
  await page.locator('input[name="username"], input[type="text"]').first().fill(username || '')
  await page.locator('input[type="password"]').first().fill(password || '')
  await page.locator('button[type="submit"]').click()
  await page.waitForURL(/\/dashboard/, { timeout: 20_000 })

  if (accountName) {
    const account = page.getByText(accountName, { exact: true }).first()
    if (await account.isVisible({ timeout: 2_000 }).catch(() => false)) {
      await account.click()
      await page.waitForURL(/\/dashboard/, { timeout: 10_000 })
    }
  }
  return null
}

async function expectRouteToFit(page: Page, route: string) {
  await page.goto(`${baseURL}${route}`, { waitUntil: 'domcontentloaded' })
  await expect(page).toHaveURL(new RegExp(route.split('?')[0].replaceAll('/', '\\/')))
  await expect(page.locator('body')).toBeVisible()

  await expect.poll(async () => page.evaluate(() => {
    const root = document.documentElement
    return root.scrollWidth - root.clientWidth
  }), {
    message: `${route} no debe desbordar horizontalmente el documento`,
    timeout: 10_000,
  }).toBeLessThanOrEqual(1)

  const appViewport = await page.evaluate(() => {
    const styles = getComputedStyle(document.documentElement)
    return {
      height: Number.parseFloat(styles.getPropertyValue('--app-height')),
      width: Number.parseFloat(styles.getPropertyValue('--app-width')),
      visualHeight: window.visualViewport?.height || window.innerHeight,
      visualWidth: window.visualViewport?.width || window.innerWidth,
    }
  })
  expect(appViewport.height).toBeGreaterThan(0)
  expect(appViewport.width).toBeGreaterThan(0)
  expect(appViewport.height).toBeLessThanOrEqual(appViewport.visualHeight + 1)
  expect(appViewport.width).toBeLessThanOrEqual(appViewport.visualWidth + 1)
}

async function expectInsideVisualViewport(page: Page, locator: Locator) {
  await expect(locator).toBeVisible()
  const box = await locator.boundingBox()
  expect(box).not.toBeNull()
  const viewport = await page.evaluate(() => ({
    left: window.visualViewport?.offsetLeft || 0,
    top: window.visualViewport?.offsetTop || 0,
    width: window.visualViewport?.width || window.innerWidth,
    height: window.visualViewport?.height || window.innerHeight,
  }))
  expect(box!.x).toBeGreaterThanOrEqual(viewport.left - 1)
  expect(box!.y).toBeGreaterThanOrEqual(viewport.top - 1)
  expect(box!.x + box!.width).toBeLessThanOrEqual(viewport.left + viewport.width + 1)
  expect(box!.y + box!.height).toBeLessThanOrEqual(viewport.top + viewport.height + 1)
  return box!
}

function waitForCanonicalProfileRequest(page: Page, contextType: string, contextId: string) {
  return page.waitForRequest(request => {
    const url = new URL(request.url())
    return url.pathname === '/api/contact-profiles/contact-1'
      && request.method() === 'GET'
      && url.searchParams.get('context_type') === contextType
      && url.searchParams.get('context_id') === contextId
  })
}

async function expectCanonicalContactDetails(page: Page) {
  await expect(page.getByText('Contacto móvil', { exact: true }).last()).toBeVisible()
  const expandContact = page.getByRole('button', { name: 'Ver todos los datos' }).last()
  if (await expandContact.isVisible().catch(() => false)) await expandContact.click()
  await expect(page.getByText('movil@example.test', { exact: true }).last()).toBeVisible()
  await expect(page.getByText('Iquitos', { exact: true }).last()).toBeVisible()
  await expect(page.getByText('Ficha canónica compartida', { exact: true }).last()).toBeVisible()
  await expect(page.getByText('Observación canónica visible', { exact: true }).last()).toBeVisible()
  await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(1)
}

async function openGoogleContactsIntegration(page: Page) {
  await expect(page.getByRole('button', { name: /^Integraciones\b/ })).toHaveCount(0)
}

async function setMockKeyboardInset(page: Page, inset: number) {
  await page.evaluate((nextInset) => {
    const viewport = window.visualViewport
    if (!viewport) throw new Error('visualViewport no está disponible para simular el teclado')
    Object.defineProperty(viewport, 'height', {
      configurable: true,
      value: Math.max(160, window.innerHeight - nextInset),
    })
    viewport.dispatchEvent(new Event('resize'))
  }, inset)
}

async function selectAllEditableText(locator: Locator, text: string) {
  await locator.fill(text)
  await expect(locator).toHaveText(text)
  await locator.evaluate(async element => {
    await new Promise<void>(resolve => requestAnimationFrame(() => requestAnimationFrame(() => resolve())))
    const selection = window.getSelection()
    if (!selection) throw new Error('No se pudo crear una selección de texto')
    const range = document.createRange()
    range.selectNodeContents(element)
    selection.removeAllRanges()
    selection.addRange(range)
    document.dispatchEvent(new Event('selectionchange'))
  })
}

async function expectToolbarOutsideEditor(page: Page, toolbar: Locator, editor: Locator) {
  type Box = { x: number; y: number; width: number; height: number }
  let toolbarBox: Box | null = null
  let editorBox: Box | null = null
  await expect.poll(async () => {
    [toolbarBox, editorBox] = await Promise.all([
      toolbar.boundingBox({ timeout: 500 }).catch(() => null),
      editor.boundingBox({ timeout: 500 }).catch(() => null),
    ])
    return Boolean(toolbarBox && editorBox)
  }, { timeout: 10_000 }).toBe(true)
  const viewport = await page.evaluate(() => ({
    left: window.visualViewport?.offsetLeft || 0,
    top: window.visualViewport?.offsetTop || 0,
    width: window.visualViewport?.width || window.innerWidth,
    height: window.visualViewport?.height || window.innerHeight,
  }))
  expect(toolbarBox!.x).toBeGreaterThanOrEqual(viewport.left - 1)
  expect(toolbarBox!.y).toBeGreaterThanOrEqual(viewport.top - 1)
  expect(toolbarBox!.x + toolbarBox!.width).toBeLessThanOrEqual(viewport.left + viewport.width + 1)
  expect(toolbarBox!.y + toolbarBox!.height).toBeLessThanOrEqual(viewport.top + viewport.height + 1)
  const horizontalOverlap = toolbarBox!.x < editorBox!.x + editorBox!.width
    && toolbarBox!.x + toolbarBox!.width > editorBox!.x
  const verticalOverlap = toolbarBox!.y < editorBox!.y + editorBox!.height
    && toolbarBox!.y + toolbarBox!.height > editorBox!.y
  expect(horizontalOverlap && verticalOverlap).toBe(false)
  expect(toolbarBox!.y + toolbarBox!.height).toBeLessThanOrEqual(editorBox!.y - 4)
}

type WhatsAppParitySurface = {
  name: string
  route: string
  contactId?: string
  openEntry: (page: Page) => Promise<void>
}

const whatsappParitySurfaces: WhatsAppParitySurface[] = [
  {
    name: 'Chats',
    route: '/dashboard/chats',
    openEntry: async page => {
      await page.getByRole('button', { name: 'Conversación con Contacto móvil' }).click()
    },
  },
  {
    name: 'Contactos',
    route: '/dashboard/contacts',
    contactId: 'contact-1',
    openEntry: async page => {
      await page.getByText('Contacto móvil', { exact: true }).first().click()
      await page.getByRole('button', { name: 'Enviar mensaje a Contacto móvil' }).click()
    },
  },
  {
    name: 'Programas > participantes',
    route: '/dashboard/programs/program-1',
    contactId: 'program-contact-1',
    openEntry: async page => {
      await page.getByRole('button', { name: /Álexis Tarillo Mejio.*5192300100.*Activo/ }).click()
      await page.getByRole('button', { name: 'Enviar mensaje a Álexis Tarillo Mejio' }).click()
    },
  },
  {
    name: 'Leads',
    route: '/dashboard/leads',
    contactId: 'contact-1',
    openEntry: async page => {
      await page.getByText('Snapshot de lead desactualizado', { exact: true }).first().click()
      await page.getByRole('button', { name: 'Enviar mensaje a Contacto móvil' }).click()
    },
  },
  {
    name: 'Eventos > participantes',
    route: '/dashboard/events/event-1',
    contactId: 'contact-1',
    openEntry: async page => {
      await page.getByText('Snapshot de evento desactualizado', { exact: true }).first().click()
      await page.getByRole('button', { name: 'Enviar mensaje a Contacto móvil' }).click()
    },
  },
]

async function openWhatsAppParitySurface(page: Page, surface: WhatsAppParitySurface) {
  await page.goto(`${baseURL}${surface.route}`, { waitUntil: 'domcontentloaded' })
  if (!surface.contactId) {
    await surface.openEntry(page)
  } else {
    const resolveRequest = page.waitForRequest(request => request.method() === 'GET' && new URL(request.url()).pathname.startsWith('/api/chats/resolve-whatsapp/'))
    const createRequest = page.waitForRequest(request => request.method() === 'POST' && new URL(request.url()).pathname === '/api/chats/new')
    await surface.openEntry(page)
    const resolved = await resolveRequest
    expect(new URL(resolved.url()).searchParams.get('contact_id')).toBe(surface.contactId)
    expect((await createRequest).postDataJSON()).toMatchObject({ contact_id: surface.contactId, device_id: 'device-1' })
  }
  await expect(page.getByRole('textbox', { name: 'Escribe un mensaje…' })).toBeVisible({ timeout: 30_000 })
}

async function insertComposerEmoji(page: Page) {
  const composer = page.getByRole('textbox', { name: 'Escribe un mensaje…' })
  const trigger = page.getByRole('button', { name: 'Abrir selector de emojis' })
  await trigger.click()
  const picker = page.getByRole('dialog', { name: 'Selector de emojis' })
  await expectInsideVisualViewport(page, picker)
  const emoji = picker.locator('button[data-unified="1f600"]').first()
  await expect(emoji).toBeVisible({ timeout: 15_000 })
  await emoji.focus()
  await page.keyboard.press('Enter')
  await expect(composer).toHaveText('😀')
  await trigger.click()
  await expect(picker).toBeHidden()
  await expect(trigger).toBeFocused()
  return '😀'
}

type MockReactionRequest = {
  chat_id: string
  target_message_id: string
  emoji: string
  operation_id: string
}

type MockReactionOutcome = {
  ok: boolean
  error?: string
  gate?: Promise<void>
}

async function installReactionMutationMock(page: Page) {
  const requests: MockReactionRequest[] = []
  const outcomes: MockReactionOutcome[] = []

  await page.route('**/api/messages/react', async route => {
    const body = route.request().postDataJSON() as MockReactionRequest
    requests.push(body)
    const outcome = outcomes.shift() || { ok: true }
    if (outcome.gate) await outcome.gate
    if (!outcome.ok) {
      await route.fulfill({
        status: 502,
        contentType: 'application/json',
        body: JSON.stringify({ success: false, error: outcome.error || 'Fallo controlado al reaccionar' }),
      })
      return
    }
    const timestamp = new Date(Date.now() + requests.length).toISOString()
    await route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({
        success: true,
        state: 'applied',
        removed: body.emoji === '',
        reaction: body.emoji === '' ? null : {
          id: `reaction-self-${requests.length}`,
          target_message_id: body.target_message_id,
          sender_jid: '__clarin_self__',
          sender_name: 'Tú',
          emoji: body.emoji,
          is_from_me: true,
          timestamp,
          operation_id: body.operation_id,
          provider: 'whatsapp_web',
        },
        timestamp,
        operation_id: body.operation_id,
        provider: 'whatsapp_web',
      }),
    })
  })

  const defer = (ok: boolean, error?: string) => {
    let release!: () => void
    const gate = new Promise<void>(resolve => { release = resolve })
    outcomes.push({ ok, error, gate })
    return release
  }

  return {
    requests,
    deferSuccess: () => defer(true),
    deferFailure: (error = 'Fallo controlado al reaccionar') => defer(false, error),
  }
}

async function openQuickReactions(page: Page, messageId: string, keyboard = false) {
  const message = page.locator(`[data-whatsapp-message-id="${messageId}"]`)
  await message.scrollIntoViewIfNeeded()
  await message.locator('[data-chat-bubble]').hover()
  const moreActions = message.getByRole('button', { name: 'Más acciones del mensaje' })
  if (keyboard) {
    await moreActions.focus()
    await page.keyboard.press('Enter')
  } else {
    await moreActions.click()
  }
  const menu = page.locator('[data-chat-overlay="message-menu"]')
  await expectInsideVisualViewport(page, menu)
  const react = menu.getByRole('menuitem', { name: 'Reaccionar' })
  if (keyboard) {
    await react.focus()
    await page.keyboard.press('Enter')
  } else {
    await react.click()
  }
  const toolbar = page.getByRole('toolbar', { name: 'Reacciones rápidas' })
  await expectInsideVisualViewport(page, toolbar)
  return { message, moreActions, toolbar }
}

async function reactWithQuickEmoji(page: Page, messageId: string, emoji: string) {
  const controls = await openQuickReactions(page, messageId)
  await controls.toolbar.getByRole('button', { name: `Reaccionar con ${emoji}` }).click()
  return controls.message
}

test.describe('Clarin responsive authenticated matrix', () => {
  test.skip(!useMockSession && (!username || !password), 'Define credenciales E2E o CLARIN_E2E_MOCK_AUTH=1 para ejecutar la matriz')
  test.describe.configure({ mode: 'serial' })

  for (const viewport of priorityMatrix) {
    test(`${viewport.name}: Inicio, Chats y Programas caben en el viewport`, async ({ page }, testInfo) => {
      test.setTimeout(90_000)
      await page.setViewportSize({ width: viewport.width, height: viewport.height })
      await authenticate(page)
      for (const route of priorityRoutes) {
        await expectRouteToFit(page, route)
        if (captureVisuals && (viewport.name === 'phone-375-tall' || viewport.name === 'desktop')) {
          const routeName = route === '/dashboard' ? 'inicio' : route.split('/').pop() || 'page'
          await page.screenshot({ path: testInfo.outputPath(`${viewport.name}-${routeName}.png`), fullPage: false })
        }
      }
    })
  }

  test('módulos secundarios caben en un teléfono de 375 px', async ({ page }) => {
    test.setTimeout(120_000)
    await page.setViewportSize({ width: 375, height: 812 })
    await authenticate(page)
    for (const route of secondaryRoutes) await expectRouteToFit(page, route)
  })

  test('Dashboard enlaza el contador y las filas vencidas con la bandeja global', async ({ page }) => {
    await authenticate(page)
    await expect(page.getByRole('link', { name: /1 mis tareas vencidas/i })).toHaveAttribute('href', '/dashboard/tasks?attention=overdue')
    await expect(page.getByRole('link', { name: /Seguimiento desde móvil/ })).toHaveAttribute('href', '/dashboard/tasks?attention=overdue&task=task-1')
  })

  test('Chats registra la lectura local hasta el último mensaje realmente mostrado', async ({ page }) => {
    await page.setViewportSize({ width: 375, height: 812 })
    await authenticate(page)
    await page.goto(`${baseURL}/dashboard/chats`, { waitUntil: 'domcontentloaded' })
    const readResponse = page.waitForResponse(response => new URL(response.url()).pathname === '/api/chats/chat-1/read' && response.request().method() === 'POST')

    await page.getByRole('button', { name: 'Conversación con Contacto móvil' }).click()

    expect((await readResponse).request().postDataJSON()).toEqual({ through_message_id: 'message-emoji-1' })
    await page.goBack()
    await expect(page.getByRole('button', { name: 'Conversación con Contacto móvil' }).getByText('2', { exact: true })).toHaveCount(0)
  })

  test('los cinco módulos de la PWA caben en 320, 375, horizontal y 768 px', async ({ page }) => {
    test.setTimeout(180_000)
    await authenticate(page)
    for (const viewport of [
      { width: 320, height: 568 },
      { width: 375, height: 812 },
      { width: 568, height: 320 },
      { width: 768, height: 1024 },
    ]) {
      await page.setViewportSize(viewport)
      for (const route of ['/dashboard/chats', '/dashboard/contacts', '/dashboard/programs', '/dashboard/surveys', '/dashboard/tasks']) {
        await expectRouteToFit(page, route)
      }
    }
  })

  test('la PWA entrega su chrome a la conversación y lo restaura al volver a la lista', async ({ page }) => {
    test.setTimeout(60_000)
    await page.setViewportSize({ width: 375, height: 812 })
    await emulateInstalledMobileApp(page)
    await authenticate(page)
    await page.goto(`${baseURL}/dashboard/chats`, { waitUntil: 'domcontentloaded' })

    await expect(page.getByTestId('mobile-app-header')).toBeVisible()
    await expect(page.getByTestId('mobile-app-bottom-navigation')).toBeVisible()
    await page.getByRole('button', { name: 'Conversación con Contacto móvil' }).click()
    await expect(page.getByRole('button', { name: 'Ver detalles de la conversación' })).toBeVisible()
    await expect(page.getByTestId('mobile-app-header')).toHaveCount(0)
    await expect(page.getByTestId('mobile-app-bottom-navigation')).toHaveCount(0)
    await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(1)

    await page.goBack()
    await expect(page.getByRole('button', { name: 'Conversación con Contacto móvil' })).toBeVisible()
    await expect(page.getByTestId('mobile-app-header')).toBeVisible()
    await expect(page.getByTestId('mobile-app-bottom-navigation')).toBeVisible()
  })

  test('Eventos conserva la vista elegida al reducir y ampliar el espacio disponible', async ({ page }) => {
    test.setTimeout(90_000)
    await page.setViewportSize({ width: 375, height: 812 })
    await authenticate(page)
    await page.goto(`${baseURL}/dashboard/events`, { waitUntil: 'domcontentloaded' })

    const eventsSurface = page.locator('[data-events-view]')
    const gridView = page.locator('[data-events-view-option="grid"]')
    const compactView = page.locator('[data-events-view-option="compact"]')
    const listView = page.locator('[data-events-view-option="list"]')

    await expect(page.getByText('Evento móvil QA')).toBeVisible()
    await expect(eventsSurface).toHaveAttribute('data-events-view', 'list')
    await expect(eventsSurface).toHaveAttribute('data-events-list-presentation', 'stacked')
    await expect(listView).toHaveAttribute('aria-pressed', 'true')
    await expect(page.locator('[data-events-stacked-list]')).toBeVisible()
    await expect(page.getByRole('button', { name: 'Acciones de Evento móvil QA' })).toBeVisible()
    await expect(page.locator('table')).toHaveCount(0)

    await page.setViewportSize({ width: 1440, height: 900 })
    await expect(eventsSurface).toHaveAttribute('data-events-view', 'list')
    await expect(eventsSurface).toHaveAttribute('data-events-list-presentation', 'table')
    await expect(page.locator('[data-events-table-list] table')).toBeVisible()
    await expect(listView).toHaveAttribute('aria-pressed', 'true')

    await gridView.click()
    await expect(eventsSurface).toHaveAttribute('data-events-view', 'grid')
    await page.setViewportSize({ width: 375, height: 812 })
    await expect(eventsSurface).toHaveAttribute('data-events-view', 'grid')
    await expect(gridView).toHaveAttribute('aria-pressed', 'true')
    await page.setViewportSize({ width: 1440, height: 900 })
    await expect(eventsSurface).toHaveAttribute('data-events-view', 'grid')

    await compactView.click()
    await expect(eventsSurface).toHaveAttribute('data-events-view', 'compact')
    await page.setViewportSize({ width: 375, height: 812 })
    await expect(eventsSurface).toHaveAttribute('data-events-view', 'compact')
    await expect(compactView).toHaveAttribute('aria-pressed', 'true')
    await page.setViewportSize({ width: 1440, height: 900 })
    await expect(eventsSurface).toHaveAttribute('data-events-view', 'compact')

    await listView.click()
    await page.setViewportSize({ width: 375, height: 812 })
    await expect(eventsSurface).toHaveAttribute('data-events-view', 'list')
    await expect(eventsSurface).toHaveAttribute('data-events-list-presentation', 'stacked')
    await expect(page.locator('[data-events-stacked-list]')).toBeVisible()
    await expect(page.locator('[data-events-table-list]')).toHaveCount(0)
    await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(1)
  })

  test('Dispositivos muestra el QR tras reintentar sin duplicar el alta y devuelve el foco al cerrar', async ({ page }) => {
    test.skip(!useMockSession, 'Este caso simula un fallo de WhatsApp y nunca vincula un teléfono real')
    test.setTimeout(60_000)
    await page.setViewportSize({ width: 1024, height: 768 })
    await authenticate(page)
    const device = { id: 'pairing-test', provider: 'whatsapp_web', name: 'Línea de prueba', status: 'disconnected', qr_code: '' }
    let creates = 0
    let connects = 0
    await page.route('**/api/devices', route => {
      if (route.request().method() === 'POST') {
        creates++
        return route.fulfill({ status: 201, json: { success: true, device } })
      }
      return route.fulfill({ json: { success: true, devices: creates ? [device] : [] } })
    })
    await page.route('**/api/devices/pairing-test/connect', route => {
      if (++connects === 1) return route.fulfill({ status: 503, json: { success: false, code: 'whatsapp_connection_failed' } })
      device.status = 'connecting'
      // Synthetic placeholder, never a WhatsApp pairing credential.
      device.qr_code = 'data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII='
      return route.fulfill({ json: { success: true } })
    })
    await page.goto(`${baseURL}/dashboard/devices`, { waitUntil: 'domcontentloaded' })
    const add = page.getByRole('button', { name: 'Agregar', exact: true })
    await add.click()
    await page.getByPlaceholder('Nombre del canal').fill(device.name)
    await page.getByRole('button', { name: 'Crear y Conectar' }).click()
    await page.getByRole('button', { name: 'Reintentar conexión' }).click()
    const dialog = page.getByRole('dialog', { name: 'Escanea el código QR' })
    await expect(dialog.getByRole('img', { name: 'Código QR de WhatsApp' })).toBeVisible()
    expect([creates, connects]).toEqual([1, 2])
    for (const width of [768, 1024, 1280, 1440]) {
      await page.setViewportSize({ width, height: width === 768 ? 520 : 768 })
      await expect(dialog).toBeInViewport({ ratio: 0.99 })
      await expect.poll(() => dialog.evaluate(node => node.scrollWidth - node.clientWidth)).toBeLessThanOrEqual(1)
    }
    await page.keyboard.press('Escape')
    await expect(dialog).toHaveCount(0)
    await expect(add).toBeFocused()
    const row = page.locator('article').filter({ hasText: device.name })
    await expect(row.getByText('Desconectado', { exact: true })).toBeVisible()
    await expect(row).not.toContainText(/Pendiente de escaneo|Preparando QR|Reconectando/)
    await page.getByRole('button', { name: 'Ver QR' }).click()
    await expect(dialog.getByRole('img', { name: 'Código QR de WhatsApp' })).toBeVisible()
    await page.setViewportSize({ width: 375, height: 667 })
    const phone = await page.evaluate(() => matchMedia('(hover: none) and (pointer: coarse)').matches)
    if (phone) {
      await expect(dialog).toHaveCount(0)
      await expect(page.getByRole('alertdialog', { name: 'Vincula este dispositivo desde una computadora' })).toBeVisible()
      await page.getByRole('button', { name: 'Entendido' }).click()
    } else {
      await expect(dialog).toBeInViewport({ ratio: 0.99 })
      await dialog.getByRole('button', { name: 'Cerrar', exact: true }).click()
    }
    await page.setViewportSize({ width: 320, height: 568 })
    await expect(page.getByRole('button', { name: 'Acciones de Línea de prueba' })).toBeVisible()
    await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(1)
    expect(connects).toBe(2)
  })

  test('Dispositivos evita bajas repetidas y espera la confirmación para liberar la plaza', async ({ page }) => {
    test.skip(!useMockSession, 'Solo simula solicitudes y eventos de dispositivos')
    test.setTimeout(60_000)
    await page.setViewportSize({ width: 1280, height: 768 })
    const ws = await installMockSession(page)
    const device = { id: 'busy-device', provider: 'whatsapp_web', name: 'Línea principal', status: 'connected' }
    const other = { ...device, id: 'second-device', name: 'Línea auxiliar' }
    const pending = { ...device, status: 'deleting', deletion: { operation_id: 'removal-1', phase: 'pending', state: 'working', attempts: 1 } }
    let rows = [device, other]
    let deletes = 0
    let checking = false
    let release!: () => void
    const gate = new Promise<void>(resolve => { release = resolve })
    await page.route('**/api/devices', async route => {
      if (deletes === 1) {
        checking = true
        await gate
      }
      await route.fulfill({ json: { success: true, devices: rows } })
    })
    await page.route('**/api/devices/busy-device', route => {
      expect(route.request().method()).toBe('DELETE')
      if (++deletes === 1) return route.fulfill({
        status: 503, json: { success: false, code: 'device_lifecycle_busy', error: 'QA internal detail' },
      })
      rows = [pending, other]
      return route.fulfill({ status: 202, json: {
        success: true, device_id: device.id, operation_id: pending.deletion.operation_id, deletion_status: 'pending',
      } })
    })
    page.on('dialog', dialog => dialog.accept())
    await page.goto(`${baseURL}/dashboard/settings?tab=devices`, { waitUntil: 'domcontentloaded' })
    const row = page.locator('article').filter({ hasText: device.name })
    const otherRow = page.locator('article').filter({ hasText: other.name })
    await expect(row.getByText('Conectado', { exact: true })).toBeVisible({ timeout: 20_000 })
    await row.getByTitle('Eliminar', { exact: true }).click({ clickCount: 2 })
    await expect.poll(() => checking).toBe(true)
    await expect(row.getByTitle('Eliminar', { exact: true })).toHaveAttribute('aria-busy', 'true')
    await expect(row.locator('button:enabled')).toHaveCount(0)
    await expect(otherRow.getByTitle('Desconectar')).toBeEnabled()
    expect(deletes).toBe(1)
    release()
    await expect(page.getByText('No se pudo eliminar el dispositivo.')).toBeVisible()
    await expect(page.getByText('QA internal detail')).toHaveCount(0)
    await page.getByRole('button', { name: 'Reintentar', exact: true }).click()
    await expect(row.getByRole('status', { name: 'Eliminando dispositivo' })).toBeVisible()
    await expect(row.locator('button:enabled')).toHaveCount(0)
    await expect(page.getByText('2 dispositivos en la cuenta', { exact: true })).toBeVisible()
    await expect(page.getByText('No se pudo eliminar el dispositivo.')).toHaveCount(0)
    rows = [other]
    ws.send({ event: 'device_deletion', data: {
      device_id: device.id, operation_id: pending.deletion.operation_id, deletion_status: 'completed', cleanup_scope: 'remote',
    } })
    await expect(row).toHaveCount(0, { timeout: 3000 })
    await expect(page.getByText('1 dispositivo en la cuenta', { exact: true })).toBeVisible()
    await expect(otherRow.getByText('Conectado', { exact: true })).toBeVisible()
    expect(deletes).toBe(2)
  })

  test('Dispositivos concilia un DELETE sin respuesta antes de permitir otra acción', async ({ page }) => {
    test.skip(!useMockSession, 'Solo simula la pérdida de la respuesta del servidor')
    test.setTimeout(60_000)
    await page.setViewportSize({ width: 1280, height: 768 })
    await installMockSession(page)
    await page.clock.install()
    const device = { id: 'slow-device', name: 'Línea en prueba', provider: 'whatsapp_web', status: 'connected' }
    const pending = { ...device, status: 'deleting', deletion: { operation_id: 'slow-job', phase: 'pending', state: 'working', attempts: 1 } }
    let deletes = 0
    let release!: () => void
    const gate = new Promise<void>(resolve => { release = resolve })
    await page.route('**/api/devices', async route => {
      if (deletes) await gate
      await route.fulfill({ json: { success: true, devices: [deletes ? pending : device] } })
    })
    await page.route('**/api/devices/slow-device', async route => {
      expect(route.request().method()).toBe('DELETE')
      deletes++
      await gate
      await route.abort()
    })
    page.on('dialog', dialog => dialog.accept())
    await page.goto(`${baseURL}/dashboard/settings?tab=devices`, { waitUntil: 'domcontentloaded' })
    const row = page.locator('article').filter({ hasText: device.name })
    const timeout = page.waitForEvent('requestfailed', request => request.method() === 'DELETE')
    await row.getByTitle('Eliminar', { exact: true }).click()
    await expect.poll(() => deletes).toBe(1)
    await page.clock.fastForward(20_001)
    await timeout
    await expect(row.locator('button:enabled')).toHaveCount(0)
    await expect(page.getByText('1 dispositivo en la cuenta', { exact: true })).toBeVisible()
    release()
    await expect(row.getByRole('status', { name: 'Eliminando dispositivo' })).toBeVisible()
    await expect(page.getByText(/No se pudo confirmar la eliminación/)).toHaveCount(0)
    expect(deletes).toBe(1)
  })

  test('Dispositivos bloquea acciones incompatibles mientras desconecta y vuelve a conectar', async ({ page }) => {
    test.skip(!useMockSession, 'Solo simula una sesión de WhatsApp')
    test.setTimeout(60_000)
    await page.setViewportSize({ width: 1280, height: 768 })
    const ws = await installMockSession(page)
    const device = { id: 'session-device', provider: 'whatsapp_web', name: 'Línea de prueba', status: 'connected' }
    const writes: string[] = []
    let disconnect!: () => void
    let connect!: () => void
    const closing = new Promise<void>(resolve => { disconnect = resolve })
    const opening = new Promise<void>(resolve => { connect = resolve })
    await page.route('**/api/devices', route => route.fulfill({ json: { success: true, devices: [device] } }))
    await page.route('**/api/devices/session-device/**', async route => {
      const action = new URL(route.request().url()).pathname.split('/').pop()!
      writes.push(action)
      expect(route.request().method()).toBe('POST')
      await (action === 'disconnect' ? closing : opening)
      device.status = action === 'disconnect' ? 'disconnected' : 'connected'
      await route.fulfill({ json: { success: true } })
    })
    await page.goto(`${baseURL}/dashboard/settings?tab=devices`, { waitUntil: 'domcontentloaded' })
    const row = page.locator('article').filter({ hasText: device.name })
    await row.getByTitle('Desconectar').click({ clickCount: 2 })
    await expect.poll(() => writes).toEqual(['disconnect'])
    await expect(row.getByTitle('Desconectar')).toHaveAttribute('aria-busy', 'true')
    await expect(row.locator('button:enabled')).toHaveCount(0)
    disconnect()
    await expect(row.getByText('Desconectado', { exact: true })).toBeVisible()
    await row.getByRole('button', { name: 'Conectar', exact: true }).click({ clickCount: 2 })
    await expect.poll(() => writes).toEqual(['disconnect', 'connect'])
    await expect(row.getByTitle('Eliminar', { exact: true })).toBeDisabled()
    await expect(row).not.toContainText(/Reconectando|Conectando|Sincronizando|Preparando QR/)
    connect()
    await expect(row.getByText('Conectado', { exact: true })).toBeVisible()
    await expect(row.getByTitle('Desconectar')).toBeEnabled()
    await expect(page.getByRole('dialog')).toHaveCount(0)
    device.status = 'logged_out'
    ws.send({ event: 'device_status', data: { device_id: device.id, status: device.status } })
    await expect(row.getByText('Desconectado', { exact: true })).toBeVisible({ timeout: 3000 })
    await expect(page.getByText('1 dispositivo en la cuenta', { exact: true })).toBeVisible()
    expect(writes).toEqual(['disconnect', 'connect'])
  })

  test('Dispositivos permite reintentar una eliminación en pausa y libera la plaza al finalizar', async ({ page }) => {
    test.skip(!useMockSession, 'Solo prueba respuestas simuladas de eliminación')
    test.setTimeout(60_000)
    await installMockSession(page)
    const device = {
      id: 'removal-test', provider: 'whatsapp_web', name: 'Línea de prueba', status: 'deleting',
      deletion: {
        operation_id: 'synthetic-removal', attempts: 6, phase: 'pending', state: 'paused',
        error_code: 'whatsapp_cleanup_retry', can_retry: true, requested_at: new Date(Date.now() - 34 * 60_000).toISOString(),
      },
    }
    let removed = false
    let retries = 0
    await page.route('**/api/devices', route => route.fulfill({ json: { success: true, devices: removed ? [] : [device] } }))
    await page.route('**/api/devices/removal-test/deletion/retry', route => {
      expect(route.request().method()).toBe('POST')
      expect(route.request().postDataJSON()).toEqual({ operation_id: device.deletion.operation_id, attempts: 6 })
      retries++
      device.deletion = { ...device.deletion, state: 'working', attempts: 7, can_retry: false, error_code: '' }
      return route.fulfill({ status: 202, json: {
        success: true, device_id: device.id, operation_id: device.deletion.operation_id, deletion_status: 'pending',
      } })
    })
    await page.goto(`${baseURL}/dashboard/settings?tab=devices`, { waitUntil: 'domcontentloaded' })
    const row = page.locator('article').filter({ hasText: device.name })
    const retry = row.getByRole('button', { name: 'Reintentar', exact: true })
    await expect(row.getByText('Desconectado', { exact: true })).toBeVisible({ timeout: 20_000 })
    await expect(retry).toBeEnabled()
    await expect(row).not.toContainText(/Eliminación en pausa|intentos|whatsapp_cleanup_retry|Comprobar estado/)
    for (const width of [1440, 1280, 1024, 768, 375, 320]) {
      await page.setViewportSize({ width, height: 740 })
      await retry.scrollIntoViewIfNeeded()
      await expect(retry).toBeInViewport({ ratio: 0.99 })
      await expect.poll(() => row.evaluate(node => node.scrollWidth - node.clientWidth)).toBeLessThanOrEqual(1)
      expect((await retry.boundingBox())?.height).toBeGreaterThanOrEqual(44)
    }
    await retry.click()
    await expect(row.getByRole('status', { name: 'Eliminando dispositivo' })).toBeVisible()
    await expect(retry).toHaveCount(0)
    await expect(row.locator('button:enabled')).toHaveCount(0)
    await expect(page.getByText('1 dispositivo en la cuenta', { exact: true })).toBeVisible()
    // A lost WebSocket message must not require a manual refresh.
    removed = true
    await expect(page.getByText('No hay dispositivos')).toBeVisible({ timeout: 10_000 })
    await expect(page.getByText('0 dispositivos en la cuenta')).toBeVisible()
    expect(retries).toBe(1)
  })

  test('Dispositivos conserva la plaza si WhatsApp no confirma el cierre tras un fallo de servicio', async ({ page }) => {
    test.skip(!useMockSession, 'Solo prueba respuestas simuladas de eliminación')
    test.setTimeout(60_000)
    await installMockSession(page)
    const device = {
      id: 'paused-provider', provider: 'whatsapp_web', name: 'Línea de prueba', status: 'deleting',
      deletion: {
        operation_id: 'same-operation', attempts: 14, phase: 'pending', state: 'paused',
        error_code: 'whatsapp_cleanup_provider', can_retry: true,
      },
    }
    const writes: { path: string; body: unknown; method: string }[] = []
    await page.route('**/api/devices', route => route.fulfill({ json: { success: true, devices: [device] } }))
    await page.route('**/api/devices/**', route => {
      const request = route.request()
      if (request.method() === 'GET') return route.fallback()
      writes.push({ method: request.method(), path: new URL(request.url()).pathname, body: request.postDataJSON() })
      device.deletion = { ...device.deletion, attempts: 15 }
      return route.fulfill({ status: 202, json: {
        success: true, device_id: device.id, operation_id: device.deletion.operation_id, deletion_status: 'pending',
      } })
    })
    await page.goto(`${baseURL}/dashboard/settings?tab=devices`, { waitUntil: 'domcontentloaded' })
    const row = page.locator('article').filter({ hasText: device.name })
    const retry = row.getByRole('button', { name: 'Reintentar', exact: true })
    await expect(row.getByText('Desconectado', { exact: true })).toBeVisible({ timeout: 20_000 })
    await expect(retry).toBeEnabled()
    await expect(row).not.toContainText(/WhatsApp informó|whatsapp_cleanup_provider|intentos|Comprobar estado|Eliminación en pausa/)
    await expect(row.getByRole('button', { name: /Retirar de Clarín|Ya lo desvinculé/ })).toHaveCount(0)
    for (const width of [1440, 768, 375, 320]) {
      await page.setViewportSize({ width, height: 740 })
      await retry.scrollIntoViewIfNeeded()
      await expect(retry).toBeInViewport({ ratio: 0.99 })
      await expect.poll(() => row.evaluate(node => node.scrollWidth - node.clientWidth)).toBeLessThanOrEqual(1)
    }
    expect(writes).toEqual([])
    const rechecked = page.waitForResponse(response => writes.length === 1 && new URL(response.url()).pathname === '/api/devices' && response.ok())
    await retry.press('Enter')
    await rechecked
    await expect(retry).toBeEnabled()
    await expect(page.getByText('1 dispositivo en la cuenta', { exact: true })).toBeVisible()
    await expect(page.getByText('No hay dispositivos')).toHaveCount(0)
    expect(writes).toEqual([{
      method: 'POST', path: '/api/devices/paused-provider/deletion/retry',
      body: { operation_id: device.deletion.operation_id, attempts: 14 },
    }])
  })

  test('Dispositivos conserva la vinculación por QR en una laptop táctil amplia', async ({ page }) => {
    test.setTimeout(60_000)
    await page.setViewportSize({ width: 1024, height: 768 })
    await authenticate(page)
    await page.goto(`${baseURL}/dashboard/settings?tab=devices`, { waitUntil: 'domcontentloaded' })
    await page.getByRole('button', { name: 'Agregar', exact: true }).click()

    const nameInput = page.getByPlaceholder('Nombre del canal')
    await expect(nameInput).toBeVisible()
    await nameInput.fill('Canal laptop táctil')
    await expect(page.getByRole('button', { name: 'Crear y Conectar' })).toBeEnabled()
    await expect(page.getByRole('button', { name: 'Requiere computadora' })).toHaveCount(0)
  })

  test('login y navegación móvil mantienen controles alcanzables', async ({ page }) => {
    await page.setViewportSize({ width: 320, height: 568 })
    await authenticate(page)
    await expectRouteToFit(page, '/dashboard')

    const openMenu = page.getByRole('button', { name: 'Abrir menú' })
    await expect(openMenu).toBeVisible()
    await openMenu.click()
    await expect(page.getByRole('button', { name: 'Cerrar menú' })).toBeVisible()
    await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(1)
  })

  test('Chats mantiene Nueva conversación dentro del viewport en horizontal', async ({ page }) => {
    test.setTimeout(60_000)
    await page.setViewportSize({ width: 568, height: 320 })
    await authenticate(page)
    await page.goto(`${baseURL}/dashboard/chats`, { waitUntil: 'domcontentloaded' })
    await page.getByRole('button', { name: 'Nuevo chat' }).click()
    const dialog = page.getByRole('dialog', { name: 'Nueva conversación' })
    await expectInsideVisualViewport(page, dialog)
    const close = page.getByRole('button', { name: /Cerrar nueva conversación|Espera a que termine/ })
    const closeBox = await close.boundingBox()
    expect(closeBox?.width).toBeGreaterThanOrEqual(40)
    expect(closeBox?.height).toBeGreaterThanOrEqual(40)
  })

  test('Chats reemplaza el popup por una bandeja móvil dentro del viewport', async ({ page }) => {
    test.setTimeout(60_000)
    await page.setViewportSize({ width: 213, height: 378 })
    await authenticate(page)
    await page.goto(`${baseURL}/dashboard/chats`, { waitUntil: 'domcontentloaded' })
    await page.getByRole('button', { name: 'Conversación con Contacto móvil' }).click()
    await page.getByRole('button', { name: 'Adjuntar archivo' }).click()
    await page.getByRole('menuitem', { name: 'Emoji' }).click()
    const accessory = page.getByTestId('mobile-composer-accessory')
    await expectInsideVisualViewport(page, accessory)
    await expect(page.getByRole('region', { name: 'Selector de emojis' })).toBeVisible()
    await expect(page.getByTestId('dashboard-mobile-header')).toBeHidden()
    await page.goBack()
    await expect(accessory).toHaveCount(0)
  })

  test('Chats intercambia teclado, emojis y stickers sin recuperar el foco indebidamente', async ({ page }) => {
    test.setTimeout(60_000)
    await page.setViewportSize({ width: 375, height: 812 })
    await authenticate(page)
    await page.goto(`${baseURL}/dashboard/chats`, { waitUntil: 'domcontentloaded' })
    await page.getByRole('button', { name: 'Conversación con Contacto móvil' }).click()

    const composer = page.getByRole('textbox', { name: 'Escribe un mensaje…' })
    await composer.click()
    await setMockKeyboardInset(page, 280)
    await page.getByRole('button', { name: 'Abrir selector de emojis' }).click()

    const accessory = page.getByTestId('mobile-composer-accessory')
    await expect(accessory).toBeVisible()
    await expect(page.getByTestId('dashboard-mobile-header')).toBeHidden()
    await expect.poll(() => composer.evaluate(element => document.activeElement === element)).toBe(false)

    await setMockKeyboardInset(page, 0)
    await expect(page.getByRole('region', { name: 'Selector de emojis' })).toBeVisible()
    await page.getByRole('tab', { name: 'Stickers' }).click()
    await expect(page.getByRole('region', { name: 'Selector de stickers' })).toBeVisible()
    await expect(page.getByRole('tab', { name: 'Recientes' })).toBeVisible()
    await expect(page.getByRole('tab', { name: 'Favoritos' })).toBeVisible()
    await expect(page.getByRole('tab', { name: 'Crear' })).toBeVisible()

    await page.getByRole('button', { name: 'Mostrar teclado' }).click()
    await expect(accessory).toHaveCount(0)
    await expect.poll(() => composer.evaluate(element => document.activeElement === element)).toBe(true)
  })

  test('Chats conserva la respuesta y abre solo el destino explícito del anuncio de Instagram', async ({ page }) => {
    test.skip(!useMockSession, 'Usa un mensaje y un anuncio sintéticos')
    test.setTimeout(90_000)
    await authenticate(page)
    const url = 'https://www.instagram.com/p/example/'
    const requests: string[] = []
    await page.context().route('https://www.instagram.com/**', async route => {
      requests.push(route.request().url())
      await route.fulfill({ body: 'Destino de prueba' })
    })
    await page.route('**/api/chats/chat-1/messages*', async route => {
      const data = mockApiPayload(new URL(route.request().url())) as { messages: Array<Record<string, unknown>> }
      const card = { origin: 'ad', platform: 'instagram', title: 'Formación de agosto', url, description: 'Información '.repeat(50), thumbnail_url: null }
      const messages = [{ ...data.messages[0], link_preview: card, body: 'Deseo más información', link_preview_version: 0 }]
      await route.fulfill({ json: { success: true, messages } })
    })
    await page.goto(`${baseURL}/dashboard/chats`, { waitUntil: 'domcontentloaded' })
    await page.getByRole('button', { name: 'Conversación con Contacto móvil' }).click()
    const card = page.locator('[data-link-preview]')
    const link = card.getByRole('link', { name: /Anuncio de Instagram/ })
    await expect(link).toHaveAttribute('href', url)
    for (const width of [320, 375, 768, 1024, 1280, 1440]) {
      await page.setViewportSize({ width, height: 800 })
      await expectInsideVisualViewport(page, card)
      await expect(page.getByText('Deseo más información', { exact: true }).last()).toBeVisible()
      expect(await card.evaluate(el => el.scrollWidth <= el.clientWidth + 1)).toBe(true)
    }
    expect(requests).toEqual([])
    await link.focus()
    const opened = page.waitForEvent('popup')
    await link.press('Enter')
    const tab = await opened
    await expect(tab).toHaveURL(url)
    await tab.close()
    expect(requests).toEqual([url])
  })

  test('La respuesta al estado se prepara en privado y requiere un envío explícito', async ({ page }) => {
    test.skip(!useMockSession, 'La prueba intercepta todas las respuestas y no usa una línea real')
    test.setTimeout(90_000)
    await authenticate(page)
    const sent: unknown[] = []
    const item = { id: 'opaque', chat_id: 'chat-1', device_id: 'device-1', kind: 'text', viewed: true,
      posted_at: new Date().toISOString(), expires_at: new Date(Date.now() + 300_000).toISOString() }
    await page.route('**/api/me', route => route.fulfill({ json: {
      ...mockApiPayload(new URL(route.request().url())), session: {
        account_id: 'account-responsive', scope: 'test', idle_timeout_minutes: 30, server_now: new Date().toISOString(),
        idle_expires_at: new Date(Date.now() + 1_800_000).toISOString(), absolute_expires_at: new Date(Date.now() + 7_200_000).toISOString(),
      },
    } }))
    await page.route('**/api/devices*', route => route.fulfill({ json: { success: true, devices: [{
      id: 'device-1', name: 'Canal QA', phone: '51999999999', status: 'connected', provider: 'whatsapp_web', receive_messages: true,
      runtime_capabilities: { ...mockWhatsAppRuntimeCapabilities, can_view_contact_statuses: true, can_reply_contact_status: true },
    }] } }))
    await page.route('**/api/whatsapp/contact-statuses**', route => {
      const path = new URL(route.request().url()).pathname
      if (path.endsWith('/opaque/reply')) {
        const payload = route.request().postDataJSON()
        sent.push(payload)
        return route.fulfill({ json: { success: true, operation_id: payload.client_operation_id, message: {
          id: 'reply', message_id: 'provider-reply', chat_id: 'chat-1', device_id: 'device-1', status: 'sent', is_from_me: true,
        } } })
      }
      if (path.endsWith('/opaque')) return route.fulfill({ json: { success: true, status: { ...item, text: 'Texto efímero' } } })
      return route.fulfill({ json: { success: true, statuses: [item] } })
    })
    await page.setViewportSize({ width: 375, height: 720 })
    await page.goto(`${baseURL}/dashboard/chats`, { waitUntil: 'domcontentloaded' })
    await page.getByRole('button', { name: /Ver estados de/ }).click({ timeout: 12_000 })
    const input = page.getByRole('textbox', { name: 'Responder en privado' })
    await input.fill('Hola')
    await input.press('Shift+Tab')
    await expect(page.getByRole('button', { name: 'Emojis de respuesta' })).toBeFocused()
    await page.keyboard.press('Enter')
    await page.getByRole('button', { name: 'Insertar 👏' }).click()
    await expect(input).toHaveValue('Hola👏')
    expect(sent).toHaveLength(0)
    await page.getByRole('button', { name: 'Enviar respuesta privada' }).click()
    await expect(page.getByText('Respuesta privada enviada')).toBeVisible()
    expect(sent).toEqual([{ chat_id: 'chat-1', device_id: 'device-1', to: '51999999999@s.whatsapp.net', body: 'Hola👏', client_operation_id: expect.any(String) }])
  })

  test('El álbum centra las flechas laterales y captura Ctrl + rueda en todo el visor de imagen', async ({ page }) => {
    test.skip(!useMockSession, 'Se usa un álbum de prueba local')
    test.setTimeout(90_000)
    await authenticate(page)
    await page.route('**/api/chats/chat-1/messages*', async route => {
      const data = mockApiPayload(new URL(route.request().url())) as { messages: Array<Record<string, unknown>> }
      const first = data.messages.find(message => message.message_type === 'image')!
      const messages = [1, 2, 3].map(index => ({
        ...first, id: 'photo-' + index, message_id: 'album-' + index,
        album_id: 'wa:photos', album_index: index - 1, reactions: [],
      }))
      await route.fulfill({ json: { success: true, messages } })
    })
    await page.goto(`${baseURL}/dashboard/chats`, { waitUntil: 'domcontentloaded' })
    await page.getByRole('button', { name: 'Conversación con Contacto móvil' }).click()
    const opener = page.getByRole('button', { name: 'Abrir foto 2 de 3' })
    await opener.click()
    const viewer = page.getByRole('dialog', { name: 'Visor de álbum' })
    const surface = viewer.getByTestId('image-viewer-surface')
    const left = viewer.getByRole('button', { name: 'Anterior' })
    const right = viewer.getByRole('button', { name: 'Siguiente' })
    await expect(viewer.getByRole('button', { name: 'Descargar imagen' })).toBeEnabled()
    for (const width of [320, 375, 768, 1024, 1280, 1440]) {
      await page.setViewportSize({ width, height: width < 768 ? 630 : 800 })
      await expectInsideVisualViewport(page, viewer)
      const box = (await surface.boundingBox())!
      for (const [arrow, side] of [[left, -1], [right, 1]] as const) {
        const rect = (await arrow.boundingBox())!
        expect(rect.width).toBeGreaterThanOrEqual(44)
        expect(Math.abs(rect.y + rect.height / 2 - box.y - box.height / 2)).toBeLessThan(2)
        expect((rect.x + rect.width / 2 - box.x - box.width / 2) * side).toBeGreaterThan(box.width / 4)
      }
    }
    await right.hover()
    await expect(viewer.getByText('Siguiente (→)')).toHaveCSS('opacity', '1')
    const pageScale = () => page.evaluate(() => [devicePixelRatio, innerWidth, visualViewport?.scale])
    const before = await pageScale()
    for (const target of [surface, left, viewer.getByRole('button', { name: 'Ver mensaje' }), viewer.getByRole('button', { name: 'Cerrar visor' })]) {
      const initial = Number(await surface.getAttribute('data-image-scale'))
      await target.hover()
      await page.keyboard.down('Control')
      try { await page.mouse.wheel(0, -80) } finally { await page.keyboard.up('Control') }
      await expect.poll(async () => Number(await surface.getAttribute('data-image-scale'))).toBeGreaterThan(initial)
      expect(await pageScale()).toEqual(before)
    }
    await page.keyboard.press('ArrowLeft')
    await expect(left).toBeDisabled()
    await page.keyboard.press('ArrowRight')
    await expect(viewer.getByText('2 de 3')).toBeVisible()
    await right.click()
    await expect(right).toBeDisabled()
    await page.keyboard.press('Escape')
    await expect(opener).toBeFocused()
  })

  test('El visor móvil captura pinch sobre la foto sin deshabilitar el zoom del documento', async ({ page }) => {
    test.setTimeout(60_000)
    await page.setViewportSize({ width: 375, height: 812 })
    await authenticate(page)
    await page.goto(`${baseURL}/dashboard/chats`, { waitUntil: 'domcontentloaded' })
    await page.getByRole('button', { name: 'Conversación con Contacto móvil' }).click()

    const chatImage = page.getByRole('img', { name: 'Imagen' })
    await expect(chatImage).toBeVisible()
    await expect(chatImage).toHaveAttribute('loading', 'lazy')
    await expect(chatImage).toHaveAttribute('decoding', 'async')
    await chatImage.click()

    const viewer = page.getByRole('dialog', { name: 'Visor de imagen' })
    const surface = page.getByTestId('image-viewer-surface')
    await expectInsideVisualViewport(page, viewer)
    await expect(surface).toHaveCSS('touch-action', 'none')
    const initialDocumentScale = await page.evaluate(() => window.visualViewport?.scale || 1)
    const box = await surface.boundingBox()
    expect(box).not.toBeNull()
    const centerX = box!.x + box!.width / 2
    const centerY = box!.y + box!.height / 2

    await surface.dispatchEvent('pointerdown', { pointerId: 1, pointerType: 'touch', clientX: centerX - 30, clientY: centerY, button: 0 })
    await surface.dispatchEvent('pointerdown', { pointerId: 2, pointerType: 'touch', clientX: centerX + 30, clientY: centerY, button: 0 })
    await surface.dispatchEvent('pointermove', { pointerId: 1, pointerType: 'touch', clientX: centerX - 70, clientY: centerY, button: 0 })
    await surface.dispatchEvent('pointermove', { pointerId: 2, pointerType: 'touch', clientX: centerX + 70, clientY: centerY, button: 0 })
    await surface.dispatchEvent('pointerup', { pointerId: 1, pointerType: 'touch', clientX: centerX - 70, clientY: centerY, button: 0 })
    await surface.dispatchEvent('pointerup', { pointerId: 2, pointerType: 'touch', clientX: centerX + 70, clientY: centerY, button: 0 })

    await expect.poll(async () => Number.parseInt((await page.getByTestId('image-viewer-scale').textContent()) || '0', 10)).toBeGreaterThan(100)
    expect(await page.evaluate(() => window.visualViewport?.scale || 1)).toBe(initialDocumentScale)
    await page.getByRole('button', { name: 'Cerrar visor' }).click()
    await expect(viewer).toHaveCount(0)
  })

  test('El visor PDF conserva el chat y funciona entre 320 y 1440 px', async ({ page }) => {
    test.setTimeout(150_000)
    await authenticate(page)

    for (const viewport of [
      { width: 320, height: 568 },
      { width: 375, height: 812 },
      { width: 768, height: 1024 },
      { width: 1280, height: 800 },
      { width: 1440, height: 900 },
    ]) {
      await page.setViewportSize(viewport)
      await page.goto(`${baseURL}/dashboard/chats`, { waitUntil: 'domcontentloaded' })
      await page.getByRole('button', { name: 'Conversación con Contacto móvil' }).click()

      const trigger = page.getByRole('button', { name: 'Abrir vista previa de Contrato de seguimiento con nombre largo.pdf' })
      await trigger.scrollIntoViewIfNeeded()
      await trigger.click()

      const viewer = page.getByRole('dialog', { name: 'Vista previa de Contrato de seguimiento con nombre largo.pdf' })
      await expectInsideVisualViewport(page, viewer)
      await expect(viewer.getByText('Contrato de seguimiento con nombre largo.pdf', { exact: true })).toBeVisible()
      await expect(viewer.getByText('Página 1 de 2', { exact: true })).toBeVisible({ timeout: 20_000 })
      await expect(viewer.getByRole('button', { name: 'Página siguiente' })).toBeEnabled()
      await viewer.getByRole('button', { name: 'Página siguiente' }).click()
      await expect(viewer.getByText('Página 2 de 2', { exact: true })).toBeVisible()
      await viewer.getByRole('button', { name: 'Acercar PDF' }).click()
      await expect(viewer.getByRole('link', { name: 'Descargar Contrato de seguimiento con nombre largo.pdf' })).toHaveAttribute('download', 'Contrato de seguimiento con nombre largo.pdf')
      await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(1)

      await page.keyboard.press('Escape')
      await expect(viewer).toHaveCount(0)
      await expect(trigger).toBeFocused()
    }
  })

  test('El visor PDF permite reintentar tras un fallo de red', async ({ page }) => {
    test.setTimeout(120_000)
    await page.setViewportSize({ width: 375, height: 812 })
    await authenticate(page)
    await page.goto(`${baseURL}/dashboard/chats`, { waitUntil: 'domcontentloaded' })
    await page.getByRole('button', { name: 'Conversación con Contacto móvil' }).click()
    const trigger = page.getByRole('button', { name: 'Abrir vista previa de Documento para reintentar.pdf' })
    await trigger.scrollIntoViewIfNeeded()
    await trigger.click()

    const viewer = page.getByRole('dialog', { name: 'Vista previa de Documento para reintentar.pdf' })
    await expect(viewer.getByRole('alert')).toContainText('No pudimos mostrar este PDF')
    await expect(viewer.getByRole('link', { name: 'Descargar original' })).toHaveAttribute('download', 'Documento para reintentar.pdf')
    await page.route('**/api/media/test-document-retry.pdf', route =>
      route.fulfill({ status: 200, contentType: 'application/pdf', body: mockPdf }))
    await viewer.getByRole('button', { name: 'Reintentar' }).click()
    await expect(viewer.getByText('Página 1 de 2', { exact: true })).toBeVisible({ timeout: 20_000 })
  })

  test('Chats cede la cabecera global al teclado solo en teléfono y conserva la conversación', async ({ page }) => {
    test.setTimeout(60_000)
    await page.setViewportSize({ width: 375, height: 812 })
    await authenticate(page)
    await page.goto(`${baseURL}/dashboard/chats`, { waitUntil: 'domcontentloaded' })
    await page.getByRole('button', { name: 'Conversación con Contacto móvil' }).click()

    const dashboardHeader = page.getByTestId('dashboard-mobile-header')
    const conversationHeader = page.getByRole('button', { name: 'Ver detalles de la conversación' })
    const composer = page.getByRole('textbox', { name: 'Escribe un mensaje…' })
    await expect(dashboardHeader).toBeVisible()
    await expect(conversationHeader).toBeVisible()

    await composer.click()
    await setMockKeyboardInset(page, 280)
    await expect(dashboardHeader).toBeHidden()
    await expect(conversationHeader).toBeVisible()

    await setMockKeyboardInset(page, 0)
    await expect(dashboardHeader).toBeVisible()
    await expect(conversationHeader).toBeVisible()

    await page.setViewportSize({ width: 768, height: 1024 })
    await page.goto(`${baseURL}/dashboard/chats`, { waitUntil: 'domcontentloaded' })
    await page.getByRole('button', { name: 'Conversación con Contacto móvil' }).click()
    await page.getByRole('textbox', { name: 'Escribe un mensaje…' }).click()
    await setMockKeyboardInset(page, 320)
    await expect(page.getByTestId('dashboard-mobile-header')).toBeVisible()
  })

  test.describe('Interacción táctil de mensajes', () => {
    test.use({ hasTouch: true })

    test('Chats móvil selecciona por pulsación larga y adapta las acciones y el compositor', async ({ page }) => {
      test.setTimeout(60_000)
      await page.setViewportSize({ width: 375, height: 812 })
      await authenticate(page)
      await page.goto(`${baseURL}/dashboard/chats`, { waitUntil: 'domcontentloaded' })
      await page.getByRole('button', { name: 'Conversación con Contacto móvil' }).click()

      await expect(page.getByText('Mensaje enviado para acciones', { exact: true })).toBeVisible()
      await expect(page.getByRole('button', { name: 'Más acciones del mensaje' })).toHaveCount(0)

      const selectedMessage = page.locator('[data-whatsapp-message-id="wa-out-1"] [role="group"]')
      await selectedMessage.dispatchEvent('pointerdown', { pointerType: 'touch', clientX: 180, clientY: 420, button: 0 })
      await page.waitForTimeout(550)
      await selectedMessage.dispatchEvent('pointerup', { pointerType: 'touch', clientX: 180, clientY: 420, button: 0 })

      const selectionMenu = page.getByRole('menu', { name: 'Acciones del mensaje seleccionado' })
      await expectInsideVisualViewport(page, selectionMenu)
      await expect(selectionMenu.getByRole('menuitem', { name: 'Responder' })).toBeVisible()
      await expect(selectionMenu.getByRole('menuitem', { name: 'Eliminar para todos' })).toBeVisible()

      await selectionMenu.getByRole('menuitem', { name: 'Reenviar' }).click()
      const forwardDialog = page.getByRole('dialog', { name: 'Reenviar mensaje' })
      await expectInsideVisualViewport(page, forwardDialog)
      await expect(forwardDialog.getByRole('textbox', { name: 'Buscar destino de reenvío' })).toBeVisible()
      await page.getByRole('button', { name: 'Cerrar reenvío' }).click()

      await selectedMessage.dispatchEvent('pointerdown', { pointerType: 'touch', clientX: 180, clientY: 420, button: 0 })
      await page.waitForTimeout(550)
      await selectedMessage.dispatchEvent('pointerup', { pointerType: 'touch', clientX: 180, clientY: 420, button: 0 })
      await selectionMenu.getByRole('menuitem', { name: 'Información del mensaje' }).click()
      const infoDialog = page.getByRole('dialog', { name: 'Información del mensaje' })
      await expectInsideVisualViewport(page, infoDialog)
      await expect(infoDialog.getByText('Entregado')).toBeVisible()
      await expect(infoDialog.getByText('Leído')).toBeVisible()
      await page.getByRole('button', { name: 'Cerrar información del mensaje' }).click()

      const composer = page.getByRole('textbox', { name: 'Escribe un mensaje…' })
      await expect(page.getByRole('button', { name: 'Abrir selector de emojis' })).toBeVisible()
      const attachments = page.getByRole('button', { name: 'Adjuntar archivo' })
      await attachments.click()
      await expectInsideVisualViewport(page, page.getByRole('menuitem', { name: 'Tomar una foto' }))
      await page.keyboard.press('Escape')
      await expect(attachments).toBeFocused()
      await page.setViewportSize({ width: 412, height: 812 })
      await expect(page.getByRole('button', { name: 'Tomar una foto' })).toBeVisible()
      await composer.fill('Hola desde móvil')
      await expect(page.getByRole('button', { name: 'Tomar una foto' })).toHaveCount(0)
      await expect(page.getByRole('button', { name: 'Enviar mensaje' })).toBeVisible()

      await composer.fill('')
      await selectedMessage.dispatchEvent('pointerdown', { pointerType: 'touch', clientX: 180, clientY: 420, button: 0 })
      await page.waitForTimeout(550)
      await selectedMessage.dispatchEvent('pointerup', { pointerType: 'touch', clientX: 180, clientY: 420, button: 0 })
      await expect(selectionMenu).toBeVisible()
      await page.goBack()
      await expect(selectionMenu).toHaveCount(0)
      await expect(page.getByRole('button', { name: 'Ver detalles de la conversación' })).toBeVisible()
    })
  })

  test('Chats adapta la bandeja al espacio disponible y conserva la lectura al redimensionar', async ({ page }, testInfo) => {
    test.skip(!useMockSession, 'Utiliza conversaciones y dispositivos simulados')
    test.setTimeout(90_000)
    await page.setViewportSize({ width: 1670, height: 940 })
    await authenticate(page)
    const sample = [
      ['Carolina Mejía', '¡Perfecto! Nos vemos el sábado.'],
      ['Gabriel Pérez', '¿Aún hay cupos disponibles para mañana?'],
      ['Equipo de diseño', 'María · Propuesta de portada'],
      ['Daniela Villanueva', 'Te envié las fotos del taller.'],
      ['Marcos Saavedra', 'Muchísimas gracias por el apoyo.'],
      ['Mónica Ríos', 'Está confirmado.'],
      ['Eduardo Paredes', '¿Me compartes la ubicación?'],
      ['Ana Lucía Reyes', 'Quedamos a las seis.'],
      ['Andrés Fuentes', 'Confirmo mi asistencia.'],
      ['Mariela Cano', 'Te escribo por el curso de fotografía.'],
      ['Natalia Torres', '¡Qué bonita quedó la portada!'],
    ]
    const now = Date.now()
    const chats = Array.from({ length: 80 }, (_, index) => ({
      id: 'chat-' + (index + 1), jid: (51999999999 - index) + '@s.whatsapp.net',
      device_id: 'device-1', device_name: 'Recepción', name: sample[index % sample.length][0] + (index >= sample.length ? ' ' + index : ''),
      last_message: sample[index % sample.length][1], last_message_at: new Date(now - (index * 50 + 2) * 60000).toISOString(),
      unread_count: index === 1 ? 3 : index === 3 ? 1 : 0,
    }))
    await page.route(/\/api\/chats(\?.*)?$/, route => route.fulfill({ json: { success: true, chats, total: chats.length } }))
    await page.route(/\/api\/chats\/chat-1(\?.*)?$/, route => route.fulfill({ json: { ...mockApiPayload(new URL(baseURL + "/api/chats/chat-1")), chat: chats[0] } }))
    const messages = [
      'Hola, buenas tardes. Quería saber si todavía hay cupos para el taller de fotografía de este sábado.',
      'Me interesa participar con una amiga.',
      '¡Hola, Carolina! Sí, todavía tenemos cupos disponibles.',
      'El taller empieza a las 9 a. m. y termina a la 1 p. m. Incluye una salida al parque y una sesión para revisar las fotos en grupo.',
      '¡Qué bueno! ¿Necesitamos llevar una cámara profesional?',
      'Pueden participar con la cámara del celular. Lo importante es tener batería suficiente y espacio para guardar las fotos.',
      '¡Genial! Entonces reserva dos lugares, por favor 😊',
      'Listo, las esperamos a las dos.',
      chats[0].last_message,
    ].map((body, i) => ({
      id: 'visual-' + i, message_id: 'wa-' + i, account_id: 'account-responsive', chat_id: 'chat-1', device_id: 'device-1',
      body, from_jid: chats[0].jid, is_from_me: [2, 3, 5, 7].includes(i), message_type: 'text', is_read: true, status: 'read',
      timestamp: new Date(now - (10 - i) * 60000).toISOString(), created_at: new Date(now - (10 - i) * 60000).toISOString(),
    }))
    await page.route(/\/api\/chats\/chat-1\/messages(\?.*)?$/, route => route.fulfill({ json: { success: true, messages } }))
    await page.goto(baseURL + '/dashboard/chats', { waitUntil: 'domcontentloaded' })
    const row = page.locator('[data-chat-row-id="chat-1"]')
    const divider = page.getByRole('separator', { name: 'Cambiar ancho de la lista de chats' })
    const viewport = page.locator('[data-chat-messages-viewport]')
    const toolbar = page.locator('[data-chat-list-header]')
    const fits = (element: Locator) => element.evaluate(node => node.scrollWidth <= node.clientWidth + 1)
    await row.click()
    await expect(viewport.getByText(chats[0].last_message)).toBeVisible()
    await page.evaluate(() => document.fonts.ready)
    await expect(row).toHaveCSS('height', '76px')
    await expect(row.locator('h3')).toHaveCSS('font-size', '16px')
    await expect(row).toHaveAttribute('aria-current', 'true')
    const capture = async (name: string) => {
      if (captureVisuals) await page.screenshot({ path: testInfo.outputPath(name + '.png'), animations: 'disabled' })
    }
    await capture('escritorio')
    const shortReply = viewport.locator('[data-whatsapp-message-id="wa-7"]')
    const shortBubble = shortReply.locator('[data-chat-bubble]')
    await shortBubble.hover()
    const react = shortReply.getByRole('button', { name: 'Reaccionar al mensaje' })
    await expect(react).toHaveCSS('pointer-events', 'auto')
    const bubbleBox = (await shortBubble.boundingBox())!
    const reactBox = (await react.boundingBox())!
    expect(reactBox.x + reactBox.width).toBeLessThanOrEqual(bubbleBox.x)
    expect(bubbleBox.height).toBeLessThanOrEqual(36)
    await expect(shortBubble.locator('[data-chat-stamp="inline"]')).toContainText(/\d{2}:\d{2}/)
    await expect(shortBubble.getByLabel('Leído en WhatsApp')).toBeVisible()
    await page.mouse.move(0, 0)
    const initialWidth = Number(await divider.getAttribute('aria-valuenow'))
    expect(initialWidth).toBeGreaterThan(360)
    await divider.press('Home')
    await expect(divider).toHaveAttribute('aria-valuenow', '320')
    await expect.poll(() => fits(toolbar)).toBe(true)
    await capture('estrecha')
    await divider.press('Enter')
    await expect(divider).toHaveAttribute('aria-valuenow', String(initialWidth))
    await row.hover()
    await row.getByRole('button', { name: /^Acciones para/ }).click()
    await expectInsideVisualViewport(page, page.getByRole('menuitem', { name: 'Abrir conversación' }))
    await page.keyboard.press('Escape')
    await expect(row.getByRole('button', { name: /^Acciones para/ })).toBeFocused()
    for (const width of [1440, 1280, 1024, 768, 375, 320]) {
      await page.setViewportSize({ width, height: 820 })
      await expect(viewport).toBeVisible()
      await expect.poll(() => fits(viewport)).toBe(true)
      await expect.poll(() => viewport.locator('[data-chat-message-text]').evaluateAll(blocks => {
        if (!blocks.length) return ['No hay burbujas de texto']
        return blocks.flatMap((block, index) => {
          const stamp = block.querySelector('[data-chat-stamp]')?.getBoundingClientRect()
          const menu = block.closest('[data-chat-direction]')?.querySelector('button[aria-haspopup="menu"]')?.getBoundingClientRect()
          const overlaps = (a: DOMRect, b: DOMRect) =>
            a.left < b.right - 1 && a.right > b.left + 1 && a.top < b.bottom - 1 && a.bottom > b.top + 1
          if (!stamp || (menu && overlaps(stamp, menu))) return [index + ': metadatos']
          const range = document.createRange()
          range.selectNodeContents(block.firstElementChild!)
          return Array.from(range.getClientRects()).flatMap(line =>
            overlaps(line, stamp) ? [index + ': hora'] : menu && overlaps(line, menu) ? [index + ': menú'] : [])
        })
      })).toEqual([])
      await expect(page.getByRole('button', { name: 'Adjuntar archivo' })).toBeVisible()
      if (width === 375 || width === 1280) await capture('chat-' + width)
    }
    await page.getByRole('button', { name: 'Volver a la lista de chats' }).click()
    await expect(row).toBeVisible()
    await expect.poll(() => fits(toolbar)).toBe(true)
    await capture('lista-320')
    await page.setViewportSize({ width: 375, height: 812 })
    await capture('lista-375')
  })

  test('Chats escritorio conserva sus acciones por mensaje y el compositor amplio', async ({ page }) => {
    test.setTimeout(60_000)
    await page.setViewportSize({ width: 1440, height: 900 })
    await authenticate(page)
    await page.goto(`${baseURL}/dashboard/chats`, { waitUntil: 'domcontentloaded' })
    await page.getByRole('button', { name: 'Conversación con Contacto móvil' }).click()

    await expect(page.getByText('Mensaje enviado para acciones', { exact: true })).toBeVisible()
    // Each of the seven fixtures (including both PDFs) must expose exactly one action menu.
    const rows = page.locator('[data-chat-message-id]')
    await expect(rows).toHaveCount(7)
    for (const row of await rows.all()) {
      await expect(row.getByRole('button', { name: 'Más acciones del mensaje' })).toHaveCount(1)
    }
    await expect(page.getByRole('button', { name: 'Adjuntar archivo' })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Abrir selector de emojis' })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Tomar una foto' })).toHaveCount(0)
    await expect(page.getByRole('menu', { name: 'Acciones del mensaje seleccionado' })).toHaveCount(0)
  })

  test('WhatsApp conserva emoji y payload en Chats, Contactos, Programas, Leads y Eventos', async ({ page }) => {
    test.skip(!useMockSession, 'Esta matriz usa API y WebSocket simulados')
    test.setTimeout(360_000)
    await page.setViewportSize({ width: 1440, height: 900 })
    await authenticate(page)

    await page.route('**/api/messages/send', route => {
      const body = route.request().postDataJSON()
      return route.fulfill({ json: { success: true, operation_id: body.client_operation_id, message: {
        id: 'sent-' + body.client_operation_id, message_id: 'wa-' + body.client_operation_id,
        account_id: 'account-responsive', device_id: body.device_id, chat_id: body.chat_id, is_from_me: true,
        message_type: 'text', body: body.body, status: 'sent', timestamp: new Date().toISOString(),
      } } })
    })

    for (const surface of whatsappParitySurfaces) {
      await test.step(surface.name, async () => {
        const reactions = await installReactionMutationMock(page)
        await openWhatsAppParitySurface(page, surface)
        const insertedEmoji = await insertComposerEmoji(page)
        const sendRequest = page.waitForRequest(request => request.method() === 'POST' && new URL(request.url()).pathname === '/api/messages/send')
        await page.getByRole('button', { name: 'Enviar mensaje', exact: true }).click()
        expect((await sendRequest).postDataJSON()).toMatchObject({
          chat_id: 'chat-1',
          device_id: 'device-1',
          to: '51999999999@s.whatsapp.net',
          body: insertedEmoji,
        })

        const sentId = (await sendRequest).postDataJSON().client_operation_id
        await expect(page.locator(`[data-whatsapp-message-id="wa-${sentId}"]`)).toBeVisible()
        const textMessage = await reactWithQuickEmoji(page, 'wa-in-1', '👍')
        await expect.poll(() => reactions.requests.length).toBe(1)
        expect(reactions.requests[0]).toMatchObject({
          chat_id: 'chat-1',
          target_message_id: 'wa-in-1',
          emoji: '👍',
          operation_id: expect.any(String),
        })
        await expect(textMessage.getByRole('button', { name: 'Ver quién reaccionó con 👍' })).toHaveCount(1)
      })
    }
  })

  test('WhatsApp reconcilia reacciones de texto, media, sticker y emoji sin duplicar ni perder rollback', async ({ page }) => {
    test.skip(!useMockSession, 'Esta matriz usa API y WebSocket simulados')
    test.setTimeout(120_000)
    await page.setViewportSize({ width: 1440, height: 900 })
    const webSocket = await authenticate(page)
    const reactions = await installReactionMutationMock(page)
    await page.goto(`${baseURL}/dashboard/chats`, { waitUntil: 'domcontentloaded' })
    await page.getByRole('button', { name: 'Conversación con Contacto móvil' }).click()
    await expect(page.locator('[data-whatsapp-message-id="wa-emoji-1"]')).toBeVisible({ timeout: 30_000 })

    const rightClickMessage = page.locator('[data-whatsapp-message-id="wa-in-1"]')
    await rightClickMessage.scrollIntoViewIfNeeded()
    const rightClickTarget = rightClickMessage.getByText('Mensaje recibido para seleccionar', { exact: true })
    const rightClickBox = await rightClickTarget.boundingBox()
    expect(rightClickBox).not.toBeNull()
    const rightClickPosition = { x: Math.min(36, rightClickBox!.width / 2), y: Math.min(28, rightClickBox!.height / 2) }
    const rightClickPoint = { x: rightClickBox!.x + rightClickPosition.x, y: rightClickBox!.y + rightClickPosition.y }
    await rightClickTarget.click({ button: 'right', position: rightClickPosition })
    const pointerMenu = page.locator('[data-chat-overlay="message-menu"]')
    await expectInsideVisualViewport(page, pointerMenu)
    const pointerMenuBox = await pointerMenu.boundingBox()
    expect(pointerMenuBox).not.toBeNull()
    expect(Math.abs(pointerMenuBox!.x - rightClickPoint.x)).toBeLessThanOrEqual(2)
    expect(Math.min(
      Math.abs(pointerMenuBox!.y - rightClickPoint.y),
      Math.abs(pointerMenuBox!.y + pointerMenuBox!.height - rightClickPoint.y),
    )).toBeLessThanOrEqual(2)
    await page.keyboard.press('Escape')
    await expect(pointerMenu).toBeHidden()
    await expect(rightClickMessage.getByRole('button', { name: 'Más acciones del mensaje' })).toBeFocused()

    const keyboardControls = await openQuickReactions(page, 'wa-in-1', true)
    await page.keyboard.press('Escape')
    await expect(keyboardControls.toolbar).toBeHidden()
    await expect(keyboardControls.moreActions).toBeFocused()

    const matrix = [
      { messageId: 'wa-in-1', emoji: '👍' },
      { messageId: 'wa-image-1', emoji: '❤️' },
      { messageId: 'wa-sticker-1', emoji: '😂' },
      { messageId: 'wa-emoji-1', emoji: '😮' },
    ]
    for (const item of matrix) {
      const before = reactions.requests.length
      const message = await reactWithQuickEmoji(page, item.messageId, item.emoji)
      await expect.poll(() => reactions.requests.length).toBe(before + 1)
      expect(reactions.requests.at(-1)).toMatchObject({
        chat_id: 'chat-1',
        target_message_id: item.messageId,
        emoji: item.emoji,
        operation_id: expect.any(String),
      })
      await expect(message.getByRole('button', { name: `Ver quién reaccionó con ${item.emoji}` })).toHaveCount(1)
    }

    await expect.poll(() => webSocket?.clientMessages.some(message => message.includes('subscribe_chat')) || false).toBe(true)
    const textRequest = reactions.requests.find(request => request.target_message_id === 'wa-in-1')!
    const echo = {
      type: 'message_reaction',
      data: {
        chat_id: 'chat-1',
        target_message_id: 'wa-in-1',
        sender_jid: '__clarin_self__',
        sender_name: 'Tú',
        emoji: '👍',
        is_from_me: true,
        removed: false,
        timestamp: new Date().toISOString(),
        operation_id: textRequest.operation_id,
        provider: 'whatsapp_web',
      },
    }
    webSocket!.send(echo)
    webSocket!.send(echo)
    const textMessage = page.locator('[data-whatsapp-message-id="wa-in-1"]')
    await expect(textMessage.getByRole('button', { name: 'Ver quién reaccionó con 👍' })).toHaveCount(1)

    const beforeChange = reactions.requests.length
    await reactWithQuickEmoji(page, 'wa-in-1', '❤️')
    await expect.poll(() => reactions.requests.length).toBe(beforeChange + 1)
    await expect(textMessage.getByRole('button', { name: 'Ver quién reaccionó con ❤️' })).toHaveCount(1)
    await expect(textMessage.getByRole('button', { name: 'Ver quién reaccionó con 👍' })).toHaveCount(0)

    const beforeRemoval = reactions.requests.length
    const { toolbar } = await openQuickReactions(page, 'wa-in-1')
    await toolbar.getByRole('button', { name: 'Quitar reacción ❤️' }).click()
    await expect.poll(() => reactions.requests.length).toBe(beforeRemoval + 1)
    expect(reactions.requests.at(-1)).toMatchObject({ target_message_id: 'wa-in-1', emoji: '' })
    await expect(textMessage.getByRole('button', { name: 'Ver quién reaccionó con ❤️' })).toHaveCount(0)

    const imageMessage = page.locator('[data-whatsapp-message-id="wa-image-1"]')
    const releaseFailure = reactions.deferFailure('WhatsApp rechazó la reacción simulada')
    const beforeFailure = reactions.requests.length
    await reactWithQuickEmoji(page, 'wa-image-1', '😂')
    await expect.poll(() => reactions.requests.length).toBe(beforeFailure + 1)
    await expect(imageMessage.getByRole('button', { name: 'Ver quién reaccionó con 😂' })).toHaveCount(1)
    await expect(imageMessage.getByRole('button', { name: 'Ver quién reaccionó con 🙏' })).toHaveCount(1)
    releaseFailure()
    await expect(page.getByText('WhatsApp rechazó la reacción simulada', { exact: true })).toBeVisible()
    await expect(imageMessage.getByRole('button', { name: 'Ver quién reaccionó con ❤️' })).toHaveCount(1)
    await expect(imageMessage.getByRole('button', { name: 'Ver quién reaccionó con 😂' })).toHaveCount(0)
    await expect(imageMessage.getByRole('button', { name: 'Ver quién reaccionó con 🙏' })).toHaveCount(1)

    const emojiMessage = page.locator('[data-whatsapp-message-id="wa-emoji-1"]')
    const releaseFirstIntent = reactions.deferSuccess()
    const beforeRapidChange = reactions.requests.length
    await reactWithQuickEmoji(page, 'wa-emoji-1', '👍')
    await expect.poll(() => reactions.requests.length).toBe(beforeRapidChange + 1)
    await reactWithQuickEmoji(page, 'wa-emoji-1', '😂')
    expect(reactions.requests).toHaveLength(beforeRapidChange + 1)
    await expect(emojiMessage.getByRole('button', { name: 'Ver quién reaccionó con 😂' })).toHaveCount(1)
    releaseFirstIntent()
    await expect.poll(() => reactions.requests.length).toBe(beforeRapidChange + 2)
    expect(reactions.requests.at(-1)).toMatchObject({ target_message_id: 'wa-emoji-1', emoji: '😂' })
    await expect(emojiMessage.getByRole('button', { name: 'Ver quién reaccionó con 😂' })).toHaveCount(1)
  })

  test.describe('WhatsApp táctil', () => {
    test.use({ hasTouch: true })
    test('WhatsApp móvil mantiene acciones táctiles y permite reaccionar por pulsación larga', async ({ page }) => {
      test.skip(!useMockSession, 'Esta prueba usa API simulada')
      test.setTimeout(60_000)
      await page.setViewportSize({ width: 375, height: 812 })
      await authenticate(page)
      const reactions = await installReactionMutationMock(page)
      await page.goto(`${baseURL}/dashboard/chats`, { waitUntil: 'domcontentloaded' })
      await page.getByRole('button', { name: 'Conversación con Contacto móvil' }).click()

      const stickerMessage = page.locator('[data-whatsapp-message-id="wa-sticker-1"]')
      const touchSurface = stickerMessage.locator('[role="group"]').first()
      await touchSurface.dispatchEvent('pointerdown', { pointerType: 'touch', clientX: 190, clientY: 430, button: 0 })
      await page.waitForTimeout(550)
      await touchSurface.dispatchEvent('pointerup', { pointerType: 'touch', clientX: 190, clientY: 430, button: 0 })
      const menu = page.getByRole('menu', { name: 'Acciones del mensaje seleccionado' })
      await expectInsideVisualViewport(page, menu)
      await menu.getByRole('button', { name: 'Reaccionar con 👍' }).click()
      await expect.poll(() => reactions.requests.length).toBe(1)
      expect(reactions.requests[0]).toMatchObject({ target_message_id: 'wa-sticker-1', emoji: '👍' })
      await expect(stickerMessage.getByRole('button', { name: 'Ver quién reaccionó con 👍' })).toHaveCount(1)
    })
  })

  test('Contactos conserva el corte medido 979/980 y reserva 480 px para la conversación', async ({ page }) => {
    test.skip(!useMockSession, 'Esta prueba usa API simulada')
    test.setTimeout(90_000)
    await page.setViewportSize({ width: 979, height: 818 })
    await authenticate(page)
    const contactsSurface = whatsappParitySurfaces.find(surface => surface.name === 'Contactos')!
    await openWhatsAppParitySurface(page, contactsSurface)
    await expect(page.getByRole('button', { name: 'Volver al detalle' })).toBeVisible()
    await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(1)
    await page.getByRole('button', { name: 'Volver al detalle' }).click()

    await page.setViewportSize({ width: 980, height: 818 })
    const resolveRequest = page.waitForRequest(request => request.method() === 'GET' && new URL(request.url()).pathname.startsWith('/api/chats/resolve-whatsapp/'))
    await page.getByRole('button', { name: 'Enviar mensaje a Contacto móvil' }).click()
    await resolveRequest
    await expect(page.getByRole('textbox', { name: 'Escribe un mensaje…' })).toBeVisible({ timeout: 30_000 })
    const conversation = page.getByRole('region', { name: 'Conversación' })
    await expect(conversation).toBeVisible()
    const measuredAt980 = await conversation.evaluate(element => element.parentElement?.getBoundingClientRect().width || 0)
    expect(measuredAt980).toBeLessThan(980)
    await expect(page.getByRole('button', { name: 'Volver al detalle' })).toBeVisible()

    // The operational shell owns a quiet border, so a 980 px viewport leaves
    // slightly less than 980 px of measured workspace. Grow only that delta
    // and assert the real container threshold, rather than inferring it from
    // window.innerWidth.
    const viewportForMeasured980 = 980 + Math.ceil(980 - measuredAt980)
    await page.setViewportSize({ width: viewportForMeasured980, height: 818 })
    await expect.poll(() => conversation.evaluate(element => element.parentElement?.getBoundingClientRect().width || 0)).toBeGreaterThanOrEqual(980)
    await expect(page.getByRole('button', { name: 'Volver al detalle' })).toHaveCount(0)
    await expect(page.getByRole('region', { name: 'Detalle CRM' })).toBeVisible()
    const conversationBox = await conversation.boundingBox()
    expect(conversationBox?.width).toBeGreaterThanOrEqual(480)
    await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(1)
  })

  test('Chats muestra el formato fuera del texto en mensaje y pie de adjunto', async ({ page }) => {
    test.setTimeout(120_000)
    await page.setViewportSize({ width: 320, height: 568 })
    await authenticate(page)
    await page.goto(`${baseURL}/dashboard/chats`, { waitUntil: 'domcontentloaded' })
    await page.getByRole('button', { name: 'Conversación con Contacto móvil' }).click()

    const composer = page.getByRole('textbox', { name: 'Escribe un mensaje…' })
    await composer.click()
    await setMockKeyboardInset(page, 220)
    await selectAllEditableText(composer, 'Mensaje para dar formato')

    const toolbar = page.getByRole('toolbar', { name: 'Formato de texto' })
    await expectToolbarOutsideEditor(page, toolbar, composer)
    await page.getByRole('button', { name: 'Negrita, Ctrl+B' }).click()
    await expect(toolbar).toBeHidden()
    await expect.poll(() => composer.evaluate(element => element.innerHTML)).toContain('<strong>Mensaje para dar formato</strong>')

    await page.locator('input[type="file"]').nth(1).setInputFiles({
      name: 'prueba.txt',
      mimeType: 'text/plain',
      buffer: Buffer.from('archivo de prueba'),
    })
    const caption = page.getByRole('textbox', { name: 'Agregar descripción...' })
    await expect(caption).toBeVisible()
    await selectAllEditableText(caption, 'Descripción del archivo')
    await expectToolbarOutsideEditor(page, toolbar, caption)
    await page.keyboard.press('Escape')
    await expect(toolbar).toBeHidden()

    await page.setViewportSize({ width: 1440, height: 900 })
    await page.goto(`${baseURL}/dashboard/chats`, { waitUntil: 'domcontentloaded' })
    await page.getByRole('button', { name: 'Conversación con Contacto móvil' }).click()
    const desktopComposer = page.getByRole('textbox', { name: 'Escribe un mensaje…' })
    await selectAllEditableText(desktopComposer, 'Formato en escritorio')
    await expectToolbarOutsideEditor(page, toolbar, desktopComposer)
  })

  test('Programas importación revisa el conflicto y conserva el archivo al cambiar de tamaño', async ({ page }, testInfo) => {
    test.setTimeout(90_000)
    test.skip(!useMockSession, 'La transferencia usa únicamente datos sintéticos en esta prueba')
    await page.setViewportSize({ width: 1440, height: 900 })
    await authenticate(page)
    const portable = { version: 1, records: [{ kind: 'program', id: 'portable-program' }], signature: 'synthetic-installation-signature' }
    const requests: Array<{ path: string; body: Record<string, unknown> }> = []
    const summary = { create: 4, update: 0, unchanged: 2, conflicts: 1 }
    await page.route('**/api/programs/transfer/**', async route => {
      const path = new URL(route.request().url()).pathname
      const body = route.request().postDataJSON() as Record<string, unknown>
      requests.push({ path, body })
      if (path.endsWith('/preview')) {
        await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({
          token: 'synthetic-preview', program_name: 'Programa de prueba', summary,
          conflicts: [{ key: 'attendance-status', kind: 'attendance', label: 'Asistencia de Ana', field: 'status', local: 'present', incoming: 'absent' }],
          items: [{ action: 'create', kind: 'session', label: 'Clase importada' }],
        }) })
        return
      }
      expect(path).toBe('/api/programs/transfer/confirm')
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({
        program_id: 'program-1', summary: { ...summary, conflicts: 0 },
      }) })
    })
    await page.goto(`${baseURL}/dashboard/programs`, { waitUntil: 'domcontentloaded' })
    const trigger = page.getByRole('button', { name: 'Importar programa', exact: true })
    await trigger.click()
    const dialog = page.getByRole('dialog', { name: 'Importar programa', exact: true })
    await expectInsideVisualViewport(page, dialog)
    await dialog.getByLabel('Archivo de programa', { exact: true }).setInputFiles({
      name: 'programa.clarin-program.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(portable)),
    })
    await expect(dialog.getByText('Seleccionado: programa.clarin-program.json')).toBeVisible()
    await dialog.getByRole('button', { name: 'Generar vista previa', exact: true }).click()
    await expect(dialog.getByRole('heading', { name: /Vista previa/ })).toBeVisible()
    await expect(dialog.getByText('Presente', { exact: true })).toBeVisible()
    await expect(dialog.getByText('Ausente', { exact: true })).toBeVisible()
    expect(requests.map(request => request.path)).toEqual(['/api/programs/transfer/preview'])
    const confirm = dialog.getByRole('button', { name: 'Confirmar importación', exact: true })
    await expect(confirm).toBeDisabled()
    await expectInsideVisualViewport(page, confirm)
    await page.setViewportSize({ width: 375, height: 667 })
    await expect(dialog).toBeHidden()
    await page.setViewportSize({ width: 1440, height: 900 })
    await expect(dialog).toBeVisible()
    await expect(dialog.getByText('Seleccionado: programa.clarin-program.json')).toBeVisible()
    await expect(confirm).toBeDisabled()
    const keepLocal = dialog.getByRole('radio', { name: 'Conservar el dato local', exact: true })
    await keepLocal.focus()
    await keepLocal.press('Space')
    await expect(confirm).toBeEnabled()
    await confirm.click()
    await expect(dialog.getByRole('status')).toHaveText(/Importación finalizada/)
    expect(requests).toEqual([
      { path: '/api/programs/transfer/preview', body: { file: portable } },
      { path: '/api/programs/transfer/confirm', body: { file: portable, token: 'synthetic-preview', decisions: { 'attendance-status': 'local' } } },
    ])
    await expect(dialog.getByRole('link', { name: 'Ver programa' })).toHaveAttribute('href', '/dashboard/programs/program-1')
    if (captureVisuals) await page.screenshot({ path: testInfo.outputPath('programa-transferencia-confirmada.png') })
    await dialog.getByRole('button', { name: 'Cerrar', exact: true }).click()
    await expect(dialog).toBeHidden()
    await expect(trigger).toBeFocused()
  })

  test('Programas experiencia compacta integra filtros y retira Eros solamente de Programas', async ({ page }, testInfo) => {
    test.setTimeout(120_000)
    await page.setViewportSize({ width: 539, height: 655 })
    await authenticate(page)
    await page.goto(`${baseURL}/dashboard/programs`, { waitUntil: 'domcontentloaded' })
    const search = page.getByRole('textbox', { name: 'Buscar programas' })
    const scope = page.getByRole('button', { name: 'Estado de programas: Activos' })
    for (const width of [539, 375, 320]) {
      await page.setViewportSize({ width, height: 655 })
      await expect(scope).toBeVisible()
      const inputBox = (await search.boundingBox())!
      const scopeBox = (await scope.boundingBox())!
      expect(Math.abs(inputBox.y - scopeBox.y)).toBeLessThanOrEqual(2)
      expect(scopeBox.height).toBeGreaterThanOrEqual(44)
      expect(inputBox.width).toBeGreaterThan(100)
      await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(1)
      if (captureVisuals) await page.screenshot({ path: testInfo.outputPath(`programas-filtro-${width}.png`) })
    }
    await scope.press('ArrowDown')
    const menu = page.getByRole('listbox', { name: 'Estado de programas' })
    await expectInsideVisualViewport(page, menu)
    await menu.press('ArrowDown')
    const completedRequest = page.waitForRequest(request => new URL(request.url()).pathname === '/api/programs' && new URL(request.url()).searchParams.get('status') === 'completed')
    await menu.press('Enter')
    await completedRequest
    await expect(page.getByRole('button', { name: 'Estado de programas: Completados' })).toBeFocused()
    for (const route of ['/dashboard/programs', '/dashboard/programs/program-1', '/dashboard/programs/courses']) {
      await page.goto(`${baseURL}${route}`, { waitUntil: 'domcontentloaded' })
      await expect(page.getByRole('button', { name: /Abrir Eros|Cerrar Eros/ })).toHaveCount(0)
      await page.keyboard.press('Control+i')
      await expect(page.getByRole('button', { name: /Cerrar Eros/ })).toHaveCount(0)
    }
    await page.goto(`${baseURL}/dashboard/programs/program-1`, { waitUntil: 'domcontentloaded' })
    for (const width of [539, 375, 320]) {
      await page.setViewportSize({ width, height: 655 })
      const participantSearch = page.getByRole('textbox', { name: 'Buscar participante por nombre o teléfono' })
      const participantScope = page.getByRole('button', { name: 'Estado de participantes: Activos 6' })
      await expect(participantScope).toBeVisible()
      const inputBox = (await participantSearch.boundingBox())!
      const scopeBox = (await participantScope.boundingBox())!
      expect(Math.abs(inputBox.y - scopeBox.y)).toBeLessThanOrEqual(2)
      expect(inputBox.width).toBeGreaterThan(80)
      await expect(page.getByRole('tablist', { name: 'Estado de participantes' })).toHaveCount(0)
      if (captureVisuals) await page.screenshot({ path: testInfo.outputPath(`participantes-filtro-${width}.png`) })
    }
    await page.setViewportSize({ width: 840, height: 655 })
    await expect(page.getByRole('tablist', { name: 'Estado de participantes' })).toBeVisible()
    await expect(page.getByRole('button', { name: /Abrir Eros/ })).toHaveCount(0)
    await page.goto(`${baseURL}/dashboard/contacts`, { waitUntil: 'domcontentloaded' })
    await expect(page.getByTestId('dashboard-mobile-header').getByRole('button', { name: 'Abrir Eros', exact: true })).toBeVisible()
  })

  test('Programas móvil permite consultar grupos y conserva la administración en escritorio', async ({ page }) => {
    test.setTimeout(60_000)
    await page.setViewportSize({ width: 320, height: 568 })
    await authenticate(page)
    await page.goto(`${baseURL}/dashboard/programs`, { waitUntil: 'domcontentloaded' })
    const mobileCreateButton = page.getByRole('button', { name: 'Nuevo', exact: true })
    await expect(mobileCreateButton).toHaveCount(0)
    await expect(page.getByText('Salud general', { exact: true })).toHaveCount(0)
    await expect(page.getByTitle('Cuadrícula')).toHaveCount(0)
    await expect(page.getByText('Programa móvil QA', { exact: true })).toBeVisible()
    await expect(page.getByRole('link', { name: 'Administrar cursos' })).toHaveCount(0)
    await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(1)

    await page.setViewportSize({ width: 1440, height: 900 })
    await expect(page.getByRole('button', { name: 'Nuevo grupo' })).toBeVisible()
    await expect(page.getByText('Salud general', { exact: true })).toBeVisible()
    await expect(page.getByTitle('Cuadrícula')).toBeVisible()
    await expect(page.getByRole('link', { name: 'Administrar cursos' })).toBeVisible()
  })

  test('Chats móvil mueve los filtros secundarios a una superficie completa', async ({ page }) => {
    await page.setViewportSize({ width: 375, height: 812 })
    await authenticate(page)
    await page.goto(`${baseURL}/dashboard/chats`, { waitUntil: 'domcontentloaded' })
    await expect(page.getByRole('button', { name: 'Nuevo chat' })).toBeVisible()
    await expect(page.getByRole('button', { name: 'No leídos', exact: true })).toBeVisible()
    await page.getByRole('button', { name: /Abrir filtros de chats/ }).click()
    const dialog = page.getByRole('dialog', { name: 'Filtros de chats' })
    await expectInsideVisualViewport(page, dialog)
    await expect(dialog.getByRole('button', { name: 'Solo no leídos' })).toHaveCount(0)
    await expect(dialog.getByRole('button', { name: 'Con reacción' })).toBeVisible()
  })

  test('Contactos móvil integra el orden en filtros y usa acciones a pantalla completa', async ({ page }) => {
    await page.setViewportSize({ width: 375, height: 812 })
    await authenticate(page)
    await page.goto(`${baseURL}/dashboard/contacts`, { waitUntil: 'domcontentloaded' })
    await expect(page.locator('#contacts-mobile-sort')).toHaveCount(0)

    await page.getByRole('button', { name: /Abrir filtros y orden/ }).click()
    await expect(page.locator('#contacts-mobile-sort')).toBeVisible()
    await page.getByRole('button', { name: 'Cerrar filtros y orden' }).click()

    await page.getByTitle('Más acciones').click()
    const actions = page.getByRole('dialog', { name: 'Más acciones de contactos' })
    await expectInsideVisualViewport(page, actions)
    const box = await actions.boundingBox()
    expect(box?.height).toBeGreaterThanOrEqual(790)
    await expect(page.getByText('Herramientas', { exact: true })).toBeVisible()
  })

  test('La ficha canónica permite editar todos los datos del contacto sin desbordar un teléfono de 320 px', async ({ page }) => {
    test.setTimeout(90_000)
    await page.setViewportSize({ width: 320, height: 568 })
    await authenticate(page)
    await page.goto(`${baseURL}/dashboard/contacts`, { waitUntil: 'domcontentloaded' })

    await page.getByText('Contacto móvil', { exact: true }).first().click()
    const contactDetail = page.getByRole('dialog', { name: 'Ficha de contacto' })
    await expect(contactDetail).toBeVisible()
    await expect(page.getByText('movil@example.test', { exact: true })).toBeVisible()
    await contactDetail.getByRole('button', { name: 'Ver todos los datos' }).click()
    await expect(page.getByText('Iquitos', { exact: true })).toBeVisible()
    await expect(page.getByText('Ficha canónica compartida', { exact: true })).toBeVisible()
    await expect(page.getByText('Observación canónica visible', { exact: true })).toBeVisible()
    await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(1)

    await contactDetail.getByRole('button', { name: 'Editar', exact: true }).click()
    await expect(page.getByRole('heading', { name: 'Editar contacto' }).first()).toBeVisible()
    await page.getByLabel('Correo').fill('canonica@example.test')
    await page.getByRole('button', { name: 'Añadir teléfono' }).click()
    await page.getByRole('textbox', { name: 'Teléfono adicional 2', exact: true }).fill('51922222222')
    await page.getByRole('textbox', { name: 'Etiqueta del teléfono 2', exact: true }).fill('Emergencia')
    const tagSearch = page.getByRole('combobox', { name: 'Buscar o crear etiqueta' })
    await tagSearch.fill('Prioridad')
    await page.waitForTimeout(550)
    await page.getByRole('option', { name: 'Prioridad' }).click()
    const createTagRequest = page.waitForRequest(request => request.url().endsWith('/api/tags') && request.method() === 'POST')
    await tagSearch.fill('Etiqueta móvil QA')
    await page.waitForTimeout(550)
    await page.getByRole('option', { name: 'Crear “Etiqueta móvil QA”' }).click()
    expect((await createTagRequest).postDataJSON()).toMatchObject({ name: 'Etiqueta móvil QA' })
    await page.getByLabel('Nivel').selectOption('avanzado')

    const save = page.getByRole('button', { name: 'Guardar contacto' })
    await expect(save).toBeVisible()
    await expect(save).toBeEnabled()
    await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(1)
    const patchRequest = page.waitForRequest(request => request.url().includes('/api/contact-profiles/contact-1?') && request.method() === 'PATCH')
    await save.click()
    const body = (await patchRequest).postDataJSON()
    expect(body.email).toBe('canonica@example.test')
    expect(body.tag_ids).toEqual(['tag-community', 'tag-priority', 'tag-created'])
    expect(body.extra_phones).toEqual([
      { id: 'phone-extra-1', phone: '51911111111', label: 'Trabajo' },
      { phone: '51922222222', label: 'Emergencia' },
    ])
    expect(body.custom_field_values).toContainEqual({ field_id: 'custom-field-1', value_text: 'avanzado' })
    await expect(page.getByText('canonica@example.test', { exact: true })).toBeVisible()
    await expect(page.getByText('Prioridad', { exact: true }).last()).toBeVisible()

    await contactDetail.getByRole('button', { name: 'Editar', exact: true }).click()
    await page.getByLabel('Nombre visible').fill('Cambio sin guardar')
    page.once('dialog', async dialog => {
      expect(dialog.message()).toContain('cambios del contacto sin guardar')
      await dialog.accept()
    })
    await page.getByRole('button', { name: 'Cerrar detalles' }).click()
    await expect(contactDetail).toHaveCount(0)
  })

  test('Leads móvil abre la ficha canónica y mantiene separado el contexto comercial', async ({ page }) => {
    test.setTimeout(60_000)
    await page.setViewportSize({ width: 375, height: 812 })
    await authenticate(page)
    await page.goto(`${baseURL}/dashboard/leads`, { waitUntil: 'domcontentloaded' })

    const snapshotLead = page.getByText('Snapshot de lead desactualizado', { exact: true }).first()
    await expect(snapshotLead).toBeVisible({ timeout: 30_000 })
    const profileRequest = waitForCanonicalProfileRequest(page, 'lead', 'lead-1')
    await snapshotLead.click()
    await profileRequest

    await expect(page.getByRole('dialog', { name: 'Matrícula del programa QA' })).toBeVisible()
    await expectCanonicalContactDetails(page)
    await expect(page.getByRole('button', { name: /Datos de la oportunidad/ })).toBeVisible()
    await expect(page.getByText('Oportunidad', { exact: true }).last()).toBeVisible()
    await expect(page.getByText('Matrícula del programa QA', { exact: true }).first()).toBeVisible()
    await expect(page.getByText('snapshot-lead@example.test', { exact: true })).toHaveCount(0)
  })

  test('Chats móvil usa la ficha canónica sin perder dispositivo ni oportunidad', async ({ page }) => {
    test.setTimeout(60_000)
    await page.setViewportSize({ width: 465, height: 818 })
    await authenticate(page)
    await page.goto(`${baseURL}/dashboard/chats`, { waitUntil: 'domcontentloaded' })

    await page.getByRole('button', { name: 'Conversación con Contacto móvil' }).click()
    const profileRequest = waitForCanonicalProfileRequest(page, 'chat', 'chat-1')
    await page.getByRole('button', { name: 'Ver detalles de la conversación' }).click()
    await profileRequest

    await expect(page.getByRole('heading', { name: 'Detalles' })).toBeVisible()
    await expectCanonicalContactDetails(page)
    await expect(page.getByRole('heading', { name: /^Oportunidades/ })).toBeVisible()
    await expect(page.getByText('Canal QA', { exact: true }).last()).toBeVisible()
    await expect(page.getByText('Matrícula del programa QA', { exact: true }).first()).toBeVisible()
  })

  test('Eventos móvil muestra el Contact canónico y conserva la participación contextual', async ({ page }) => {
    test.setTimeout(60_000)
    await page.setViewportSize({ width: 465, height: 818 })
    await authenticate(page)
    await page.goto(`${baseURL}/dashboard/events/event-1`, { waitUntil: 'domcontentloaded' })

    const snapshotParticipant = page.getByText('Snapshot de evento desactualizado', { exact: true }).first()
    await expect(snapshotParticipant).toBeVisible({ timeout: 30_000 })
    const profileRequest = waitForCanonicalProfileRequest(page, 'event_participant', 'event-participant-1')
    await snapshotParticipant.click()
    await profileRequest

    const detail = page.getByRole('dialog', { name: 'Evento móvil QA' })
    await expectInsideVisualViewport(page, detail)
    await expectCanonicalContactDetails(page)
    const eventContext = detail.getByRole('region', { name: 'Evento móvil QA' })
    await expect(eventContext.getByText('Participación en evento', { exact: true })).toBeVisible()
    await expect(eventContext.getByText('Participación activa', { exact: true })).toBeVisible()
    await expect(eventContext.getByText('Oportunidades relacionadas', { exact: true })).toBeVisible()
    await expect(detail.getByText('snapshot-evento@example.test', { exact: true })).toHaveCount(0)
    await expect.poll(() => detail.evaluate(element => element.scrollWidth - element.clientWidth)).toBeLessThanOrEqual(1)
  })

  test('Eventos usa el picker date-only de Tareas sobre la ventana CRM en la matriz acordada', async ({ page }) => {
    test.setTimeout(120_000)
    await page.setViewportSize({ width: 1747, height: 818 })
    await authenticate(page)
    let contactWrites = 0
    page.on('request', request => {
      const url = new URL(request.url())
      if (url.pathname === '/api/contact-profiles/contact-1' && request.method() === 'PATCH') contactWrites += 1
    })

    await page.goto(`${baseURL}/dashboard/events/event-1`, { waitUntil: 'domcontentloaded' })
    await page.getByText('Snapshot de evento desactualizado', { exact: true }).first().click()
    const detail = page.getByRole('dialog', { name: 'Evento móvil QA' })
    await expect(detail).toBeVisible({ timeout: 30_000 })
    await detail.getByRole('button', { name: 'Editar' }).click()

    const editor = detail.getByRole('form', { name: 'Editar contacto' })
    await expect(editor).toBeVisible()
    await expect(editor.locator('input[type="date"]')).toHaveCount(0)
    await expect(editor.getByRole('button', { name: 'Renovación: 15/06/2026' })).toBeVisible()
    const birthTrigger = editor.getByRole('button', { name: 'Fecha de nacimiento: 03/04/1995' })

    const picker = page.getByRole('dialog', { name: 'Elegir Fecha de nacimiento' })
    for (const width of [1747, 320, 375, 833, 1024, 1440]) {
      await page.setViewportSize({ width, height: 818 })
      await birthTrigger.scrollIntoViewIfNeeded()
      await birthTrigger.click()
      await expectInsideVisualViewport(page, picker)
      await expect(picker.getByLabel('Hora')).toHaveCount(0)
      await expect(picker.getByText('Todo el día', { exact: true })).toHaveCount(0)
      await expect(picker.getByText('Mañana', { exact: true })).toHaveCount(0)
      const layers = await page.evaluate(() => ({
        picker: Number.parseInt(getComputedStyle(document.querySelector('[data-operational-date-picker]') as HTMLElement).zIndex, 10),
        window: Number.parseInt(getComputedStyle(document.querySelector('[data-window-kind="operational-window"]') as HTMLElement).zIndex, 10),
      }))
      expect(layers.picker).toBeGreaterThan(layers.window)
      await page.keyboard.press('Escape')
      await expect(picker).toBeHidden()
      await expect(editor).toBeVisible()
      await expect(birthTrigger).toBeFocused()
      expect(contactWrites).toBe(0)
    }

    await page.setViewportSize({ width: 1747, height: 818 })
    await birthTrigger.scrollIntoViewIfNeeded()
    await birthTrigger.click()
    await page.getByRole('button', { name: 'Elegir mes y año' }).click()
    await page.getByRole('spinbutton', { name: 'Año' }).fill('1990')
    await page.getByRole('button', { name: /^may$/i }).click()
    await page.locator('[data-date-key="1990-05-08"]').click()
    await page.getByRole('button', { name: 'Aplicar' }).click()
    await expect(editor.getByRole('button', { name: 'Fecha de nacimiento: 08/05/1990' })).toBeVisible()
    expect(contactWrites).toBe(0)

    const patchRequest = page.waitForRequest(request => request.url().includes('/api/contact-profiles/contact-1?') && request.method() === 'PATCH')
    await editor.getByRole('button', { name: 'Guardar contacto' }).click()
    const body = (await patchRequest).postDataJSON()
    expect(body.birth_date).toBe('1990-05-08')
    expect(body.custom_field_values).toContainEqual({ field_id: 'custom-field-date', value_date: '2026-06-15' })
    expect(contactWrites).toBe(1)
  })

  test('Eventos usa la jerarquía operativa, conserva acordeones y maximiza Mensaje desde el primer clic', async ({ page }) => {
    test.setTimeout(90_000)
    await page.setViewportSize({ width: 1081, height: 818 })
    await authenticate(page)

    let releaseResolution!: () => void
    const resolutionGate = new Promise<void>(resolve => { releaseResolution = resolve })
    await page.route('**/api/chats/resolve-whatsapp/**', async route => {
      await resolutionGate
      await route.fallback()
    })

    await page.goto(`${baseURL}/dashboard/events/event-1`, { waitUntil: 'domcontentloaded' })
    await page.getByText('Snapshot de evento desactualizado', { exact: true }).first().click()

    const shell = page.locator('[data-window-kind="operational-window"]')
    const detail = page.getByRole('dialog', { name: 'Evento móvil QA' })
    await expect(detail).toBeVisible({ timeout: 30_000 })
    await expect(shell).toHaveAttribute('data-window-mode', 'docked')
    await expect(detail.getByRole('region', { name: 'Etiquetas' })).toBeVisible()
    const observationSection = detail.getByRole('region', { name: 'Observaciones del contacto' })
    await expect(observationSection).toHaveCount(1)
    await expect(observationSection.getByText('Observación canónica visible')).toBeVisible()
    await expect(detail.getByText('Comunidad', { exact: true }).first()).toBeVisible()
    const contactSection = detail.getByRole('button', { name: /Ver todos los datos|Ocultar datos adicionales/ })
    await contactSection.click()
    await expect(contactSection).toHaveAttribute('aria-expanded', 'true')
    const message = detail.getByRole('button', { name: 'Enviar mensaje a Contacto móvil' })
    await message.click()
    await expect(shell).toHaveAttribute('data-window-mode', 'maximized')
    releaseResolution()
    await expect(page.getByRole('textbox', { name: 'Escribe un mensaje…' })).toBeVisible({ timeout: 30_000 })
    await page.getByRole('button', { name: 'Volver a la lista de chats' }).click()
    await expect(shell).toHaveAttribute('data-window-mode', 'docked')
    await expect(contactSection).toHaveAttribute('aria-expanded', 'true')
    await expect(message).toBeFocused()

    await page.setViewportSize({ width: 833, height: 818 })
    await message.click()
    await expect(shell).toHaveAttribute('data-window-mode', 'maximized')
    await expect(page.getByRole('button', { name: 'Volver al detalle' })).toBeVisible({ timeout: 30_000 })
    await page.getByRole('button', { name: 'Volver al detalle' }).click()
    await expect(shell).toHaveAttribute('data-window-mode', 'docked')
    await expect(contactSection).toHaveAttribute('aria-expanded', 'true')
  })

  test('Leads y Eventos muestran el overlay apilado de Tareas y escriben una sola etapa por gesto', async ({ page }) => {
    test.setTimeout(90_000)
    await page.setViewportSize({ width: 1440, height: 900 })
    await authenticate(page)
    let leadStageWrites = 0
    let eventStageWrites = 0
    page.on('request', request => {
      const path = new URL(request.url()).pathname
      if (request.method() === 'PATCH' && path === '/api/leads/lead-1/stage') leadStageWrites += 1
      if (request.method() === 'PATCH' && path === '/api/events/event-1/participants/event-participant-1/stage') eventStageWrites += 1
    })

    const dragToStage = async (handle: Locator, target: Locator, destination: string) => {
      const handleBox = await handle.boundingBox()
      const targetBox = await target.boundingBox()
      expect(handleBox).not.toBeNull()
      expect(targetBox).not.toBeNull()
      await page.mouse.move(handleBox!.x + handleBox!.width / 2, handleBox!.y + handleBox!.height / 2)
      await page.mouse.down()
      await page.mouse.move(handleBox!.x + handleBox!.width / 2 + 12, handleBox!.y + handleBox!.height / 2 + 8, { steps: 3 })
      await page.mouse.move(targetBox!.x + targetBox!.width / 2, targetBox!.y + Math.min(90, targetBox!.height / 2), { steps: 12 })
      const overlay = page.locator('[data-operational-drag-overlay]')
      await expect(overlay).toBeVisible()
      await expect(overlay).toContainText(`Mover a ${destination}`)
      await expect(target).toHaveClass(/ring-2/)
      await expect(page.getByRole('status').filter({ hasText: 'Destino crm-stage:' })).toHaveCount(1)
      const sourceCard = handle.locator('xpath=ancestor::*[@data-crm-pipeline-card][1]')
      expect(Number.parseFloat(await sourceCard.evaluate(element => getComputedStyle(element).opacity))).toBeLessThanOrEqual(0.25)
      await page.mouse.up()
      await expect(overlay).toBeHidden()
    }

    await page.goto(`${baseURL}/dashboard/leads`, { waitUntil: 'domcontentloaded' })
    const leadCard = page.locator('[data-crm-pipeline-card="lead-1"]')
    const leadTarget = page.locator('[data-crm-pipeline-stage="stage-2"]')
    const leadRequest = page.waitForRequest(request => request.url().endsWith('/api/leads/lead-1/stage') && request.method() === 'PATCH')
    await dragToStage(page.getByRole('button', { name: 'Mover Snapshot de lead desactualizado' }), leadTarget, 'Contactado')
    const leadMove = await leadRequest
    expect(leadMove.postDataJSON()).toMatchObject({ stage_id: 'stage-2', operation_id: expect.any(String) })
    await expect(leadTarget.locator('[data-crm-pipeline-card="lead-1"]')).toBeVisible()
    await expect(leadCard).toHaveCount(1)
    expect(leadStageWrites).toBe(1)

    await page.goto(`${baseURL}/dashboard/events/event-1`, { waitUntil: 'domcontentloaded' })
    const participantCard = page.locator('[data-crm-pipeline-card="event-participant-1"]')
    const eventTarget = page.locator('[data-crm-pipeline-stage="event-stage-confirmed"]')
    const eventRequest = page.waitForRequest(request => request.url().endsWith('/api/events/event-1/participants/event-participant-1/stage') && request.method() === 'PATCH')
    await dragToStage(page.getByRole('button', { name: 'Mover Snapshot de evento desactualizado' }), eventTarget, 'Confirmados')
    const eventMove = await eventRequest
    expect(eventMove.postDataJSON()).toMatchObject({ stage_id: 'event-stage-confirmed', operation_id: expect.any(String) })
    await expect(eventTarget.locator('[data-crm-pipeline-card="event-participant-1"]')).toBeVisible()
    await expect(participantCard).toHaveCount(1)
    expect(eventStageWrites).toBe(1)
  })

  test('Programas muestra la ficha sin esperar la red y descarta la respuesta anterior al cambiar de contacto', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 })
    await authenticate(page)
    let resume!: () => void
    const gate = new Promise<void>(resolve => { resume = resolve })
    const requests: string[] = []
    await page.route('**/api/contact-profiles/program-contact-*?**', async route => {
      const path = new URL(route.request().url()).pathname
      if (/program-contact-[12]$/.test(path)) {
        requests.push(path)
        if (path.endsWith('-1')) await gate
      }
      await route.fallback()
    })
    await page.goto(`${baseURL}/dashboard/programs/program-1`, { waitUntil: 'domcontentloaded' })
    await page.getByRole('button', { name: /Álexis Tarillo Mejio.*5192300100.*Activo/ }).click()
    try {
      await expect(page.getByRole('heading', { name: 'Álexis Tarillo Mejio', exact: true })).toBeVisible()
      await page.getByRole('button', { name: 'Cerrar detalles' }).click()
      await page.getByRole('button', { name: /Participante Móvil 2.*Activo/ }).click()
      await expect(page.getByRole('heading', { name: 'Participante Móvil 2', exact: true })).toBeVisible()
      await expect(page.getByText('Observación móvil existente', { exact: true })).toBeVisible()
    } finally {
      resume()
    }
    await expect(page.getByRole('heading', { name: 'Álexis Tarillo Mejio', exact: true })).toHaveCount(0)
    expect(requests).toEqual(['/api/contact-profiles/program-contact-1', '/api/contact-profiles/program-contact-2'])
  })

  test('Google Sync está a la vista en los cinco módulos y en Programas móvil', async ({ page }) => {
    test.setTimeout(120_000)
    await page.setViewportSize({ width: 320, height: 568 })
    await authenticate(page)
    await installGoogleContactSyncMock(page)

    const expectSyncAction = async () => {
      await openGoogleContactsIntegration(page)
      await expect(page.getByRole('button', { name: 'Sincronizar contacto con Google Contacts' })).toBeVisible()
      await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(1)
    }

    await page.goto(`${baseURL}/dashboard/contacts`, { waitUntil: 'domcontentloaded' })
    await page.getByText('Contacto móvil', { exact: true }).first().click()
    await expectSyncAction()

    await page.setViewportSize({ width: 375, height: 812 })
    await page.goto(`${baseURL}/dashboard/leads`, { waitUntil: 'domcontentloaded' })
    await page.getByText('Snapshot de lead desactualizado', { exact: true }).first().click()
    await expectSyncAction()

    await page.setViewportSize({ width: 465, height: 818 })
    await page.goto(`${baseURL}/dashboard/chats`, { waitUntil: 'domcontentloaded' })
    await page.getByRole('button', { name: 'Conversación con Contacto móvil' }).click()
    await page.getByRole('button', { name: 'Ver detalles de la conversación' }).click()
    await expectSyncAction()

    await page.goto(`${baseURL}/dashboard/events/event-1`, { waitUntil: 'domcontentloaded' })
    await page.getByText('Snapshot de evento desactualizado', { exact: true }).first().click()
    await expectSyncAction()

    await page.goto(`${baseURL}/dashboard/programs/program-1`, { waitUntil: 'domcontentloaded' })
    await page.getByRole('button', { name: /Álexis Tarillo Mejio.*5192300100.*Activo/ }).click()
    await expectSyncAction()
    await page.setViewportSize({ width: 1440, height: 900 })
    await expectSyncAction()

    await page.setViewportSize({ width: 1440, height: 900 })
    await page.goto(`${baseURL}/dashboard/contacts`, { waitUntil: 'domcontentloaded' })
    await page.getByText('Contacto móvil', { exact: true }).first().click()
    await expectSyncAction()
  })

  test('Google Sync ejecuta POST y DELETE, recupera errores y respeta un 403 sin alertas', async ({ page }) => {
    test.setTimeout(120_000)
    await page.setViewportSize({ width: 320, height: 568 })
    await authenticate(page)
    const google = await installGoogleContactSyncMock(page)
    await page.goto(`${baseURL}/dashboard/contacts`, { waitUntil: 'domcontentloaded' })
    await page.getByText('Contacto móvil', { exact: true }).first().click()
    await openGoogleContactsIntegration(page)

    const postRequest = page.waitForRequest(request => request.url().endsWith('/api/google/contacts/contact-1/sync') && request.method() === 'POST')
    await page.getByRole('button', { name: 'Sincronizar contacto con Google Contacts' }).click()
    await postRequest
    await expect(page.getByText('Sincronización iniciada. Google Contacts se actualizará en segundo plano.', { exact: true })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Actualizar contacto en Google Contacts' })).toBeVisible()

    const deleteRequest = page.waitForRequest(request => request.url().endsWith('/api/google/contacts/contact-1/sync') && request.method() === 'DELETE')
    await page.getByRole('button', { name: 'Quitar contacto de Google Contacts' }).click()
    await page.getByRole('alertdialog', { name: 'Quitar de Google Contacts' }).getByRole('button', { name: 'Confirmar', exact: true }).click()
    await deleteRequest
    await expect(page.getByText('El contacto se quitó de Google Contacts.', { exact: true })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Sincronizar contacto con Google Contacts' })).toBeVisible()

    google.failNextMutation(500, 'Fallo controlado al sincronizar')
    await page.getByRole('button', { name: 'Sincronizar contacto con Google Contacts' }).click()
    await expect(page.getByText('Fallo controlado al sincronizar', { exact: true })).toBeVisible()
    await page.getByRole('button', { name: 'Sincronizar contacto con Google Contacts' }).click()
    await expect(page.getByRole('button', { name: 'Actualizar contacto en Google Contacts' })).toBeVisible()

    await page.getByRole('button', { name: 'Cerrar Ficha de contacto' }).click()
    google.setStatusMode('error')
    await page.getByText('Contacto móvil', { exact: true }).first().click()
    await openGoogleContactsIntegration(page)
    await expect(page.getByText('Google Contacts no está disponible temporalmente', { exact: true })).toBeVisible()
    google.setStatusMode('connected')
    await page.getByRole('button', { name: 'Reintentar Google Contacts' }).click()
    await expect(page.getByRole('region', { name: 'Google Contacts' })).toBeVisible()

    await page.getByRole('button', { name: 'Cerrar Ficha de contacto' }).click()
    google.setStatusMode('forbidden')
    const forbiddenResponse = page.waitForResponse(response => response.url().endsWith('/api/google/status') && response.status() === 403)
    await page.getByText('Contacto móvil', { exact: true }).first().click()
    await forbiddenResponse
    await expect(page.getByRole('region', { name: 'Google Contacts' })).toHaveCount(0)
    await expect(page.getByText('Sin permiso de integraciones', { exact: true })).toHaveCount(0)
    expect(google.mutations).toEqual([
      { method: 'POST', contactId: 'contact-1' },
      { method: 'DELETE', contactId: 'contact-1' },
      { method: 'POST', contactId: 'contact-1' },
      { method: 'POST', contactId: 'contact-1' },
    ])
  })

  test('Google Sync descarta una respuesta tardía al cambiar rápidamente de participante', async ({ page }) => {
    test.setTimeout(90_000)
    await page.setViewportSize({ width: 1440, height: 900 })
    await authenticate(page)
    const google = await installGoogleContactSyncMock(page)
    await page.goto(`${baseURL}/dashboard/programs/program-1`, { waitUntil: 'domcontentloaded' })

    google.queueStatus('error', 2_000)
    google.queueStatus('connected')
    await page.getByRole('button', { name: /Álexis Tarillo Mejio.*5192300100.*Activo/ }).click()
    await openGoogleContactsIntegration(page)
    await expect(page.getByRole('status', { name: 'Consultando Google Contacts' })).toBeVisible()
    await page.getByRole('button', { name: 'Cerrar detalles' }).click()
    await page.getByRole('button', { name: /Participante Móvil 2.*Activo/ }).click()
    const secondParticipant = page.getByRole('region', { name: 'Participante Móvil 2' })
    await expect(secondParticipant.getByRole('heading', { name: 'Participante Móvil 2' })).toBeVisible()
    await openGoogleContactsIntegration(page)
    await page.waitForTimeout(2_200)
    await expect(page.getByText('Google Contacts no está disponible temporalmente', { exact: true })).toHaveCount(0)
    await expect(page.getByRole('button', { name: 'Sincronizar contacto con Google Contacts' })).toBeVisible()
  })

  test('Programas interpreta una respuesta null de sesiones como lista vacía', async ({ page }) => {
    await page.setViewportSize({ width: 375, height: 812 })
    await authenticate(page)
    await page.goto(`${baseURL}/dashboard/programs/program-1`, { waitUntil: 'domcontentloaded' })
    await expect(page.getByRole('heading', { name: 'Programa sin sesiones' })).toBeVisible({ timeout: 30_000 })
    await expect(page.getByTitle('Editar programa')).toHaveCount(0)
    await page.getByRole('tab', { name: 'Sesiones', exact: true }).click()
    await expect(page.getByRole('tab', { name: 'Sesiones', exact: true })).toHaveAttribute('aria-selected', 'true')
    await expect(page.getByRole('heading', { name: 'Sin sesiones programadas' })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Nueva Sesión' })).toHaveCount(0)
    await expect(page.getByText('No se pudieron cargar las sesiones.', { exact: true })).toHaveCount(0)

    await expect(page.getByRole('button', { name: 'Generar Horario' })).toHaveCount(0)
    await page.setViewportSize({ width: 1440, height: 900 })
    await page.getByRole('button', { name: 'Nueva Sesión' }).click()
    const createDialog = page.getByRole('dialog', { name: 'Nueva Sesión' })
    await expectInsideVisualViewport(page, createDialog)
    await expect(createDialog.getByText('Continuación sugerida', { exact: true })).toBeVisible()
    await expect(createDialog.getByText('Bienvenida', { exact: true }).first()).toBeVisible()
    await expect(createDialog.getByRole('button', { name: 'Tema libre' })).toBeVisible()
    await createDialog.getByRole('button', { name: /Bienvenida.*Formación inicial/ }).click()
    const sessionRequest = page.waitForRequest(request => request.url().endsWith('/api/programs/program-1/sessions') && request.method() === 'POST')
    await createDialog.getByRole('button', { name: 'Crear Sesión' }).click()
    const submitted = await sessionRequest
    expect(submitted.postDataJSON()).toMatchObject({
      topics: [{ kind: 'course', course_topic_id: 'topic-1', title: 'Bienvenida' }],
    })
  })

  test('Programas interpreta participantes null como una lista vacía', async ({ page }) => {
    await page.setViewportSize({ width: 375, height: 812 })
    await authenticate(page)
    await page.route('**/api/programs/program-1/participants', route => route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: 'null',
    }))
    await page.goto(`${baseURL}/dashboard/programs/program-1`, { waitUntil: 'domcontentloaded' })

    await expect(page.getByRole('heading', { name: 'Programa sin sesiones' })).toBeVisible({ timeout: 30_000 })
    await expect(page.getByText('No se pudieron cargar los participantes.', { exact: true })).toHaveCount(0)
    await expect(page.getByLabel('0 participantes')).toBeVisible()
    await expect(page.getByRole('button', { name: 'Agregar participantes' })).toHaveCount(0)
    await expect(page.getByText('Puedes agregar participantes desde la vista de escritorio', { exact: false })).toBeVisible()

    await page.setViewportSize({ width: 1440, height: 900 })
    await expect(page.getByRole('button', { name: 'Agregar', exact: true })).toBeVisible()
  })

  test('Sesiones permite un tema por cada plan y sugiere la continuidad anterior', async ({ page }) => {
    await page.setViewportSize({ width: 465, height: 818 })
    await authenticate(page)
    await page.route('**/api/programs/program-1/academic-config', route => route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({ ...mockAcademicConfig(), courses: [mockCoursePlan, mockSecondCoursePlan] }),
    }))
    await page.route('**/api/programs/program-1/sessions', async route => {
      const request = route.request()
      let body = [mockPreviousSession]
      if (request.method() === 'POST') body = [{ ...mockPreviousSession, id: 'session-created', ...request.postDataJSON() }]
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(body) })
    })
    await page.goto(`${baseURL}/dashboard/programs/program-1`, { waitUntil: 'domcontentloaded' })

    await page.getByRole('tab', { name: 'Sesiones', exact: true }).click()
    await expect(page.getByRole('heading', { name: 'Sesión de apertura' })).toBeVisible()
    await expect(page.getByText('Formación inicial · Bienvenida', { exact: true })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Nueva Sesión' })).toHaveCount(0)
    await page.setViewportSize({ width: 1440, height: 900 })
    await page.getByRole('button', { name: 'Nueva Sesión' }).click()
    const dialog = page.getByRole('dialog', { name: 'Nueva Sesión' })
    const sessionName = dialog.getByRole('textbox', { name: 'Nombre de la sesión' })
    await expect(sessionName).toHaveValue('Sesión 2')
    await expect(dialog.getByText('Continuación sugerida', { exact: true })).toBeVisible()
    await expect(dialog.getByRole('button', { name: /Principios básicos.*Formación inicial/ })).toBeVisible()
    await expect(dialog.getByRole('button', { name: /Práctica guiada.*Habilidades prácticas/ })).toBeVisible()
    await expect(dialog.getByLabel('Temas seleccionados')).toHaveCount(0)

    await dialog.getByRole('button', { name: /Principios básicos.*Formación inicial/ }).click()
    await expect(sessionName).toHaveValue('Principios básicos')
    await sessionName.fill('Sesión estratégica del grupo')
    await page.setViewportSize({ width: 560, height: 655 })
    await expect(dialog).toBeHidden()
    await expect(page.getByRole('button', { name: 'Generar Horario' })).toHaveCount(0)
    await page.keyboard.press('Escape')
    await page.setViewportSize({ width: 1440, height: 900 })
    await expect(dialog).toBeVisible()
    await expect(sessionName).toHaveValue('Sesión estratégica del grupo')
    await dialog.getByRole('button', { name: /Práctica guiada.*Habilidades prácticas/ }).click()
    await expect(dialog.getByLabel('Temas seleccionados')).toContainText('Formación inicial · Principios básicos')
    await expect(dialog.getByLabel('Temas seleccionados')).toContainText('Habilidades prácticas · Práctica guiada')

    await dialog.getByRole('button', { name: /Bienvenida/ }).last().click()
    await expect(sessionName).toHaveValue('Sesión estratégica del grupo')
    await expect(dialog.getByLabel('Temas seleccionados')).toContainText('Formación inicial · Bienvenida')
    await expect(dialog.getByLabel('Temas seleccionados')).not.toContainText('Principios básicos')
    const requestPromise = page.waitForRequest(request => request.url().endsWith('/api/programs/program-1/sessions') && request.method() === 'POST')
    await dialog.getByRole('button', { name: 'Crear Sesión' }).click()
    const requestBody = (await requestPromise).postDataJSON()
    expect(requestBody.title).toBe('Sesión estratégica del grupo')
    expect(requestBody.topics).toEqual([
      { kind: 'course', course_topic_id: 'topic-4', title: 'Práctica guiada' },
      { kind: 'course', course_topic_id: 'topic-1', title: 'Bienvenida' },
    ])
  })

  test('Asistencia móvil usa P F T, conserva observaciones y guarda desde la barra inferior', async ({ page }, testInfo) => {
    test.setTimeout(90_000)
    await page.setViewportSize({ width: 560, height: 655 })
    await authenticate(page)
    const attendanceObservations = [
      { id: 'attendance-observation-2', notes: 'Llegó con una incidencia informada', created_by_name: 'Responsive QA', created_at: mockNow, source_label: 'Programa sin sesiones · Sesión de apertura · 20/07/2026' },
      { id: 'attendance-observation-1', notes: 'Primera observación', created_by_name: 'Responsive QA', created_at: '2026-07-16T12:00:00.000Z', source_label: 'Programa sin sesiones · Sesión de apertura · 20/07/2026' },
    ]
    const addedAttendanceObservationBodies: Array<Record<string, unknown>> = []
    await page.route('**/api/programs/program-1/sessions', route => route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify([mockPreviousSession]),
    }))
    await page.route('**/api/programs/program-1/sessions/session-previous/roster', route => route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({ success: true, roster: [{
        participant_id: 'program-participant-1',
        contact_id: 'program-contact-1',
        contact_name: 'Álexis Tarillo Mejio',
        contact_phone: '5192300100',
        participation_status: 'active',
        enrolled_at: mockNow,
        attendance_status: 'absent',
        observation_count: 2,
        observation_preview: [{ id: 'attendance-observation-2', notes: 'Llegó con una incidencia informada', created_by_name: 'Responsive QA', created_at: mockNow, source_label: 'Programa sin sesiones · Sesión de apertura · 20/07/2026' }],
      }] }),
    }))
    const sessionComments: Array<Record<string, unknown>> = []
    const sessionCommentWrites: Array<Record<string, unknown>> = []
    await page.route('**/api/programs/program-1/sessions/session-previous/observations', async route => {
      if (route.request().method() === 'POST') {
        const body = route.request().postDataJSON()
        sessionCommentWrites.push(body)
        const observation = { id: 'session-note-created', ...body, can_edit: true, can_delete: true, can_pin: true, created_at: mockNow, updated_at: mockNow, created_by_name: 'Responsive QA' }
        sessionComments.unshift(observation)
        return route.fulfill({ status: 201, contentType: 'application/json', body: JSON.stringify({ success: true, observation }) })
      }
      return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ success: true, observations: sessionComments }) })
    })
    await page.route('**/api/programs/program-1/sessions/session-previous/participants/program-participant-1/attendance-observations', async route => {
      if (route.request().method() === 'POST') {
        const body = route.request().postDataJSON() as Record<string, unknown>
        addedAttendanceObservationBodies.push(body)
        const observation = { id: `attendance-observation-created-${addedAttendanceObservationBodies.length}`, notes: body.notes, created_by_name: 'Responsive QA', created_at: mockNow, source_label: 'Programa sin sesiones · Sesión de apertura · 20/07/2026' }
        attendanceObservations.unshift(observation as typeof attendanceObservations[number])
        await route.fulfill({ status: 201, contentType: 'application/json', body: JSON.stringify({ success: true, observation }) })
        return
      }
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ success: true, observations: attendanceObservations }) })
    })
    await page.route('**/api/programs/program-1/sessions/session-previous/attendance/batch', route => route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({ success: true, count: 1 }),
    }))
    await page.goto(`${baseURL}/dashboard/programs/program-1`, { waitUntil: 'domcontentloaded' })

    await page.getByRole('tab', { name: 'Sesiones', exact: true }).click()
    for (const name of ['Generar Horario', 'Nueva Sesión', 'Editar sesión', 'Eliminar sesión']) {
      await expect(page.getByRole('button', { name, exact: true })).toHaveCount(0)
    }
    if (captureVisuals) await page.screenshot({ path: testInfo.outputPath('programas-560x655-sesiones-consulta.png'), fullPage: false })
    await page.getByRole('button', { name: 'Asistencia', exact: true }).click()
    const attendanceDialog = page.getByRole('dialog', { name: 'Tomar asistencia' })
    await expectInsideVisualViewport(page, attendanceDialog)
    const attendanceSearch = attendanceDialog.getByRole('searchbox', { name: 'Buscar participante por nombre o teléfono' })
    await expect(attendanceSearch).toBeVisible()
    const detailsToggle = attendanceDialog.getByRole('button', { name: 'Detalles', exact: true })
    await expect(detailsToggle).toHaveAttribute('aria-expanded', 'false')
    const commentDraft = attendanceDialog.getByPlaceholder('Ej.: Se dictó el tema… Observaciones generales…')
    await expect(commentDraft).not.toBeVisible()
    await detailsToggle.click()
    await commentDraft.fill('Borrador conservado durante la búsqueda')
    await attendanceSearch.fill('92300100')
    await expect(commentDraft).not.toBeVisible()
    await expect(attendanceDialog.getByText('Temas programados', { exact: true })).not.toBeVisible()
    await expect(attendanceDialog.getByTestId('program-attendance-search-bar').getByText('1 de 1', { exact: true })).toBeVisible()
    for (const width of [536, 586]) {
      await page.setViewportSize({ width, height: 655 })
      await expect.poll(async () => (await attendanceDialog.boundingBox())?.width).toBeLessThanOrEqual(width + 1)
      await expectInsideVisualViewport(page, attendanceDialog)
      const searchBox = (await attendanceSearch.boundingBox())!
      const headerBox = (await attendanceDialog.locator('header').boundingBox())!
      expect(searchBox.width).toBeGreaterThan(headerBox.width * 0.65)
      if (captureVisuals) await page.screenshot({ path: testInfo.outputPath(`asistencia-busqueda-${width}.png`) })
    }
    await attendanceDialog.getByRole('button', { name: 'Limpiar búsqueda de asistencia' }).click()
    await expect(commentDraft).toBeVisible()
    await expect(commentDraft).toHaveValue('Borrador conservado durante la búsqueda')
    await expect(attendanceDialog.getByRole('button', { name: 'Presente: Álexis Tarillo Mejio' })).toBeVisible()
    await expect(attendanceDialog.getByRole('button', { name: 'Faltó: Álexis Tarillo Mejio' })).toBeVisible()
    await expect(attendanceDialog.getByRole('button', { name: 'Tarde: Álexis Tarillo Mejio' })).toBeVisible()
    await expect(attendanceDialog.getByRole('button', { name: /Justificada/ })).toHaveCount(0)
    await expect(attendanceDialog.getByText('Llegó con una incidencia informada').first()).toBeVisible()
    await expect(attendanceDialog.getByRole('button', { name: 'Añadir observación de asistencia de Álexis Tarillo Mejio', exact: true })).toBeVisible()
    await expect(attendanceDialog.getByRole('button', { name: /Ver todas/ })).toHaveCount(0)
    await attendanceDialog.getByPlaceholder('Ej.: Se dictó el tema… Observaciones generales…').fill('Comentario añadido desde móvil')
    await attendanceDialog.getByRole('button', { name: 'Añadir', exact: true }).click()
    await expect.poll(() => sessionCommentWrites.length).toBe(1)
    await expect(attendanceDialog.getByText('Comentario añadido desde móvil', { exact: true })).toBeVisible()
    for (const name of ['Editar', 'Eliminar', 'Fijar']) await expect(attendanceDialog.getByRole('button', { name, exact: true })).toHaveCount(0)
    const observationsAccess = attendanceDialog.getByRole('button', { name: 'Ver 2 observaciones de asistencia de Álexis Tarillo Mejio' })
    await expect(observationsAccess).toBeVisible()

    await observationsAccess.click()
    await expect(page.getByRole('heading', { name: 'Observaciones de asistencia' })).toBeVisible()
    await expect(page.getByText('Primera observación', { exact: true })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Eliminar', exact: true })).toHaveCount(0)
    await expect(page.getByText('Programa sin sesiones · Sesión de apertura · 20/07/2026').first()).toBeVisible()
    await expect(page.getByPlaceholder(/Escribir observación de asistencia/)).toHaveCount(0)
    await page.getByRole('button', { name: 'Nueva observación' }).click()
    const attendanceObservationInput = page.getByPlaceholder(/Escribir observación de asistencia/)
    await expect(attendanceObservationInput).toBeVisible()
    await attendanceObservationInput.fill('Primera alta consecutiva')
    await page.getByRole('button', { name: 'Agregar', exact: true }).click()
    await expect(attendanceObservationInput).toBeVisible()
    await expect(attendanceObservationInput).toHaveValue('')
    await attendanceObservationInput.fill('Segunda alta consecutiva')
    await page.getByRole('button', { name: 'Agregar', exact: true }).click()
    await expect(attendanceObservationInput).toBeVisible()
    await expect(attendanceObservationInput).toHaveValue('')
    await expect.poll(() => addedAttendanceObservationBodies.length).toBe(2)
    expect(addedAttendanceObservationBodies.map(body => body.notes)).toEqual(['Primera alta consecutiva', 'Segunda alta consecutiva'])
    await page.getByRole('button', { name: 'Cerrar observaciones' }).click()

    await attendanceDialog.getByRole('button', { name: 'Presente: Álexis Tarillo Mejio' }).click()
    await page.setViewportSize({ width: 465, height: 818 })
    await expect(attendanceDialog.getByRole('button', { name: 'Guardar Asistencia' })).toBeVisible()
    const saveRequest = page.waitForRequest(request => request.url().endsWith('/api/programs/program-1/sessions/session-previous/attendance/batch') && request.method() === 'POST')
    await attendanceDialog.getByRole('button', { name: 'Guardar Asistencia' }).click()
    expect((await saveRequest).postDataJSON()).toEqual({ records: [{ participant_id: 'program-participant-1', status: 'present', expected_status: 'absent' }] })
  })

  test('Asistencia Kanban fija sus cabeceras, acepta destinos vacíos y mantiene compactas las observaciones', async ({ page }) => {
    test.setTimeout(120_000)
    await page.setViewportSize({ width: 465, height: 818 })
    await authenticate(page)

    const longObservation = 'Esta observación extensa solo debe aparecer dentro de la ventana de observaciones y nunca agrandar la ficha Kanban.'
    const boardRoster = Array.from({ length: 24 }, (_, index) => ({
      participant_id: `board-participant-${index + 1}`,
      contact_id: `board-contact-${index + 1}`,
      contact_name: `Participante Kanban ${String(index + 1).padStart(2, '0')}`,
      contact_phone: `5198800${String(index + 1).padStart(3, '0')}`,
      participation_status: 'active',
      enrolled_at: mockNow,
      attendance_status: 'present',
      observation_count: index === 11 ? 50 : 0,
      observation_preview: index === 11 ? [{ id: 'board-observation-1', notes: longObservation, created_by_name: 'Responsive QA', created_at: mockNow }] : [],
    }))
    const boardObservations = Array.from({ length: 50 }, (_, index) => ({
      id: `board-observation-${index + 1}`,
      notes: index === 0 ? longObservation : `Observación histórica ${index + 1}`,
      created_by_name: 'Responsive QA',
      created_at: mockNow,
      source_label: 'Programa sin sesiones · Sesión de apertura · 20/07/2026',
    }))
    const attendanceWrites: Array<{ records: Array<{ participant_id: string; status: string; expected_status: string }> }> = []
    let attendanceRosterRequests = 0

    await page.route('**/api/programs/program-1/sessions', route => route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify([mockPreviousSession]),
    }))
    await page.route('**/api/programs/program-1/sessions/session-previous/roster', route => {
      // Search is intentionally local and must not reload the roster.
      attendanceRosterRequests += 1
      return route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({ success: true, roster: boardRoster }),
      })
    })
    await page.route('**/api/programs/program-1/sessions/session-previous/observations', route => route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({ success: true, observations: [] }),
    }))
    await page.route(/\/api\/programs\/program-1\/sessions\/session-previous\/participants\/board-participant-12\/attendance-observations$/, route => route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({ success: true, observations: boardObservations }),
    }))
    await page.route('**/api/programs/program-1/sessions/session-previous/attendance/batch', async route => {
      attendanceWrites.push(route.request().postDataJSON())
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ success: true, count: 1 }) })
    })

    await page.goto(`${baseURL}/dashboard/programs/program-1`, { waitUntil: 'domcontentloaded' })
    await page.getByRole('tab', { name: 'Sesiones', exact: true }).click()
    await page.setViewportSize({ width: 1510, height: 987 })
    await page.getByRole('button', { name: 'Asistencia', exact: true }).click()

    const dialog = page.getByRole('dialog', { name: 'Tomar asistencia' })
    await dialog.getByRole('button', { name: 'Tablero' }).click()
    const scrollViewport = dialog.getByTestId('program-attendance-scroll')
    const stickyHeader = dialog.getByTestId('program-attendance-board-header')
    const headerScroller = dialog.getByTestId('program-attendance-board-header-scroll')
    const board = dialog.getByTestId('program-attendance-board')
    await expect(stickyHeader).toBeVisible()
    const attendanceSearch = dialog.getByRole('searchbox', { name: 'Buscar participante por nombre o teléfono' })
    await expect(attendanceSearch).toBeVisible()
    const rosterRequestsBeforeSearch = attendanceRosterRequests
    await attendanceSearch.fill('kanban 12')
    await expect(dialog.getByText('Mostrando 1 de 24 participantes')).toBeVisible()
    await expect(dialog.locator('[data-attendance-participant-card="board-participant-12"]')).toHaveCount(1)
    await expect(dialog.locator('[data-attendance-participant-card="board-participant-11"]')).toHaveCount(0)
    expect(attendanceRosterRequests).toBe(rosterRequestsBeforeSearch)
    await dialog.getByRole('button', { name: 'Limpiar búsqueda de asistencia' }).click()
    await expect(dialog.locator('[data-attendance-participant-card="board-participant-11"]')).toHaveCount(1)
    await attendanceSearch.fill('sin coincidencias')
    await expect(dialog.getByTestId('program-attendance-no-results')).toBeVisible()
    await dialog.getByTestId('program-attendance-no-results').getByRole('button', { name: 'Limpiar búsqueda' }).click()
    await expect(dialog.locator('[data-attendance-participant-card="board-participant-12"]')).toHaveCount(1)

    await board.evaluate(element => {
      element.scrollLeft = 160
      element.dispatchEvent(new Event('scroll', { bubbles: true }))
    })
    await expect.poll(() => headerScroller.evaluate(element => element.scrollLeft)).toBe(160)
    const [presentHeaderBox, presentColumnBox] = await Promise.all([
      dialog.locator('[data-attendance-column-header="present"]').boundingBox(),
      dialog.locator('[data-attendance-column="present"]').boundingBox(),
    ])
    expect(presentHeaderBox).not.toBeNull()
    expect(presentColumnBox).not.toBeNull()
    expect(Math.abs(presentHeaderBox!.x - presentColumnBox!.x)).toBeLessThanOrEqual(1)
    await board.evaluate(element => {
      element.scrollLeft = 0
      element.dispatchEvent(new Event('scroll', { bubbles: true }))
    })
    await dialog.getByRole('button', { name: 'Maximizar ventana de asistencia' }).click()
    await scrollViewport.evaluate(element => { element.scrollTop = 900 })
    await expect.poll(async () => {
      const [viewportBox, headerBox] = await Promise.all([scrollViewport.boundingBox(), stickyHeader.boundingBox()])
      if (!viewportBox || !headerBox) return Number.POSITIVE_INFINITY
      return Math.abs(headerBox.y - viewportBox.y)
    }).toBeLessThanOrEqual(4)

    const sourceCard = dialog.locator('[data-attendance-participant-card="board-participant-12"]')
    await sourceCard.scrollIntoViewIfNeeded()
    const observationButton = sourceCard.getByRole('button', { name: /Ver .* observaciones de asistencia de Participante Kanban 12/ })
    await expect(observationButton).toHaveText('Ver 50')
    await expect(sourceCard.getByText(longObservation, { exact: true })).toHaveCount(0)
    await expect(sourceCard.getByText('Responsive QA', { exact: true })).toHaveCount(0)
    await observationButton.click()
    await expect(page.getByRole('heading', { name: 'Observaciones de asistencia' })).toBeVisible()
    await expect(page.getByText(longObservation, { exact: true })).toBeVisible()
    await page.getByRole('button', { name: 'Cerrar observaciones' }).click()

    const sourceHandle = sourceCard.getByRole('button', { name: 'Mover a Participante Kanban 12' })
    const emptyDestination = dialog.getByRole('region', { name: 'Confirmado: 0 participantes' })
    const emptySurface = emptyDestination.locator('[data-attendance-column-surface]')
    const [handleBox, destinationBox, surfaceBox, viewportBox, stickyBox] = await Promise.all([
      sourceHandle.boundingBox(),
      emptyDestination.boundingBox(),
      emptySurface.boundingBox(),
      scrollViewport.boundingBox(),
      stickyHeader.boundingBox(),
    ])
    expect(handleBox).not.toBeNull()
    expect(destinationBox).not.toBeNull()
    expect(surfaceBox).not.toBeNull()
    expect(viewportBox).not.toBeNull()
    expect(stickyBox).not.toBeNull()
    const destinationY = Math.min(
      destinationBox!.y + destinationBox!.height - 24,
      viewportBox!.y + viewportBox!.height - 48,
    )
    expect(destinationY).toBeGreaterThan(surfaceBox!.y + surfaceBox!.height + 24)
    expect(destinationY).toBeGreaterThan(stickyBox!.y + stickyBox!.height)
    await page.mouse.move(handleBox!.x + handleBox!.width / 2, handleBox!.y + handleBox!.height / 2)
    await page.mouse.down()
    await page.mouse.move(handleBox!.x + handleBox!.width / 2 + 10, handleBox!.y + handleBox!.height / 2 + 8, { steps: 3 })
    await page.mouse.move(destinationBox!.x + destinationBox!.width / 2, destinationY, { steps: 20 })
    await expect(emptyDestination).toHaveClass(/ring-2/)
    await page.mouse.up()

    await expect(dialog.getByRole('region', { name: 'Confirmado: 1 participante' }).locator('[data-attendance-participant-card="board-participant-12"]')).toHaveCount(1)
    expect(attendanceWrites).toHaveLength(0)
    await dialog.getByRole('button', { name: 'Guardar Asistencia' }).click()
    await expect.poll(() => attendanceWrites.length).toBe(1)
    expect(attendanceWrites[0]).toEqual({ records: [{ participant_id: 'board-participant-12', status: 'confirmed', expected_status: 'present' }] })
  })

  test('Asistencia permite reintentar una carga 500 y no cierra ni pierde cambios si falla el guardado', async ({ page }) => {
    await page.setViewportSize({ width: 375, height: 812 })
    await authenticate(page)
    let attendanceLoadAttempts = 0
    const failedAttendanceBodies: Array<{ records: Array<{ participant_id: string; status: string; expected_status: string }> }> = []
    await page.route('**/api/programs/program-1/sessions', route => route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify([mockPreviousSession]),
    }))
    await page.route('**/api/programs/program-1/sessions/session-previous/roster', async route => {
      attendanceLoadAttempts += 1
      await route.fulfill(attendanceLoadAttempts === 1
        ? { status: 500, contentType: 'application/json', body: JSON.stringify({ error: 'No se pudo consultar la asistencia' }) }
        : { status: 200, contentType: 'application/json', body: JSON.stringify({ success: true, roster: [{
          participant_id: 'program-participant-1',
          contact_id: 'program-contact-1',
          contact_name: 'Álexis Tarillo Mejio',
          contact_phone: '5192300100',
          participation_status: 'active',
          enrolled_at: mockNow,
          attendance_status: '',
          observation_count: 0,
          observation_preview: [],
        }] }) })
    })
    await page.route('**/api/programs/program-1/sessions/session-previous/observations', route => route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({ success: true, observations: [] }),
    }))
    await page.route('**/api/programs/program-1/sessions/session-previous/attendance/batch', async route => {
      failedAttendanceBodies.push(route.request().postDataJSON())
      await route.fulfill({
        status: 500,
        contentType: 'application/json',
        body: JSON.stringify({ error: 'No se pudo guardar la asistencia' }),
      })
    })
    await page.goto(`${baseURL}/dashboard/programs/program-1`, { waitUntil: 'domcontentloaded' })

    await page.getByRole('tab', { name: 'Sesiones', exact: true }).click()
    const openAttendanceButton = page.getByRole('button', { name: 'Asistencia', exact: true })
    await openAttendanceButton.click()
    const dialog = page.getByRole('dialog', { name: 'Tomar asistencia' })
    await expect(dialog).toBeVisible()
    await expect(dialog.getByText('No se pudo consultar la asistencia', { exact: true })).toBeVisible()
    await dialog.getByRole('button', { name: 'Reintentar' }).click()
    await expect(dialog.getByRole('button', { name: 'Añadir observación de asistencia de Álexis Tarillo Mejio', exact: true })).toBeVisible()
    await expect(dialog.getByRole('button', { name: /Ver .* observaciones de asistencia/ })).toHaveCount(0)
    const saveButton = dialog.getByRole('button', { name: 'Guardar Asistencia' })
    await expect(saveButton).toBeDisabled()

    const presentButton = dialog.getByRole('button', { name: 'Presente: Álexis Tarillo Mejio' })
    await presentButton.click()
    await expect(saveButton).toBeEnabled()
    await saveButton.click()
    await expect(page.getByText('No se pudo guardar la asistencia. No se aplicaron cambios parciales.', { exact: true })).toBeVisible()
    await expect(dialog).toBeVisible()
    expect(failedAttendanceBodies[0]).toEqual({ records: [{ participant_id: 'program-participant-1', status: 'present', expected_status: '' }] })

    const lateButton = dialog.getByRole('button', { name: 'Tarde: Álexis Tarillo Mejio' })
    await lateButton.click()
    await expect(lateButton).toHaveClass(/ring-2/)
    await saveButton.click()
    await expect.poll(() => failedAttendanceBodies.length).toBe(2)
    expect(failedAttendanceBodies[1]).toEqual({ records: [{ participant_id: 'program-participant-1', status: 'late', expected_status: '' }] })
    await expect(dialog).toBeVisible()
    await expect(saveButton).toBeEnabled()
  })

  test('Programas foto: recorte JPEG, error, conflicto, reintento y eliminación conservan la configuración pendiente', async ({ page }, testInfo) => {
    test.skip(!useMockSession, 'Esta prueba usa API simulada')
    test.setTimeout(testInfo.project.name === 'responsive-mobile-safari' ? 180_000 : 120_000)
    await page.setViewportSize({ width: 1440, height: 900 })
    await authenticate(page)
    const state = await installProgramIdentityMock(page)
    await page.goto(`${baseURL}/dashboard/programs/program-1`, { waitUntil: 'domcontentloaded' })
    await page.getByRole('button', { name: 'Editar programa' }).click()
    const settings = page.getByRole('dialog', { name: 'Editar programa', exact: true })
    await settings.getByRole('textbox', { name: 'Nombre' }).fill('Nombre local pendiente')
    const source = await programPhotoFixture(page)
    const fileChooser = page.waitForEvent('filechooser')
    await settings.getByRole('button', { name: 'Subir foto' }).click()
    await (await fileChooser).setFiles(source)
    let editor = page.getByRole('dialog', { name: 'Editar foto del programa', exact: true })
    await expectInsideVisualViewport(page, editor)
    await expect(editor.getByRole('button', { name: 'Guardar foto' })).toBeEnabled()
    const zoom = editor.getByRole('slider', { name: 'Zoom', exact: true })
    await zoom.focus(); await zoom.press('Home')
    for (let step = 0; step < 10; step++) await zoom.press('ArrowRight')
    await editor.getByRole('button', { name: 'Girar', exact: true }).click()
    state.failNextPhoto(503)
    await editor.getByRole('button', { name: 'Guardar foto' }).click()
    await expect(editor.getByRole('alert')).toContainText('Reintenta')
    await expect(editor.getByRole('slider', { name: 'Zoom', exact: true })).toHaveValue('1.5')
    await editor.getByRole('button', { name: 'Guardar foto' }).click()
    await expect(editor).toBeHidden()
    await expect(settings.getByRole('textbox', { name: 'Nombre' })).toHaveValue('Nombre local pendiente')
    await expect(settings.getByRole('button', { name: 'Cambiar foto' })).toBeVisible()
    expect(state.avatarWrites.map(write => write.revision)).toEqual([0, 0])
    const encoded = state.avatarWrites[1].bytes!
    expect(encoded.byteLength).toBeLessThanOrEqual(250 * 1024)
    expect(encoded.subarray(0, 2).equals(Buffer.from([255, 216]))).toBe(true)
    const dimensions = await page.evaluate(async dataURL => { const image = new Image(); image.src = dataURL; await image.decode(); return [image.naturalWidth, image.naturalHeight] }, `data:image/jpeg;base64,${encoded.toString('base64')}`)
    expect(dimensions).toEqual([512, 512])

    const replacementChooser = page.waitForEvent('filechooser')
    await settings.getByRole('button', { name: 'Cambiar foto' }).click()
    await (await replacementChooser).setFiles(source)
    editor = page.getByRole('dialog', { name: 'Editar foto del programa', exact: true })
    await expect(editor.getByRole('button', { name: 'Guardar foto' })).toBeEnabled()
    state.failNextPhoto(409)
    await editor.getByRole('button', { name: 'Guardar foto' }).click()
    await expect(editor.getByRole('alert')).toContainText('otra ventana')
    await editor.getByRole('button', { name: 'Actualizar versión' }).click()
    await editor.getByRole('button', { name: 'Guardar foto' }).click()
    await expect(editor).toBeHidden()
    expect(state.avatarWrites.map(write => write.revision)).toEqual([0, 0, 1, 2])
    await expect(settings.getByRole('textbox', { name: 'Nombre' })).toHaveValue('Nombre local pendiente')
    await expect(settings.getByRole('textbox', { name: 'Descripción' })).toHaveValue('Descripción actualizada en otra ventana')
    await settings.getByRole('button', { name: 'Quitar', exact: true }).click()
    await page.getByRole('dialog', { name: 'Quitar foto del programa' }).getByRole('button', { name: 'Quitar foto', exact: true }).click()
    await expect(settings.getByRole('button', { name: 'Subir foto' })).toBeVisible()
    expect(state.avatarWrites.at(-1)).toEqual({ method: 'DELETE', revision: 3 })
    if (captureVisuals) await page.screenshot({ path: testInfo.outputPath('programas-foto-antes-de-guardar.png') })
    await settings.getByRole('button', { name: 'Guardar cambios' }).click()
    await expect(settings).toBeHidden()
    expect(state.programWrites).toHaveLength(1)
    expect(state.programWrites[0]).toMatchObject({ name: 'Nombre local pendiente', description: 'Descripción actualizada en otra ventana' })
  })

  test('Programas configuración: ventana 840x655, geometría y recorte sobreviven escritorio móvil escritorio', async ({ page }, testInfo) => {
    test.skip(!useMockSession, 'Esta prueba usa API simulada')
    test.setTimeout(120_000)
    await page.setViewportSize({ width: 840, height: 655 })
    await authenticate(page)
    const state = await installProgramIdentityMock(page)
    await page.goto(`${baseURL}/dashboard/programs/program-1`, { waitUntil: 'domcontentloaded' })
    await page.getByRole('button', { name: 'Editar programa' }).click()
    const settings = page.getByRole('dialog', { name: 'Editar programa', exact: true })
    await expectInsideVisualViewport(page, settings)
    await expect(settings.getByRole('button', { name: 'Guardar cambios' })).toBeVisible()
    await settings.getByRole('textbox', { name: 'Descripción' }).fill('Borrador protegido al cambiar de tamaño')
    if (captureVisuals) await page.screenshot({ path: testInfo.outputPath('programas-configuracion-840x655.png'), fullPage: false, style: 'nextjs-portal { display: none !important; }' })
    await page.setViewportSize({ width: 1440, height: 900 })
    await settings.getByRole('button', { name: 'Ventana flotante' }).click()
    const shell = page.locator('[data-window-kind="program-settings"]')
    await expect(shell).toHaveAttribute('data-window-mode', 'floating')
    const before = await settings.boundingBox()
    const title = await settings.getByRole('heading', { name: 'Editar programa' }).boundingBox()
    await page.mouse.move(title!.x + 15, title!.y + 10); await page.mouse.down(); await page.mouse.move(title!.x + 55, title!.y + 30, { steps: 5 }); await page.mouse.up()
    await expect.poll(async () => (await settings.boundingBox())!.x).toBeGreaterThan(before!.x + 10)
    const moved = await settings.boundingBox()
    await page.mouse.move(moved!.x + moved!.width - 3, moved!.y + moved!.height - 3); await page.mouse.down(); await page.mouse.move(moved!.x + moved!.width + 25, moved!.y + moved!.height + 10, { steps: 5 }); await page.mouse.up()
    await expect.poll(async () => (await settings.boundingBox())!.width).toBeGreaterThan(moved!.width)
    await settings.getByRole('button', { name: 'Maximizar', exact: true }).click()
    await expect(shell).toHaveAttribute('data-window-mode', 'maximized')
    await settings.getByRole('button', { name: 'Restaurar', exact: true }).click()
    await expect(shell).toHaveAttribute('data-window-mode', 'floating')
    await settings.getByRole('button', { name: 'Acoplar a la derecha' }).click()
    await expect(shell).toHaveAttribute('data-window-mode', 'docked')
    await settings.getByRole('button', { name: 'Ventana flotante' }).click()
    const restored = await settings.boundingBox()
    const source = await programPhotoFixture(page)
    const picker = page.waitForEvent('filechooser')
    await settings.getByRole('button', { name: 'Subir foto' }).click()
    await (await picker).setFiles(source)
    const editor = page.getByRole('dialog', { name: 'Editar foto del programa', exact: true })
    const zoom = editor.getByRole('slider', { name: 'Zoom', exact: true })
    await expect(editor.getByRole('button', { name: 'Guardar foto' })).toBeEnabled()
    await zoom.focus(); await zoom.press('Home')
    for (let step = 0; step < 13; step++) await zoom.press('ArrowRight')
    await page.setViewportSize({ width: 536, height: 655 })
    await expect(settings).toBeHidden(); await expect(editor).toBeHidden()
    await expect.poll(() => page.evaluate(() => Boolean(document.activeElement?.closest('[hidden],[inert]')))).toBe(false)
    expect(state.avatarWrites).toHaveLength(0); expect(state.programWrites).toHaveLength(0)
    await page.setViewportSize({ width: 1440, height: 900 })
    await expect(editor).toBeVisible(); await expect(zoom).toHaveValue('1.65'); await expect(zoom).toBeFocused()
    await editor.getByRole('button', { name: 'Cancelar', exact: true }).click()
    await page.getByRole('dialog', { name: '¿Descartar el recorte?' }).getByRole('button', { name: 'Descartar', exact: true }).click()
    await expect(settings.getByRole('textbox', { name: 'Descripción' })).toHaveValue('Borrador protegido al cambiar de tamaño')
    const after = await settings.boundingBox()
    expect(Math.abs(after!.x - restored!.x)).toBeLessThan(2); expect(Math.abs(after!.width - restored!.width)).toBeLessThan(2)
    await expectInsideVisualViewport(page, settings)
    await settings.getByRole('button', { name: 'Cancelar', exact: true }).click()
    await expect(page.getByRole('alertdialog', { name: '¿Descartar los cambios?' })).toBeVisible()
    await page.getByRole('button', { name: 'Seguir editando', exact: true }).click()
    expect(state.avatarWrites).toHaveLength(0); expect(state.programWrites).toHaveLength(0)
  })

  test('Programas ciclo de vida: concluir, archivar, restaurar Completado y reabrir conserva el padrón', async ({ page }, testInfo) => {
    test.skip(!useMockSession, 'Esta prueba usa API simulada')
    test.setTimeout(90_000)
    await page.setViewportSize({ width: 1440, height: 900 })
    await authenticate(page)
    const state = await installProgramIdentityMock(page)
    await page.goto(`${baseURL}/dashboard/programs/program-1`, { waitUntil: 'domcontentloaded' })
    await page.getByRole('button', { name: 'Concluir programa', exact: true }).click()
    const conclusion = page.getByRole('alertdialog', { name: 'Concluir programa' })
    await expect(conclusion).toContainText('No se podrán añadir participantes ni crear sesiones')
    await conclusion.getByRole('button', { name: 'Concluir programa', exact: true }).click()
    await expect(page.getByRole('button', { name: 'Reabrir programa', exact: true })).toBeVisible()
    expect(state.current().status).toBe('completed')
    await page.getByRole('button', { name: /Sesiones/ }).first().click()
    await expect(page.getByRole('button', { name: 'Nueva Sesión', exact: true })).toHaveCount(0)
    await expect(page.getByRole('button', { name: 'Generar Horario', exact: true })).toHaveCount(0)
    if (captureVisuals) await page.screenshot({ path: testInfo.outputPath('programas-completado-escritorio.png') })
    await page.getByRole('button', { name: 'Más opciones', exact: true }).click()
    await page.getByRole('button', { name: 'Archivar', exact: true }).click()
    await page.getByRole('alertdialog', { name: 'Archivar programa' }).getByRole('button', { name: 'Archivar programa', exact: true }).click()
    await expect.poll(() => state.current().status).toBe('archived')
    expect(state.current().archived_from_status).toBe('completed')
    await page.getByRole('button', { name: 'Más opciones', exact: true }).click()
    await page.getByRole('button', { name: 'Desarchivar', exact: true }).click()
    const restoration = page.getByRole('alertdialog', { name: 'Desarchivar programa' })
    await expect(restoration).toContainText('volverá a Completados')
    await restoration.getByRole('button', { name: 'Desarchivar programa', exact: true }).click()
    await expect(page.getByRole('button', { name: 'Reabrir programa', exact: true })).toBeVisible()
    await page.getByRole('button', { name: 'Reabrir programa', exact: true }).click()
    await page.getByRole('alertdialog', { name: 'Reabrir programa' }).getByRole('button', { name: 'Reabrir programa', exact: true }).click()
    await expect(page.getByRole('button', { name: 'Concluir programa', exact: true })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Nueva Sesión', exact: true })).toBeVisible()
    expect(state.programWrites.map(write => write.status)).toEqual(['completed', 'archived', 'completed', 'active'])
    expect(state.current().participant_count).toBe(6)
    await page.setViewportSize({ width: 536, height: 655 })
    await expect(page.getByRole('button', { name: 'Concluir programa', exact: true })).toHaveCount(0)
    await expect(page.getByRole('button', { name: 'Nueva Sesión', exact: true })).toHaveCount(0)
  })

  test('Programas configura, persiste y ordena las columnas de Salud con ratón y teclado', async ({ page }) => {
    test.setTimeout(120_000)
    await page.setViewportSize({ width: 1440, height: 900 })
    await authenticate(page)

    let canonicalProgram = {
      id: 'program-1', account_id: 'account-responsive', name: 'Programa sin sesiones', description: '',
      status: 'active', color: '#10b981', created_by: 'user-responsive', created_at: mockNow, updated_at: mockNow,
      participant_count: 6, session_count: 0, type: 'course',
      health_view_columns: ['health', 'attendance', 'signals'],
    }
    await page.route('**/api/programs/program-1', async route => {
      if (route.request().method() === 'PUT') {
        const body = route.request().postDataJSON()
        canonicalProgram = { ...canonicalProgram, ...body, updated_at: '2026-07-17T13:00:00.000Z' }
      }
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(canonicalProgram) })
    })
    await page.goto(`${baseURL}/dashboard/programs/program-1`, { waitUntil: 'domcontentloaded' })

    const table = page.getByRole('table').first()
    await expect(table.getByRole('button', { name: /Ordenar por Participante/ })).toBeVisible({ timeout: 30_000 })
    await expect(table.getByRole('button', { name: /Ordenar por Salud/ })).toBeVisible()
    await expect(table.getByRole('button', { name: /Ordenar por Asistencia/ })).toBeVisible()
    await expect(table.getByRole('button', { name: /Ordenar por Señales/ })).toBeVisible()
    await expect(table.getByRole('button', { name: /Ordenar por Ingreso/ })).toHaveCount(0)
    await expect(table.getByRole('button', { name: /Ordenar por Antigüedad/ })).toHaveCount(0)

    await page.getByRole('button', { name: 'Editar programa' }).click()
    const dialog = page.getByRole('dialog', { name: 'Editar programa' })
    await dialog.getByRole('button', { name: /Vista de participantes/ }).click()
    await expect(dialog.getByRole('checkbox', { name: 'Participante siempre visible' })).toBeDisabled()
    await expect(dialog.getByRole('checkbox', { name: 'Acciones siempre visible' })).toBeDisabled()
    await dialog.getByRole('checkbox', { name: 'Fecha de incorporación' }).check()
    await dialog.getByRole('checkbox', { name: 'Antigüedad' }).check()
    const saveRequest = page.waitForRequest(request => request.url().endsWith('/api/programs/program-1') && request.method() === 'PUT')
    await dialog.getByRole('button', { name: 'Guardar cambios' }).click()
    expect((await saveRequest).postDataJSON()).toMatchObject({
      health_view_columns: ['health', 'attendance', 'signals', 'enrolled_at', 'tenure'],
      expected_updated_at: mockNow,
    })

    await expect(table.getByRole('button', { name: /Ordenar por Ingreso/ })).toBeVisible()
    await expect(table.getByRole('button', { name: /Ordenar por Antigüedad/ })).toBeVisible()
    await expect(table.getByText('10 jul 2026', { exact: true })).toBeVisible()
    await expect(table.getByLabel(/Antigüedad: 0 años, 0 meses y 7 días/)).toBeVisible()

    const participantSort = table.getByRole('button', { name: /Ordenar por Participante/ })
    await participantSort.click()
    await participantSort.click()
    await expect(table.getByRole('columnheader', { name: /Ordenar por Participante/ })).toHaveAttribute('aria-sort', 'descending')
    await expect(table.locator('tbody tr').first()).toContainText('Participante Móvil 6')

    const enrollmentSort = table.getByRole('button', { name: /Ordenar por Ingreso/ })
    await enrollmentSort.focus()
    await page.keyboard.press('Enter')
    await expect(table.getByRole('columnheader', { name: /Ordenar por Ingreso/ })).toHaveAttribute('aria-sort', 'ascending')
    await expect(table.locator('tbody tr').first()).toContainText('Álexis Tarillo Mejio')

    await participantSort.click()
    await participantSort.click()
    await page.getByRole('textbox', { name: 'Buscar participante por nombre o teléfono' }).fill('participante móvil')
    await expect(table.locator('tbody tr')).toHaveCount(5)
    await expect(table.locator('tbody tr').first()).toContainText('Participante Móvil 6')
    await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(1)

    await page.reload({ waitUntil: 'domcontentloaded' })
    const reloadedTable = page.getByRole('table').first()
    await expect(reloadedTable.getByRole('button', { name: /Ordenar por Ingreso/ })).toBeVisible({ timeout: 30_000 })
    await expect(reloadedTable.getByRole('button', { name: /Ordenar por Antigüedad/ })).toBeVisible()
  })

  test('Programas móvil separa el padrón activo del historial sin perder las participaciones', async ({ page }) => {
    test.setTimeout(90_000)
    await page.setViewportSize({ width: 320, height: 568 })
    await authenticate(page)
    const historicalParticipants = [
      { ...mockProgramParticipants[0], id: 'program-participant-7', contact_id: 'program-contact-7', contact_name: 'Participante retirado', contact_phone: '5192300107', status: 'dropped', dropped_at: '2026-07-16T12:00:00.000Z', drop_reason: 'Cambio de horario' },
      { ...mockProgramParticipants[1], id: 'program-participant-8', contact_id: 'program-contact-8', contact_name: 'Participante completado', contact_phone: '5192300108', status: 'completed', completed_at: '2026-07-17T12:00:00.000Z' },
    ]
    await page.route('**/api/programs/program-1/participants', route => route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify([...mockProgramParticipants, ...historicalParticipants]),
    }))
    await page.goto(`${baseURL}/dashboard/programs/program-1`, { waitUntil: 'domcontentloaded' })

    await expect(page.getByRole('button', { name: 'Estado de participantes: Activos 6' })).toBeVisible()
    await expect(page.getByTestId('mobile-program-participant-row')).toHaveCount(6)
    await expect(page.getByText('Participante retirado', { exact: true })).toHaveCount(0)

    await page.getByRole('button', { name: 'Estado de participantes: Activos 6' }).click()
    await page.getByRole('option', { name: /Historial 2/ }).click()
    await expect(page.getByRole('button', { name: 'Estado de participantes: Historial 2' })).toBeVisible()
    await expect(page.getByTestId('mobile-program-participant-history-row')).toHaveCount(2)
    await expect(page.getByText('Participante retirado', { exact: true })).toBeVisible()
    await expect(page.getByText('Cambio de horario', { exact: true })).toBeVisible()
    await expect(page.getByText('Participante completado', { exact: true })).toBeVisible()
    await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(1)
  })

  test('Programas a 522x655 muestra dos secciones y conserva búsqueda sin acciones de escritorio', async ({ page }, testInfo) => {
    test.setTimeout(90_000)
    await page.setViewportSize({ width: 522, height: 655 })
    await authenticate(page)
    await page.goto(`${baseURL}/dashboard/programs/program-1`, { waitUntil: 'domcontentloaded' })

    const participantsTab = page.getByRole('tab', { name: 'Participantes', exact: true })
    const sessionsTab = page.getByRole('tab', { name: 'Sesiones', exact: true })
    await expect(participantsTab).toHaveAttribute('aria-selected', 'true', { timeout: 30_000 })
    await expect(sessionsTab).toBeVisible()
    for (const tab of [participantsTab, sessionsTab]) {
      const box = await tab.boundingBox()
      expect(box?.height).toBeGreaterThanOrEqual(44)
    }
    for (const name of ['Agregar participantes', 'Exportar participantes filtrados a Excel', 'Plan e instructores', 'Estadísticas', 'Encuestas']) {
      await expect(page.getByRole('button', { name, exact: true })).toHaveCount(0)
    }
    await expect(page.getByRole('button', { name: /Cambiar sección/ })).toHaveCount(0)
    const search = page.getByRole('textbox', { name: 'Buscar participante por nombre o teléfono' })
    const searchBox = await search.boundingBox()
    const scopeBox = await page.getByRole('button', { name: 'Estado de participantes: Activos 6' }).boundingBox()
    expect(searchBox?.width).toBeGreaterThan(240)
    expect(Math.abs(searchBox!.y - scopeBox!.y)).toBeLessThanOrEqual(2)
    expect(scopeBox!.x + scopeBox!.width - searchBox!.x).toBeGreaterThan(450)
    await search.fill('sin coincidencias')
    await expect(page.getByTestId('mobile-program-participant-row')).toHaveCount(0)
    await expect(page.getByRole('button', { name: 'Agregar participantes' })).toHaveCount(0)
    await search.fill('')
    await expect(page.getByTestId('mobile-program-participant-row')).toHaveCount(6)
    if (captureVisuals) await page.screenshot({ path: testInfo.outputPath('programas-522x655-participantes.png'), fullPage: false, style: 'nextjs-portal { display: none !important; }' })

    await sessionsTab.click()
    await expect(sessionsTab).toHaveAttribute('aria-selected', 'true')
    await expect(page.getByRole('heading', { name: 'Sin sesiones programadas' })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Nueva Sesión' })).toHaveCount(0)
    await expect(page.getByRole('button', { name: 'Generar Horario' })).toHaveCount(0)
    await participantsTab.click()
    await expect(search).toHaveValue('')
    await expect(page.getByTestId('mobile-program-participant-row')).toHaveCount(6)
    await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(1)
    await page.setViewportSize({ width: 1440, height: 900 })
    await expect(page.getByRole('button', { name: 'Plan e instructores' })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Estadísticas', exact: true })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Encuestas', exact: true })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Agregar', exact: true })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Exportar participantes filtrados a Excel' })).toBeVisible()
    if (captureVisuals) await page.screenshot({ path: testInfo.outputPath('programas-1440x900-escritorio.png'), fullPage: false, style: 'nextjs-portal { display: none !important; }' })
  })

  test('Programas conserva selección y búsqueda del alta al estrechar y escribe solo al confirmar', async ({ page }) => {
    test.setTimeout(90_000)
    await page.setViewportSize({ width: 1440, height: 900 })
    await authenticate(page)
    const participantWrites: unknown[] = []
    await page.route(/\/api\/people\/search(?:\?.*)?$/, route => route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({ success: true, total: 1, people: [{ id: 'contact-new-program', name: 'Contacto para incorporar', phone: '5192300999', email: 'nuevo@example.test', source_type: 'contact', tags: [] }] }),
    }))
    await page.route('**/api/programs/program-1/participants/bulk', async route => {
      participantWrites.push(route.request().postDataJSON())
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ success: true, summary: { requested: 1, created: 1, already_present: 0, rejected: 0 } }) })
    })
    await page.goto(`${baseURL}/dashboard/programs/program-1`, { waitUntil: 'domcontentloaded' })
    await page.getByRole('button', { name: 'Agregar', exact: true }).click()
    const selector = page.getByRole('dialog', { name: 'Agregar participantes', exact: true })
    await expectInsideVisualViewport(page, selector)
    const search = selector.getByPlaceholder('Buscar por nombre, teléfono, email...')
    await expect(search).toBeFocused()
    await search.fill('incorporar')
    await selector.getByRole('button', { name: /Contacto para incorporar.*5192300999/ }).click()
    await expect(selector.getByText('1 seleccionado', { exact: true })).toBeVisible()

    await page.setViewportSize({ width: 522, height: 655 })
    await expect(selector).toBeHidden()
    await expect(page.getByRole('tab', { name: 'Participantes', exact: true })).toHaveAttribute('aria-selected', 'true')
    await expect(page.getByRole('tab', { name: 'Participantes', exact: true })).toBeFocused()
    await page.getByRole('tab', { name: 'Sesiones', exact: true }).click()
    await page.keyboard.press('Escape')
    expect(participantWrites).toEqual([])

    await page.setViewportSize({ width: 1440, height: 900 })
    await expectInsideVisualViewport(page, selector)
    await expect(search).toHaveValue('incorporar')
    await expect(selector.getByText('1 seleccionado', { exact: true })).toBeVisible()
    await expect(selector.getByRole('button', { name: 'Agregar seleccionados (1)', exact: true })).toBeEnabled()
    expect(participantWrites).toEqual([])
    await selector.getByRole('button', { name: 'Agregar seleccionados (1)', exact: true }).click()
    await expect(selector).toBeHidden()
    expect(participantWrites).toEqual([{ contact_ids: ['contact-new-program'] }])
  })

  test('Programas conserva el borrador de mensaje al pasar a consulta móvil sin portales ni envíos', async ({ page }) => {
    test.setTimeout(90_000)
    await page.setViewportSize({ width: 1440, height: 900 })
    await authenticate(page)
    await openWhatsAppParitySurface(page, whatsappParitySurfaces.find(surface => surface.name === 'Programas > participantes')!)
    const composer = page.getByRole('textbox', { name: 'Escribe un mensaje…' })
    await composer.fill('Borrador que continúa en escritorio')
    await page.getByRole('button', { name: 'Abrir selector de emojis' }).click()
    await expect(page.getByRole('dialog', { name: 'Selector de emojis' })).toBeVisible()
    const sends: string[] = []
    page.on('request', request => {
      if (request.method() === 'POST' && ['/api/messages/send', '/api/chats/new'].includes(new URL(request.url()).pathname)) sends.push(request.url())
    })
    await page.setViewportSize({ width: 560, height: 655 })
    await expect(composer).toBeHidden()
    await expect(page.getByRole('dialog', { name: 'Selector de emojis' })).toBeHidden()
    await expect(page.getByRole('heading', { name: 'Detalle del participante', exact: true })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Enviar mensaje a Álexis Tarillo Mejio' })).toHaveCount(0)
    await page.getByRole('button', { name: /Historial general del contacto/ }).click()
    await expect(page.getByText('Observación móvil existente')).toBeVisible()
    await page.setViewportSize({ width: 1440, height: 900 })
    await expect(composer).toBeVisible()
    await expect(composer).toHaveText('Borrador que continúa en escritorio')
    expect(sends).toEqual([])
  })

  test('Programas móvil prioriza búsqueda, filas densas y detalle enfocado sin alterar escritorio', async ({ page }) => {
    test.setTimeout(180_000)
    await page.setViewportSize({ width: 375, height: 812 })
    await authenticate(page)
    await page.goto(`${baseURL}/dashboard/programs/program-1`, { waitUntil: 'domcontentloaded' })

    await expect(page.getByRole('heading', { name: 'Programa sin sesiones' })).toBeVisible({ timeout: 30_000 })
    await expect(page.getByLabel('6 participantes')).toBeVisible()
    await expect(page.getByRole('tab', { name: 'Participantes', exact: true })).toHaveAttribute('aria-selected', 'true')
    await expect(page.getByRole('tab', { name: 'Sesiones', exact: true })).toBeVisible()
    const search = page.getByRole('textbox', { name: 'Buscar participante por nombre o teléfono' })
    await expect(search).toBeVisible()
    await search.focus()
    await expect(search).toBeFocused()
    await expect(page.getByRole('button', { name: 'Agregar participantes' })).toHaveCount(0)
    await expect(page.getByRole('button', { name: 'Exportar participantes filtrados a Excel' })).toHaveCount(0)
    await expect(page.getByText('Salud', { exact: true })).toHaveCount(0)
    await expect(page.getByText('Asistencia', { exact: true })).toHaveCount(0)

    const rows = page.getByTestId('mobile-program-participant-row')
    await expect(rows).toHaveCount(6)
    const firstRowBox = await rows.first().boundingBox()
    expect(firstRowBox?.height).toBeLessThanOrEqual(90)

    await search.fill('alexis')
    await expect(page.getByRole('button', { name: 'Exportar participantes filtrados a Excel' })).toHaveCount(0)
    await page.waitForTimeout(250)
    await expect(rows).toHaveCount(6)
    await expect(rows).toHaveCount(1)
    await expect(page.getByText('Álexis Tarillo Mejio', { exact: true })).toBeVisible()
    await search.press('Enter')
    await search.blur()
    await expect(page.getByRole('button', { name: 'Exportar participantes filtrados a Excel' })).toHaveCount(0)
    await page.getByRole('button', { name: /Álexis Tarillo Mejio.*5192300100.*Activo/ }).click()

    const participantDetail = page.getByRole('dialog', { name: 'Detalle del participante' })
    await expect(participantDetail.getByRole('heading', { name: 'Detalle del participante' })).toBeVisible()
    await expect(page.getByText('participante1@example.test')).toBeVisible()
    await expect(page.getByText('Observación móvil existente')).toHaveCount(0)
    await participantDetail.getByRole('button', { name: /Historial general del contacto/ }).click()
    await expect(page.getByText('Observación móvil existente')).toBeVisible()
    await expect(page.getByText('Participación en el programa')).toBeVisible()
    await participantDetail.getByRole('button', { name: 'Observación', exact: true }).click()
    const contextualComposer = page.getByPlaceholder(/Escribir observación/)
    await expect(contextualComposer).toBeVisible()
    await contextualComposer.fill('Seguimiento exclusivo de este programa')
    const contextualWrite = page.waitForRequest(request => new URL(request.url()).pathname === '/api/interactions' && request.method() === 'POST')
    await page.getByRole('button', { name: 'Agregar', exact: true }).click()
    expect((await contextualWrite).postDataJSON()).toMatchObject({
      program_id: 'program-1', program_participant_id: 'program-participant-1', contact_id: 'program-contact-1', type: 'note', notes: 'Seguimiento exclusivo de este programa',
    })
    await page.getByRole('button', { name: 'Cerrar observaciones' }).click()

    for (const name of ['Modificar fecha de incorporación', 'Completar', 'Retirar', 'Editar']) {
      await expect(participantDetail.getByRole('button', { name, exact: true })).toHaveCount(0)
    }
    await expect(page.getByRole('heading', { name: 'Asistencia y progreso' })).toBeVisible()
    await expect(page.getByText('67%', { exact: true })).toBeVisible()
    await expect(page.getByText('Ética aplicada', { exact: true })).toBeVisible()
    await expect(page.getByLabel('—: Sin registrar')).toBeVisible()
    await expect(page.getByLabel('P: Estuvo presente')).toBeVisible()
    await expect(page.getByLabel('F: Faltó')).toBeVisible()
    await expect(page.getByLabel('T: Asistió, llegó tarde')).toBeVisible()
    await page.getByRole('button', { name: 'Observaciones (2)' }).click()
    const attendanceObservations = page.getByRole('heading', { name: 'Observaciones de asistencia' })
    await expect(attendanceObservations).toBeVisible()
    await expect(page.getByPlaceholder(/Escribir observación de asistencia/)).toHaveCount(0)
    await page.getByRole('button', { name: 'Nueva observación' }).click()
    const attendanceComposer = page.getByPlaceholder(/Escribir observación de asistencia/)
    await attendanceComposer.fill('Seguimiento añadido desde la ficha individual')
    await page.getByRole('button', { name: 'Agregar', exact: true }).click()
    await expect(attendanceComposer).toBeVisible()
    await expect(attendanceComposer).toHaveValue('')
    await page.getByRole('button', { name: 'Cerrar observaciones' }).click()
    await expect(page.getByText('Generar Documento')).toHaveCount(0)
    await expect(page.getByText('Nueva tarea')).toHaveCount(0)
    await expect(page.getByText('Eliminar', { exact: true })).toHaveCount(0)
    await expect(page.getByRole('button', { name: 'Enviar mensaje a Álexis Tarillo Mejio' })).toHaveCount(0)
    await expect(participantDetail.getByRole('button', { name: 'Añadir nota general' })).toHaveCount(0)
    await page.getByRole('button', { name: 'Cerrar detalles' }).click()
    await expect(search).toHaveValue('alexis')

    await page.getByRole('button', { name: 'Abrir observaciones de Álexis Tarillo Mejio' }).click()
    await expect(page.getByRole('heading', { name: 'Historial de Observaciones' })).toBeVisible()
    const observationAuthor = page.getByTestId('observation-author')
    await expect(observationAuthor).toBeVisible()
    await expect(observationAuthor).toContainText('Responsive QA')
    await expect(page.getByPlaceholder(/Escribir observación/)).toHaveCount(0)
    await page.getByRole('button', { name: 'Nueva observación' }).click()
    await expect(page.getByPlaceholder(/Escribir observación/)).toBeVisible()

    await page.setViewportSize({ width: 320, height: 568 })
    await page.goto(`${baseURL}/dashboard/programs/program-1`, { waitUntil: 'domcontentloaded' })
    await expect(page.getByRole('textbox', { name: 'Buscar participante por nombre o teléfono' })).toBeVisible()
    await page.getByRole('button', { name: /Álexis Tarillo Mejio.*5192300100.*Activo/ }).click()
    const narrowDetail = page.getByRole('dialog', { name: 'Detalle del participante' })
    await expectInsideVisualViewport(page, narrowDetail)
    await expect(narrowDetail.getByRole('heading', { name: 'Asistencia y progreso' })).toBeVisible()
    await expect.poll(() => narrowDetail.evaluate(element => element.scrollWidth - element.clientWidth)).toBeLessThanOrEqual(1)
    await narrowDetail.getByRole('button', { name: 'Cerrar detalles' }).click()
    await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(1)

    await page.setViewportSize({ width: 465, height: 818 })
    await page.goto(`${baseURL}/dashboard/programs/program-1`, { waitUntil: 'domcontentloaded' })
    await page.getByRole('button', { name: /Álexis Tarillo Mejio.*5192300100.*Activo/ }).click()
    const phoneDetail = page.getByRole('dialog', { name: 'Detalle del participante' })
    await expectInsideVisualViewport(page, phoneDetail)
    await expect(phoneDetail.getByText('participante1@example.test')).toBeVisible()
    await expect(phoneDetail.getByRole('heading', { name: 'Asistencia y progreso' })).toBeVisible()
    await phoneDetail.getByRole('button', { name: 'Cerrar detalles' }).click()

    await page.setViewportSize({ width: 768, height: 1024 })
    await page.goto(`${baseURL}/dashboard/programs/program-1`, { waitUntil: 'domcontentloaded' })
    const tabletParticipantsTab = page.getByRole('button', { name: /Participantes \(6\)/ })
    await expect(tabletParticipantsTab).toBeAttached({ timeout: 15_000 })
    await tabletParticipantsTab.scrollIntoViewIfNeeded()
    await expect(tabletParticipantsTab).toBeVisible()
    await expect(page.getByRole('textbox', { name: 'Buscar participante por nombre o teléfono' })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Exportar participantes filtrados a Excel' })).toBeVisible()

    await page.setViewportSize({ width: 1440, height: 900 })
    await page.goto(`${baseURL}/dashboard/programs/program-1`, { waitUntil: 'domcontentloaded' })
    await expect(page.getByRole('button', { name: /Participantes \(6\)/ })).toBeVisible()
    await expect(page.getByText('Salud', { exact: true }).first()).toBeVisible()
    await expect(page.getByText('Asistencia', { exact: true }).first()).toBeVisible()
    await expect(page.getByRole('textbox', { name: 'Buscar participante por nombre o teléfono' })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Exportar participantes filtrados a Excel' })).toBeVisible()

    await page.getByRole('button', { name: /Participantes \(6\)/ }).click()
    await page.getByRole('textbox', { name: 'Buscar participante por nombre o teléfono' }).fill('alexis')
    const exportButton = page.getByRole('button', { name: 'Exportar participantes filtrados a Excel' })
    await expect(exportButton).toBeEnabled()
    const [participantsDownload] = await Promise.all([
      page.waitForEvent('download'),
      exportButton.click(),
    ])
    expect(participantsDownload.suggestedFilename()).toBe('Programa_sin_sesiones_participantes.xlsx')
  })

  test('Programas móvil explica con precisión los registros anteriores a la incorporación', async ({ page }) => {
    await page.setViewportSize({ width: 375, height: 812 })
    await authenticate(page)
    await page.goto(`${baseURL}/dashboard/programs/program-1`, { waitUntil: 'domcontentloaded' })
    await page.getByRole('button', { name: /Participante Móvil 2.*Activo/ }).click()
    const detail = page.getByRole('dialog', { name: 'Detalle del participante' })
    await expectInsideVisualViewport(page, detail)
    await expect(detail.getByText('Solo historial', { exact: true })).toBeVisible()
    await expect(detail.getByText('No hay sesiones dentro de su periodo', { exact: true })).toBeVisible()
    await expect(detail.getByText(/1 registro de asistencia anterior a la incorporación/)).toBeVisible()
    await detail.getByRole('button', { name: /Registros fuera del periodo de participación/ }).click()
    await expect(detail.getByText('Sesión anterior a la incorporación', { exact: true })).toBeVisible()
    await expect.poll(() => detail.evaluate(element => element.scrollWidth - element.clientWidth)).toBeLessThanOrEqual(1)
  })

  test('Cursos permite consultar en móvil y conserva la edición de escritorio al estrechar', async ({ page }) => {
    test.setTimeout(60_000)
    await page.setViewportSize({ width: 375, height: 812 })
    await authenticate(page)
    await page.route(/\/api\/programs\/courses(?:\?.*)?$/, route => route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({ courses: [mockCoursePlan, mockSecondCoursePlan, mockThirdCoursePlan], total: 3, page: 1, page_size: 10 }),
    }))
    await page.goto(`${baseURL}/dashboard/programs/courses`, { waitUntil: 'domcontentloaded' })

    await expect(page.getByRole('heading', { name: 'Cursos', exact: true })).toBeVisible({ timeout: 30_000 })
    await expect(page.getByRole('textbox', { name: 'Buscar cursos' })).toBeVisible()
    await expect(page.getByText('Formación inicial', { exact: true })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Editar', exact: true })).toHaveCount(0)
    const firstTrigger = page.getByRole('button', { name: 'Ver detalles de Formación inicial' })
    const secondTrigger = page.getByRole('button', { name: 'Ver detalles de Habilidades prácticas' })
    const thirdTrigger = page.getByRole('button', { name: 'Ver detalles de Comunicación efectiva' })
    await expect(firstTrigger).toHaveAttribute('aria-expanded', 'false')
    await expect(secondTrigger).toHaveAttribute('aria-expanded', 'false')
    await expect(thirdTrigger).toHaveAttribute('aria-expanded', 'false')

    const firstPanelID = await firstTrigger.getAttribute('aria-controls')
    const secondPanelID = await secondTrigger.getAttribute('aria-controls')
    expect(firstPanelID).toBeTruthy()
    expect(secondPanelID).toBeTruthy()
    const firstPanel = page.locator(`#${firstPanelID}`)
    const secondPanel = page.locator(`#${secondPanelID}`)
    await expect(firstPanel).toHaveCount(1)
    await expect(firstPanel).toHaveAttribute('role', 'region')
    await expect(firstPanel).toHaveAttribute('aria-labelledby', await firstTrigger.getAttribute('id') || '')
    await expect(firstPanel).toHaveAttribute('aria-hidden', 'true')
    await expect(firstPanel).toHaveAttribute('inert', '')
    await expect(firstPanel).toHaveClass(/grid-rows-\[0fr\]/)

    await firstTrigger.focus()
    await page.keyboard.press('Tab')
    await expect(secondTrigger).toBeFocused()

    await firstTrigger.click()
    await expect(page.getByRole('button', { name: 'Contraer Formación inicial' })).toHaveAttribute('aria-expanded', 'true')
    await expect(firstPanel).toHaveAttribute('aria-hidden', 'false')
    await expect(firstPanel).not.toHaveAttribute('inert', '')
    await expect(firstPanel).toHaveClass(/grid-rows-\[1fr\]/)
    await expect(page.getByRole('region', { name: /Formación inicial/ })).toBeVisible()

    await secondTrigger.click()
    await expect(firstTrigger).toHaveAttribute('aria-expanded', 'false')
    await expect(firstPanel).toHaveAttribute('inert', '')
    await expect(secondPanel).toHaveAttribute('aria-hidden', 'false')
    await expect(secondPanel).not.toHaveAttribute('inert', '')

    await page.emulateMedia({ reducedMotion: 'reduce' })
    await expect.poll(() => secondPanel.evaluate(element => getComputedStyle(element).transitionProperty)).toBe('none')
    await page.emulateMedia({ reducedMotion: 'no-preference' })

    await firstTrigger.click()
    await expect(page.getByRole('button', { name: 'Contraer Formación inicial' })).toBeVisible()
    for (const name of ['Editar', 'Archivar', 'Eliminar', 'Nuevo curso']) {
      await expect(page.getByRole('button', { name, exact: true })).toHaveCount(0)
    }

    await page.setViewportSize({ width: 1440, height: 900 })
    await page.goto(`${baseURL}/dashboard/programs/courses`, { waitUntil: 'domcontentloaded' })
    const desktopCourseTrigger = page.getByRole('button', { name: 'Editar Formación inicial', exact: true })
    await expect(desktopCourseTrigger).not.toHaveAttribute('aria-expanded', /.+/)
    await expect(page.getByText('Principios básicos', { exact: true }).first()).toBeVisible()
    await desktopCourseTrigger.click()
    await expect(page.getByRole('heading', { name: 'Editar curso' })).toBeVisible()
    await expect(page.getByRole('dialog', { name: 'Editar curso' })).toHaveCount(0)
    await page.locator('#course-name').fill('Formación inicial ajustada')
    await page.setViewportSize({ width: 560, height: 655 })
    await expect(page.locator('#course-name')).toBeHidden()
    await expect(page.getByRole('button', { name: 'Guardar curso' })).toBeHidden()
    await page.keyboard.press('Escape')
    await page.setViewportSize({ width: 1440, height: 900 })
    await expect(page.locator('#course-name')).toHaveValue('Formación inicial ajustada')
    await page.locator('a[href="/dashboard/programs"]:visible').first().click()
    const navigationConfirm = page.getByRole('alertdialog', { name: 'Salir sin guardar' })
    await expect(navigationConfirm).toContainText('Si navegas a otra sección')
    await navigationConfirm.getByRole('button', { name: 'Cancelar' }).click()
    await expect(page).toHaveURL(/\/dashboard\/programs\/courses/)
  })

  test('Cursos muestra carga, vacío, error recuperable y conserva el borrador si falla el guardado', async ({ page }) => {
    await page.setViewportSize({ width: 820, height: 900 })
    await authenticate(page)
    let listMode: 'empty' | 'error' | 'data' = 'empty'
    let releaseInitialList!: () => void
    const initialListGate = new Promise<void>(resolve => { releaseInitialList = resolve })
    let initialListPending = true

    await page.route(/\/api\/programs\/courses(?:\?.*)?$/, async route => {
      if (listMode === 'error') {
        await route.fulfill({ status: 500, contentType: 'application/json', body: JSON.stringify({ error: 'Catálogo temporalmente no disponible' }) })
        return
      }
      if (listMode === 'empty' && initialListPending) {
        await initialListGate
        initialListPending = false
      }
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify(listMode === 'empty'
          ? { courses: [], total: 0, page: 1, page_size: 10 }
          : { courses: [mockCoursePlan], total: 1, page: 1, page_size: 10 }),
      })
    })
    await page.route('**/api/programs/courses/course-1', async route => {
      if (route.request().method() === 'PUT') {
        await route.fulfill({ status: 500, contentType: 'application/json', body: JSON.stringify({ error: 'No fue posible guardar este curso de prueba.' }) })
        return
      }
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ course: mockCoursePlan }) })
    })

    await page.goto(`${baseURL}/dashboard/programs/courses`, { waitUntil: 'domcontentloaded' })
    await expect(page.getByLabel('Cargando cursos')).toBeVisible()
    releaseInitialList()
    await expect(page.getByText('Crea tu primer curso', { exact: true })).toBeVisible()

    listMode = 'error'
    await page.getByRole('tab', { name: 'Archivados' }).click()
    await expect(page.getByText('No pudimos cargar los cursos', { exact: true })).toBeVisible()
    await expect(page.getByText('Catálogo temporalmente no disponible', { exact: true })).toBeVisible()

    listMode = 'data'
    await page.getByRole('button', { name: 'Reintentar' }).click()
    await expect(page.getByText('Formación inicial', { exact: true })).toBeVisible()
    await page.getByRole('button', { name: 'Ver detalles de Formación inicial' }).click()
    await page.getByRole('button', { name: 'Editar', exact: true }).click()

    const editor = page.getByRole('dialog', { name: 'Editar curso' })
    await editor.locator('#course-name').fill('Borrador que debe conservarse')
    await editor.getByRole('button', { name: 'Guardar curso' }).click()
    await expect(editor.getByText('No fue posible guardar este curso de prueba.', { exact: true })).toBeVisible()
    await expect(editor.locator('#course-name')).toHaveValue('Borrador que debe conservarse')
    await expect(editor).toBeVisible()
  })

  test('Programa administra plan e instructores en escritorio y conserva el borrador al estrechar', async ({ page }) => {
    test.setTimeout(90_000)
    await page.setViewportSize({ width: 1440, height: 900 })
    await authenticate(page)
    await page.goto(`${baseURL}/dashboard/programs/program-1`, { waitUntil: 'domcontentloaded' })
    await expect(page.getByRole('heading', { name: 'Programa sin sesiones' })).toBeVisible({ timeout: 30_000 })
    await page.getByRole('button', { name: 'Plan e instructores', exact: true }).click()

    await expect(page.getByRole('heading', { name: 'Plan de clases' })).toBeVisible()
    await expect(page.getByText('Formación inicial', { exact: true })).toBeVisible()
    await expect(page.getByRole('heading', { name: 'Instructores' })).toBeVisible()
    await expect(page.getByText('Instructora Responsive', { exact: true })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Agregar curso' })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Agregar instructor' })).toBeVisible()
    await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(1)

    await page.getByRole('button', { name: 'Desasociar Formación inicial' }).click()
    await expect(page.getByText('Tienes cambios sin guardar', { exact: false })).toBeVisible()

    await page.setViewportSize({ width: 522, height: 655 })
    await expect(page.getByRole('heading', { name: 'Plan de clases' })).toBeHidden()
    await expect(page.getByRole('button', { name: 'Guardar plan' })).toBeHidden()
    await expect(page.getByRole('tab', { name: 'Participantes', exact: true })).toHaveAttribute('aria-selected', 'true')
    await page.getByRole('tab', { name: 'Sesiones', exact: true }).click()
    await expect(page.getByRole('heading', { name: 'Sin sesiones programadas' })).toBeVisible()
    await page.keyboard.press('Escape')
    await expect(page.getByRole('alertdialog', { name: 'Confirmar acción' })).toHaveCount(0)

    await page.setViewportSize({ width: 1440, height: 900 })
    await expect(page.getByRole('heading', { name: 'Plan de clases' })).toBeVisible()
    await expect(page.getByText('Tienes cambios sin guardar', { exact: false })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Desasociar Formación inicial' })).toHaveCount(0)
    const academicSaveRequest = page.waitForRequest(request => request.url().endsWith('/api/programs/program-1/academic-config') && request.method() === 'PUT')
    await page.getByRole('button', { name: 'Guardar plan' }).click()
    expect((await academicSaveRequest).postDataJSON()).toMatchObject({
      course_ids: [],
      contact_ids: ['instructor-contact-1'],
      expected_updated_at: mockNow,
    })
    await expect(page.getByText('Tienes cambios sin guardar', { exact: false })).toBeHidden()

    await page.getByRole('button', { name: 'Desasociar Formación inicial' }).click()
    await expect(page.getByText('Tienes cambios sin guardar', { exact: false })).toBeVisible()
    await page.getByRole('button', { name: 'Sesiones (0)', exact: true }).click()
    const sectionConfirm = page.getByRole('alertdialog', { name: 'Confirmar administración' })
    await expect(sectionConfirm).toContainText('Si cambias de sección')
    await sectionConfirm.getByRole('button', { name: 'Cancelar' }).click()
    await expect(page.getByRole('heading', { name: 'Plan de clases' })).toBeVisible()

    await page.getByRole('button', { name: 'Administrar cursos' }).click()
    const catalogConfirm = page.getByRole('alertdialog', { name: 'Confirmar acción' })
    await expect(catalogConfirm).toContainText('Si sales de esta página')
    await catalogConfirm.getByRole('button', { name: 'Confirmar' }).click()
    await expect(page).toHaveURL(/\/dashboard\/programs\/courses/)
  })

  test('Programa instancia encuestas en escritorio y conserva nombre y plantilla al estrechar', async ({ page }) => {
    test.setTimeout(60_000)
    await page.setViewportSize({ width: 1440, height: 900 })
    await authenticate(page)
    await page.goto(`${baseURL}/dashboard/programs/program-1`, { waitUntil: 'domcontentloaded' })
    await expect(page.getByRole('heading', { name: 'Programa sin sesiones' })).toBeVisible({ timeout: 30_000 })

    await page.getByRole('button', { name: 'Encuestas', exact: true }).click()
    await expect(page.getByRole('heading', { name: 'Encuestas del programa' })).toBeVisible()
    await expect(page.getByText('Encuesta inicial', { exact: true })).toBeVisible()
    await expect(page.getByText('2', { exact: true }).first()).toBeVisible()

    await page.getByRole('button', { name: 'Crear encuesta', exact: true }).click()
    const createDialog = page.getByRole('dialog', { name: 'Crear encuesta' })
    await expectInsideVisualViewport(page, createDialog)
    await expect(createDialog.getByText('Satisfacción del programa', { exact: true })).toBeVisible()
    const instanceName = createDialog.getByRole('textbox', { name: 'Nombre de esta aplicación' })
    await expect(instanceName).not.toHaveValue('')
    await instanceName.fill('Encuesta con borrador conservado')

    await page.setViewportSize({ width: 522, height: 655 })
    await expect(createDialog).toBeHidden()
    await expect(page.getByRole('heading', { name: 'Encuestas del programa' })).toBeHidden()
    await page.getByRole('tab', { name: 'Sesiones', exact: true }).click()
    await page.keyboard.press('Escape')
    await expect(page.getByRole('dialog', { name: 'Crear encuesta' })).toBeHidden()

    await page.setViewportSize({ width: 1440, height: 900 })
    await expectInsideVisualViewport(page, createDialog)
    await expect(instanceName).toHaveValue('Encuesta con borrador conservado')
    await expect(createDialog.getByText('Satisfacción del programa', { exact: true })).toBeVisible()
    const createRequest = page.waitForRequest(request => request.url().endsWith('/api/programs/program-1/surveys') && request.method() === 'POST')
    await createDialog.getByRole('button', { name: 'Crear y obtener enlaces' }).click()
    expect((await createRequest).postDataJSON()).toMatchObject({
      template_id: 'survey-template-1',
      status: 'active',
      audience_mode: 'program_participants',
      name: 'Encuesta con borrador conservado',
    })

    const linksDialog = page.getByRole('dialog', { name: 'Enlaces por participante' })
    await expectInsideVisualViewport(page, linksDialog)
    await expect(linksDialog.getByText('Álexis Tarillo Mejio', { exact: true })).toBeVisible()
    await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(1)
  })

  test('Aplicación de encuesta del programa no ofrece enlace ni QR sin destinatario', async ({ page }) => {
    await page.setViewportSize({ width: 320, height: 568 })
    await authenticate(page)

    const surveyId = 'survey-program-restricted'
    await page.route(url => url.pathname === `/api/surveys/${surveyId}`, async route => {
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({
          id: surveyId,
          account_id: 'account-responsive',
          name: 'Encuesta privada del programa',
          description: '',
          slug: 'encuesta-privada-programa',
          status: 'active',
          welcome_title: '',
          welcome_description: '',
          thank_you_title: '',
          thank_you_message: '',
          thank_you_redirect_url: '',
          branding: {},
          template_id: 'survey-template-1',
          template_revision: 3,
          origin_type: 'program',
          origin_label: 'Programa sin sesiones',
          program_id: 'program-1',
          audience_mode: 'program_participants',
          legacy_instance: false,
          created_at: mockNow,
          updated_at: mockNow,
        }),
      })
    })
    await page.route(url => url.pathname === `/api/surveys/${surveyId}/questions`, async route => {
      await route.fulfill({ status: 200, contentType: 'application/json', body: '[]' })
    })

    await page.goto(`${baseURL}/dashboard/surveys/${surveyId}?mode=instance&tab=share`, { waitUntil: 'domcontentloaded' })
    await expect(page.getByRole('heading', { name: 'Enlaces individuales por participante' })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Copiar enlace' })).toHaveCount(0)
    await expect(page.getByRole('link', { name: 'Abrir', exact: true })).toHaveCount(0)
    await expect(page.getByRole('heading', { name: 'Código QR' })).toHaveCount(0)
    await expect(page.locator('a[href^="/f/"]')).toHaveCount(0)
    await expect(page.getByRole('link', { name: 'Ir al programa' })).toHaveAttribute('href', '/dashboard/programs/program-1')
    await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(1)
  })

  test('Editor de encuesta bloquea un snapshot parcial y conserva todas las preguntas al reintentar', async ({ page }) => {
    await page.setViewportSize({ width: 1024, height: 768 })
    await authenticate(page)

    const surveyId = 'survey-legacy-load-guard'
    const questions = [
      { id: 'legacy-question-1', survey_id: surveyId, order_index: 0, type: 'short_text', title: 'Primera pregunta', description: '', required: true, config: {}, logic_rules: [], created_at: mockNow, updated_at: mockNow },
      { id: 'legacy-question-2', survey_id: surveyId, order_index: 1, type: 'long_text', title: 'Segunda pregunta', description: '', required: false, config: {}, logic_rules: [], created_at: mockNow, updated_at: mockNow },
    ]
    let questionLoads = 0
    let savedQuestions: Array<{ id: string; title: string }> | null = null

    await page.route(url => url.pathname === `/api/surveys/${surveyId}`, async route => {
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({
          id: surveyId,
          account_id: 'account-responsive',
          name: 'Encuesta legado protegida',
          description: '',
          slug: 'encuesta-legado-protegida',
          status: 'draft',
          welcome_title: '',
          welcome_description: '',
          thank_you_title: '',
          thank_you_message: '',
          thank_you_redirect_url: '',
          branding: {},
          audience_mode: 'public',
          legacy_instance: true,
          created_at: mockNow,
          updated_at: mockNow,
        }),
      })
    })
    await page.route(url => url.pathname === `/api/surveys/${surveyId}/questions`, async route => {
      if (route.request().method() === 'PUT') {
        savedQuestions = route.request().postDataJSON()
        await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(savedQuestions) })
        return
      }
      questionLoads += 1
      if (questionLoads === 1) {
        await route.fulfill({ status: 500, contentType: 'application/json', body: JSON.stringify({ error: 'Fallo controlado al cargar preguntas' }) })
        return
      }
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(questions) })
    })

    await page.goto(`${baseURL}/dashboard/surveys/${surveyId}`, { waitUntil: 'domcontentloaded' })
    await expect(page.getByRole('heading', { name: 'No pudimos cargar la encuesta completa' })).toBeVisible()
    await expect(page.getByText('Fallo controlado al cargar preguntas', { exact: true })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Guardar', exact: true })).toHaveCount(0)
    await expect(page.getByText('Sin preguntas aún', { exact: true })).toHaveCount(0)

    await page.getByRole('button', { name: 'Reintentar' }).click()
    await expect(page.getByText('Preguntas (2)', { exact: true })).toBeVisible()
    await page.locator('input[placeholder="Escribe tu pregunta aquí..."]').fill('Primera pregunta editada')
    await page.getByRole('button', { name: 'Guardar', exact: true }).click()

    await expect.poll(() => savedQuestions?.length || 0).toBe(2)
    expect(savedQuestions).toEqual(expect.arrayContaining([
      expect.objectContaining({ id: 'legacy-question-1', title: 'Primera pregunta editada' }),
      expect.objectContaining({ id: 'legacy-question-2', title: 'Segunda pregunta' }),
    ]))
  })

  test('Eros permanece dentro del viewport móvil y conserva el modo acoplado de escritorio', async ({ page }) => {
    test.setTimeout(60_000)
    await page.setViewportSize({ width: 375, height: 667 })
    await authenticate(page)

    const openVisibleEros = async () => {
      const triggers = page.getByRole('button', { name: 'Abrir Eros' })
      await triggers.first().waitFor({ state: 'attached', timeout: 10_000 })
      for (let index = 0; index < await triggers.count(); index += 1) {
        const trigger = triggers.nth(index)
        const box = await trigger.boundingBox()
        const viewport = page.viewportSize()
        const intersectsViewport = Boolean(box && viewport
          && box.x + box.width > 0
          && box.y + box.height > 0
          && box.x < viewport.width
          && box.y < viewport.height)
        if (await trigger.isVisible() && intersectsViewport) {
          await trigger.click()
          return
        }
      }
      throw new Error('No se encontró un botón visible para abrir Eros')
    }

    await openVisibleEros()
    const mobileEros = page.getByLabel('Asistente Eros')
    await expectInsideVisualViewport(page, mobileEros)
    await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(1)
    await page.getByRole('button', { name: 'Cerrar', exact: true }).click()

    await page.setViewportSize({ width: 1440, height: 900 })
    await page.goto(`${baseURL}/dashboard`, { waitUntil: 'domcontentloaded' })
    await openVisibleEros()
    const desktopEros = page.getByLabel('Asistente Eros')
    await expectInsideVisualViewport(page, desktopEros)
    const dock = page.getByTitle('Acoplar a la derecha')
    await expect(dock).toBeVisible()
    await dock.click()
    await expectInsideVisualViewport(page, desktopEros)
    await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(1)

    const collapseSidebar = page.getByTitle('Colapsar menú')
    await expect(collapseSidebar).toBeVisible()
    await collapseSidebar.click()
    await expectInsideVisualViewport(page, desktopEros)
  })
})

test.describe('Tag pointer association regression', () => {
  test.skip(!useMockSession, 'Uses isolated synthetic API responses')
  const surfaces = [
    { quick: true, name: 'Contactos', route: '/dashboard/contacts', open: async (page: Page) => { await page.getByText('Contacto móvil', { exact: true }).first().click() } },
    { quick: true, name: 'Leads', route: '/dashboard/leads', open: async (page: Page) => { await page.getByText('Snapshot de lead desactualizado', { exact: true }).first().click() } },
    { quick: true, name: 'Eventos', route: '/dashboard/events/event-1', open: async (page: Page) => { await page.getByText('Snapshot de evento desactualizado', { exact: true }).first().click() } },
    { quick: true, name: 'Programas', route: '/dashboard/programs/program-1', open: async (page: Page) => { await page.getByRole('button', { name: /Álexis Tarillo Mejio.*5192300100.*Activo/ }).click() } },
    { quick: true, name: 'Chats', route: '/dashboard/chats', open: async (page: Page) => {
      await page.getByRole('button', { name: 'Conversación con Contacto móvil' }).click()
      const details = page.getByRole('button', { name: 'Ver detalles de la conversación' })
      if (await details.isVisible()) await details.click()
    } },
    { quick: true, name: 'Chats incrustados', route: '/dashboard/leads', open: async (page: Page) => {
      await page.getByText('Snapshot de lead desactualizado', { exact: true }).first().click()
      await page.getByRole('button', { name: 'Enviar mensaje a Contacto móvil' }).click()
      await page.getByRole('button', { name: 'Ver detalles de la conversación' }).click()
    } },
    { quick: false, name: 'Difusiones', route: '/dashboard/broadcasts', open: async (page: Page) => {
      if ((page.viewportSize()?.width || 1280) < 640) {
        await page.getByRole('button', { name: 'Acciones de Difusión móvil QA', exact: true }).click()
        await page.getByRole('button', { name: 'Ver detalles', exact: true }).click()
      } else {
        await page.getByText('Difusión móvil QA', { exact: true }).first().click()
        await page.getByRole('button', { name: 'Ver Destinatarios', exact: true }).click()
      }
      await page.getByRole('button', { name: /^Destinatarios \(/ }).click()
      await page.getByTitle('Editar destinatario').click()
    } },
  ]
  for (const surface of surfaces) {
    test(`tag pointer: ${surface.name} saves, restores errors and reloads`, async ({ page }, testInfo) => {
      test.setTimeout(120_000)
      await page.setViewportSize({ width: testInfo.project.name.includes('mobile') ? 375 : 1280, height: 900 })
      await authenticate(page)
      const known = new Map<string, any>([
        ['tag-community', { id: 'tag-community', name: 'Comunidad', color: '#10b981' }],
        ['tag-program-1', { id: 'tag-program-1', name: 'Comunidad', color: '#6366f1' }],
        ['tag-priority', { id: 'tag-priority', name: 'Prioridad', color: '#f59e0b' }],
      ])
      const assigned = new Map<string, any[]>()
      let writes = 0
      let failNext = false
      await page.route(/\/api\/contact-profiles\/[^/?]+(?:\?.*)?$/, async route => {
        const request = route.request()
        const url = new URL(request.url())
        const payload: any = mockApiPayload(url, 'GET')
        const contactId = url.pathname.split('/').pop()!
        let tags = assigned.get(contactId) || payload.contact.structured_tags || []
        if (request.method() === 'PATCH') {
          writes += 1
          if (failNext) {
            failNext = false
            await route.fulfill({ status: 503, contentType: 'application/json', body: JSON.stringify({ success: false, error: 'Guardado de prueba temporalmente no disponible' }) })
            return
          }
          const body = request.postDataJSON()
          if (Array.isArray(body.tag_ids)) tags = body.tag_ids.map((id: string) => known.get(id))
          assigned.set(contactId, tags)
        }
        await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ ...payload, contact: { ...payload.contact, structured_tags: tags, tags: tags.map((tag: any) => tag.name) } }) })
      })
      // The embedded chat and its CRM sibling can show the same Contact at once.
      const controls = surface.name === 'Chats incrustados' ? page.getByRole('region', { name: 'Conversación', exact: true }) : page
      const openSurface = async () => {
        await page.goto(`${baseURL}${surface.route}`, { waitUntil: 'domcontentloaded' })
        await surface.open(page)
        await expect(surface.quick ? controls.getByRole('button', { name: 'Etiqueta', exact: true }).last() : controls.getByRole('combobox', { name: 'Buscar o crear etiqueta' }).last()).toBeVisible({ timeout: 30_000 })
      }
      const pick = async () => {
        if (surface.quick) await controls.getByRole('button', { name: 'Etiqueta', exact: true }).last().click()
        const input = controls.getByRole('combobox', { name: 'Buscar o crear etiqueta' }).last()
        await input.fill('Prioridad')
        await expect(input).toHaveAttribute('aria-controls', /.+/)
        const menuId = await input.getAttribute('aria-controls')
        const option = page.locator(`[id="${menuId}"]`).getByRole('option', { name: 'Prioridad', exact: true })
        await expect(option).toBeVisible()
        await expect.poll(() => option.evaluate(element => getComputedStyle(element).pointerEvents)).toBe('auto')
        const hit = await option.evaluate(element => {
          const r = element.getBoundingClientRect()
          return element.contains(document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2))
        })
        expect(hit).toBe(true)
        const inputRect = await input.boundingBox()
        const menuRect = await page.locator(`[id="${menuId}"]`).boundingBox()
        expect(inputRect).not.toBeNull()
        expect(menuRect).not.toBeNull()
        const separation = menuRect!.y >= inputRect!.y + inputRect!.height
          ? menuRect!.y - inputRect!.y - inputRect!.height
          : inputRect!.y - menuRect!.y - menuRect!.height
        expect(separation).toBeGreaterThanOrEqual(0)
        expect(separation).toBeLessThanOrEqual(8)
        if (surface.name === 'Contactos') {
          const screenshotName = 'menu-etiquetas-' + testInfo.project.name
          const screenshotPath = testInfo.outputPath(screenshotName + '.png')
          await page.screenshot({ path: screenshotPath })
          await testInfo.attach(screenshotName, { path: screenshotPath, contentType: 'image/png' })
        }
        const rect = await option.boundingBox()
        expect(rect).not.toBeNull()
        if (testInfo.project.name.includes('mobile')) await page.touchscreen.tap(rect!.x + rect!.width / 2, rect!.y + rect!.height / 2)
        else await page.mouse.click(rect!.x + rect!.width / 2, rect!.y + rect!.height / 2)
      }
      await openSurface()
      await pick()
      const remove = controls.getByRole('button', { name: 'Quitar etiqueta Prioridad', exact: true }).last()
      await expect(remove).toBeVisible()
      await expect.poll(() => writes).toBe(1)
      // A canonical reload retains the association.
      await openSurface()
      await expect(remove).toBeVisible()
      failNext = true
      await remove.click()
      const saveError = surface.name === 'Difusiones'
        ? controls.getByRole('alert').filter({ hasText: 'Guardado de prueba temporalmente no disponible' })
        : controls.getByText('Guardado de prueba temporalmente no disponible', { exact: true }).last()
      await expect(saveError).toBeVisible()
      await expect(remove).toBeVisible()
      await expect.poll(() => writes).toBe(2)
      await remove.click()
      await expect(remove).toHaveCount(0)
      await expect.poll(() => writes).toBe(3)
    })
  }

  test('tag pointer: full edit keeps tags in explicit drafts in floating and maximized windows', async ({ page }) => {
    test.setTimeout(120_000)
    // Both projects exercise the desktop operational-window contract at this width.
    await page.setViewportSize({ width: 1440, height: 900 })
    await authenticate(page)
    const availableTags = [
      { id: 'tag-priority', name: 'Prioridad', color: '#f59e0b' },
      ...mockCanonicalContact.structured_tags,
    ]
    let assignedTags = mockCanonicalContact.structured_tags
    await page.route(/\/api\/contact-profiles\/contact-1(?:\?.*)?$/, async route => {
      const request = route.request()
      const body = request.method() === 'PATCH' ? request.postDataJSON() : undefined
      const payload: any = mockApiPayload(new URL(request.url()), request.method(), body)
      if (Array.isArray(body?.tag_ids)) assignedTags = body.tag_ids.map((id: string) => availableTags.find(tag => tag.id === id))
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({
        ...payload,
        contact: { ...payload.contact, structured_tags: assignedTags, tags: assignedTags.map(tag => tag.name) },
      }) })
    })
    await page.route(/\/api\/contact-profiles\/contact-1\/tags(?:\?.*)?$/, async route => {
      const query = (new URL(route.request().url()).searchParams.get('q') || '').toLocaleLowerCase('es')
      const tags = availableTags.filter(tag => query && tag.name.toLocaleLowerCase('es').includes(query))
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ success: true, tags, total: tags.length }) })
    })
    let writes = 0
    let savedContact: { tag_ids?: string[] } | undefined
    page.on('request', request => {
      if (new URL(request.url()).pathname === '/api/contact-profiles/contact-1' && request.method() === 'PATCH') {
        writes++
        savedContact = request.postDataJSON()
      }
    })
    await page.goto(`${baseURL}/dashboard/contacts`, { waitUntil: 'domcontentloaded' })
    await page.getByText('Contacto móvil', { exact: true }).first().click()
    await page.getByRole('button', { name: 'Ventana flotante', exact: true }).click()
    const panel = page.getByRole('dialog', { name: 'Ficha de contacto', exact: true })
    const heading = panel.locator(':scope > header').getByRole('heading', { name: 'Ficha de contacto', exact: true })
    await heading.hover()
    const beforeDrag = await expectInsideVisualViewport(page, panel)
    const handle = await heading.boundingBox()
    expect(handle).not.toBeNull()
    await page.mouse.move(handle!.x + handle!.width / 2, handle!.y + handle!.height / 2)
    await page.mouse.down()
    await page.mouse.move(1408, 868, { steps: 12 })
    await page.mouse.up()
    await expect.poll(async () => (await panel.boundingBox())!.x - beforeDrag.x).toBeGreaterThan(5)
    await expect.poll(async () => (await panel.boundingBox())!.y - beforeDrag.y).toBeGreaterThan(5)
    const moved = await expectInsideVisualViewport(page, panel)
    expect(1440 - moved.x - moved.width).toBeLessThanOrEqual(20)
    expect(900 - moved.y - moved.height).toBeLessThanOrEqual(20)
    await page.getByRole('button', { name: 'Editar', exact: true }).last().click()
    const form = page.getByRole('form', { name: 'Editar contacto' })
    await expect(form).toBeVisible()
    const input = form.getByRole('combobox', { name: 'Buscar o crear etiqueta' })
    const scrollOwner = form.locator('xpath=..')
    const scrollBox = await scrollOwner.boundingBox()
    expect(scrollBox).not.toBeNull()
    const beforeScroll = await scrollOwner.evaluate(element => element.scrollTop)
    await page.mouse.move(scrollBox!.x + scrollBox!.width / 2, scrollBox!.y + scrollBox!.height / 2)
    await page.mouse.wheel(0, 520)
    await expect.poll(() => scrollOwner.evaluate(element => element.scrollTop)).toBeGreaterThan(beforeScroll)
    await input.scrollIntoViewIfNeeded()
    await input.fill('Prioridad')
    const menu = page.getByRole('listbox', { name: 'Etiquetas disponibles' })
    const priority = menu.getByRole('option', { name: 'Prioridad', exact: true })
    await expect(priority).toBeVisible()
    await expectInsideVisualViewport(page, menu)
    expect(await priority.evaluate(element => {
      const rect = element.getBoundingClientRect()
      return element.contains(document.elementFromPoint(rect.left + rect.width / 2, rect.top + rect.height / 2))
    })).toBe(true)
    await priority.click()
    const reselectCommunityByKeyboard = async () => {
      await form.getByRole('button', { name: 'Quitar etiqueta Comunidad', exact: true }).click()
      await input.fill('Comunidad')
      const community = menu.getByRole('option', { name: 'Comunidad', exact: true })
      await expect(community).toBeVisible()
      await expectInsideVisualViewport(page, menu)
      expect(await community.evaluate(element => {
        const rect = element.getBoundingClientRect()
        return element.contains(document.elementFromPoint(rect.left + rect.width / 2, rect.top + rect.height / 2))
      })).toBe(true)
      await input.press('Escape')
      await expect(menu).toHaveCount(0)
      await expect(input).toBeFocused()
      await expect(form).toBeVisible()
      await input.press('ArrowDown')
      await expect(community).toBeVisible()
      await input.press('Enter')
      await expect(form.getByRole('button', { name: 'Quitar etiqueta Comunidad', exact: true })).toBeVisible()
      await expect(form.getByRole('button', { name: 'Quitar etiqueta Prioridad', exact: true })).toBeVisible()
    }
    await reselectCommunityByKeyboard()
    expect(writes).toBe(0)
    await form.getByRole('button', { name: 'Guardar contacto', exact: true }).click()
    await expect.poll(() => writes).toBe(1)
    expect(savedContact?.tag_ids?.slice().sort()).toEqual(['tag-community', 'tag-priority'].sort())
    await expect(form).toHaveCount(0)
    // The blocking Contact editor owns its backdrop; change window mode between edits.
    await page.getByRole('button', { name: 'Maximizar', exact: true }).click()
    await page.getByRole('button', { name: 'Editar', exact: true }).last().click()
    await expect(form).toBeVisible()
    await expect(form.getByRole('button', { name: 'Quitar etiqueta Prioridad', exact: true })).toBeVisible()
    await reselectCommunityByKeyboard()
    // Keyboard changes in the reopened editor remain local without a second save.
    expect(writes).toBe(1)
    page.once('dialog', async dialog => {
      expect(dialog.message()).toContain('sin guardar')
      await dialog.accept()
    })
    await form.getByRole('button', { name: 'Cancelar', exact: true }).click()
    await expect(form).toHaveCount(0)
    expect(writes).toBe(1)
  })

  test('tag pointer: creation catalogs support pointer, keyboard and bounded import selection', async ({ page }, testInfo) => {
    test.setTimeout(120_000)
    await page.setViewportSize({ width: testInfo.project.name.includes('mobile') ? 375 : 1280, height: 900 })
    await authenticate(page)
    const choose = async (name: string, keyboard = false) => {
      const input = page.getByRole('combobox', { name: 'Buscar o crear etiqueta' }).last()
      await input.fill(name)
      const option = page.getByRole('option', { name, exact: true })
      await expect(option).toBeVisible()
      await expectInsideVisualViewport(page, page.getByRole('listbox', { name: 'Etiquetas disponibles' }))
      if (keyboard) await input.press('Enter')
      else if (testInfo.project.name.includes('mobile')) await option.tap()
      else await option.click()
      await expect(page.getByRole('button', { name: 'Quitar etiqueta ' + name, exact: true }).last()).toBeVisible()
    }
    await page.goto(baseURL + '/dashboard/contacts', { waitUntil: 'domcontentloaded' })
    await page.getByTitle('Más acciones').click()
    await page.getByRole('button', { name: 'Nuevo contacto', exact: true }).last().click()
    const contactDialog = page.getByRole('dialog', { name: 'Nuevo contacto' })
    await expect(contactDialog).toBeVisible()
    await choose('Prioridad')
    await choose('Comunidad', true)
    await contactDialog.getByRole('button', { name: 'Cancelar', exact: true }).click()

    await page.goto(baseURL + '/dashboard/leads', { waitUntil: 'domcontentloaded' })
    await page.getByTitle('Más acciones').click()
    await page.getByRole('button', { name: 'Nueva oportunidad', exact: true }).click()
    const leadDialog = page.getByRole('dialog', { name: 'Nueva oportunidad' })
    await expect(leadDialog).toBeVisible()
    await choose('Prioridad')
    await choose('Comunidad', true)
    await leadDialog.getByRole('button', { name: 'Cancelar', exact: true }).click()
    await page.getByTitle('Más acciones').click()
    await page.getByRole('button', { name: 'Importar Excel', exact: true }).click()
    await page.getByRole('button', { name: 'Usar etiqueta', exact: true }).click()
    await choose('Prioridad')
    await choose('Comunidad')
    await expect(page.getByRole('button', { name: 'Quitar etiqueta Prioridad', exact: true })).toHaveCount(0)
  })

  test('tag pointer: two sessions reconcile canonical tags without reload', async ({ page, browser }) => {
    test.setTimeout(120_000)
    await page.setViewportSize({ width: 1280, height: 900 })
    await authenticate(page)
    const observerContext = await browser.newContext({ viewport: { width: 1280, height: 900 } })
    try {
      const observer = await observerContext.newPage()
      const observerSocket = await authenticate(observer)
      let assigned = mockCanonicalContact.structured_tags
      const priority = { id: 'tag-priority', name: 'Prioridad', color: '#f59e0b' }
      for (const session of [page, observer]) {
        await session.route(/\/api\/contact-profiles\/contact-1(?:\?.*)?$/, async route => {
          const payload: any = mockApiPayload(new URL(route.request().url()), 'GET')
          if (route.request().method() === 'PATCH') {
            assigned = route.request().postDataJSON().tag_ids.map((id: string) => id === priority.id ? priority : mockCanonicalContact.structured_tags.find(tag => tag.id === id))
          }
          await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ ...payload, contact: { ...payload.contact, structured_tags: assigned, tags: assigned.map(tag => tag.name) } }) })
        })
        await session.goto(baseURL + '/dashboard/contacts', { waitUntil: 'domcontentloaded' })
        await session.getByText('Contacto móvil', { exact: true }).first().click()
        await expect(session.getByRole('button', { name: 'Etiqueta', exact: true })).toBeVisible()
      }
      await page.getByRole('button', { name: 'Etiqueta', exact: true }).click()
      await page.getByRole('combobox', { name: 'Buscar o crear etiqueta' }).fill('Prioridad')
      await page.getByRole('option', { name: 'Prioridad', exact: true }).click()
      await expect(page.getByRole('button', { name: 'Quitar etiqueta Prioridad', exact: true })).toBeVisible()
      const before = await observer.evaluate(() => performance.getEntriesByType('navigation').length)
      observerSocket!.send({ event: 'contact_update', data: { action: 'updated', contact_id: 'contact-1', updated_at: new Date().toISOString() } })
      await expect(observer.getByRole('button', { name: 'Quitar etiqueta Prioridad', exact: true })).toBeVisible()
      expect(await observer.evaluate(() => performance.getEntriesByType('navigation').length)).toBe(before)
    } finally { await observerContext.close() }
  })

  test('tag pointer: automation assigns and removes with a visual single choice', async ({ page }, testInfo) => {
    test.setTimeout(120_000)
    // The designer stays at desktop width; projects verify mouse and touch selection.
    await page.setViewportSize({ width: 1280, height: 900 })
    await authenticate(page)
    const automation = { id: 'auto-tags-qa', account_id: 'account-responsive', name: 'Etiquetas QA', description: '', trigger: 'manual', trigger_config: {}, is_active: false, execution_count: 0, created_at: mockNow, updated_at: mockNow, graph: { nodes: [
      { id: 'assign-qa', type: 'assign_tag', position: { x: 250, y: 160 }, data: { label: 'Asignar etiqueta QA', tag_id: 'tag-priority' } },
      { id: 'remove-qa', type: 'remove_tag', position: { x: 250, y: 360 }, data: { label: 'Quitar etiqueta QA', tag_id: '' } },
    ], edges: [] } }
    let saved: any
    await page.route('**/api/automations/auto-tags-qa', async route => {
      if (route.request().method() === 'PUT') saved = route.request().postDataJSON()
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ success: true, automation: { ...automation, ...(saved || {}) } }) })
    })
    await page.goto(baseURL + '/dashboard/automations/auto-tags-qa', { waitUntil: 'domcontentloaded' })
    await page.locator('.react-flow__node[data-id="assign-qa"]').click()
    await expect(page.getByRole('button', { name: 'Quitar etiqueta Prioridad', exact: true })).toBeVisible()
    await page.getByRole('combobox', { name: 'Buscar o crear etiqueta' }).fill('Comunidad')
    const community = page.getByRole('option', { name: 'Comunidad', exact: true })
    if (testInfo.project.name.includes('mobile')) await community.tap()
    else await community.click()
    await expect(page.getByRole('button', { name: 'Quitar etiqueta Prioridad', exact: true })).toHaveCount(0)
    await expect(page.getByRole('button', { name: 'Quitar etiqueta Comunidad', exact: true })).toBeVisible()
    await page.locator('.react-flow__node[data-id="remove-qa"]').click()
    await page.getByRole('combobox', { name: 'Buscar o crear etiqueta' }).fill('Prioridad')
    const priority = page.getByRole('option', { name: 'Prioridad', exact: true })
    if (testInfo.project.name.includes('mobile')) await priority.tap()
    else await priority.click()
    await page.getByRole('button', { name: 'Guardar', exact: true }).click()
    await expect.poll(() => saved?.graph?.nodes?.find((node: any) => node.id === 'assign-qa')?.data.tag_id).toBe('tag-community')
    expect(saved.graph.nodes.find((node: any) => node.id === 'remove-qa').data.tag_id).toBe('tag-priority')
  })
})
