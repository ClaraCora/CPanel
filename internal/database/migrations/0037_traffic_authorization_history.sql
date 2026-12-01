-- Retain Hub-owned relationships for late accounting. One edge per configured
-- relationship avoids materializing every possible user/node pair. Closed
-- edges can be discarded after the telemetry acceptance window has elapsed.
CREATE TABLE traffic_authorization_edges (
    kind text NOT NULL,
    source_id text NOT NULL,
    target_id text NOT NULL,
    started_at timestamptz NOT NULL,
    ended_at timestamptz,
    expires_at timestamptz
);
CREATE UNIQUE INDEX traffic_authorization_live ON traffic_authorization_edges(kind,source_id,target_id) WHERE ended_at IS NULL;
CREATE INDEX traffic_authorization_lookup ON traffic_authorization_edges(kind,source_id,target_id,started_at);
CREATE INDEX traffic_authorization_cleanup ON traffic_authorization_edges(ended_at) WHERE ended_at IS NOT NULL;

-- Authorization before migration cannot be reconstructed. Current bindings
-- continue to use the existing live accounting path.
LOCK TABLE users, plans, access_groups, access_group_nodes, nodes IN SHARE ROW EXCLUSIVE MODE;
INSERT INTO traffic_authorization_edges(kind,source_id,target_id,started_at,expires_at)
    SELECT CASE WHEN access_group_override_id IS NOT NULL THEN 'user_group' ELSE 'user_plan' END,
           id,COALESCE(access_group_override_id,plan_id),statement_timestamp(),expires_at
    FROM users WHERE status='active' AND COALESCE(access_group_override_id,plan_id) IS NOT NULL;
INSERT INTO traffic_authorization_edges(kind,source_id,target_id,started_at)
    SELECT 'plan_group',id,access_group_id,statement_timestamp() FROM plans
    UNION ALL SELECT 'active_group',id,id,statement_timestamp() FROM access_groups WHERE status='active'
    UNION ALL SELECT 'node_group',node_id,access_group_id,statement_timestamp() FROM access_group_nodes
    UNION ALL SELECT 'node_machine',id,machine_id,statement_timestamp() FROM nodes WHERE status='published';

-- Map a configuration row to its accounting evidence. Quota and presence
-- changes do not rewrite this history.
CREATE TYPE traffic_authorization_edge AS (kind text,source_id text,target_id text,expires_at timestamptz);
CREATE FUNCTION traffic_edge_for(source_table text, item jsonb) RETURNS traffic_authorization_edge
LANGUAGE sql STABLE STRICT AS $$
    SELECT CASE source_table
      WHEN 'users' THEN CASE WHEN item->>'status'='active' THEN
        ROW(CASE WHEN item->>'access_group_override_id' IS NULL THEN 'user_plan' ELSE 'user_group' END,
            item->>'id',COALESCE(item->>'access_group_override_id',item->>'plan_id'),(item->>'expires_at')::timestamptz)::traffic_authorization_edge END
      WHEN 'plans' THEN ROW('plan_group',item->>'id',item->>'access_group_id',NULL)::traffic_authorization_edge
      WHEN 'access_groups' THEN CASE WHEN item->>'status'='active' THEN ROW('active_group',item->>'id',item->>'id',NULL)::traffic_authorization_edge END
      WHEN 'access_group_nodes' THEN ROW('node_group',item->>'node_id',item->>'access_group_id',NULL)::traffic_authorization_edge
      WHEN 'nodes' THEN CASE WHEN item->>'status'='published' THEN ROW('node_machine',item->>'id',item->>'machine_id',NULL)::traffic_authorization_edge END
    END
$$;
CREATE FUNCTION track_traffic_authorization() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    previous traffic_authorization_edge;
    following traffic_authorization_edge;
    changed_at timestamptz;
BEGIN
    IF TG_OP <> 'INSERT' THEN previous := traffic_edge_for(TG_TABLE_NAME,to_jsonb(OLD)); END IF;
    IF TG_OP <> 'DELETE' THEN following := traffic_edge_for(TG_TABLE_NAME,to_jsonb(NEW)); END IF;
    IF previous IS NOT DISTINCT FROM following THEN RETURN NULL; END IF;
    changed_at := clock_timestamp();
    IF previous.target_id IS NOT NULL THEN
        UPDATE traffic_authorization_edges SET ended_at=changed_at
        WHERE kind=previous.kind AND source_id=previous.source_id AND target_id=previous.target_id AND ended_at IS NULL;
    END IF;
    IF following.target_id IS NOT NULL THEN
        INSERT INTO traffic_authorization_edges(kind,source_id,target_id,started_at,expires_at)
        VALUES(following.kind,following.source_id,following.target_id,changed_at,following.expires_at);
    END IF;
    RETURN NULL;
END $$;
CREATE TRIGGER traffic_user_history AFTER INSERT OR UPDATE OF status,expires_at,access_group_override_id,plan_id OR DELETE ON users FOR EACH ROW EXECUTE FUNCTION track_traffic_authorization();
CREATE TRIGGER traffic_plan_history AFTER INSERT OR UPDATE OF access_group_id OR DELETE ON plans FOR EACH ROW EXECUTE FUNCTION track_traffic_authorization();
CREATE TRIGGER traffic_group_history AFTER INSERT OR UPDATE OF status OR DELETE ON access_groups FOR EACH ROW EXECUTE FUNCTION track_traffic_authorization();
CREATE TRIGGER traffic_node_group_history AFTER INSERT OR UPDATE OR DELETE ON access_group_nodes FOR EACH ROW EXECUTE FUNCTION track_traffic_authorization();
CREATE TRIGGER traffic_node_machine_history AFTER INSERT OR UPDATE OF status,machine_id OR DELETE ON nodes FOR EACH ROW EXECUTE FUNCTION track_traffic_authorization();

CREATE FUNCTION traffic_authorized_at(account_id text, node text, machine text, sampled timestamptz)
RETURNS boolean LANGUAGE sql STABLE AS $$
    WITH edges AS NOT MATERIALIZED (
        SELECT kind,source_id,target_id FROM traffic_authorization_edges
        WHERE started_at<=sampled AND (ended_at IS NULL OR sampled<ended_at)
          AND (expires_at IS NULL OR sampled<expires_at)
    ), user_groups AS (
        SELECT target_id AS group_id FROM edges WHERE kind='user_group' AND source_id=account_id
        UNION ALL
        SELECT p.target_id FROM edges u JOIN edges p ON p.kind='plan_group' AND p.source_id=u.target_id
        WHERE u.kind='user_plan' AND u.source_id=account_id
    )
    SELECT EXISTS (SELECT 1 FROM user_groups u
        JOIN edges g ON g.kind='active_group' AND g.source_id=u.group_id
        JOIN edges n ON n.kind='node_group' AND n.source_id=node AND n.target_id=u.group_id)
      AND EXISTS (SELECT 1 FROM edges WHERE kind='node_machine' AND source_id=node AND target_id=machine)
$$;
