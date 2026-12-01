-- The cycle a probe was sent in, shared by a target and the targets compared
-- with it (compare_with); '' for a target probed on its own. See
-- internal/store/doc.go.
ALTER TABLE samples ADD COLUMN cycle TEXT NOT NULL DEFAULT '';
