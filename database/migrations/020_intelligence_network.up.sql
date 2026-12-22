-- Migration 020 : INTELLIGENCE_NETWORK (axe 4) — Réseau relationnel orienté graphe
-- SNISID Strategic Data Base — Plateforme d'Intelligence Stratégique Prédictive et Interopérable
-- Positionnement : analyse de liens de criminalité et traçage graphe (calibre CJIS / DHS)
--
-- Modèle :
--   * intel_node             : nœuds entités (PERSON / ORGANIZATION / LOCATION / ZONE / ACCOUNT)
--   * intel_edge             : relations pondérées (confiance 0-1, fréquence, indice de
--                              criminalité 0-1, provenance module d'évidence)
--   * shortest_criminal_path : plus court chemin borné (BFS SQL, graphe NON orienté),
--                              avec goulot d'étranglement min_confidence = LEAST(confiance)
--   * intel_net_snapshot     : audit JSONB des calculs de chemin (historisation)
--
-- Principes d'audit :
--   * Détermination totale : déduplication par paire (max de confiance par voisin) + parcours
--     lexicographique ; un auditeur relisant la fonction SQL et le miroir Go obtient le
--     même chemin (principe CJIS-style de double exécution auditable).
--   * Goulot d'étranglement : la fiabilité d'un chemin est la confiance MINIMALE le long du
--     chemin (principe de la chaîne la plus faible), jamais une moyenne.

CREATE SCHEMA IF NOT EXISTS snisid_intel_net;

-- Catégories d'entités du graphe
CREATE TYPE snisid_intel_net.entity_type AS ENUM (
    'PERSON',
    'ORGANIZATION',
    'LOCATION',
    'ZONE',
    'ACCOUNT'
);

-- Types de relations (alignés sur les taxonomies existantes :
-- snisid_social_medias.connection_type et RelationshipType du service counterintel-ht)
CREATE TYPE snisid_intel_net.relation_type AS ENUM (
    'ASSOCIATION',
    'FINANCIAL',
    'TRANSACTION',
    'COMMUNICATION',
    'KIN',
    'EMPLOYMENT',
    'MEMBERSHIP'
);

-- Nœuds du réseau : entités observées
CREATE TABLE snisid_intel_net.intel_node (
    node_id      UUID NOT NULL DEFAULT uuid_generate_v4() PRIMARY KEY,
    entity_type  snisid_intel_net.entity_type NOT NULL,
    label        TEXT NOT NULL,
    is_criminal  BOOLEAN NOT NULL DEFAULT FALSE,
    attributes   JSONB NOT NULL DEFAULT '{}'::JSONB,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_intel_node_label UNIQUE (label)
);

CREATE INDEX idx_intel_node_type ON snisid_intel_net.intel_node (entity_type);
CREATE INDEX idx_intel_node_criminal ON snisid_intel_net.intel_node (is_criminal) WHERE is_criminal;

-- Arêtes pondérées : relations entre entités avec métadonnées d'évidence
CREATE TABLE snisid_intel_net.intel_edge (
    edge_id           UUID NOT NULL DEFAULT uuid_generate_v4() PRIMARY KEY,
    source_node_id    UUID NOT NULL REFERENCES snisid_intel_net.intel_node (node_id) ON DELETE CASCADE,
    target_node_id    UUID NOT NULL REFERENCES snisid_intel_net.intel_node (node_id) ON DELETE CASCADE,
    relation_type     snisid_intel_net.relation_type NOT NULL,
    confidence        DECIMAL(4,3) NOT NULL DEFAULT 1.0 CHECK (confidence BETWEEN 0 AND 1),
    frequency         INTEGER NOT NULL DEFAULT 1 CHECK (frequency >= 0),
    criminality_score DECIMAL(4,3) NOT NULL DEFAULT 0.0 CHECK (criminality_score BETWEEN 0 AND 1),
    evidence_module   VARCHAR(120) NOT NULL DEFAULT 'unknown', -- provenance : module ayant produit l'évidence
    evidence_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT chk_intel_edge_no_self CHECK (source_node_id <> target_node_id)
);

CREATE INDEX idx_intel_edge_source ON snisid_intel_net.intel_edge (source_node_id);
CREATE INDEX idx_intel_edge_target ON snisid_intel_net.intel_edge (target_node_id);
CREATE INDEX idx_intel_edge_criminal ON snisid_intel_net.intel_edge (criminality_score DESC);
CREATE INDEX idx_intel_edge_module ON snisid_intel_net.intel_edge (evidence_module);

-- Plus court chemin de liens de criminalité — BFS borné, graphe non orienté.
--   * p_criminal_only = TRUE : seules les arêtes criminality_score >= 0.5 sont traversées.
--   * Déterminisme : déduplication par paire (MAX(confiance)) + sélection du chemin
--     lexicographiquement minimal parmi les chemins les plus courts.
--   * min_confidence = LEAST(confiance) le long du chemin retenu (goulot d'étranglement).
--   * p_max_depth : nombre MAXIMAL de nœuds parcourus (hops max = p_max_depth - 1).
CREATE OR REPLACE FUNCTION snisid_intel_net.shortest_criminal_path(
    p_from UUID,
    p_to UUID,
    p_max_depth INT DEFAULT 8,
    p_criminal_only BOOLEAN DEFAULT TRUE
) RETURNS TABLE(
    found BOOLEAN,
    hops INT,
    path TEXT[],
    min_confidence NUMERIC
) LANGUAGE SQL STABLE STRICT AS
$$
    WITH RECURSIVE
    undirected AS (
        SELECT source_node_id AS src, target_node_id AS dst, confidence, criminality_score
        FROM snisid_intel_net.intel_edge
        UNION ALL
        SELECT target_node_id, source_node_id, confidence, criminality_score
        FROM snisid_intel_net.intel_edge
    ),
    dedup AS (
        SELECT src, dst, MAX(confidence) AS confidence
        FROM undirected
        WHERE (NOT p_criminal_only) OR criminality_score >= 0.5
        GROUP BY src, dst
    ),
    traverse(hop, cur, path, min_conf) AS (
        SELECT 1, p_from::TEXT, ARRAY[p_from::TEXT], NULL::NUMERIC
        UNION ALL
        SELECT t.hop + 1,
               d.dst::TEXT,
               t.path || d.dst::TEXT,
               LEAST(COALESCE(t.min_conf, 1.0::NUMERIC), d.confidence)
        FROM traverse t
        JOIN dedup d ON d.src::TEXT = t.cur
        WHERE t.hop < p_max_depth
          AND NOT (d.dst::TEXT = ANY (t.path))  -- anti-boucle : n'importe pas un nœud déjà visité
    ),
    reached AS (
        SELECT * FROM traverse WHERE cur = p_to::TEXT
    )
    SELECT
        (SELECT COUNT(*) FROM reached) > 0 AS found,
        COALESCE((SELECT MIN(hop) - 1 FROM reached), 0) AS hops,
        (SELECT MIN(path) FROM reached WHERE hop = (SELECT MIN(hop) FROM reached)) AS path,
        (SELECT min_conf FROM reached WHERE hop = (SELECT MIN(hop) FROM reached) ORDER BY path LIMIT 1) AS min_confidence
$$;

-- Audit JSONB : chaque calcul de chemin est historisé (chaînage avec snisid_audit)
CREATE TABLE snisid_intel_net.intel_net_snapshot (
    snapshot_id    UUID NOT NULL DEFAULT uuid_generate_v4() PRIMARY KEY,
    computed_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    payload        JSONB NOT NULL, -- {found, hops, path, min_confidence, criminal_only, max_depth}
    computed_by    VARCHAR(120) NOT NULL DEFAULT 'intel-network-svc',
    CONSTRAINT chk_snapshot_payload CHECK (payload ? 'found')
);

CREATE INDEX idx_intel_net_snapshot_at ON snisid_intel_net.intel_net_snapshot (computed_at DESC);

COMMENT ON SCHEMA snisid_intel_net IS
    'Axe 4 — INTELLIGENCE_NETWORK : réseau relationnel orienté graphe avec métadonnées de confiance/fréquence et plus court chemin de liens de criminalité (BFS borné, déterministe, audité).';
COMMENT ON TABLE snisid_intel_net.intel_edge IS
    'Arêtes pondérées ; confidence ∈ [0,1], criminality_score ∈ [0,1] (seuil 0.5 = lien criminalisé). evidence_module trace la provenance (counterintel-ht, snisid_social_medias, snisid_eco_social...).';
COMMENT ON FUNCTION snisid_intel_net.shortest_criminal_path(UUID, UUID, INT, BOOLEAN) IS
    'Plus court chemin de liens de criminalité entre deux nœuds, borné à p_max_depth nœuds, filtré sur criminality_score >= 0.5 si p_criminal_only. min_confidence = goulot d''étranglement (LEAST des confiances).';
