-- What the provider or gateway said a turn cost, in USD; NULL when it
-- reported none and the turn is priced from its tokens. See
-- internal/store/doc.go.
ALTER TABLE samples ADD COLUMN cost_usd REAL;
