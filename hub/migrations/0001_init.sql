-- piplon hub, first schema. Times are Unix seconds, UTC.

-- One row per enrolled probe. The token is stored as its SHA-256 (hex) only.
CREATE TABLE agents (
  id           TEXT PRIMARY KEY,              -- ag_<16 hex>
  token_hash   TEXT NOT NULL UNIQUE,
  city         TEXT NOT NULL,
  country      TEXT NOT NULL,
  lat          REAL,
  lon          REAL,
  official     INTEGER NOT NULL DEFAULT 0,
  banned       INTEGER NOT NULL DEFAULT 0,
  created      INTEGER NOT NULL,
  first_report INTEGER,                       -- when its first report was accepted
  last_report  INTEGER,                       -- when its latest report was accepted
  last_hour    INTEGER                        -- the latest hour it reported
);

-- One report per probe and hour, as it was sent. A new report for the same
-- hour replaces the old one.
CREATE TABLE reports (
  agent_id  TEXT NOT NULL REFERENCES agents(id),
  hour      INTEGER NOT NULL,
  received  INTEGER NOT NULL,
  version   TEXT NOT NULL,
  body      TEXT NOT NULL,
  PRIMARY KEY (agent_id, hour)
);

-- The targets of each report, one row each, for the read API.
CREATE TABLE report_targets (
  agent_id        TEXT NOT NULL,
  hour            INTEGER NOT NULL,
  endpoint        TEXT NOT NULL,
  model           TEXT NOT NULL,
  region          TEXT NOT NULL DEFAULT '',
  scenario        TEXT NOT NULL,
  probes          INTEGER NOT NULL,
  ok              INTEGER NOT NULL,
  errors          TEXT NOT NULL DEFAULT '{}', -- JSON object, class -> count
  ttft_p50        INTEGER,
  ttft_p90        INTEGER,
  cache_expected  INTEGER,
  cache_hit       INTEGER,
  PRIMARY KEY (agent_id, hour, endpoint, model, region, scenario)
);
CREATE INDEX report_targets_hour ON report_targets (hour);

-- The incidents each report carries. An incident is known by its probe,
-- target, state and opening time; it may open in one report and close in a
-- later one.
CREATE TABLE report_incidents (
  agent_id  TEXT NOT NULL,
  hour      INTEGER NOT NULL,
  endpoint  TEXT NOT NULL,
  model     TEXT NOT NULL,
  region    TEXT NOT NULL DEFAULT '',
  scenario  TEXT NOT NULL,
  state     TEXT NOT NULL,
  opened    INTEGER NOT NULL,
  closed    INTEGER
);
CREATE INDEX report_incidents_agent_hour ON report_incidents (agent_id, hour);
CREATE INDEX report_incidents_opened ON report_incidents (opened);

-- Rate limits. Enrolments are counted per client IP, stored only as
-- sha256(IP_SALT || ip); rows older than 2 days are purged.
CREATE TABLE enrolments (
  ip_hash TEXT NOT NULL,
  at      INTEGER NOT NULL
);
CREATE INDEX enrolments_ip ON enrolments (ip_hash, at);

CREATE TABLE report_attempts (
  agent_id TEXT NOT NULL,
  at       INTEGER NOT NULL
);
CREATE INDEX report_attempts_agent ON report_attempts (agent_id, at);
