-- Preserve existing legacy machines while removing shared access for new machines.
ALTER TABLE machines ADD COLUMN agent_upgrade_progress_at TIMESTAMPTZ;

CREATE TABLE legacy_shared_agent_access (
    machine_id TEXT PRIMARY KEY REFERENCES machines(id) ON DELETE CASCADE,
    last_used_at TIMESTAMPTZ
);
INSERT INTO legacy_shared_agent_access(machine_id)
SELECT m.id FROM machines m
WHERE m.status <> 'archived' AND m.agent_protocol = 'legacy'
  AND EXISTS (SELECT 1 FROM agent_shared_credentials)
  AND EXISTS (SELECT 1 FROM settings WHERE section='agent' AND key='allow_legacy_protocol' AND value='true'::jsonb)
  AND NOT EXISTS (SELECT 1 FROM agent_identities i WHERE i.machine_id=m.id);
