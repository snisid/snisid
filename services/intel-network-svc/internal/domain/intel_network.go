// Package domain — axe 4 INTELLIGENCE_NETWORK.
// Miroir exact de la fonction SQL snisid_intel_net.shortest_criminal_path :
// graphe NON orienté, déduplication par paire (max de confiance), plus court
// chemin simple borné, sélection lexicographique, goulot d'étranglement =
// LEAST(confiance). stdlib-only, aucune dépendance externe.
package domain

import "math"

// ----- Constantes d'alignement (miroir du schéma SQL 020) -----

// Seuil de criminalisation : une arête est « criminalisée » si
// criminality_score >= 0.5 (aligné sur le CHECK SQL et le paramètre
// p_criminal_only de shortest_criminal_path).
const CriminalityThreshold = 0.5

// Profondeur par défaut (nombre MAXIMAL de nœuds du chemin, incluant les
// extrémités) — identique au p_max_depth par défaut de la fonction SQL.
const DefaultMaxDepth = 8

// ----- Types du domaine -----

type EntityType string

const (
	EntityTypePerson      EntityType = "PERSON"
	EntityTypeOrganization EntityType = "ORGANIZATION"
	EntityTypeLocation    EntityType = "LOCATION"
	EntityTypeZone        EntityType = "ZONE"
	EntityTypeAccount     EntityType = "ACCOUNT"
)

// ValidType renvoie true si t est une entité connue du schéma.
func (t EntityType) Valid() bool {
	switch t {
	case EntityTypePerson, EntityTypeOrganization, EntityTypeLocation, EntityTypeZone, EntityTypeAccount:
		return true
	}
	return false
}

type RelationType string

// Types de relations alignés sur snisid_social_medias.connection_type et
// RelationshipType (services/counterintel-ht).
const (
	RelationAssociation   RelationType = "ASSOCIATION"
	RelationFinancial     RelationType = "FINANCIAL"
	RelationTransaction   RelationType = "TRANSACTION"
	RelationCommunication RelationType = "COMMUNICATION"
	RelationKin           RelationType = "KIN"
	RelationEmployment    RelationType = "EMPLOYMENT"
	RelationMembership    RelationType = "MEMBERSHIP"
)

// Node est un nœud du réseau relationnel.
type Node struct {
	NodeID     string     `json:"node_id"`
	EntityType EntityType `json:"entity_type"`
	Label      string     `json:"label"`
	IsCriminal bool       `json:"is_criminal"`
}

// Edge est une relation pondérée entre deux nœuds (arête non orientée ;
// source/target définissent la direction d'évidence, le parcours est
// symétrique).
type Edge struct {
	EdgeID            string  `json:"edge_id"`
	SourceNodeID      string  `json:"source_node_id"`
	TargetNodeID      string  `json:"target_node_id"`
	RelationType      string  `json:"relation_type"`
	Confidence        float64 `json:"confidence"`         // [0,1]
	Frequency         int     `json:"frequency"`          // >= 0
	CriminalityScore  float64 `json:"criminality_score"`  // [0,1]
	EvidenceModule    string  `json:"evidence_module"`    // provenance de l'évidence
}

// PathResult est la réponse du plus court chemin (miroir des colonnes de la
// table de retour SQL : found, hops, path, min_confidence).
type PathResult struct {
	Found         bool     `json:"found"`
	Hops          int      `json:"hops"` // nombre d'arêtes du chemin retenu
	Path          []string `json:"path"` // nœuds, de l'origine à la cible
	MinConfidence float64  `json:"min_confidence"` // goulot d'étranglement (LEAST)
	CriminalOnly  bool     `json:"criminal_only"`
	MaxDepth      int      `json:"max_depth"`
}

// ----- Algorithme -----

// nœud de liste d'adjacence.
type adjacency struct {
	dst string
	conf float64
}

