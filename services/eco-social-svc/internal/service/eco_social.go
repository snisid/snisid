// Package service orchestre l'évaluation ECO-SOCIAL_INDEX d'une zone
// (axe 1). Le calcul est purement fonctionnel (package domain) ; ce module
// l'emballe pour l'API, le POC et l'audit.
package service

import (
	"fmt"
	"math"

	"github.com/snisid/eco-social-svc/internal/domain"
)

// ZoneAssessment : résultat d'évaluation (sérialisable en JSON pour l'API/POC).
type ZoneAssessment struct {
	ZoneCode      string  `json:"zone_code"`
	Commune       string  `json:"commune"`
	Departement   string  `json:"departement"`
	PopulationEst int     `json:"population_est"`

	PovertyRate     float64 `json:"poverty_rate"`
	CrimeCases365d  int     `json:"crime_cases_365d"`
	AvgCaseSeverity  float64 `json:"avg_case_severity"`

	CrimeNorm     float64 `json:"crime_norm"`
	IPC           float64 `json:"ipc_poverty_weighted"`
	SecurityGini  float64 `json:"security_gini"`
	SocioSecIndex float64 `json:"socio_sec_index"`
	RiskBand      string  `json:"risk_band"`
}

// Service évalue les zones. Sans état — déterministe.
type Service struct{}

// New renvoie le service.
func New() *Service { return &Service{} }

// Assess évalue une zone. Si quartierCases est fourni (répartition pondérée
// des dossiers par quartier), le Gini de sécurité est dérivé de cette
// répartition ; sinon in.SecurityGini est utilisé tel quel.
func (s *Service) Assess(in domain.ZoneInput, quartierCases []float64) (ZoneAssessment, error) {
	if in.PopulationEst < 0 {
		return ZoneAssessment{}, fmt.Errorf("service: population estimée négative (%s)", in.ZoneCode)
	}
	if in.AvgCaseSeverity < 0 || in.AvgCaseSeverity > 5 {
		return ZoneAssessment{}, fmt.Errorf("service: sévérité moyenne hors bornes [1,5] (%s)", in.ZoneCode)
	}
	if len(quartierCases) > 0 {
		g, err := domain.SecurityGiniFromQuartiers(quartierCases)
		if err != nil {
			return ZoneAssessment{}, err
		}
		in.SecurityGini = g
	}

	return ZoneAssessment{
		ZoneCode:        in.ZoneCode,
		Commune:         in.Commune,
		Departement:     in.Departement,
		PopulationEst:   in.PopulationEst,
		PovertyRate:     round4(in.PovertyRate),
		CrimeCases365d:  in.CrimeCases365d,
		AvgCaseSeverity: round2(in.AvgCaseSeverity),
		CrimeNorm:       round4(in.CrimeNorm()),
		IPC:             round4(in.IPC()),
		SecurityGini:    round4(in.SecurityGini),
		SocioSecIndex:   in.SocioSecIndex(),
		RiskBand:        in.RiskBand(),
	}, nil
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }
func round4(v float64) float64 { return math.Round(v*10000) / 10000 }
