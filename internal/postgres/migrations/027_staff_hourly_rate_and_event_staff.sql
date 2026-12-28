ALTER TABLE staff
    ADD COLUMN IF NOT EXISTS hourly_rate_cents BIGINT NOT NULL DEFAULT 0 CHECK (hourly_rate_cents >= 0);

ALTER TABLE workspace_settings
    ADD COLUMN IF NOT EXISTS default_staff_hourly_rate_cents BIGINT NOT NULL DEFAULT 0 CHECK (default_staff_hourly_rate_cents >= 0);

CREATE TABLE IF NOT EXISTS event_staff (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    event_id UUID NOT NULL REFERENCES events(id) ON DELETE CASCADE,
    staff_id UUID NOT NULL REFERENCES staff(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (event_id, staff_id)
);
