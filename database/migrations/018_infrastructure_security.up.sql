-- Migration 018 : Module INFRASTRUCTURE_SECURITY amélioré (Axe 2 — Stratégique)
-- Schéma snisid_infra_sec : Modélisation de Dépendance inter-active et
-- SIMULATE_FAILURE pre-calculant l'impact systémique d'une panne.
--
-- Amarrages :
--   services/critical-infra-protection-ht (CriticalAsset : secteurs, criticité)
--   snisid_eco_social.zone_registry        (zones d'impact, axe 1)
--   snisid_audit                           (traçabilité des simulations)

CREATE SCHEMA IF NOT EXISTS snisid_infra_sec;

CREATE TYPE snisid_infra_sec.severity_band AS ENUM (
    'FAIBLE',
    'MOYEN',
    'ELEVE',
    'CRITIQUE'
);

CREATE TYPE snisid_infra_sec.dep_type AS ENUM (
    'POWER',
    'COMMS',
    'DATA',
    'BACKUP',
    'OTHER'
);

-- ---------------------------------------------------------------------------
-- 1. Registre des actifs infrastructurels (aligné sur CriticalAsset)
-- ---------------------------------------------------------------------------
CREATE TABLE snisid_infra_sec.infra_asset (
    asset_id           UUID PRIMARY KEY,
    asset_code         VARCHAR(20) NOT NULL UNIQUE,   -- ex. 'P-GEN1'
    asset_name         VARCHAR(200) NOT NULL,
    sector             VARCHAR(20) NOT NULL,          -- ENERGY/TELECOM/... (critical-infra-protection-ht)
    criticality        VARCHAR(10) NOT NULL CHECK (criticality IN ('CRITICAL','HIGH','MEDIUM','LOW')),
    impact_zone        VARCHAR(20),                  -- clé vers snisid_eco_social.zone_registry
    rto_hours          NUMERIC(6,1) NOT NULL DEFAULT 24 CHECK (rto_hours >= 0),
    owner_entity       VARCHAR(120),
    source_ref         VARCHAR(50),                  -- ex. 'CIPHT' (provenance de l'enregistrement)
    created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- ---------------------------------------------------------------------------
-- 2. Graphe de dépendance (arête : A « depends on » B, de type, poids 0..1)
-- ---------------------------------------------------------------------------
CREATE TABLE snisid_infra_sec.dependency_edge (
    asset_id       UUID NOT NULL REFERENCES snisid_infra_sec.infra_asset(asset_id) ON DELETE CASCADE,
    depends_on     UUID NOT NULL REFERENCES snisid_infra_sec.infra_asset(asset_id) ON DELETE CASCADE,
    dep_type       snisid_infra_sec.dep_type NOT NULL DEFAULT 'OTHER',
    weight         DECIMAL(4,3) NOT NULL DEFAULT 1.0 CHECK (weight BETWEEN 0 AND 1),
    documented_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (asset_id, depends_on, dep_type),
    CHECK (asset_id <> depends_on)
);

CREATE INDEX idx_infra_edges_depends_on ON snisid_infra_sec.dependency_edge (depends_on);

-- ---------------------------------------------------------------------------
-- 3. SIMULATE_FAILURE(Infrastructure_ID, Impact_Zone)
--    Cascade amont/aval en SQL : WITH RECURSIVE depuis l'actif défaillant,
--    propagation vers les actifs qui en DÉPENDENT (impact = produits de
--    poids le long du chemin), jusqu'à profondeur bornée (20).
-- ---------------------------------------------------------------------------
CREATE OR REPLACE FUNCTION snisid_infra_sec.simulate_failure(
    p_failed_asset  UUID,
    p_impact_zone   VARCHAR(20),
    p_max_depth     INT DEFAULT 20
) RETURNS TABLE (
    affected_asset   UUID,
    affected_code    VARCHAR(20),
    cascade_depth    INT,
    path_weight      DECIMAL(8,6),
    sector           VARCHAR(20),
    criticality      VARCHAR(10),
    rto_hours        NUMERIC(6,1),
    zone_match       BOOLEAN
) LANGUAGE SQL STABLE AS $$
    WITH RECURSIVE cascade AS (
        -- Ancrage : l'actif défaillant (profondeur 0, force 1)
        SELECT a.asset_id, 0::int AS depth, 1.0::numeric(8,6) AS path_w, 0::int AS hops
        FROM snisid_infra_sec.infra_asset a
        WHERE a.asset_id = p_failed_asset

        UNION ALL

        -- Récursion : vers les actifs qui DÉPENDENT du courant,
        -- force = produit des poids le long du chemin (borné à p_max_depth)
        SELECT e.asset_id, c.depth + 1, c.path_w * e.weight, c.hops + 1
        FROM cascade c
        JOIN snisid_infra_sec.dependency_edge e ON e.depends_on = c.asset_id
        WHERE c.hops < p_max_depth
    )
    SELECT c.asset_id,
           a.asset_code,
           c.depth,
           ROUND(c.path_w, 6),
           a.sector,
           a.criticality,
           a.rto_hours,
           (a.impact_zone = p_impact_zone OR p_impact_zone IS NULL)
    FROM cascade c
    JOIN snisid_infra_sec.infra_asset a ON a.asset_id = c.asset_id
    WHERE c.depth > 0;
$$;

-- ---------------------------------------------------------------------------
-- 4. Table de simulation pré-calculée (historisation — audit)
-- ---------------------------------------------------------------------------
CREATE TABLE snisid_infra_sec.failure_simulation (
    simulation_id    UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    failed_asset     UUID NOT NULL REFERENCES snisid_infra_sec.infra_asset(asset_id),
    impact_zone      VARCHAR(20),
    cascade_depth_max INT,
    assets_affected  INT NOT NULL,
    total_impact     DECIMAL(10,4),
    max_rto_hours    NUMERIC(6,1),
    severity_band    snisid_infra_sec.severity_band,
    payload          JSONB,                 -- détail machine (liste des affectés)
    computed_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_infra_sim_failed ON snisid_infra_sec.failure_simulation (failed_asset, computed_at DESC);
