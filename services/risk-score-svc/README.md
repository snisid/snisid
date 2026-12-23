# risk-score-svc — SNISID Risk Score Proactif (Axe 6 : ANALYSE PRÉDICTIVE)

Module d'intégration de la **Plateforme d'Intelligence Stratégique Prédictive
et Interopérable**. Il produit le **score de risque prédictif d'une zone sur
72 heures** (niveaux `Faible / Moyen / Élevé / Critique` = `LOW / MEDIUM /
HIGH / CRITICAL`), en agrégeant les signaux de risque émis par les modules
sources, et en déterminant le **niveau d'accès requis** pour les jeux de
données de cette zone — le pont direct vers **GOVERNANCE_POLICY (axe 5)**.

## Positionnement stratégique (CJIS-style)

Comme les modules des axes 1 à 5, ce module est **autonome, stdlib-only
(zéro dépendance externe)** et **miroir exact de sa fonction SQL**. Le calcul
SQL (`snisid_risk.predict_zone_risk`, migration 022) et le calcul Go
(`domain.PredictZoneRisk`) produisent le même résultat sur le même flux
d'événements : **double exécution auditable et recomputable**, le cœur du
principe d'interopérabilité stratégique.

## Schéma SQL (preuve a) — migration `022_risk_score_proactive`

| Objet | Rôle |
| --- | --- |
| `snisid_risk.risk_factor_weight` | Pondération calibrée par facteur (0.00 à 1.00) — EPIDEMIC 0.30, CYBER 0.30, INFRASTRUCTURE 0.15, SOCIOECONOMIC 0.10, TERROR 0.15. |
| `snisid_risk.risk_event` | Flux d'événements de risque (un par signal, produit par un module source). `zone_id`, `factor_type`, `occurred_at`, `severity` ∈ [0,1], `source_module`. |
| `snisid_risk.risk_zone_score` | Instantanés de score (traçabilité CJIS-style, PK `(zone_id, scored_at)`), avec `factors_breakdown` JSONB. |
| `snisid_risk.predict_zone_risk(zone, horizon, now)` | Fonction déterministe : **une ligne toujours retournée** (score 0 / `LOW` sans événement), `total_score`, `level`, `event_count`, `factors_breakdown`. |

### Formule du score (déterministe et auditable)

- **demi-vie** = `max(horizon / 6, 1 h)` → 12 h sur une fenêtre de 72 h ;
- **décroissance** `decay(t) = 0.5 ^ (âge_heures / demi-vie)` ;
- **score** = `min(100, 100 · Σ(sev·w·decay) / Σ(w·decay))` (moyenne pondérée) ;
- **niveau** : `score < 40 → LOW`, `< 70 → MEDIUM`, `< 90 → HIGH`, sinon `CRITICAL`.

La moyenne est pondérée par les poids *décroissants*, ce qui élimine
automatiquement l'effet des événements anciens : plus un signal est récent,
plus il pèse. Les seuils des niveaux sont appliqués au score **arrondi à
deux décimales** (cohérent avec le `CASE` de la fonction SQL sur
`total_score`).

## Code Go (preuve b)

`internal/domain/risk_score.go` — `PredictZoneRisk(req, events, weights)` :
miroir exact (mêmes formules, même fenêtre ouverte `occurred_at > now − horizon`,
même borne `min(100, …)`). Les événements d'un facteur **sans pondération définie**
ou **hors fenêtre** sont ignorés — identique au `JOIN` interne + `WHERE` de la
fonction SQL ; un nouveau facteur n'exige donc aucun changement de code, seulement
une ligne dans `risk_factor_weight`.

`internal/service/risk_score_svc.go` — `Service.Predict` (validation + horloge
injectée), `RequiredAccessLevel` (le pont axe 6 → 5), et `Snapshot` (journal
d'instantanés séquencé par zone et horodaté décroissant, miroir de
`risk_zone_score`).

## POC (preuve c)

`go test ./services/risk-score-svc/...` exécute 8 tests `TestPOC_*` :

