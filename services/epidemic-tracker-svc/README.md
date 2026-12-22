# EPIDEMIC_TRACKER (axe 3 — Plateforme d'Intelligence Stratégique SNISID)

Sous-module **POPULATION_SECURITY** : traçage temps réel des maladies croisé
avec les facteurs de risque environnementaux (pollution, vecteurs,
saisonnalité) et exposition de l'API **« Indice de Risque Sanitaire du
Quartier X »** (HRI, 0-100, bandes FAIBLE / MOYEN / ÉLÉVÉ / CRITIQUE).

## 1. Quatre preuves du livrable

| Preuve | Emplacement | Nature |
|---|---|---|
| **(a) Schéma SQL** | `database/migrations/019_epidemic_tracker.up.sql` | Schéma `snisid_epi_tracker` : catalogue maladies, profils environnementaux par saison, flux d'observations, fonction `health_risk_index(zone, season)`, table de snapshots JSONB |
| **(b) Code Go — fonction principale** | `services/epidemic-tracker-svc/internal/domain/epidemic_tracker.go` (`HRI()`) + `internal/service/hri.go` (`ComputeHRI()`, `SnapshotPayload()`) | Miroir exact de la fonction SQL ; zéro dépendance externe (audit par re-lecture) |
| **(c) POC** | `services/epidemic-tracker-svc/internal/service/hri_test.go` (6 tests `TestPOC_*`) + `go test ./...` / `go run ./cmd -poc` | 6 POC : CRITIQUE / ÉLÉVÉ / FAIBLE / fenêtre glissante 14 j / payload de snapshot / contrats de validation — tous PASS |
| **(d) Glossaire** | §3 ci-dessous (interactions ≥ 2 modules existants) + §4 (architecture SQL ⇄ Go) | Documentation de l'amarrage au système |

## 2. Schéma `snisid_epi_tracker` (rappel des tables)

| Objet | Rôle | Clés / contraintes |
|---|---|---|
| `disease_catalog` | Maladies surveillées (codes alignés sur `case_reports.disease`) | `disease_code` PK, `ref_cases_14d > 0` |
| `neighborhood_env_profile` | Profil environnemental saisonnier du quartier | PK `(zone_code, season)`, FK → `snisid_eco_social.zone_registry`, indices bornés [0,1] |
| `epi_observation` | Flux temps réel des cas | FK zone + maladie, `cases ≥ 0`, index `(zone_code, reported_at DESC)` |
| `health_risk_index(zone, season)` | **API « Risque Sanitaire du Quartier X »** | `LANGUAGE SQL STABLE`, CTE `profile → load → comp → h` |
| `health_risk_snapshot` | Historisation des calculs (audit) | `components JSONB`, index `(zone_code, computed_at DESC)` |

## 3. Glossaire des interactions (≥ 2 modules existants)

### 3.1 `epidemiological-surveillance-ht` (module GORM existant) — interaction **1**

Le module de surveillance HT alimente `epi_observation` : chaque
`case_reports` de son référentiel (maladies : CHOLERA, CHOLERA_LIKE,
ACUTE_DIARRHEA, MALARIA, DENGUE, TUBERCULOSIS, MEASLES) est projeté vers
le schéma `snisid_epi_tracker` par son code maladie. Le catalogue
`disease_catalog` reprend les **mêmes valeurs** de la colonne
`disease` (index `idx_epi_disease`) : aucun mapping de codes n'est
nécessaire au point d'ingestion, et la valeur `source_ref = 'EPI-HT'`
marque la provenance. C'est l'amarrage naturel : ce module observe déjà
les flux ; `EPIDEMIC_TRACKER` les **contextualise** avec l'environnement
et en tire un indice actionnable.

### 3.2 `snisid_eco_social` (axe 1, migration 017) — interaction **2**

La clé `zone_code` des tables d'`EPIDEMIC_TRACKER` référence
`snisid_eco_social.zone_registry.zone_code` (ex. `PAP-VV07`) : le
quartier sanitaire **est** la zone analytique de l'axe 1, ce qui permet
aux tableaux de bord de croiser le risque socio-économique
(`socio_sec_index`) et le risque sanitaire (HRI) sur la même granularité.

### 3.3 `snisid_audit` — interaction **3** (traçabilité)

Chaque snapshot HRI (`health_risk_snapshot.components` JSONB) est la
preuve machine de l'indice, au même titre que les snapshots
`failure_simulation` de l'axe 2 : un historique immuable (calculateur,
horodatage, composantes) que la couche d'audit (CJIS-style) peut
rejouer et comparer aux re-calculs.

### 3.4 Ponts vers les axes 4 et 6

- **Axe 4 — INTELLIGENCE_NETWORK (graphe)** : les liens
  « quartier × maladie × vecteur » se modéliseront ensuite dans le graphe
  d'intelligence ; le HRI fournit le **nœud pondéré** (score 0-100) du
  côté sanitaire.
- **Axe 6 — Risk Score Proactif (ML)** : le HRI (bandes FAIBLE / MOYEN /
  ÉLÉVÉ / CRITIQUE, seuils 20/45/70) est **commensurable** aux bandes
  de l'axe 1 (IPC) et de l'axe 2 (`severity_band`) : c'est l'entrée
  sanitaire du score prédictif 72 h — les trois familles échangent sur
  une même échelle 0-100, ce qui rend la fusion déterministe et
  auditable.

## 4. Architecture SQL ⇄ Go (double exécution auditable)

`internal/domain` porte le **calcul** (miroir fonction par fonction de la
SQL : `EpiComponentValue` ↔ CTE `load`, `EnvComponentValue` ↔ CTE `comp`,
`SeasonFactorOf` ↔ `CASE`, `BandOf` ↔ bande) ; `internal/service` porte
**l'orchestration** (validation, snapshot). Le module est en
`go 1.26.0`, stdlib-only, et référencé dans `go.work` ; le POC se lance
par `go test ./services/epidemic-tracker-svc/...` ou
`go run ./services/epidemic-tracker-svc/cmd -poc`.

## 5. Commandes

```bash
# POC (6 tests) + vet
go test -v ./services/epidemic-tracker-svc/...
go vet ./services/epidemic-tracker-svc/...

# Démonstration JSON des 3 bandes
go run ./services/epidemic-tracker-svc/cmd -poc
```
