-- ============================================================================
-- SNISID DATA BASE - Migration 021 (axe 5 strategic)
-- GOVERNANCE_POLICY : couche de metadonnees de partage legal
-- ---------------------------------------------------------------------------
-- Positionnement : metadonnees de partages juridiques sur les ensembles de
-- donnees SNISID - cadre legal, accords MoU, niveaux d'acces et regles
-- d'exception. Le role de reference est la fonction
--   query_by_policy(Data_ID, Required_Access_Level, Requester, Today)
-- qui arbitre le partage selon : (1) l'exception la plus prioritaire
-- (DENY/ALLOW), (2) la clearance, (3) l'accord MoU actif.
--
-- Miroir : services/gov-policy-svc (Go, stdlib only, calcul identique).
-- ============================================================================

CREATE SCHEMA IF NOT EXISTS snisid_gov_policy;

-- ----------------------------------------------------------------------------
-- Niveaux d'acces (ordre croissant de sensibilité)
-- ----------------------------------------------------------------------------
CREATE TYPE snisid_gov_policy.access_level AS ENUM (
  'PUBLIC',
  'INTERNAL',
  'RESTRICTED',
  'CONFIDENTIAL',
  'SECRET',
  'TOP_SECRET'
);

-- Cadres juridiques admissibles (provenance d'un partage)
CREATE TYPE snisid_gov_policy.legal_basis AS ENUM (
  'STATUTE',      -- texte de loi
  'COURT_ORDER',  -- mandat judiciaire
  'CONSENT',      -- consentement de la personne
  'INTERPOL',     -- canal international policier
  'EVIDENCE',     -- preuve / chaîne de preuve
  'RESEARCH',     -- accord de recherche
  'COUNTERINTEL', -- contre-intelligence (chiffre)
  'MOU',          -- accord inter-organisme
  'TREATY',       -- traité international
  'DECLASSIFIED'  -- déclassification
);

-- Type de partenaire (aligne partner-manager-svc : PartnerType)
CREATE TYPE snisid_gov_policy.partner_type AS ENUM (
  'GOVERNMENT',
  'PRIVATE',
  'INTERNATIONAL',
  'NGO',
  'FINANCIAL'
);

-- Statut d'un partenaire (aligne partner-manager-svc : PartnerStatus)
CREATE TYPE snisid_gov_policy.partner_status AS ENUM (
  'ACTIVE',
  'SUSPENDED',
  'REVOKED',
  'PENDING'
);

-- ----------------------------------------------------------------------------
-- Catalogue de donnees : qu'est-ce qui est partageable et a quelle classe
-- ----------------------------------------------------------------------------
CREATE TABLE snisid_gov_policy.gov_data (
  data_id        TEXT PRIMARY KEY,                      -- identifiant de l'ensemble (ex. D1)
  dataset        TEXT NOT NULL,                         -- nom du dataset (ex. SNISID_SOCIAL)
  classification snisid_gov_policy.access_level NOT NULL DEFAULT 'INTERNAL',
  owner_module   TEXT NOT NULL,                         -- module SNISID propriétaire
  record_count   INTEGER NOT NULL DEFAULT 0 CHECK (record_count >= 0),
  registered_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT chk_gov_data_records_nonneg CHECK (record_count >= 0)
);

CREATE INDEX idx_gov_data_classification ON snisid_gov_policy.gov_data (classification);
CREATE INDEX idx_gov_data_owner ON snisid_gov_policy.gov_data (owner_module);

COMMENT ON TABLE snisid_gov_policy.gov_data IS
  'Catalogue des ensembles de donnees SNISID avec leur classe d''acces et leur module proprietaire (axe 5 GOVERNANCE_POLICY).';

-- ----------------------------------------------------------------------------
-- Accords de partage (MoU) : quel partenaire, jusqu'a quel niveau, sur quoi
-- ----------------------------------------------------------------------------
CREATE TABLE snisid_gov_policy.gov_mou (
  mou_key        TEXT PRIMARY KEY,
  partner_key    TEXT NOT NULL,                 -- AgencyID de partner-manager-svc
  partner_agency TEXT NOT NULL,                  -- nom lisible de l'agence
  partner_type   snisid_gov_policy.partner_type NOT NULL DEFAULT 'GOVERNMENT',
  partner_status snisid_gov_policy.partner_status NOT NULL DEFAULT 'ACTIVE',
  allowed_level  snisid_gov_policy.access_level NOT NULL,  -- plafond partageable
  legal_basis    snisid_gov_policy.legal_basis NOT NULL,
  purpose        TEXT,
  valid_until    DATE NOT NULL,
  created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT chk_gov_mou_valid_until_future CHECK (valid_until >= DATE '2000-01-01')
);

CREATE INDEX idx_gov_mou_partner ON snisid_gov_policy.gov_mou (partner_key, partner_status);
CREATE INDEX idx_gov_mou_allowed_level ON snisid_gov_policy.gov_mou (allowed_level);

COMMENT ON TABLE snisid_gov_policy.gov_mou IS
  'Accords de partage (MoU / traites) entre SNISID et ses partenaires : plafond de niveau partageable et cadre juridique (axe 5 GOVERNANCE_POLICY).';

-- ----------------------------------------------------------------------------
-- Regles de politique : exceptions ciblées (DENY l'emporte sur ALLOW)
-- ----------------------------------------------------------------------------
CREATE TABLE snisid_gov_policy.gov_policy_rule (
  rule_key   TEXT PRIMARY KEY,
  dataset    TEXT NOT NULL,           -- dataset OU data_id vise par la regle
  condition  TEXT NOT NULL,           -- description de la condition (audit)
  action     TEXT NOT NULL CHECK (action IN ('ALLOW', 'DENY')),
  priority   INTEGER NOT NULL DEFAULT 100 CHECK (priority >= 0),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_gov_policy_rule_dataset ON snisid_gov_policy.gov_policy_rule (dataset);
CREATE INDEX idx_gov_policy_rule_priority ON snisid_gov_policy.gov_policy_rule (priority, rule_key);

COMMENT ON TABLE snisid_gov_policy.gov_policy_rule IS
  'Regles de politique de partage : DENY/ALLOW par dataset, priorité croissante (1 = la plus forte) (axe 5 GOVERNANCE_POLICY).';

-- ----------------------------------------------------------------------------
-- Journal d'acces : chaque arbitrage est trace (CJIS-style)
-- ----------------------------------------------------------------------------
CREATE TABLE snisid_gov_policy.data_access_log (
  id            BIGSERIAL PRIMARY KEY,
  requester     TEXT NOT NULL,
  data_id       TEXT NOT NULL,
  required_level snisid_gov_policy.access_level NOT NULL,
  allowed       BOOLEAN NOT NULL,
  basis         TEXT,                    -- CLEARANCE | MOU | RULE_DENY | CLASSIFICATION | DATA_NOT_FOUND
  rule_applied  TEXT,
  reason        TEXT,
  requested_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_data_access_log_requester ON snisid_gov_policy.data_access_log (requester, requested_at DESC);
CREATE INDEX idx_data_access_log_data ON snisid_gov_policy.data_access_log (data_id);

COMMENT ON TABLE snisid_gov_policy.data_access_log IS
  'Journal d''audit des arbitrages de partage (qui, quoi, niveau requis, decision, base juridique) (axe 5 GOVERNANCE_POLICY).';

-- ----------------------------------------------------------------------------
-- Fonction de reference : QUERY_BY_POLICY
-- ----------------------------------------------------------------------------
-- Arbitre le partage d'un ensemble de donnees pour un demandeur :
--   1. regle DENY applicable  -> REJET (l'exception negative est absolue) ;
--   2. classe <= niveau requis -> ACCUEIL par clearance ;
--   3. sinon, MoU actif (partenaire, statut ACTIVE, valide au p_today)
--      dont le plafond couvre la classe -> ACCUEIL par accord ;
--   4. sinon                    -> REJET (niveau insuffisant).
-- Determinisme : regle applicable = premiere par (priority, rule_key) ;
-- MoU retenu = plafond maximal, exaequo par mou_key.
-- Les LEFT JOIN LATERAL (et non CROSS) garantissent TOUJOURS une ligne de
-- sortie : donnee absente -> found=FALSE / DATA_NOT_FOUND ; ni regle ni MoU
-- applicable -> niveau insuffisant explicite. Le miroir Go renvoie le meme
-- resultat dans tous les cas (double execution auditable).
CREATE FUNCTION snisid_gov_policy.query_by_policy(
  p_data_id        TEXT,
  p_required_level snisid_gov_policy.access_level,
  p_requester      TEXT,
  p_today          DATE DEFAULT CURRENT_DATE
)
RETURNS TABLE (
  found             BOOLEAN,
  data_id           TEXT,
  classification    snisid_gov_policy.access_level,
  allowed           BOOLEAN,
  effective_basis   TEXT,
  rule_applied      TEXT,
  reason            TEXT
)
LANGUAGE SQL
STABLE
AS $function$
  WITH base AS (
    SELECT p_data_id AS requested
  ),
  meta AS (
    SELECT
      d.data_id,
      d.dataset,
      d.classification,
      CASE d.classification
        WHEN 'PUBLIC' THEN 0 WHEN 'INTERNAL' THEN 1 WHEN 'RESTRICTED' THEN 2
        WHEN 'CONFIDENTIAL' THEN 3 WHEN 'SECRET' THEN 4 WHEN 'TOP_SECRET' THEN 5
        ELSE -1 END AS c_lvl,
      CASE p_required_level
        WHEN 'PUBLIC' THEN 0 WHEN 'INTERNAL' THEN 1 WHEN 'RESTRICTED' THEN 2
        WHEN 'CONFIDENTIAL' THEN 3 WHEN 'SECRET' THEN 4 WHEN 'TOP_SECRET' THEN 5
        ELSE -1 END AS req_lvl
    FROM snisid_gov_policy.gov_data d
    WHERE d.data_id = p_data_id
  )
  SELECT
    m.data_id IS NOT NULL AS found,
    COALESCE(m.data_id, p_data_id) AS data_id,
    m.classification,
    CASE
      WHEN m.data_id IS NULL THEN FALSE
      WHEN tr.action = 'DENY' THEN FALSE
      WHEN m.c_lvl <= m.req_lvl THEN TRUE
      WHEN bm.mou_lvl IS NOT NULL AND bm.mou_lvl >= m.c_lvl THEN TRUE
      ELSE FALSE
    END AS allowed,
    CASE
      WHEN m.data_id IS NULL THEN NULL
      WHEN tr.action = 'DENY' THEN 'RULE_DENY'
      WHEN m.c_lvl <= m.req_lvl THEN 'CLEARANCE'
      WHEN bm.mou_lvl IS NOT NULL AND bm.mou_lvl >= m.c_lvl THEN 'MOU'
      ELSE 'CLASSIFICATION'
    END AS effective_basis,
    CASE
      WHEN m.data_id IS NULL THEN NULL
      WHEN tr.rule_key IS NOT NULL THEN tr.rule_key
      ELSE NULL
    END AS rule_applied,
    CASE
      WHEN m.data_id IS NULL THEN 'DATA_NOT_FOUND'
      WHEN tr.action = 'DENY' THEN 'RULE_DENIED:' || tr.rule_key
      WHEN m.c_lvl <= m.req_lvl THEN 'CLASSIFICATION_OK'
      WHEN bm.mou_lvl IS NOT NULL AND bm.mou_lvl >= m.c_lvl THEN 'MOU_COVERED:' || bm.mou_key
      ELSE 'LEVEL_INSUFFICIENT'
    END AS reason
  FROM base
  LEFT JOIN meta m ON TRUE
  LEFT JOIN LATERAL (
    SELECT r.rule_key, r.action
    FROM snisid_gov_policy.gov_policy_rule r
    WHERE (m.data_id IS NOT NULL)
      AND (r.dataset = m.data_id OR r.dataset = m.dataset)
    ORDER BY r.priority ASC, r.rule_key ASC
    LIMIT 1
  ) tr ON TRUE
  LEFT JOIN LATERAL (
    SELECT mo.mou_key,
      CASE mo.allowed_level
        WHEN 'TOP_SECRET' THEN 5 WHEN 'SECRET' THEN 4 WHEN 'CONFIDENTIAL' THEN 3
        WHEN 'RESTRICTED' THEN 2 WHEN 'INTERNAL' THEN 1 WHEN 'PUBLIC' THEN 0
        ELSE -1 END AS mou_lvl
    FROM snisid_gov_policy.gov_mou mo
    WHERE mo.partner_key = p_requester
      AND mo.partner_status = 'ACTIVE'
      AND mo.valid_until >= p_today
    ORDER BY
      CASE mo.allowed_level
        WHEN 'TOP_SECRET' THEN 5 WHEN 'SECRET' THEN 4 WHEN 'CONFIDENTIAL' THEN 3
        WHEN 'RESTRICTED' THEN 2 WHEN 'INTERNAL' THEN 1 WHEN 'PUBLIC' THEN 0
        ELSE -1 END DESC,
      mo.mou_key ASC
    LIMIT 1
  ) bm ON TRUE;
$function$;

COMMENT ON FUNCTION snisid_gov_policy.query_by_policy(TEXT, snisid_gov_policy.access_level, TEXT, DATE) IS
  'Arbitrage de partage legal (axe 5) : DENY > clearance > MoU actif ; retourne la decision, la base juridique et la regle appliquee.';
