-- ============================================================================
-- SNISID DATA BASE — Migration 022 (Axe 6 : ANALYSE PRÉDICTIVE)
--
-- « SNISID Risk Score Proactif » : score de risque prédictif d'une zone sur
-- 72 heures (horizon par défaut), niveaux LOW / MEDIUM / HIGH / CRITICAL.
--
-- Couche d'intégration : agrège les événements de risque produits par les
-- modules sources (epidemic-tracker-svc, intel-network-svc,
-- infra-security-svc, eco-social-index) et alimente GOVERNANCE_POLICY
-- (axe 5) : un score HIGH/CRITICAL détermine le niveau d'accès requis pour
-- les jeux de données de la zone (query_by_policy).
--
-- Formule déterministe et auditable (miroir Go exact) :
--   demi-vie   = max(horizon / 6, 1 h)            -- 12 h sur 72 h
--   decay(t)   = 0.5 ^ (age_hours / demi-vie)
--   score      = min(100, 100 * Σ(sev·w·decay) / Σ(w·decay))  (moyenne pondérée)
--   niveau     : score < 40 LOW | < 70 MEDIUM | < 90 HIGH | sinon CRITICAL
--
-- La fonction renvoie exactement une ligne même sans événement
-- (score 0, LOW) — même propriété d'auditabilité que query_by_policy (axe 5).
-- ============================================================================

CREATE SCHEMA IF NOT EXISTS snisid_risk;

DO $$ BEGIN
    CREATE TYPE snisid_risk.risk_factor_type AS ENUM (
        'EPIDEMIC', 'CYBER', 'INFRASTRUCTURE', 'SOCIOECONOMIC', 'TERROR');
EXCEPTION WHEN duplicate_object THEN NULL; END $$;

DO $$ BEGIN
    CREATE TYPE snisid_risk.risk_level AS ENUM ('LOW', 'MEDIUM', 'HIGH', 'CRITICAL');
EXCEPTION WHEN duplicate_object THEN NULL; END $$;

-- ----------------------------------------------------------------------------
-- risk_factor_weight : pondération par facteur (0.00 à 1.00) — calibration
-- stratégique de la plateforme (défauts ajustables, versionnés, auditables).
-- ----------------------------------------------------------------------------
CREATE TABLE snisid_risk.risk_factor_weight (
    factor_type snisid_risk.risk_factor_type PRIMARY KEY,
    weight      NUMERIC(4,2) NOT NULL CHECK (weight >= 0 AND weight <= 1)
);

INSERT INTO snisid_risk.risk_factor_weight (factor_type, weight) VALUES
    ('EPIDEMIC',       0.30),
    ('CYBER',          0.30),
    ('INFRASTRUCTURE', 0.15),
    ('SOCIOECONOMIC',  0.10),
    ('TERROR',         0.15)
ON CONFLICT (factor_type) DO NOTHING;

