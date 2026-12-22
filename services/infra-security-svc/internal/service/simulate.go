package service

import (
	"github.com/snisid/infra-security-svc/internal/domain"
)

// Service encapsule un graphe de dépendance (pré-calculé, auditable) et
// expose SIMULATE_FAILURE — la fonction critique de l'axe 2.
type Service struct {
	graph *domain.Graph
}

// New construit le service depuis le registre et les arêtes de dépendance.
func New(assets []domain.Asset, edges []domain.Edge) (*Service, error) {
	g, err := domain.NewGraph(assets, edges)
	if err != nil {
		return nil, err
	}
	return &Service{graph: g}, nil
}

// SimulateFailure : SIMULATE_FAILURE(Infrastructure_ID, Impact_Zone).
// Pré-calcule l'impact systémique d'une panne de l'actif donné.
func (s *Service) SimulateFailure(InfrastructureID, ImpactZone string) (domain.FailureImpact, error) {
	return s.graph.SimulateFailure(InfrastructureID, ImpactZone)
}
