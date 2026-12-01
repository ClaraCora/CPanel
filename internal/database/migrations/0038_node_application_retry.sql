ALTER TABLE node_revisions ADD COLUMN retry_of integer CHECK (retry_of > 0 AND retry_of < revision);