1. `TestPOC_WeightedScore` — le score Z-01 est la moyenne pondérée des 3 facteurs avec décroissance (l'événement hors fenêtre est exclu, `EventCount = 3`).
2. `TestPOC_Levels` — les 4 niveaux sont atteints sur des zones distinctes (Z-01 HIGH, Z-02 MEDIUM/60, Z-03 LOW/0, Z-04 CRITICAL).
3. `TestPOC_HighThreshold` — le seuil HIGH (≥ 70, < 90) est testé de part et d'autre (0.75 → HIGH, 0.95 → CRITICAL).
4. `TestPOC_WindowExclusion` — l'événement de 72 h 30 est exclu à 72 h mais inclus à 96 h.
5. `TestPOC_Decay` — le score décroît avec l'âge à sévérité et facteur constants.
6. `TestPOC_Breakdown` — le détail par facteur est cohérent, et vide sans événement.
7. `TestPOC_RequiredLevel` — le pont `RequiredAccessLevel` mappe LOW/MEDIUM/HIGH/CRITICAL sur INTERNAL/RESTRICTED/CONFIDENTIAL.
8. `TestPOC_Snapshot` — le journal est séquencé par zone, horodaté décroissant, et porte le niveau requis.

La démo `cmd` (`go run ./cmd -poc`) imprime les 4 niveaux + le journal en JSON indenté.

## Glossaire & interactions avec les modules (preuve d)

### Pont avec **epidemic-tracker-svc (axe 3)** — producteur de signaux
Les signaux épidémiques (taux d'incidence, pics de propagation) alimentent
`risk_event` avec `factor_type = 'EPIDEMIC'`, `source_module = 'epidemic-tracker-svc'`.
Un pic de propagation recent produit un événement de forte sévérité qui, grâce à
la décroissance par demi-vie, pèse lourd sur le score des 72 h à venir.

### Pont avec **intel-network-svc (axe 4)** — production multi-domaine
Le module de réseau d'intelligence (cyber, terrorisme, infrastructure) alimente
`risk_event` avec `factor_type ∈ {CYBER, TERROR, INFRASTRUCTURE}`. C'est la
principale source de signaux `CRITICAL` : un signal de menace plein et récent
pousse le score de la zone au-dessus du seuil 90.

### Pont avec **infra-security-svc (axe 2)** et **eco-social-index (axe 1)**
Les indicateurs de sécurité d'infrastructure (exposition aux pannes,
vulnérabilités) et les indices socio-économiques (précarité, pression
socio-démographique) alimentent `INFRASTRUCTURE` et `SOCIOECONOMIC`. Leur
pondération plus faible (0.15 / 0.10) reflète leur rôle de **facteur de fond**
contre l'effet de pic des menaces actives.

### Pont avec **gov-policy-svc (axe 5)** — consommation (le plus stratégique)
Le niveau de risque détermine le **niveau d'accès requis** pour les jeux de
données de la zone (fonction `RequiredAccessLevel`) :

| Niveau de risque | Niveau d'accès requis (axe 5) |
| --- | --- |
| `LOW` (Faible) | `INTERNAL` |
| `MEDIUM` (Moyen) | `RESTRICTED` |
| `HIGH` (Élevé) | `CONFIDENTIAL` |
| `CRITICAL` (Critique) | `CONFIDENTIAL` |

Ce niveau s'insère directement dans `snisid_gov_policy.query_by_policy(Data_ID,
Required_Access_Level)` : une zone passée `HIGH`/`CRITICAL` resserre
automatiquement l'accès à ses données sensibles, sans intervention manuelle.
C'est la boucle **prédiction → politique d'accès** qui fait du système une
plateforme *prédictive* et *interopérable*, et non seulement réactive.

### Pont avec **partner-manager-svc** (via l'axe 5)
Comme le niveau d'accès requis est un `access_level` du schéma axe 5, tout
partenaire (`partner-manager-svc`) dont le MoU couvre ce niveau peut toujours
accéder ; les partenaires sous le plafond sont écartés par `query_by_policy`.
L'axe 6 devient ainsi le **moteur de classification dynamique** des données de
zone, piloté par le risque prédictif et non plus par une statique administrative.
