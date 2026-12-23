# ECO-SOCIAL_INDEX — Module d'axe 1 (plateforme SNISID Data Base)

> Intégration stratégique : « Plateforme d'Intelligence Stratégique Prédictive et Interopérable ».
> Lier les données de **sécurité** (criminalité, surveillance) aux **indicateurs socio-économiques**
> par géolocalisation (quartier / commune) — *Indice Gini de la sécurité* et
> *taux de pauvreté pondéré par l'activité criminalistique*.

## 1. Composition de l'axe 1 (livrables)

| Livrable (preuve) | Emplacement |
|---|---|
| **a — Schéma DB (SQL)** | `database/migrations/017_eco_social_index.up.sql` (+ `.down.sql`) |
| **b — Code logique critique (Go)** | `services/eco-social-svc/internal/domain/eco_social.go` (calculs) + `internal/service/eco_social.go` (orchestration) |
| **c — POC** | `services/eco-social-svc/internal/service/poc_test.go` (`go test ./...`) + `cmd/main.go -poc` |
| **d — Glossaire d'intégration** | § 2 et § 3 ci-dessous |

## 2. Schéma — `snisid_eco_social`

```
snisid_eco_social
├── zone_registry          grain analytique : quartier/commune (département, coords, population)
├── zone_indicators        indicateurs bruts (pauvreté, Gini revenu, emploi, revenu médian HTG)
│                          + entrées criminalité (cases_365d, sévérité moyenne, Gini sécurité)
│                          + colonnes pré-calculées : crime_norm, ipc_poverty_weighted,
│                            socio_sec_index [0,100], risk_band (FAIBLE/MOYEN/ELEVE/CRITIQUE)
├── zone_crime_rollup      Vue : aggregation 365 j de snisid_criminal.cases par zone,
│                          via case_persons → citizens (niu) → géolocalisation
└── fonctions SQL          crime_norm(), ipc_poverty_weighted(), socio_sec_index(),
                           risk_band_of(), finalize_zone_indicators()
```

**Formules (miroir SQL ⇄ Go — double exécution auditable)**

- `crime_norm = min(1, (cas/100k ÷ 100) × (sévérité/5))` — pression criminalistique normalisée
- `IPC = P × (0,5 + 0,5 × C)` — **Indice de Pauvreté Criminalistique** : le taux de pauvreté
  est *pondéré par l'activité criminalistique* (P seul plafonne à 0,5 ; criminalité élevée le fait monter)
- `socio_sec_index = 100 × (0,45·P + 0,35·C + 0,20·G_sécurité)` borné [0,100]
- **Indice Gini de la sécurité** : Gini de la répartition pondérée des dossiers par quartier
  (forte valeur = criminalité concentrée dans peu de quartiers)
- Bandes : `<20 FAIBLE · <45 MOYEN · <70 ELEVE · ≥70 CRITIQUE`

## 3. Glossaire d'intégration — interaction avec les modules existants

| Module existant | Schéma / nœud | Interaction avec ECO-SOCIAL_INDEX |
|---|---|---|
| **Identité nationale** | `snisid_identity.citizens` (001) | **Jointure géographique** : `citizens.departement_residence` + `commune_residence` (et `niu CHAR(10)`) relient chaque cas criminel (via `case_persons.niu`) à une `zone_registry`. La table `citizens` partitionnée LIST par département sert de dictionnaire géo officiel (10 départements haïtiens, même ENUM `department_code`). |
| **Criminalistique** | `snisid_criminal.cases / case_persons / evidence` (005) | **Source de pression** : la vue `zone_crime_rollup` compte les dossiers 365 j (avec `severity` 1–5) liés aux résidents de chaque zone — alimente `crime_cases_365d`, `avg_case_severity` et donc `crime_norm`. |
| **Chaîne d'audit** | `snisid_audit` (002) | **Traçabilité** : chaque écriture dans `zone_indicators` (source, période) est immuable et horodatée (`computed_at`, `source`) — conforme au pattern de preuve de la chaîne d'audit SNISID ; le recalcul `finalize_zone_indicators()` est reproductible. |
| **ML / Risk Score** | `snisid_ml.model_registry` + `feature_cache_audit` (006) — consommé par l'axe 6 | **Consommation en aval** : `socio_sec_index`, `ipc_poverty_weighted` et `security_gini` sont des features prêtes à l'emploi (même discipline que `feature_cache_audit` : clé `niu`/zone + valeur + horodatage) pour le *SNISID Risk Score Proactif 72 h* (axe 6). Les bandes FAIBLE/MOYEN/ELEVE/CRITIQUE reprennent l'ENUM de risque de l'identité. |

> **≥ 2 modules existants exigés par le mandat : 4 documentés** (identité, criminalistique, audit, ML).

## 4. Preuve POC (c) — exécution

```powershell
cd "G:\snisid os\SNISID DATA BASE\SNISID system\services\eco-social-svc"
go test -v ./...      # POC Port-au-Prince + zone stable + bornes + Gini
go run ./cmd -poc     # scénario sans base de données, sortie JSON
```

**Scénario POC (mandat : « taux de pauvreté 0,6 × zone de forte criminalité Port-au-Prince »)**
— département OUEST, 85 000 hab., pauvreté 0,60, 42 dossiers / 365 j (sévérité 4,2),
répartition quartier [14, 9, 7, 6, 4, 2] :

```
crime_norm ≈ 0,4151 · Gini sécurité ≈ 0,3016 (76/252) · IPC ≈ 0,4245
→ socio_sec_index ≈ 47,56 → bande ELEVE
```

Contraste : zone Capthère (CENTRE), pauvreté 0,15, 6 dossiers sévérité 2,1 → indice ≈ 12,82 → FAIBLE.
Bornes : signal maximal → 100 / CRITIQUE ; aucun signal → 0 / FAIBLE.

## 5. Intégration au workspace Go

Module autonome `github.com/snisid/eco-social-svc` (zéro dépendance externe : stdlib uniquement,
audit par re-lecture possible), ajouté à `go.work` (voisin de `audit-svc`).
Les formules Go sont un **miroir exact** des fonctions SQL : l'audit peut rejouer les deux et
comparer les résultats (principe de double exécution, comme la CJIS HMAC).
