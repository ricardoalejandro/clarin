-- +goose Up
SET LOCAL lock_timeout = '5s';

-- Keep the existing row, timestamp, author, pins and academic references. Only
-- infer a missing owner from unambiguous identifiers within the same account.
WITH evidence AS (
    SELECT i.id, i.account_id, i.contact_id, i.source_label,
           l.contact_id AS lead_contact, ep.contact_id AS event_contact,
           pp.contact_id AS program_contact, l.title, e.name AS event_name,
           p.name AS program_name, l.id AS valid_lead,
           (i.lead_id IS NULL OR l.id IS NOT NULL)
           AND (i.participant_id IS NULL OR ep.id IS NOT NULL AND e.id IS NOT NULL)
           AND (i.event_id IS NULL OR e.id IS NOT NULL AND (ep.id IS NULL OR e.id=ep.event_id))
           AND (i.program_participant_id IS NULL OR pp.id IS NOT NULL AND p.id IS NOT NULL)
           AND (i.program_id IS NULL OR p.id IS NOT NULL AND (pp.id IS NULL OR p.id=pp.program_id)) AS valid_context
    FROM interactions i
    LEFT JOIN leads l ON l.id=i.lead_id AND l.account_id=i.account_id
    LEFT JOIN event_participants ep ON ep.id=i.participant_id
    LEFT JOIN events e ON e.id=COALESCE(i.event_id,ep.event_id) AND e.account_id=i.account_id
    LEFT JOIN program_participants pp ON pp.id=i.program_participant_id
    LEFT JOIN programs p ON p.id=COALESCE(i.program_id,pp.program_id) AND p.account_id=i.account_id
    WHERE i.contact_id IS NULL OR btrim(i.source_label)='' OR (i.type='note' AND i.lead_id IS NOT NULL)
), resolved AS (
    SELECT x.id, c.id AS owner_id, x.valid_lead,
           CASE WHEN btrim(x.source_label)<>'' THEN x.source_label
                WHEN x.program_name IS NOT NULL THEN 'Programa · ' || x.program_name
                WHEN x.event_name IS NOT NULL THEN 'Evento · ' || x.event_name
                WHEN x.title IS NOT NULL THEN 'Oportunidad · ' || x.title
                WHEN c.id IS NOT NULL THEN 'Contacto'
                ELSE x.source_label END AS label
    FROM evidence x
    LEFT JOIN contacts c ON c.account_id=x.account_id
        AND c.id=COALESCE(x.contact_id,x.lead_contact,x.event_contact,x.program_contact)
        AND (x.contact_id IS NOT NULL OR (
             x.valid_context
             AND (x.event_contact IS NULL OR x.event_name IS NOT NULL AND x.event_contact=c.id)
             AND (x.program_contact IS NULL OR x.program_name IS NOT NULL AND x.program_contact=c.id)
             AND (x.lead_contact IS NULL OR x.lead_contact=c.id)))
)
UPDATE interactions i
SET contact_id=COALESCE(i.contact_id,r.owner_id),
    source_label=r.label,
    -- Calls (including local calls awaiting their first slot) are synced per
    -- lead by Kommo. The FK is ON DELETE SET NULL, never the history owner.
    lead_id=CASE WHEN i.type='note' AND i.kommo_call_slot IS NULL AND r.owner_id IS NOT NULL
                       AND r.valid_lead IS NOT NULL THEN NULL ELSE i.lead_id END
FROM resolved r WHERE i.id=r.id AND (
    (i.contact_id IS NULL AND r.owner_id IS NOT NULL) OR i.source_label IS DISTINCT FROM r.label OR
    (i.type='note' AND i.kommo_call_slot IS NULL AND r.owner_id IS NOT NULL AND r.valid_lead IS NOT NULL)
);

CREATE INDEX interactions_contact_history ON interactions
    (account_id,contact_id,(type='note' AND is_pinned) DESC,pinned_at DESC NULLS LAST,created_at DESC,id DESC)
    WHERE contact_id IS NOT NULL;

CREATE INDEX program_participant_notes_contact_history ON program_participant_notes
    (account_id,contact_id,created_at DESC,id DESC);
