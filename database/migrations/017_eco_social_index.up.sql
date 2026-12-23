-- Migration 017 : Module ECO-SOCIAL_INDEX (Axe 1 — Stratégique)
-- Schéma snisid_eco_social : liaison des données de sécurité (criminalité,
-- surveillance) aux indicateurs socio-économiques par géolocalisation
-- (quartier / commune), avec pré-calcul des indices composites.
--
-- Jointures amarrantes :
--   snisid_criminal.cases / case_persons  -> pression criminalistique
--   snisid_identity.citizens              -> clé géographique (dépt + commune)
--   snisid_ml (axe 6, futur)              -> alimente le Risk Score Proactif

CREATE SCHEMA IF NOT EXISTS snisid_eco_social;

CREATE TYPE snisid_eco_social.risk_band AS ENUM (
    'FAIBLE',
    'MOYEN',
    'ELEVE',
    'CRITIQUE'
);

-- ---------------------------------------------------------------------------
-- 1. Registre des zones (grain analytique : quartier ou commune)
-- ---------------------------------------------------------------------------
CREATE TABLE snisid_eco_social.zone_registry (
    zone_code      VARCHAR(20) NOT NULL PRIMARY KEY,   -- ex. 'PAP-VV07'
    quartier       VARCHAR(100),
    commune        VARCHAR(100) NOT NULL,
    departement    snisid_identity.department_code NOT NULL,
    latitude       DOUBLE PRECISION,
    longitude      DOUBLE PRECISION,
    population_est INTEGER NOT NULL DEFAULT 0 CHECK (population_est >= 0),
    source         VARCHAR(50),
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_eco_zones_commune ON snisid_eco_social.zone_registry (departement, commune);

-- ---------------------------------------------------------------------------
-- 2. Indicateurs socio-économiques par zone et par période
--    (bruts + résultats pré-calculés par finalize_zone_indicators())
-- ---------------------------------------------------------------------------
CREATE TABLE snisid_eco_social.zone_indicators (
    zone_code             VARCHAR(20) NOT NULL
        REFERENCES snisid_eco_social.zone_registry(zone_code) ON DELETE CASCADE,
    period                VARCHAR(10) NOT NULL,          -- ex. '2026-Q4'

    -- Indicateurs socio-économiques (bruts)
    poverty_rate          DECIMAL(4,3) CHECK (poverty_rate BETWEEN 0 AND 1),
    gini_income           DECIMAL(5,4) CHECK (gini_income BETWEEN 0 AND 1),
    employment_rate       DECIMAL(4,3) CHECK (employment_rate BETWEEN 0 AND 1),
    median_income_htg     NUMERIC(12,2),

    -- Entrées criminalité (miroir du roll-up, figent la période)
    crime_cases_365d      INTEGER NOT NULL DEFAULT 0 CHECK (crime_cases_365d >= 0),
    avg_case_severity     DECIMAL(3,2) CHECK (avg_case_severity BETWEEN 1 AND 5),
    security_gini         DECIMAL(5,4) CHECK (security_gini BETWEEN 0 AND 1),

    -- Résultats pré-calculés (miroir exact du moteur Go — cf. README axe 1)
    crime_norm            DECIMAL(6,4),
    ipc_poverty_weighted  DECIMAL(6,4),
    socio_sec_index       DECIMAL(5,2) CHECK (socio_sec_index BETWEEN 0 AND 100),
    risk_band             snisid_eco_social.risk_band,

    source                VARCHAR(50),
    computed_at           TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (zone_code, period)
);

CREATE INDEX idx_eco_indicators_band  ON snisid_eco_social.zone_indicators (risk_band, period);
CREATE INDEX idx_eco_indicators_index ON snisid_eco_social.zone_indicators (period, socio_sec_index DESC);

-- ---------------------------------------------------------------------------
-- 3. Roll-up criminalité par zone
--    (cas 365 j liés aux résidents de la zone via l'identité)
-- ---------------------------------------------------------------------------
CREATE VIEW snisid_eco_social.zone_crime_rollup AS
SELECT
    z.zone_code,
    COUNT(DISTINCT c.case_id)::INT   AS cases_365d,
    ROUND(AVG(c.severity), 2)         AS avg_severity
FROM snisid_criminal.cases c
JOIN snisid_criminal.case_persons p  ON p.case_id = c.case_id
JOIN snisid_identity.citizens ci     ON ci.niu = p.niu
JOIN snisid_eco_social.zone_registry z
  ON z.departement = ci.departement_residence
 AND z.commune     = ci.commune_residence
WHERE c.opened_at >= NOW() - INTERVAL '365 days'
GROUP BY z.zone_code;

-- ---------------------------------------------------------------------------
-- 4. Fonctions d'indices (formules miroir du moteur Go — audit double)
--    crime_norm  = min(1, cas/100k rapporté à 100 cas/100k × sévérité/5)
--    IPC         = P × (0,5 + 0,5 × C)   (pauvreté pondérée par la criminalité)
--    indice      = 100 × (0,45·P + 0,35·C + 0,20·G_sécurité), borné [0,100]
--    bandes      : FAIBLE < 20 ≤ MOYEN < 45 ≤ ELEVE < 70 ≤ CRITIQUE
-- ---------------------------------------------------------------------------
CREATE OR REPLACE FUNCTION snisid_eco_social.crime_norm(
    p_cases      INT,
    p_severity   DECIMAL,
    p_population INT
) RETURNS DECIMAL(6,4) LANGUAGE SQL IMMUTABLE AS $$
    SELECT COALESCE(
        LEAST(1, GREATEST(0,
            (p_cases * 100000.0 / NULLIF(p_population, 0)) / 100.0
            * (LEAST(GREATEST(COALESCE(p_severity, 1), 1), 5) / 5.0)
        )),
        0);
$$;

CREATE OR REPLACE FUNCTION snisid_eco_social.ipc_poverty_weighted(
    p_poverty    DECIMAL,
    p_crime_norm DECIMAL
) RETURNS DECIMAL(6,4) LANGUAGE SQL IMMUTABLE AS $$
    SELECT COALESCE(
        LEAST(1, GREATEST(0, COALESCE(p_poverty, 0)))
        * (0.5 + 0.5 * LEAST(1, GREATEST(0, COALESCE(p_crime_norm, 0)))),
        0);
$$;

CREATE OR REPLACE FUNCTION snisid_eco_social.socio_sec_index(
    p_poverty    DECIMAL,
    p_crime_norm DECIMAL,
    p_gini       DECIMAL
) RETURNS DECIMAL(5,2) LANGUAGE SQL IMMUTABLE AS $$
    SELECT ROUND(LEAST(100, GREATEST(0,
        0.45 * LEAST(1, GREATEST(0, COALESCE(p_poverty, 0)))
      + 0.35 * LEAST(1, GREATEST(0, COALESCE(p_crime_norm, 0)))
      + 0.20 * LEAST(1, GREATEST(0, COALESCE(p_gini, 0)))
    ) * 100), 2);
$$;

CREATE OR REPLACE FUNCTION snisid_eco_social.risk_band_of(p_index DECIMAL)
RETURNS snisid_eco_social.risk_band LANGUAGE SQL IMMUTABLE AS $$
    SELECT CASE
        WHEN COALESCE(p_index, 0) < 20 THEN 'FAIBLE'::snisid_eco_social.risk_band
        WHEN p_index < 45               THEN 'MOYEN'::snisid_eco_social.risk_band
        WHEN p_index < 70               THEN 'ELEVE'::snisid_eco_social.risk_band
        ELSE                                 'CRITIQUE'::snisid_eco_social.risk_band
    END;
$$;

-- Re-calcule les colonnes dérivées d'une ligne zone_indicators.
CREATE OR REPLACE FUNCTION snisid_eco_social.finalize_zone_indicators(
    z_zone   VARCHAR(20),
    p_period VARCHAR(10)
) RETURNS void LANGUAGE plpgsql AS $$
DECLARE
    r   snisid_eco_social.zone_indicators%ROWTYPE;
    pop INT;
    cn  DECIMAL;
BEGIN
    SELECT population_est INTO pop
    FROM snisid_eco_social.zone_registry
    WHERE zone_code = z_zone;
    IF pop IS NULL OR pop <= 0 THEN
        RAISE EXCEPTION 'zone % : population_est absente ou nulle', z_zone;
    END IF;

    SELECT * INTO r
    FROM snisid_eco_social.zone_indicators
    WHERE zone_code = z_zone AND period = p_period;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'indicateur (% , %) introuvable', z_zone, p_period;
    END IF;

    cn := snisid_eco_social.crime_norm(r.crime_cases_365d, r.avg_case_severity, pop);

    UPDATE snisid_eco_social.zone_indicators
    SET
        crime_norm           = cn,
        ipc_poverty_weighted = snisid_eco_social.ipc_poverty_weighted(r.poverty_rate, cn),
        socio_sec_index      = snisid_eco_social.socio_sec_index(r.poverty_rate, cn, r.security_gini),
        risk_band            = snisid_eco_social.risk_band_of(
                                   snisid_eco_social.socio_sec_index(r.poverty_rate, cn, r.security_gini)),
        computed_at          = NOW()
    WHERE zone_code = z_zone AND period = p_period;
END;
$$;
