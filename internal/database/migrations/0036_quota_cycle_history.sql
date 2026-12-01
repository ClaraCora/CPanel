CREATE TABLE user_quota_cycles (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id text NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    changed_at timestamptz NOT NULL DEFAULT now(),
    previous_reset timestamptz,
    next_reset timestamptz,
    previous_used bigint NOT NULL,
    next_used bigint NOT NULL,
    source text NOT NULL
);
CREATE INDEX user_quota_cycles_user_time ON user_quota_cycles(user_id,changed_at DESC,id DESC);

-- Capture the first writer that advances the period, including an incoming
-- traffic batch that arrives before the scheduled reconciliation.
CREATE FUNCTION cpanel_record_quota_cycle() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO user_quota_cycles(user_id,previous_reset,next_reset,previous_used,next_used,source)
    VALUES(NEW.id,OLD.traffic_reset_at,NEW.traffic_reset_at,OLD.traffic_used_bytes,NEW.traffic_used_bytes,
           COALESCE(NULLIF(current_setting('cpanel.quota_source',true),''),'account_update'));
    RETURN NULL;
END $$;
CREATE TRIGGER cpanel_quota_cycle AFTER UPDATE OF traffic_reset_at ON users
FOR EACH ROW WHEN (OLD.traffic_reset_at IS DISTINCT FROM NEW.traffic_reset_at)
EXECUTE FUNCTION cpanel_record_quota_cycle();

CREATE INDEX agent_upgrade_batch_items_machine_time
    ON agent_upgrade_batch_items(machine_id,updated_at DESC,batch_id DESC);
