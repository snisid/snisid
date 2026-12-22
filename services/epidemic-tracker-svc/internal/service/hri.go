// Package service orchestre le calcul de l'Indice de Risque Sanitaire (HRI)
// et la construction des snapshots d'audit — couche au-dessus du domaine,
// à l'image de services/infra-security-svc (axe 2) et services/eco-social-svc (axe 1).
package service

import (
	"errors"
	"fmt"

	"github.com/snisid/epidemic-tracker-svc/internal/domain"
)

// ErrInvalidInput — entrée HRI invalide (quartier vide, saison inconnue,
// horloge nulle, observation négative, repère non borné…).
var ErrInvalidInput = errors.New("epidemic-tracker: entrée invalide")

// ComputeHRI valide l'entrée puis délègue au calcul du domaine.
// Miroir de l'appel SQL :
//
//	SELECT * FROM snisid_epi_tracker.health_risk_index(zone_code, season);
//
// Renforcement Go par rapport au SQL (documenté dans le README) :
//  - saison inconnue → erreur (le SQL est permissif via ELSE 1.00) ;
//  - horloge de référence obligatoire (le SQL s'appuie sur NOW()).
func ComputeHRI(in domain.HRIInput) (domain.HRIResult, error) {
	if in.ZoneCode == "" {
		return domain.HRIResult{}, fmt.Errorf("%w: zone_code vide", ErrInvalidInput)
	}
	switch in.Season {
	case domain.SeasonDry, domain.SeasonRainy, domain.SeasonSpring, domain.SeasonWinter:
	default:
		return domain.HRIResult{}, fmt.Errorf("%w: saison inconnue %q (attendu DRY|RAINY|SPRING|WINTER)", ErrInvalidInput, in.Season)
	}
	if in.Now.IsZero() {
		return domain.HRIResult{}, fmt.Errorf("%w: horloge de référence (Now) nulle", ErrInvalidInput)
	}
	for _, o := range in.Observations {
		if o.Cases < 0 {
			return domain.HRIResult{}, fmt.Errorf("%w: cas négatifs (%d) pour %s", ErrInvalidInput, o.Cases, o.DiseaseCode)
		}
	}
	for _, d := range in.Catalog {
		if d.RefCases14d <= 0 {
			return domain.HRIResult{}, fmt.Errorf("%w: repère d'alerte (%d) non borné pour %s", ErrInvalidInput, d.RefCases14d, d.Code)
		}
	}
	return in.HRI(), nil
}

// SnapshotPayload construit le champ JSONB `components` du miroir
// snisid_epi_tracker.health_risk_snapshot — preuve d'audit machine
// (traçabilité amarrée à snisid_audit, comme les axes 1 et 2).
func SnapshotPayload(res domain.HRIResult) map[string]any {
	return map[string]any{
		"hri": res.HRI,
		"band": res.Band,
		"components": map[string]float64{
			"epi":    res.EpiComponent,
			"env":    res.EnvComponent,
			"vector": res.VectorComponent,
			"season": res.SeasonComponent,
		},
	}
}
