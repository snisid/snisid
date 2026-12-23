# INFRASTRUCTURE_SECURITY — Module d'axe 2 (plateforme SNISID Data Base)

> Intégration stratégique : **Modélisation de Dépendance** inter-actifs et
> fonction `SIMULATE_FAILURE(Infrastructure_ID, Impact_Zone)` — pré-calcul de
> l'impact **systémique** d'une panne (cascade, profondeur, zones, RTO, sévérité),
> avant qu'elle n'arrive.

## 1. Composition de l'axe 2 (livrables)

| Livrable (preuve) | Emplacement |
|---|---|
| **a — Schéma DB (SQL)** | `database/migrations/018_infrastructure_security.up.sql` (+ `.down.sql`) |
| **b — Code logique critique (Go)** | `services/infra-security-svc/internal/domain/infra_security.go` (graphe + `SimulateFailure`) + `internal/service/simulate.go` |
| **c — POC** | `services/infra-security-svc/internal/service/simulate_test.go` (`go test ./...`) + `cmd/main.go -poc` |
| **d — Glossaire d'intégration** | § 2 et § 3 ci-dessous |

## 2. Schéma — `snisid_infra_sec`

```
snisid_infra_sec
├── infra_asset            registre (asset_code, sector, criticality, impact_zone, rto_hours)
├── dependency_edge        arêtes : X « dépend de » Y (POWER/COMMS/DATA/BACKUP/OTHER, poids 0..1)
├── simulate_failure()     FONCTION SQL — WITH RECURSIVE de la cascade (profondeur bornée 20)
└── failure_simulation     historisation des pré-calculs (payload JSONB, bande de sévérité)
```

**Modèle de cascade (miroir SQL ⇄ Go)**
- Une panne de `A` propage vers tout actif qui **dépend** de `A` (aval) — produit
  des poids le long du chemin le plus fort, borné en profondeur.
- `ImpactScore(x) = criticité(x) × poids_chemin(x)` ; sévérité sur la moyenne :
  `<0,15 FAIBLE · <0,35 MOYEN · <0,60 ELEVE · ≥0,60 CRITIQUE`.
- `RTO_max` = pire objectif de reprise parmi les actifs touchés → fenêtre de décision.

## 3. Glossaire d'intégration — interaction avec les modules existants

| Module existant | Interaction |
|---|---|
| **critical-infra-protection-ht** | `infra_asset` est l'amarrage direct du `CriticalAsset` existant : mêmes secteurs (ENERGY/TELECOM/WATER/…), même criticité (CRITICAL/HIGH/MEDIUM/LOW), même RTO. Les incidents (`InfrastructureIncident`) alimentent les simulations post-mortem ; le registre peut être synchronisé via `source_ref='CIPHT'`. |
| **snisid_eco_social (axe 1)** | `infra_asset.impact_zone` = clé de `zone_registry.zone_code` : une panne infra est re-prédictible en termes de **population et de risque socio-économique** (le `risk_band` d'une zone peut monter à cause d'une panne infrastructurelle — le pont axe 1 ↔ axe 2). |
| **snisid_audit** | Chaque `failure_simulation` est une ligne immuable horodatée (`computed_at`, payload) : les pré-calculs sont reproductibles et auditables, conformément à la chaîne d'audit SNISID. |
| **INTELLIGENCE_NETWORK (axe 4)** | Le graphe `dependency_edge` est un **sous-graphe orienté** du futur réseau relationnel : les algorithmes de chemin/cascade de l'axe 4 pourront le traiter comme le graphe des infrastructures. |

> **≥ 2 modules existants exigés : 3 documentés** (+ pont vers l'axe 4).

## 4. Preuve POC (c) — exécution

```powershell
cd "G:\snisid os\SNISID DATA BASE\SNISID system\services\infra-security-svc"
go test -v ./...     # 4 tests : cascade P-GEN1, filtre zone Z-03, panne isolée, asset inconnu
go run ./cmd -poc    # SIMULATE_FAILURE(P-GEN1) sans base de données, sortie JSON
```

**Scénario POC (signature exacte du mandat)** — panne de la centrale `P-GEN1` :

```
6 actifs affectés en 3 sauts de cascade (BANK1 ← DC1 ← TEL1 ← GEN1)
impact total ≈ 3,16 · moyenne 0,527 → bande ELEVE
zones touchées [Z-01 Z-02 Z-03] · RTO max 24 h (core bancaire)
filtrage Z-03 : 2 actifs seulement (WATER1, HOSP1), impact ≈ 0,70, RTO max 12 h
panne de P-TEL2 (isolée) : 0 affectés → FAIBLE
```

## 5. Intégration au workspace Go

Module autonome `github.com/snisid/infra-security-svc` (stdlib uniquement), ajouté à
`go.work`. Les calculs Go sont le **miroir exact** de la fonction SQL
`snisid_infra_sec.simulate_failure` : l'audit rejoue les deux exécutions et compare.
