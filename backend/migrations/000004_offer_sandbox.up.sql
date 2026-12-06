-- PubScale sandbox offers (API body {"sandbox": true}) are the only offers whose
-- tracking links work for a sandbox app, so we keep them marked.
ALTER TABLE offers ADD COLUMN is_sandbox BOOLEAN NOT NULL DEFAULT FALSE;
