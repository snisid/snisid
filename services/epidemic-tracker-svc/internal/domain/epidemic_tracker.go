// Package domain implémente le modèle de calcul de l'Indice de Risque Sanitaire
// (HRI) du module EPIDEMIC_TRACKER (axe 3, sous-module POPULATION_SECURITY).
//
// Chaque fonction est le miroir exact de sa contrepartie SQL
// (migration 019, schéma snisid_epi_tracker.health_risk_index) :
// double exécution auditable, principe CJIS-style hérité des axes 1 et 2.
package domain

import (
	"math"
	"time"
)

// Bandes de risque (miroir du ENUM snisid_epi_tracker.risk_band).
const (
	BandFaible   = "FAIBLE"
	BandMoyen    = "MOYEN"
	BandEleve    = "ELEVE"
	BandCritique = "CRITIQUE"
)

// Saisons déclarées (miroir du CHECK saison de neighborhood_env_profile).
const (
	SeasonDry    = "DRY"
	SeasonRainy  = "RAINY"
	SeasonSpring = "SPRING"
	SeasonWinter = "WINTER"
)

// Facteurs saisonniers (miroir du CASE SQL de health_risk_index).
const (
	SeasonFactorRainy  = 1.00
	SeasonFactorDry    = 0.85
	SeasonFactorSpring = 0.60
	SeasonFactorWinter = 0.40
	// Saison inconnue : le SQL retombe sur 1.00 (ELSE) — même comportement ici.
	SeasonFactorDefault = 1.00
)

// Poids des composantes du HRI (miroir exact de la formule SQL) :
//
//	HRI = 100 × (0.40·Epi + 0.25·Env + 0.20·Vec + 0.15·Sea), borné [0,100]
const (
	WeightEpi    = 0.40
	WeightEnv    = 0.25
	WeightVector = 0.20
	WeightSeason = 0.15

	// Pondération interne de la composante environnementale
	// (miroir de LEAST(GREATEST(0.5·pollution + 0.3·eau + 0.2·assainissement,0),1))
	WeightPollution  = 0.5
	WeightWater      = 0.3
	WeightSanitation = 0.2
)

// Seuils de bandes (miroir du CASE SQL : 20 / 45 / 70 sur HRI ∈ [0,100]).
// Vocabulaire identique aux axes 1 (snisid_eco_social) et 2 (snisid_infra_sec) :
// échelles commensurables pour la fusion « SNISID Risk Score Proactif » (axe 6).
const (
	ThresholdMoyen    = 20
	ThresholdEleve    = 45
	ThresholdCritique = 70
)

// WindowEpi : fenêtre glissante de cumul des cas (miroir de INTERVAL '14 days').
const WindowEpi = 14 * 24 * time.Hour

// DiseaseInfo — ligne de snisid_epi_tracker.disease_catalog.
// Les codes de maladies sont alignés sur
// services/epidemiological-surveillance-ht.case_reports.disease.
type DiseaseInfo struct {
	Code        string
	Name        string
	Transmission string
	RefCases14d int // repère d'alerte : au-delà, la composante épidémique sature
}

// EnvProfile — ligne de snisid_epi_tracker.neighborhood_env_profile (pour une saison).
type EnvProfile struct {
	PollutionIndex    float64 // [0,1]
	WaterDeficit      float64 // [0,1]
	SanitationDeficit float64 // [0,1]
	VectorIndex       float64 // [0,1]
}

// EpiObservation — ligne de snisid_epi_tracker.epi_observation.
type EpiObservation struct {
	DiseaseCode string
	Cases       int
	ReportedAt  time.Time
}

// HRIInput — agrégat d'entrée d'un calcul « Indice de Risque Sanitaire du Quartier X ».
type HRIInput struct {
	ZoneCode     string        // clé de snisid_eco_social.zone_registry (axe 1)
	Season       string        // DRY | RAINY | SPRING | WINTER
	Env          EnvProfile
	Observations []EpiObservation
	Catalog      []DiseaseInfo
	Now          time.Time     // horloge de référence de la fenêtre glissante
}

