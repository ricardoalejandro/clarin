-- +goose Up
SET LOCAL lock_timeout = '5s';

-- The request remains scoped by the original run. No chat text or receipt
-- is copied here. Old publications keep their previous no-ack behavior.
ALTER TABLE ai_bot_runs
    ADD COLUMN handoff_reason text NOT NULL DEFAULT '',
    ADD COLUMN handoff_action text NOT NULL DEFAULT '',
    ADD COLUMN confirmation_expires_at timestamptz,
    ADD COLUMN burst_inputs uuid[],
    ADD CONSTRAINT ai_burst_inputs CHECK (burst_inputs IS NULL OR
        (incoming_id IS NOT NULL AND array_ndims(burst_inputs)=1 AND array_lower(burst_inputs,1)=1
         AND cardinality(burst_inputs) BETWEEN 2 AND 6 AND array_position(burst_inputs,NULL) IS NULL
         AND burst_inputs[cardinality(burst_inputs)]=incoming_id)),
    ADD CONSTRAINT ai_handoff_reason CHECK (handoff_reason IN
        ('','requested','accepted','declined','policy','opt_out','unsafe','loop')),
    ADD CONSTRAINT ai_handoff_action CHECK (handoff_action IN
        ('','prompt','offer','notice','decline')),
    ADD CONSTRAINT ai_handoff_expiry CHECK (confirmation_expires_at IS NULL OR
        (state='sent' AND handoff_action IN ('offer','prompt') AND outgoing_id IS NOT NULL));
