# intel-network-svc — INTELLIGENCE_NETWORK (Axe 4)

Module stratégique autonome **stdlib-only** (zéro dépendance externe, audit par
re-lecture) implémentant le **réseau relationnel orienté graphe** du mandat
« Plateforme d'Intelligence Stratégique Prédictive et Interopérable » :
relations entre entités avec **métadonnées de confiance 0–1 et de fréquence**,
et **plus court chemin de liens de criminalité** borné et déterministe.

Migration associée : `database/migrations/020_intelligence_network.up.sql`
(schéma `snisid_intel_net`) — les fonctions Go de ce module sont le
**miroir exact** de la fonction SQL `shortest_criminal_path` (double
exécution auditable, principe CJIS-style : le SQL calcule en base, le Go
recalcule hors base, les deux doivent concorder).

---

## 1. Les quatre preuves

| Preuve | Localisation | Contenu |
|--------|-------------|---------|
| (a) Schéma SQL | `database/migrations/020_intelligence_network.up.sql` | Schéma `snisid_intel_net` : `intel_node`, `intel_edge` (confidence 0–1, frequency, criminality_score 0–1, evidence_module), fonction `shortest_criminal_path` (BFS SQL borné, CTE `undirected → dedup → traverse → reached`), table d'audit `intel_net_snapshot` (JSONB). |
| (b) Code Go | `internal/domain/intel_network.go`, `internal/service/path.go` | `ShortestCriminalPath` (miroir exact de la SQL : symétrisation, dédup par paire, parcours simple borné, sélection lexicographique, goulot `LEAST`), `ComputeShortestPath` (validation), `SnapshotPayload` (JSONB d'audit). |
| (c) POC | `internal/service/path_test.go` + `cmd/main.go -poc` | 8 tests `TestPOC_*` + validation des entrées ; démonstration JSON de 3 scénarios (criminal_only, chemin direct, route complète). Exécution : `go run ./cmd -poc` depuis le module. |
| (d) Glossaire | §2 ci-dessous | Interaction documentée avec ≥ 2 modules existants (`snisid_social_medias`, `services/counterintel-ht`) + ponts vers les axes 3 et 5. |

## 2. Glossaire — interactions avec les modules existants

- **`snisid_social_medias.aggregated_connections`** (migration 015,
  `services/snisid_social_medias`) — **interaction 1** : c'est déjà une
  topologie relationnelle (type de lien `connection_type`, force
  `strength_score_average` ∈ [0,1], fréquence `unique_participants`). Les
  arêtes de cet agrégat alimentent `intel_edge` avec
  `evidence_module = 'snisid_social_medias'` : la force d'une connexion
  sociale agrégée devient la `confidence` du graphe. Les types de liens
  sociaux (`FRIEND`, `FAMILY`, `ACQUAINTANCE`…) se projettent sur les
  valeurs `MEMBERSHIP` / `KIN` de l'enum `relation_type` — d'où la
  compatibilité lexicale des deux taxonomies.
- **`services/counterintel-ht`** (service Go existant, GORM/Kafka) —
  **interaction 2** : son domaine expose déjà un `RelationshipType`
  (DIPLOMATIC, BUSINESS, ACADEMIC, FAMILY, PERSONAL) et des
  `BackgroundInvestigation` avec niveaux de classification
  (`UNCLASSIFIED → TOP_SECRET`) et types d'alerte (dont `COLLUSION`).
  C'est le module de production principal des arêtes criminalisées
  (`evidence_module = 'counterintel-ht'`) : une alerte de collusion confirmée
  devient un lien `ASSOCIATION` avec `criminality_score ≥ 0.5`.
- **Ponts vers les autres axes** :
  - *Axe 3* (`snisid_eco_tracker` / `intel_edge.evidence_module` « snisid_eco_social ») :
    un quartier à HRI critique est un nœud `ZONE` dont les arêtes
    criminalisées sont pondérées par le contexte sanitaire — le graphe du
    risque fusionne risque sanitaire et risque criminel.
  - *Axe 5* (`GOVERNANCE_POLICY`) : chaque `intel_edge` porte un
    `evidence_module` ; la couche de gouvernance classera les arêtes par
    niveau d'accès légal avant tout `shortest_criminal_path`.
  - *Axe 6* (`Risk Score Proactif`) : le goulot d'étranglement
    `min_confidence` du plus court chemin est l'entrée « réseau » du score
    proactif 72 h — plus le maillage criminel est court et fiable, plus le
    score monte.

## 3. Architecture SQL ⇄ Go

- **Symétrisation** : la SQL fait `UNION ALL` source→cible / cible→source ;
  le Go duplique chaque arête dans les deux directions (`buildAdjacency`).
- **Déduplication par paire** : `GROUP BY src,dst` + `MAX(confidence)` en
  SQL ; `map[src][dst] = max` en Go. Raison : entre deux entités il peut
  exister plusieurs relations de provenance distincte ; seule la plus forte
  compte, pour que le plus court chemin soit unique et **re-lecturable par
  un auditeur** (déterminisme d'audit).
- **Goulot d'étranglement** : `LEAST` des confiances le long du chemin
  retenu (miroir `COALESCE(t.min_conf,1.0)` de la CTE `traverse`). Un
  maillage de 3 liens à 0.9–0.8–0.7 a une fiabilité 0.7, jamais la
  moyenne — principe de la chaîne la plus faible, fondamental en
  contre-espionnage (l'évidence du maillon faible invalide tout le reste).
- **Bornage et anti-boucle** : `p_max_depth` nœuds max (`WHERE t.hop <
  p_max_depth`) + interdiction de revisiter un nœud (`NOT (dst = ANY
  (path))` en SQL ; `visited` en Go).
- **Déterminisme du résultat final** : parmi les chemins de longueur
  minimale, `MIN(path)` en SQL (ordre lexicographique de `TEXT[]`),
  `lessOrEqual` en Go — un auditeur comparant les deux exécutions obtient
  toujours le même chemin.

## 4. Commandes

```bash
cd services/intel-network-svc
go vet ./...
go test -v ./internal/service/   # POC : 8 tests
go run ./cmd -poc                # démonstration JSON (3 scénarios)
go run ./cmd -from P1 -to P4 -criminal-only=false
```

## 5. Valeurs POC vérifiées à la main

| Scénario | Résultat | Justification |
|----------|---------|---------------|
| P1→P4 criminal_only | P1 P2 P3 P4, 3 sauts, goulot 0.7 | le lien direct P1–P4 (0.2 < seuil 0.5) est masqué ; dédup P1–P2 retient 0.9 (pas 0.4) ; LEAST(0.9,0.8,0.7)=0.7 |
| P1→P4 sans filtre | 1 saut, goulot 0.3 | le chemin direct (conf 0.3) bat la route de 3 sauts |
| P1→P5 criminal_only | 4 sauts, goulot 0.6 | P1→P2→P3→P4→P5 ; LEAST(0.9,0.8,0.7,0.6)=0.6 |
| P1→P5, maxDepth=2 | non trouvé | la route exige 5 nœuds ; le bornage interrompt la recherche |
| A→D (deux chemins à 2 sauts) | A B D, goulot 0.8 | [A B D] < [A C D] lexicographiquement ; LEAST(0.9,0.8)=0.8 |