// HRIResult — miroir de la ligne de retour de health_risk_index().
type HRIResult struct {
	ZoneCode        string  `json:"zone_code"`
	Season          string  `json:"season"`
	HRI             float64 `json:"hri"`          // [0,100], 2 décimales
	Band            string  `json:"band"`         // FAIBLE | MOYEN | ELEVE | CRITIQUE
	EpiComponent    float64 `json:"epi_component"`    // [0,1], 3 décimales
	EnvComponent    float64 `json:"env_component"`    // [0,1], 3 décimales
	VectorComponent float64 `json:"vector_component"` // [0,1], 3 décimales
	SeasonComponent float64 `json:"season_component"` // [0,1], 3 décimales
}

// EpiComponentValue — miroir du CTE `load` du SQL :
//
//	LEAST(GREATEST(SUM(cas 14 j) / MIN(repère), 0), 1)
//
// Les observations inconnues du catalogue sont exclues (miroir du JOIN SQL).
func (i HRIInput) EpiComponentValue() float64 {
	total := 0
	minRef := 0
	hadMatch := false
	low := i.Now.Add(-WindowEpi) // frontière strictement inférieure (miroir du `>`)
	for _, o := range i.Observations {
		if o.Cases < 0 {
			continue
		}
		if !low.Before(o.ReportedAt) { // reported_at > NOW() - 14 days (strict)
			continue
		}
		var ref int
		for _, d := range i.Catalog {
			if d.Code == o.DiseaseCode {
				ref = d.RefCases14d
				break
			}
		}
		if ref == 0 {
			continue // maladie non référencée au catalogue (miroir du JOIN)
		}
		total += o.Cases
		if !hadMatch || ref < minRef {
			minRef = ref
			hadMatch = true
		}
	}
	if !hadMatch {
		return 0 // miroir du COALESCE(SUM…, 0) sur flux vide
	}
	return clamp01(float64(total) / float64(minRef))
}

// EnvComponentValue — miroir de 0.5·pollution + 0.3·eau + 0.2·assainissement, borné [0,1].
func (i HRIInput) EnvComponentValue() float64 {
	e := i.Env
	return clamp01(WeightPollution*e.PollutionIndex +
		WeightWater*e.WaterDeficit +
		WeightSanitation*e.SanitationDeficit)
}

// VectorComponentValue — pression vectorielle (indice [0,1]).
// Renforcement Go : bornage défensif, le SQL repose sur le CHECK de la colonne.
func (i HRIInput) VectorComponentValue() float64 {
	return clamp01(i.Env.VectorIndex)
}

// SeasonFactorOf — miroir du CASE SQL (repli 1.00 sur saison inconnue).
func SeasonFactorOf(season string) float64 {
	switch season {
	case SeasonRainy:
		return SeasonFactorRainy
	case SeasonDry:
		return SeasonFactorDry
	case SeasonSpring:
		return SeasonFactorSpring
	case SeasonWinter:
		return SeasonFactorWinter
	default:
		return SeasonFactorDefault
	}
}

// BandOf — miroir du CASE SQL (comparaisons sur la valeur non arrondie,
// comme le SQL : la bande découle de hri01·100 avant ROUND).
func BandOf(hri100 float64) string {
	switch {
	case hri100 >= float64(ThresholdCritique):
		return BandCritique
	case hri100 >= float64(ThresholdEleve):
		return BandEleve
	case hri100 >= float64(ThresholdMoyen):
		return BandMoyen
	default:
		return BandFaible
	}
}

// HRI — fonction principale de l'axe 3, miroir exact de
// snisid_epi_tracker.health_risk_index(zone_code, season).
func (i HRIInput) HRI() HRIResult {
	epi := i.EpiComponentValue()
	env := i.EnvComponentValue()
	vec := i.VectorComponentValue()
	sea := SeasonFactorOf(i.Season)

	hri01 := clamp01(WeightEpi*epi + WeightEnv*env + WeightVector*vec + WeightSeason*sea)
	hri100 := hri01 * 100

	return HRIResult{
		ZoneCode:        i.ZoneCode,
		Season:          i.Season,
		HRI:             round2(hri100),
		Band:            BandOf(hri100),
		EpiComponent:    round3(epi),
		EnvComponent:    round3(env),
		VectorComponent: round3(vec),
		SeasonComponent: round3(sea),
	}
}

// --- utilitaires de bornage / arrondi (miroirs du SQL) ---

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// round2 — miroir de ROUND(x, 2) : HRI affiché à 2 décimales.
func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

// round3 — miroir de ROUND(x, 3) : composantes affichées à 3 décimales.
func round3(v float64) float64 {
	return math.Round(v*1000) / 1000
}
