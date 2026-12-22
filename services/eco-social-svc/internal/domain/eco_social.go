// Package domain implémente les calculs déterministes de l'axe 1
// (ECO-SOCIAL_INDEX) de la plateforme SNISID Data Base.
//
// Zéro dépendance externe, par design d'auditabilité : uniquement la stdlib,
// et les mêmes formules que les fonctions SQL de la migration
// 017_eco_social_index (cf. database/migrations/017_eco_social_index.up.sql)
// — double exécution miroir SQL/Go, les deux vérifiables par audit.
package domain

import (
	"errors"
	"math"
	"sort"
)

// Bandes de risque — noms identiques à l'ENUM snisid_eco_social.risk_band.
const (
	BandFaible   = "FAIBLE"
	BandMoyen    = "MOYEN"
	BandEleve    = "ELEVE"
	BandCritique = "CRITIQUE"
)

// Poids du composite et seuils de bandes — miroir exact des fonctions SQL.
const (
	WeightPoverty = 0.45 // P : poids de la pauvreté
	WeightCrime   = 0.35 // C : poids de la pression criminalistique
	WeightGini    = 0.20 // G : poids du Gini de sécurité

	ThresholdMoyen    = 20.0 // FAIBLE  < 20
	ThresholdEleve    = 45.0 // MOYEN   20–44,99 ; ELEVE 45–69,99
	ThresholdCritique = 70.0 // CRITIQUE ≥ 70
)

// ZoneInput : saisie brute d'une zone pour l'évaluation.
type ZoneInput struct {
	ZoneCode        string  // ex. "PAP-VV07"
	Commune         string  // ex. "PORT-AU-PRINCE"
	Departement     string  // ex. "OUEST"
	PopulationEst   int     // estimation démographique de la zone
	PovertyRate     float64 // 0..1 — taux de pauvreté pondéré
	GiniIncome      float64 // 0..1 — Gini du revenu (si disponible)
	SecurityGini    float64 // 0..1 — Gini de la répartition par quartier
	CrimeCases365d  int     // dossiers criminalité 365 j (miroir du roll-up SQL)
	AvgCaseSeverity float64 // 1..5 — moyenne des sévérités
}

// clamp01 borne une valeur dans [0,1].
func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// CrimeNorm normalise la pression criminalistique de la zone :
// cas/100k habitants rapportés à 100 cas/100k, pondérés par la sévérité
// moyenne (sur 5), borné à [0,1] — identique à snisid_eco_social.crime_norm().
func (z ZoneInput) CrimeNorm() float64 {
	if z.PopulationEst <= 0 {
		return 0
	}
	casesPer100k := float64(z.CrimeCases365d) / float64(z.PopulationEst) * 1e5
	return clamp01(casesPer100k / 100.0 * clamp01(z.AvgCaseSeverity / 5.0))
}

// IPC : Indice de Pauvreté Criminalistique — taux de pauvreté pondéré par
// l'activité criminalistique : IPC = P × (0,5 + 0,5 × C).
func (z ZoneInput) IPC() float64 {
	return z.PovertyRate * (0.5 + 0.5*z.CrimeNorm())
}

// SocioSecIndex : indice composite 0–100 :
// S = 100 × (0,45·P + 0,35·C + 0,20·G_sécurité), arrondi à 2 décimales.
func (z ZoneInput) SocioSecIndex() float64 {
	s := WeightPoverty*clamp01(z.PovertyRate) +
		WeightCrime*z.CrimeNorm() +
		WeightGini*clamp01(z.SecurityGini)
	return math.Round(clamp01(s)*10000) / 100
}

// RiskBand convertit l'indice en bande (seuils 20 / 45 / 70).
func (z ZoneInput) RiskBand() string {
	switch v := z.SocioSecIndex(); {
	case v < ThresholdMoyen:
		return BandFaible
	case v < ThresholdEleve:
		return BandMoyen
	case v < ThresholdCritique:
		return BandEleve
	default:
		return BandCritique
	}
}

// Gini calcule le coefficient de Gini d'une distribution (valeurs ≥ 0).
// Distribution vide ou uniforme → 0 ; concentration maximale → ~1.
func Gini(values []float64) (float64, error) {
	if len(values) == 0 {
		return 0, nil
	}
	vs := make([]float64, len(values))
	copy(vs, values)
	for _, v := range vs {
		if v < 0 {
			return 0, errors.New("domain: Gini — valeur négative")
		}
	}
	if len(vs) == 1 {
		return 0, nil
	}
	sort.Float64s(vs)
	n := float64(len(vs))
	var sum, weighted float64
	for i, x := range vs {
		sum += x
		weighted += float64(i+1) * x
	}
	if sum == 0 {
		return 0, nil
	}
	return (2.0*weighted - (n + 1.0) * sum) / (n * sum), nil
}

// SecurityGiniFromQuartiers dérive le « Gini de la sécurité » d'une zone à
// partir de la répartition pondérée des signalements/dossiers par quartier :
// une forte valeur = activité criminalistique concentrée dans peu de quartiers.
func SecurityGiniFromQuartiers(quarterCaseWeights []float64) (float64, error) {
	return Gini(quarterCaseWeights)
}
