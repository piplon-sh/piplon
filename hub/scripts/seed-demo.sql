-- FICTIONAL DEMO DATA. Nothing in this file was measured.
--
-- Six made-up probes (Frankfurt, Ashburn, Singapore, São Paulo, Tokyo,
-- Paris) with 90 days of invented hourly reports, a few closed incidents and
-- one open incident, so the page can be looked at and screenshotted before
-- real probes report. `npm run demo` loads it into a local D1 only; never
-- apply it to the production database.
--
-- Times are relative to now, so the page looks current whenever it runs.
-- Every demo row belongs to an agent whose id starts with ag_de00000.

DROP TABLE IF EXISTS demo_rows;
DROP TABLE IF EXISTS demo_hours;
DROP TABLE IF EXISTS demo_targets;
DROP TABLE IF EXISTS demo_clock;
DROP TABLE IF EXISTS demo_agents;
DROP TABLE IF EXISTS demo_incidents;

DELETE FROM report_incidents WHERE agent_id LIKE 'ag_de00000%';
DELETE FROM report_targets WHERE agent_id LIKE 'ag_de00000%';
DELETE FROM reports WHERE agent_id LIKE 'ag_de00000%';
DELETE FROM agents WHERE id LIKE 'ag_de00000%';

-- The last hour that is over, and 90 days before it.
CREATE TABLE demo_clock AS
  SELECT (unixepoch('now') / 3600 - 1) * 3600 AS last_hour;

CREATE TABLE demo_agents (id TEXT, city TEXT, country TEXT, lat REAL, lon REAL, official INTEGER);
INSERT INTO demo_agents VALUES
  ('ag_de00000100000000', 'Frankfurt', 'DE', 50.1, 8.7, 1),
  ('ag_de00000200000000', 'Ashburn', 'US', 39.05, -77.5, 1),
  ('ag_de00000300000000', 'Singapore', 'SG', 1.35, 103.8, 1),
  ('ag_de00000400000000', 'São Paulo', 'BR', -23.55, -46.6, 0),
  ('ag_de00000500000000', 'Tokyo', 'JP', 35.7, 139.7, 0),
  ('ag_de00000600000000', 'Paris', 'FR', 48.9, 2.35, 0);

INSERT INTO agents (id, token_hash, city, country, lat, lon, official, banned, created, first_report, last_report, last_hour)
SELECT id, 'fictional-demo-token-' || id, city, country, lat, lon, official, 0,
       last_hour - 91 * 86400, last_hour - 90 * 86400, unixepoch('now') - 100, last_hour
  FROM demo_clock, demo_agents;

-- What each fictional probe measures, and its invented typical TTFT.
CREATE TABLE demo_targets (agent_id TEXT, endpoint TEXT, model TEXT, region TEXT, base INTEGER);
INSERT INTO demo_targets VALUES
  ('ag_de00000100000000', 'anthropic', 'claude-sonnet-4-6', '', 610),
  ('ag_de00000100000000', 'bedrock', 'eu.anthropic.claude-sonnet-4-6', 'eu-central-1', 700),
  ('ag_de00000100000000', 'openai', 'gpt-4.1-mini', '', 430),
  ('ag_de00000200000000', 'anthropic', 'claude-sonnet-4-6', '', 470),
  ('ag_de00000200000000', 'bedrock', 'us.anthropic.claude-sonnet-4-6', 'us-east-1', 520),
  ('ag_de00000200000000', 'openai', 'gpt-4.1-mini', '', 350),
  ('ag_de00000300000000', 'anthropic', 'claude-sonnet-4-6', '', 780),
  ('ag_de00000300000000', 'openai', 'gpt-4.1-mini', '', 610),
  ('ag_de00000400000000', 'anthropic', 'claude-sonnet-4-6', '', 880),
  ('ag_de00000400000000', 'openai', 'gpt-4.1-mini', '', 690),
  ('ag_de00000500000000', 'anthropic', 'claude-sonnet-4-6', '', 820),
  ('ag_de00000500000000', 'openrouter', 'anthropic/claude-sonnet-4.6', '', 900),
  ('ag_de00000600000000', 'anthropic', 'claude-sonnet-4-6', '', 640),
  ('ag_de00000600000000', 'openai', 'gpt-4.1-mini', '', 450);

