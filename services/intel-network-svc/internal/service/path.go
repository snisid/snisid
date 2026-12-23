// Package service — axe 4 INTELLIGENCE_NETWORK : orchestration + validation.
package service

import (
	"errors"

	"github.com/snisid/intel-network-svc/internal/domain"
)

// Erreurs de validation (miroir des préconditions de la fonction SQL).
var (
	ErrMissingFrom   = errors.New("intel-network: nœud origine manquant")
	ErrMissingTo     = errors.New("intel-network: nœud cible manquant")
	ErrUnknownNode   = errors.New("intel-network: nœud inconnu du réseau")
	ErrEmptyNetwork  = errors.New("intel-network: réseau vide (aucun nœud)")
	ErrBadEdge       = errors.New("intel-network: arête invalide (bornes [0,1] / extrémités identiques)")
)

// Input est la requête de plus court chemin.
type Input struct {
	Nodes        []domain.Node `json:"nodes"`
	Edges        []domain.Edge `json:"edges"`
	From         string        `json:"from"`
	To           string        `json:"to"`
	MaxDepth     int           `json:"max_depth"`     // <=0 → DefaultMaxDepth
	CriminalOnly bool         `json:"criminal_only"`
}

// ComputeShortestPath valide les entrées puis exécute le miroir Go de
// shortest_criminal_path (déterministe, auditable).
func ComputeShortestPath(in Input) (domain.PathResult, error) {
	if len(in.Nodes) == 0 {
		return domain.PathResult{}, ErrEmptyNetwork
	}
	if in.From == "" {
		return domain.PathResult{}, ErrMissingFrom
	}
	if in.To == "" {
		return domain.PathResult{}, ErrMissingTo
	}

	known := make(map[string]bool, len(in.Nodes))
	for _, n := range in.Nodes {
		known[n.NodeID] = true
	}
	if !known[in.From] {
		return domain.PathResult{}, ErrUnknownNode
	}
	if !known[in.To] {
		return domain.PathResult{}, ErrUnknownNode
	}
	for _, e := range in.Edges {
		if e.SourceNodeID == e.TargetNodeID {
			return domain.PathResult{}, ErrBadEdge
		}
		if e.Confidence < 0 || e.Confidence > 1 || e.CriminalityScore < 0 || e.CriminalityScore > 1 {
			return domain.PathResult{}, ErrBadEdge
		}
	}

	maxDepth := in.MaxDepth
	if maxDepth <= 0 {
		maxDepth = domain.DefaultMaxDepth
	}
	return domain.ShortestCriminalPath(in.Nodes, in.Edges, in.From, in.To, maxDepth, in.CriminalOnly), nil
}

// SnapshotPayload prépare la charge JSONB d'audit (miroir de
// snisid_intel_net.intel_net_snapshot.payload) — le chemin est copié afin
// que la charge d'audit reste indépendante du résultat de calcul.
func SnapshotPayload(res domain.PathResult) map[string]interface{} {
	path := append([]string(nil), res.Path...)
	return map[string]interface{}{
		"found":          res.Found,
		"hops":           res.Hops,
		"path":           path,
		"min_confidence": res.MinConfidence,
		"criminal_only":  res.CriminalOnly,
		"max_depth":      res.MaxDepth,
	}
}
