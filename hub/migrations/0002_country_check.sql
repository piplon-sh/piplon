-- The country Cloudflare saw a probe enrol from, and whether it matches the
-- country the probe gave. A probe whose country did not match stays off the
-- public map until an admin verifies it. Probes enrolled before this check
-- count as verified.
ALTER TABLE agents ADD COLUMN country_seen TEXT;
ALTER TABLE agents ADD COLUMN country_ok INTEGER NOT NULL DEFAULT 1;
