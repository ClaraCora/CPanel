ALTER TABLE machines
    ADD COLUMN agent_upgrade_deliveries integer NOT NULL DEFAULT 0,
    ADD COLUMN agent_upgrade_last_delivery_at timestamptz;

-- Already dispatched commands from pre-migration Hubs keep their original single delivery.
CREATE TABLE agent_upgrade_previous_attempts (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    batch_id text NOT NULL,
    machine_id text NOT NULL,
    task_id text NOT NULL,
    agent_version text NOT NULL,
    status text NOT NULL CHECK (status IN ('failed','timed_out')),
    error text NOT NULL,
    ended_at timestamptz NOT NULL,
    FOREIGN KEY (batch_id,machine_id) REFERENCES agent_upgrade_batch_items ON DELETE CASCADE
);
CREATE INDEX agent_upgrade_previous_attempts_machine ON agent_upgrade_previous_attempts(machine_id,ended_at DESC);
CREATE INDEX agent_upgrade_batch_items_machine_history ON agent_upgrade_batch_items(machine_id,updated_at DESC);
