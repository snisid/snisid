# gov-policy-svc — GOVERNANCE_POLICY (axe 5 stratégique)

Couche de **métadonnées de partage légal** de SNISID Data Base : qui peut
recevoir quel ensemble de données, sur quelle base juridique (statut, mandat,
MoU, traité), dans quelles limites, et **pourquoi** — avec journal
d'audit CJIS-style.

Positionnement concurrent : c'est l'équivalent du *Legal Data Sharing
Framework* des systèmes nationaux américains (CJIS / DHS) : la donnée
n'est jamais déplacée sans une base légale vérifiée et traçable.

## Architecture (double exécution auditable)

| Couche | Rôle |
|---|---|
| `database/migrations/021_governance_policy.up.sql` | Schéma `snisid_gov_policy` + fonction SQL de référence `query_by_policy` |
| `internal/domain/gov_policy.go` | **Miroir Go exact** de la fonction SQL (mêmes ordinaux, mêmes tris, mêmes raisons) |
| `internal/service/service.go` | Validation + journal d'accès (`data_access_log` en mémoire) |
| `cmd/main.go` | CLI : `-poc` (démo) ou arbitrage ad hoc `-data/-level/-requester` |

Le module est **stdlib-only** (zéro dépendance externe) : l'audit se fait
par re-lecture du code, comme tous les modules stratégiques SNISID.

## Glossaire opérationnel

### Niveaux d'accès (`access_level`)
Ordinaux 0→5 : `PUBLIC < INTERNAL < RESTRICTED < CONFIDENTIAL < SECRET < TOP_SECRET`.
L'arbitrage compare les ordinaux : `classe ≤ niveau requis → CLEARANCE`.

### MoU (`gov_mou`)
Accord de partage entre SNISID et un partenaire : `partner_key` (identifiant
d'agence), `allowed_level` (plafond partageable), `legal_basis` (cadre
juridique : STATUTE, MOU, TREATY, RESEARCH…), `valid_until` (date limite).
Seuls les MoU **ACTIVE** et **valables à `p_today`** comptent.

### Règles de politique (`gov_policy_rule`)
Exceptions ciblées par dataset : `DENY` (rejette, **absolu**) ou `ALLOW`
(documente la base légale). Priorité croissante : `0` = la plus forte ;
règle applicable = première par `(priority ASC, rule_key ASC)`.

### Cascade d'arbitrage `query_by_policy(Data_ID, Required_Level, Requester, Today)`
1. donnée introuvable → `found=false`, `reason=DATA_NOT_FOUND` ;
2. règle DENY applicable → `allowed=false`, `basis=RULE_DENY` ;
3. `classe ≤ niveau requis` → `allowed=true`, `basis=CLEARANCE` ;
4. MoU actif du demandeur dont le plafond couvre la classe
   (plafond maximal, ex æquo par `mou_key`) → `allowed=true`,
   `basis=MOU`, `reason=MOU_COVERED:<mou_key>` ;
5. sinon → `allowed=false`, `basis=CLASSIFICATION`,
   `reason=LEVEL_INSUFFICIENT`.

Chaque arbitrage produit une ligne de journal (`data_access_log` :
qui, quoi, niveau requis, décision, base, règle, motif).

## Interactions documentées avec les modules existants (≥ 2)

### 1. `partner-manager-svc` (source des identifiants et statuts)
Les `partner_key` des MoU sont les **`Partner.AgencyID`** du module
partenaires ; les statuts `partner_status` (`ACTIVE/SUSPENDED/REVOKED/
PENDING`) et les types (`GOVERNMENT/PRIVATE/INTERNATIONAL/NGO/FINANCIAL`)
sont **alignés sur `PartnerStatus`/`PartnerType`** de
`partner-manager-svc`. Un partenaire `SUSPENDED` ou `REVOKED` dans
partner-manager-svc n'a donc aucun MoU actif ici — la suspension est
répercutée sans double maintenance. Les `Permissions []string` du
partenaire définissent ce qu'il *peut demander* ; ce module décide ce qui
lui *est partagé*.

### 2. `governance-svc` (domaines distincts, cohabitation)
`governance-svc` gère les **licences logicielles** (SPDX, conformité OSI,
`PolicyRule{condition, action, priority}` du code). Ce module, lui,
gouverne les **données** : `gov_policy_rule` est un homologue *données*
de `PolicyRule` — même schéma conceptuel (condition/action/priorité),
domaine d'application différent. Cohabitation sans collision :
`governance-svc` classe le logiciel, `gov-policy-svc` classe la donnée.

### 3. Ponts vers les autres axes stratégiques
- **Axe 4 (`intel-network-svc`)** : les `intel_net_snapshot` JSONB sont des
  datasets à classer (`SNISID_INTEL_NET`, exemple `D2`) ; le partage des
  liens de criminalité exige un plafond SECRET/TOP_SECRET ou un MoU traité.
- **Axe 6 (Risk Score prédictif)** : les prédictions `min_confidence` de
  l'axe 6 alimentent les *niveaux requis* des demandes — plus la
  confiance d'une prédiction est faible, plus le niveau d'accès requis
  monte ; `QUERY_BY_POLICY` arbitre alors le partage.

## Lancer le POC

```bash
cd services/gov-policy-svc
go test ./...      # 8 tests TestPOC_* (valeurs recalculées à la main)
go run ./cmd -poc  # démo JSON indentée des 5 scénarios + journal
```
