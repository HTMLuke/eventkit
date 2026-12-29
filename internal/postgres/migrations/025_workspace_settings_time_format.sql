ALTER TABLE workspace_settings
ADD COLUMN IF NOT EXISTS billing_time_format TEXT NOT NULL DEFAULT '24h';