CREATE TABLE demo_hours AS
  WITH RECURSIVE h(hour) AS (
    SELECT last_hour FROM demo_clock
    UNION ALL SELECT hour - 3600 FROM h, demo_clock WHERE hour > last_hour - 90 * 86400 + 3600
  )
  SELECT hour FROM h;

INSERT INTO reports (agent_id, hour, received, version, body)
SELECT a.id, h.hour, h.hour + 3600 + 90, '0.2.0', '{"demo":"fictional data from scripts/seed-demo.sql"}'
  FROM agents a, demo_hours h WHERE a.id LIKE 'ag_de00000%';

-- 12 probes per target and hour; a failure now and then (none in the last
-- two hours), a bad afternoon for Anthropic 23 days ago, and some cache
-- misses on Bedrock.
CREATE TABLE demo_rows AS
  SELECT t.agent_id, h.hour, t.endpoint, t.model, t.region, t.base,
         abs(random()) % 1000 AS r1, abs(random()) % 160 AS jitter, abs(random()) % 100 AS r2,
         (t.endpoint = 'anthropic' AND h.hour BETWEEN c.last_hour - 23 * 86400 AND c.last_hour - 23 * 86400 + 4 * 3600) AS bad
    FROM demo_targets t, demo_hours h, demo_clock c;

INSERT INTO report_targets (agent_id, hour, endpoint, model, region, scenario, probes, ok, errors,
                            ttft_p50, ttft_p90, cache_expected, cache_hit)
SELECT agent_id, hour, endpoint, model, region, 'standard-v2', 12, 12 - f,
       CASE WHEN f = 0 THEN '{}' WHEN bad THEN json_object('overloaded', f) ELSE json_object('server', f) END,
       p50, p50 * 17 / 10, 12, 12 - CASE WHEN endpoint = 'bedrock' AND r2 < 20 THEN 1 ELSE 0 END
  FROM (
    SELECT *, CASE WHEN bad THEN 4 + r2 % 3 WHEN hour >= (SELECT last_hour FROM demo_clock) - 3600 THEN 0
                WHEN r1 < 25 THEN 1 WHEN r1 < 29 THEN 2 ELSE 0 END AS f,
           base - 60 + jitter AS p50
      FROM demo_rows
  );

-- Closed incidents of the last week, all invented.
CREATE TABLE demo_incidents (agent_id TEXT, endpoint TEXT, model TEXT, region TEXT, state TEXT, ago INTEGER, open_at INTEGER, close_at INTEGER);
INSERT INTO demo_incidents VALUES
  ('ag_de00000400000000', 'openai', 'gpt-4.1-mini', '', 'errors', 2 * 86400 + 5 * 3600, 600, 2700),
  ('ag_de00000500000000', 'anthropic', 'claude-sonnet-4-6', '', 'cache_miss', 4 * 86400 + 9 * 3600, 300, 3300),
  ('ag_de00000100000000', 'bedrock', 'eu.anthropic.claude-sonnet-4-6', 'eu-central-1', 'slow', 5 * 86400 + 14 * 3600, 1200, 3540);
INSERT INTO report_incidents (agent_id, hour, endpoint, model, region, scenario, state, opened, closed)
SELECT agent_id, last_hour - ago, endpoint, model, region, 'standard-v2', state,
       last_hour - ago + open_at, last_hour - ago + close_at
  FROM demo_clock, demo_incidents;

-- The open incident: Singapore sees Anthropic slow since 40 minutes into
-- the last hour, and its TTFT that hour shows it.
INSERT INTO report_incidents (agent_id, hour, endpoint, model, region, scenario, state, opened, closed)
SELECT 'ag_de00000300000000', last_hour, 'anthropic', 'claude-sonnet-4-6', '', 'standard-v2', 'slow', last_hour + 2400, NULL
  FROM demo_clock;
UPDATE report_targets SET ttft_p50 = 1840, ttft_p90 = 3120, ok = 12, errors = '{}'
 WHERE agent_id = 'ag_de00000300000000' AND endpoint = 'anthropic'
   AND hour = (SELECT last_hour FROM demo_clock);

DROP TABLE demo_rows;
DROP TABLE demo_hours;
DROP TABLE demo_targets;
DROP TABLE demo_clock;
DROP TABLE demo_agents;
DROP TABLE demo_incidents;