// buildAdjacency matérialise le graphe NON orienté dédupliqué : pour chaque
// paire directionnelle (src,dst) on retient le MAX de confiance, après
// éventuel filtrage criminalOnly. C'est le miroir des CTEs `undirected` puis
// `dedup` de la fonction SQL.
func buildAdjacency(edges []Edge, criminalOnly bool) map[string][]adjacency {
	best := make(map[string]map[string]float64)
	add := func(src, dst string, conf float64) {
		if src == dst {
			return
		}
		m := best[src]
		if m == nil {
			m = make(map[string]float64)
			best[src] = m
		}
		if c, ok := m[dst]; !ok || conf > c {
			m[dst] = conf
		}
	}
	for _, e := range edges {
		if criminalOnly && e.CriminalityScore < CriminalityThreshold {
			continue
		}
		if e.Confidence > 1 {
			e.Confidence = 1
		}
		if e.Confidence < 0 {
			e.Confidence = 0
		}
		add(e.SourceNodeID, e.TargetNodeID, e.Confidence)
		add(e.TargetNodeID, e.SourceNodeID, e.Confidence) // symétrie non orientée
	}
	adj := make(map[string][]adjacency, len(best))
	for src, m := range best {
		out := make([]adjacency, 0, len(m))
		for dst, conf := range m {
			out = append(out, adjacency{dst: dst, conf: conf})
		}
		adj[src] = out
	}
	return adj
}

// ShortestCriminalPath calcule le plus court chemin de liens de criminalité
// entre from et to. Miroir exact de la SQL :
//   * graphe non orienté (symétrisation),
//   * déduplication par paire (max de confiance par voisin),
//   * recherche de chemins simples bornés à maxDepth nœuds,
//   * parmi les chemins de longueur minimale, le chemin LEXICOGRAPHIQUEMENT
//     minimal est retenu (déterminisme d'audit),
//   * MinConfidence = LEAST des confidences du chemin retenu (goulot d'étranglement).
//
// from/to doivent être des nœuds connus ; si aucun chemin n'existe,
// Found=false et Path est nil.
func ShortestCriminalPath(nodes []Node, edges []Edge, from, to string, maxDepth int, criminalOnly bool) PathResult {
	if maxDepth < 1 {
		maxDepth = DefaultMaxDepth
	}
	res := PathResult{CriminalOnly: criminalOnly, MaxDepth: maxDepth}
	if from == "" || to == "" {
		res.Found = false
		return res
	}

	adj := buildAdjacency(edges, criminalOnly)

	// Enchaînement de chemins simples (DFS déterministe) borné à maxDepth nœuds.
	type hit struct {
		path    []string
		minConf float64
	}
	var reached []hit
	visited := make(map[string]bool)
	visited[from] = true

	// tri déterministe des voisins par destination.
	sorted := make(map[string][]adjacency, len(adj))
	for src, list := range adj {
		ln := make([]adjacency, len(list))
		copy(ln, list)
		for i := 1; i < len(ln); i++ {
			for j := i; j > 0 && ln[j].dst < ln[j-1].dst; j-- {
				ln[j], ln[j-1] = ln[j-1], ln[j]
			}
		}
		sorted[src] = ln
	}

	var dfs func(cur string, path []string, minConf float64)
	dfs = func(cur string, path []string, minConf float64) {
		if cur == to {
			cp := make([]string, len(path))
			copy(cp, path)
			reached = append(reached, hit{cp, minConf})
			return
		}
		if len(path) >= maxDepth {
			return
		}
		for _, nb := range sorted[cur] {
			if visited[nb.dst] {
				continue
			}
			visited[nb.dst] = true
			nc := minConf
			if nb.conf < nc {
				nc = nb.conf
			}
			dfs(nb.dst, append(path, nb.dst), nc)
			visited[nb.dst] = false
		}
	}

	dfs(from, []string{from}, 1.0) // 1.0 = élément neutre de LEAST (COALESCE(min_conf,1.0))

	if len(reached) == 0 {
		res.Found = false
		return res
	}

	// Miroir du MIN(hop) puis MIN(path) : le plus court, puis le lexicographique.
	best := reached[0]
	for _, h := range reached[1:] {
		if len(h.path) < len(best.path) ||
			(len(h.path) == len(best.path) && lessOrEqual(h.path, best.path)) {
			best = h
		}
	}

	res.Found = true
	res.Path = best.path
	res.Hops = len(best.path) - 1
	res.MinConfidence = round3(best.minConf)
	return res
}

// lessOrEqual renvoie true si a <= b au sens lexicographique des éléments
// (comparaison element par element, identique à MIN sur TEXT[] dans la SQL).
func lessOrEqual(a, b []string) bool {
	for i := 0; i < len(a) && i < len(b); i++ {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return len(a) <= len(b)
}

// round3 arrondit à 3 décimales (miroir de DECIMAL(4,3) du schéma SQL).
func round3(v float64) float64 {
	return math.Round(v*1000) / 1000
}
