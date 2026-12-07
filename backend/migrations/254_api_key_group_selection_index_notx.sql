CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_api_keys_selected_groups
    ON api_keys USING gin (group_ids jsonb_path_ops)
    WHERE group_ids IS NOT NULL AND deleted_at IS NULL;
