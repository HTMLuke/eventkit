ALTER TABLE documents
    ADD COLUMN IF NOT EXISTS event_id UUID REFERENCES events(id) ON DELETE SET NULL;

CREATE INDEX IF NOT EXISTS documents_event_id_idx ON documents (event_id);
