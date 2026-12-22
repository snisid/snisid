-- Migration 019 : Module EPIDEMIC_TRACKER (Axe 3 — Stratégique, sous-module POPULATION_SECURITY)
-- Schéma snisid_epi_tracker : traçage temps réel des maladies croisé avec les
-- facteurs de risque environnementaux (pollution, vecteurs, saisonnalité) —
-- API « Indice de Risque Sanitaire du Quartier X » (HRI, 0-100).
--
-- Modèle : HRI = 100 × (0,40·Epi + 0,25·Env + 0,20·Vec + 0,15·Sea), borné [0,100]
--   Epi = min(SUM cas 14 j / repère d'alerte ; 1)   (flux epi_observation)
--   Env = clamp01(0,5·pollution + 0,3·eau + 0,2·assainissement)
--   Vec = indice de pression vectorielle [0,1]
--   Sea = intensité saisonnière (RAINY 1,0 · DRY 0,85 · SPRING 0,6 · WINTER 0,4)
-- Bandes : <20 FAIBLE · <45 MOYEN · <70 ELEVE · ≥70 CRITIQUE
--   (vocabulaire identique à l'axe 1 snisid_eco_social.risk_band — fusion
--    commensurable pour le « SNISID Risk Score Proactif » de l'axe 6)
--
-- Amarrages :
--   services/epidemiological-surveillance-ht (case_reports : alimente epi_observation)
--   snisid_eco_social.zone_registry           (quartier/commune, axe 1 — FK)
--   snisid_audit                              (traçabilité des snapshots)

CREATE SCHEMA IF NOT EXISTS snisid_epi_tracker;

CREATE TYPE snisid_epi_tracker.risk_band AS ENUM (
    'FAIBLE',
    'MOYEN',
    'ELEVE',
    'CRITIQUE'
);

CREATE TYPE snisid_epi_tracker.transmission_mode AS ENUM (
    'WATERBORNE',
    'VECTOR_BORNE',
    'RESPIRATORY',
    'CONTACT'
);

-- ---------------------------------------------------------------------------
-- 1. Catalogue des maladies surveillées
--    Valeurs alignées sur epidemiological-surveillance-ht.case_reports.disease
-- ---------------------------------------------------------------------------
CREATE TABLE snisid_epi_tracker.disease_catalog (
    disease_code   VARCHAR(30) NOT NULL PRIMARY KEY,  -- CHOLERA, CHOLERA_LIKE, ACUTE_DIARRHEA,
                                                      -- MALARIA, DENGUE, TUBERCULOSIS, MEASLES...
    disease_name   VARCHAR(100) NOT NULL,
    transmission   snisid_epi_tracker.transmission_mode NOT NULL,
    ref_cases_14d  INT NOT NULL DEFAULT 20 CHECK (ref_cases_14d > 0),  -- repère d'alerte
    active         BOOLEAN NOT NULL DEFAULT TRUE
);

-- ---------------------------------------------------------------------------
-- 2. Profil environnemental du quartier (FK → zone_registry, axe 1)
--    (zone_code, season) : un profil par saison déclarée
-- ---------------------------------------------------------------------------
CREATE TABLE snisid_epi_tracker.neighborhood_env_profile (
    zone_code          VARCHAR(20) NOT NULL
        REFERENCES snisid_eco_social.zone_registry(zone_code) ON DELETE CASCADE,
    season             VARCHAR(10) NOT NULL CHECK (season IN ('DRY','RAINY','SPRING','WINTER')),
    pollution_index    DECIMAL(4,3) NOT NULL CHECK (pollution_index BETWEEN 0 AND 1),
    water_deficit      DECIMAL(4,3) NOT NULL CHECK (water_deficit BETWEEN 0 AND 1),
    sanitation_deficit DECIMAL(4,3) NOT NULL CHECK (sanitation_deficit BETWEEN 0 AND 1),
    vector_index       DECIMAL(4,3) NOT NULL CHECK (vector_index BETWEEN 0 AND 1),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (zone_code, season)
);

-- ---------------------------------------------------------------------------
-- 3. Observations épidémiques temps réel (flux du module de surveillance)
-- ---------------------------------------------------------------------------
CREATE TABLE snisid_epi_tracker.epi_observation (
    observation_id  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    zone_code       VARCHAR(20) NOT NULL
        REFERENCES snisid_eco_social.zone_registry(zone_code) ON DELETE CASCADE,
    disease_code    VARCHAR(30) NOT NULL REFERENCES snisid_epi_tracker.disease_catalog(disease_code),
    cases           INT NOT NULL CHECK (cases >= 0),
    reported_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    source_ref      VARCHAR(50)                 -- ex. 'EPI-HT' (provenance du signalement)
);

CREATE INDEX idx_epi_obs_zone_time ON snisid_epi_tracker.epi_observation (zone_code, reported_at DESC);

-- ---------------------------------------------------------------------------
-- 4. HEALTH_RISK_INDEX(zone_code, season) — « Indice de Risque Sanitaire »
--    Miroir SQL exact du calcul Go (services/epidemic-tracker-svc).
--    Retourne zéro ligne si le quartier n'a pas de profil saisonnier déclaré.
-- ---------------------------------------------------------------------------
CREATE OR REPLACE FUNCTION snisid_epi_tracker.health_risk_index(
    p_zone_code  VARCHAR(20),
    p_season     VARCHAR(10)
) RETURNS TABLE (
    hri              DECIMAL(5,2),
    band             snisid_epi_tracker.risk_band,
    epi_component    DECIMAL(5,3),
    env_component    DECIMAL(5,3),
    vector_component DECIMAL(5,3),
    season_component DECIMAL(5,3)
) LANGUAGE SQL STABLE AS $$
    WITH profile AS (
        SELECT pollution_index AS p,
               water_deficit   AS w,
               sanitation_deficit AS s,
               vector_index    AS v
        FROM snisid_epi_tracker.neighborhood_env_profile
        WHERE zone_code = p_zone_code AND season = p_season
    ),
    load AS (
        SELECT LEAST(GREATEST(COALESCE(SUM(o.cases) * 1.0 / MIN(d.ref_cases_14d), 0), 0), 1) AS epi
        FROM snisid_epi_tracker.epi_observation o
        JOIN snisid_epi_tracker.disease_catalog d ON d.disease_code = o.disease_code
        WHERE o.zone_code = p_zone_code
          AND o.reported_at > NOW() - INTERVAL '14 days'
    ),
    comp AS (
        SELECT COALESCE(l.epi, 0) AS epi_c,
               LEAST(GREATEST(0.5 * pr.p + 0.3 * pr.w + 0.2 * pr.s, 0), 1) AS env_c,
               COALESCE(pr.v, 0) AS vec_c,
               CASE p_season
                    WHEN 'RAINY'  THEN 1.00
                    WHEN 'DRY'    THEN 0.85
                    WHEN 'SPRING' THEN 0.60
                    WHEN 'WINTER' THEN 0.40
                    ELSE 1.00 END AS sea_c
        FROM profile pr CROSS JOIN load l
    ),
    h AS (
        SELECT epi_c, env_c, vec_c, sea_c,
               LEAST(GREATEST(0.40 * epi_c + 0.25 * env_c + 0.20 * vec_c + 0.15 * sea_c, 0), 1) AS hri01
        FROM comp
    )
    SELECT ROUND(h.hri01 * 100, 2) AS hri,
           CASE
                WHEN h.hri01 * 100 >= 70 THEN 'CRITIQUE'
                WHEN h.hri01 * 100 >= 45 THEN 'ELEVE'
                WHEN h.hri01 * 100 >= 20 THEN 'MOYEN'
                ELSE 'FAIBLE'
           END::snisid_epi_tracker.risk_band AS band,
           ROUND(h.epi_c, 3),
           ROUND(h.env_c, 3),
           ROUND(h.vec_c, 3),
           ROUND(h.sea_c, 3)
    FROM h;
$$;

-- ---------------------------------------------------------------------------
-- 5. Historisation pré-calculée (audit)
-- ---------------------------------------------------------------------------
CREATE TABLE snisid_epi_tracker.health_risk_snapshot (
    snapshot_id   UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    zone_code     VARCHAR(20) NOT NULL,
    season        VARCHAR(10) NOT NULL,
    hri           DECIMAL(5,2) NOT NULL,
    band          snisid_epi_tracker.risk_band NOT NULL,
    components    JSONB,                    -- détail machine (épisodique/env/vect/sais)
    computed_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_epi_snap_zone ON snisid_epi_tracker.health_risk_snapshot (zone_code, computed_at DESC);
