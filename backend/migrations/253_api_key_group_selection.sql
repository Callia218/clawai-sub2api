-- NULL represents the pre-existing scalar selection, including unbound keys.
-- Only multi-group keys need new storage. No data or credentials are copied.
ALTER TABLE api_keys ADD COLUMN IF NOT EXISTS group_ids JSONB;

DO $$ BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conrelid = 'api_keys'::regclass
                    AND conname = 'api_keys_group_selection_default') THEN
        -- Existing rows have NULL. Enforce writes without scanning the table.
        ALTER TABLE api_keys ADD CONSTRAINT api_keys_group_selection_default CHECK (
            group_ids IS NULL OR CASE WHEN jsonb_typeof(group_ids) = 'array' THEN
                group_id IS NOT NULL AND jsonb_array_length(group_ids) >= 2
                AND (group_ids -> 0) = to_jsonb(group_id)
            ELSE FALSE END
        ) NOT VALID;
    END IF;
END $$;

CREATE OR REPLACE FUNCTION check_api_key_group_selection() RETURNS TRIGGER
LANGUAGE plpgsql AS $$
DECLARE matched BIGINT;
BEGIN
    -- A pre-upgrade writer can change only group_id. Never retain stale extras
    -- on such a rebind, including changes issued directly by an older service.
    IF TG_OP = 'UPDATE' AND OLD.group_id IS DISTINCT FROM NEW.group_id
       AND OLD.group_ids IS NOT DISTINCT FROM NEW.group_ids THEN
        NEW.group_ids := NULL;
    END IF;
    IF NEW.group_ids IS NULL THEN RETURN NEW; END IF;
    IF jsonb_typeof(NEW.group_ids) <> 'array' THEN
        RAISE EXCEPTION 'group_ids must be an array' USING ERRCODE = '23514';
    END IF;
    IF EXISTS (SELECT 1 FROM jsonb_array_elements(NEW.group_ids) e(id)
               WHERE jsonb_typeof(id) <> 'number' OR id::text !~ '^[1-9][0-9]*$'
                  OR id > '9223372036854775807'::jsonb) THEN
        RAISE EXCEPTION 'group_ids must contain positive bigint IDs' USING ERRCODE = '23514';
    END IF;
    -- One match per DISTINCT group. Locks keep a referenced group from being
    -- physically removed while the key is written. Group soft deletes retain
    -- the selected ID so authorization can deny it, rather than silently unbind.
    PERFORM g.id FROM groups g
    WHERE g.id IN (SELECT id::bigint FROM jsonb_array_elements_text(NEW.group_ids) e(id))
    ORDER BY g.id FOR KEY SHARE;
    GET DIAGNOSTICS matched = ROW_COUNT;
    IF matched <> jsonb_array_length(NEW.group_ids) THEN
        RAISE EXCEPTION 'unknown or duplicate API key group' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END $$;
DROP TRIGGER IF EXISTS trg_api_keys_group_selection ON api_keys;
CREATE TRIGGER trg_api_keys_group_selection BEFORE INSERT OR UPDATE OF group_id, group_ids ON api_keys
FOR EACH ROW EXECUTE FUNCTION check_api_key_group_selection();

-- Reuse the durable, credential-hashing outbox. Membership-only updates matter
-- even when the default is unchanged. Do not enqueue quota/last-used writes.
CREATE OR REPLACE FUNCTION enqueue_api_key_auth_cache_invalidation() RETURNS TRIGGER
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        PERFORM enqueue_auth_cache_invalidation(OLD.key);
        RETURN OLD;
    END IF;
    IF (OLD.key, OLD.status, OLD.deleted_at, OLD.user_id, OLD.group_id, OLD.group_ids,
        OLD.ip_whitelist, OLD.ip_blacklist, OLD.expires_at) IS DISTINCT FROM
       (NEW.key, NEW.status, NEW.deleted_at, NEW.user_id, NEW.group_id, NEW.group_ids,
        NEW.ip_whitelist, NEW.ip_blacklist, NEW.expires_at) THEN
        PERFORM enqueue_auth_cache_invalidation(OLD.key);
        IF NEW.deleted_at IS NULL AND NEW.key IS DISTINCT FROM OLD.key THEN
            PERFORM enqueue_auth_cache_invalidation(NEW.key);
        END IF;
    END IF;
    RETURN NEW;
END $$;

CREATE OR REPLACE FUNCTION enqueue_selected_group_keys(gid BIGINT, uid BIGINT) RETURNS VOID
LANGUAGE sql AS $$
    INSERT INTO auth_cache_invalidation_outbox (cache_key)
    SELECT encode(sha256(convert_to(k.key, 'UTF8')), 'hex') FROM api_keys k
     WHERE k.deleted_at IS NULL AND k.key <> '' AND (uid IS NULL OR k.user_id = uid)
       AND (k.group_id = gid OR k.group_ids @> to_jsonb(gid));
$$;

-- Preserve the security, pricing and profit-control changes watched by 193.
CREATE OR REPLACE FUNCTION enqueue_group_auth_cache_invalidation() RETURNS TRIGGER
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        PERFORM enqueue_selected_group_keys(OLD.id, NULL);
        RETURN OLD;
    END IF;
    IF (OLD.status, OLD.is_exclusive, OLD.allow_image_generation, OLD.platform, OLD.subscription_type,
        OLD.rate_multiplier, OLD.peak_rate_enabled, OLD.peak_start, OLD.peak_end, OLD.peak_rate_multiplier,
        OLD.profit_control_enabled, OLD.profit_min_margin, OLD.profit_safety_buffer, OLD.deleted_at) IS DISTINCT FROM
       (NEW.status, NEW.is_exclusive, NEW.allow_image_generation, NEW.platform, NEW.subscription_type,
        NEW.rate_multiplier, NEW.peak_rate_enabled, NEW.peak_start, NEW.peak_end, NEW.peak_rate_multiplier,
        NEW.profit_control_enabled, NEW.profit_min_margin, NEW.profit_safety_buffer, NEW.deleted_at) THEN
        PERFORM enqueue_selected_group_keys(OLD.id, NULL);
    END IF;
    RETURN NEW;
END $$;

-- Changes in grants matter both for exclusive groups and for users whose public
-- groups are restricted. Include secondary selections in either case.
CREATE OR REPLACE FUNCTION enqueue_allowed_group_auth_cache_invalidation() RETURNS TRIGGER
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'UPDATE' AND (OLD.user_id, OLD.group_id) IS NOT DISTINCT FROM (NEW.user_id, NEW.group_id) THEN
        RETURN NEW;
    END IF;
    IF TG_OP <> 'INSERT' THEN
        PERFORM enqueue_selected_group_keys(OLD.group_id, OLD.user_id);
    END IF;
    IF TG_OP <> 'DELETE' THEN
        PERFORM enqueue_selected_group_keys(NEW.group_id, NEW.user_id);
        RETURN NEW;
    END IF;
    RETURN OLD;
END $$;