-- ----------------------------------------------------------------------------
-- risk_event : flux d'événements de risque agrégés (un par signal produit
-- par un module source). zone_id aligné sur les zones SNISID ; source_module
-- documente le producteur (audit).
-- ----------------------------------------------------------------------------
CREATE TABLE snisid_risk.risk_event (
    event_id      BIGSERIAL PRIMARY KEY,
    zone_id       TEXT NOT NULL,
    factor_type   snisid_risk.risk_factor_type NOT NULL,
    occurred_at   TIMESTAMPTZ NOT NULL,
    severity      NUMERIC(4,2) NOT NULL CHECK (severity >= 0 AND severity <= 1),
    source_module TEXT NOT NULL,
    recorded_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_risk_event_zone_time ON snisid_risk.risk_event (zone_id, occurred_at DESC);

-- ----------------------------------------------------------------------------
-- risk_zone_score : instantanés de score — traçabilité d'audit
-- (le même flux d'événements donne toujours le même score : recomputable).
-- ----------------------------------------------------------------------------
CREATE TABLE snisid_risk.risk_zone_score (
    zone_id           TEXT NOT NULL,
    scored_at         TIMESTAMPTZ NOT NULL,
    horizon_hours     INT NOT NULL CHECK (horizon_hours > 0),
    total_score       NUMERIC(5,2) NOT NULL CHECK (total_score >= 0 AND total_score <= 100),
    level             snisid_risk.risk_level NOT NULL,
    event_count       INT NOT NULL,
    factors_breakdown JSONB NOT NULL DEFAULT '{}'::jsonb,
    PRIMARY KEY (zone_id, scored_at)
);

CREATE INDEX idx_risk_zone_score_zone_time ON snisid_risk.risk_zone_score (zone_id, scored_at DESC);

COMMENT ON TABLE snisid_risk.risk_factor_weight IS 'Pondération calibrée par facteur de risque (0.00 à 1.00).';
COMMENT ON TABLE snisid_risk.risk_event IS 'Flux d''événements de risque agrégés, produits par les modules sources.';
COMMENT ON TABLE snisid_risk.risk_zone_score IS 'Instantanés de score de risque (traçabilité CJIS-style, recomputable).';

-- ============================================================================
-- predict_zone_risk(zone, horizon (déf. 72 h), now) → une ligne :
--   zone_id, horizon_hours, scored_at, total_score, level, event_count,
--   factors_breakdown (JSONB : score par facteur)
-- ============================================================================
CREATE OR REPLACE FUNCTION snisid_risk.predict_zone_risk(
    p_zone_id       TEXT,
    p_horizon_hours INT DEFAULT 72,
    p_now           TIMESTAMPTZ DEFAULT now()
) RETURNS TABLE (
    zone_id           TEXT,
    horizon_hours     INT,
    scored_at         TIMESTAMPTZ,
    total_score       NUMERIC,
    level             snisid_risk.risk_level,
    event_count       INT,
    factors_breakdown JSONB
) LANGUAGE sql STABLE AS $fn$
    WITH windowed AS (
        -- Événements de la zone dans la fenêtre ouverte (occurred_at > p_now - horizon)
        SELECT e.factor_type,
               e.severity::float8 AS severity,
               w.weight::float8   AS weight,
               EXTRACT(EPOCH FROM (p_now - e.occurred_at)) / 3600.0 AS age_hours
        FROM snisid_risk.risk_event e
        JOIN snisid_risk.risk_factor_weight w ON w.factor_type = e.factor_type
        WHERE e.zone_id = p_zone_id
          AND e.occurred_at > p_now - make_interval(hours => p_horizon_hours)
    ),
    scored AS (
        SELECT factor_type,
               weight   * power(0.5, age_hours / GREATEST(p_horizon_hours / 6.0, 1.0)) AS decayed_weight,
               severity * weight * power(0.5, age_hours / GREATEST(p_horizon_hours / 6.0, 1.0)) AS weighted
        FROM windowed
    ),
    agg AS (
        SELECT COALESCE(SUM(weighted), 0)      AS sw,
               COALESCE(SUM(decayed_weight), 0) AS sd,
               COUNT(*)                         AS n
        FROM scored
    ),
    calc AS (
        SELECT CASE WHEN agg.sd > 0
                    THEN LEAST(100, ROUND(100 * agg.sw / agg.sd, 2))
                    ELSE 0 END AS total_score
        FROM agg
    ),
    factor_scores AS (
        SELECT factor_type,
               CASE WHEN SUM(decayed_weight) > 0
                    THEN LEAST(100, ROUND(100 * SUM(weighted) / SUM(decayed_weight), 2))
                    ELSE 0 END AS s
        FROM scored
        GROUP BY factor_type
    )
    SELECT p_zone_id,
           p_horizon_hours,
           p_now,
           calc.total_score,
           CASE
               WHEN calc.total_score < 40 THEN 'LOW'::snisid_risk.risk_level
               WHEN calc.total_score < 70 THEN 'MEDIUM'::snisid_risk.risk_level
               WHEN calc.total_score < 90 THEN 'HIGH'::snisid_risk.risk_level
               ELSE 'CRITICAL'::snisid_risk.risk_level
           END,
           agg.n::INT,
           COALESCE((SELECT jsonb_object_agg(factor_type, s) FROM factor_scores), '{}'::jsonb)
    FROM agg, calc;
$fn$;

COMMENT ON FUNCTION snisid_risk.predict_zone_risk(TEXT, INT, TIMESTAMPTZ) IS
'SNISID Risk Score Proactif (axe 6) : score prédictif d''une zone sur 72 h, '
'niveaux LOW/MEDIUM/HIGH/CRITICAL. Décroissance exponentielle (demi-vie horizon/6), '
'moyenne pondérée des facteurs calibrés. Déterministe et auditable ; miroir Go dans services/risk-score-svc.';
