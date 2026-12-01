-- The imported ID namespace represents one source site. Existing importers
-- always derived the PostgreSQL DATE from UTC for Unix timestamps.
CREATE TABLE xboard_history_timezone (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    timezone text NOT NULL
);
INSERT INTO xboard_history_timezone (timezone)
SELECT 'UTC'
WHERE EXISTS (SELECT FROM imported_node_traffic_daily WHERE starts_with(node_id,'nod_xb_'))
   OR EXISTS (SELECT FROM imported_user_traffic_daily WHERE starts_with(user_id,'usr_xb_'));
