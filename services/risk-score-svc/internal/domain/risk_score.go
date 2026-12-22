// Package domain — axe 6 ANALYSE PRÉDICTIVE.
// Miroir Go de la fonction SQL snisid_risk.predict_zone_risk
// (database/migrations/022_risk_score_proactive.up.sql) : « SNISID Risk
// Score Proactif » d'une zone sur une fenêtre de 72 heures (par défaut).
package domain

import (
	"math"
	"time"
)

// RiskFactorType : facteur de risque (ENUM risk_factor_type de la migration 022).
type RiskFactorType string

const (
	FactorEpidemic       RiskFactorType = "EPIDEMIC"
	FactorCyber          RiskFactorType = "CYBER"
	FactorInfrastructure RiskFactorType = "INFRASTRUCTURE"
	FactorSocioeconomic  RiskFactorType = "SOCIOECONOMIC"
	FactorTerror         RiskFactorType = "TERROR"
)

// RiskLevel : niveau du score de risque (ENUM risk_level).
type RiskLevel string

const (
	LevelLow      RiskLevel = "LOW"
	LevelMedium   RiskLevel = "MEDIUM"
	LevelHigh     RiskLevel = "HIGH"
	LevelCritical RiskLevel = "CRITICAL"
)

// Weights : pondération calibrée par facteur (table risk_factor_weight).
type Weights map[RiskFactorType]float64

// DefaultWeights : calibration par défaut de la migration 022
// (EPIDEMIC 0.30, CYBER 0.30, INFRASTRUCTURE 0.15, SOCIOECONOMIC 0.10, TERROR 0.15).
func DefaultWeights() Weights {
	return Weights{
		FactorEpidemic:       0.30,
		FactorCyber:          0.30,
		FactorInfrastructure: 0.15,
		FactorSocioeconomic:  0.10,
		FactorTerror:         0.15,
	}
}

// Event : événement de risque agrégé (table risk_event). Severity en [0, 1].
type Event struct {
	ZoneID       string
	Factor       RiskFactorType
	OccurredAt   time.Time
	Severity     float64
	SourceModule string
}

// PredictionRequest : paramètres d'entrée de predict_zone_risk.
type PredictionRequest struct {
	ZoneID       string
	HorizonHours int // horizon en heures (72 par défaut)
	Now          time.Time
}

// Prediction : résultat du score de risque prédictif. Toujours défini,
// même sans événement (score 0, niveau LOW) — une ligne, comme en SQL.
type Prediction struct {
	ZoneID           string
	HorizonHours     int
	ScoredAt         time.Time
	TotalScore       float64 // 0.00 à 100.00
	Level            RiskLevel
	EventCount       int
	FactorsBreakdown map[RiskFactorType]float64
}

// halfLife miroire GREATEST(p_horizon_hours / 6.0, 1.0) : 12 h sur 72 h.
func halfLife(horizonHours int) float64 {
	hl := float64(horizonHours) / 6.0
	if hl < 1 {
		hl = 1
	}
	return hl
}

// decay miroire power(0.5, age_hours / demi_vie). Un âge négatif (événement
// daté dans le futur) donne un decay > 1, identique à Postgres : la borne
// du score (LEAST(100, …) / clampScore) reste garantie par severity ≤ 1.
func decay(ageHours, halfLifeHours float64) float64 {
	return math.Pow(0.5, ageHours/halfLifeHours)
}

// clampScore miroire LEAST(100, ROUND(x, 2)).
func clampScore(v float64) float64 {
	if v > 100 {
		v = 100
	}
	return math.Round(v*100) / 100
}

// levelFromScore : < 40 LOW | < 70 MEDIUM | < 90 HIGH | sinon CRITICAL.
// Appliqué au score arrondi, comme la fonction SQL (CASE sur total_score).
func levelFromScore(score float64) RiskLevel {
	switch {
	case score < 40:
		return LevelLow
	case score < 70:
		return LevelMedium
	case score < 90:
		return LevelHigh
	default:
		return LevelCritical
	}
}

// PredictZoneRisk : miroir exact de la fonction SQL (mêmes formules, même
// fenêtre, mêmes agrégats). Les événements sans pondération définie ou hors
// fenêtre sont ignorés — identique au JOIN interne + WHERE de la fonction
// SQL (un facteur nouveau n'exige aucun changement de code, seulement une
// ligne dans risk_factor_weight).
func PredictZoneRisk(req PredictionRequest, events []Event, weights Weights) Prediction {
	hl := halfLife(req.HorizonHours)
	windowStart := req.Now.Add(-time.Duration(req.HorizonHours) * time.Hour)

	var sw, sd float64
	type acc struct{ weighted, decayed float64 }
	perFactor := make(map[RiskFactorType]acc)
	count := 0

	for _, e := range events {
		if e.ZoneID != req.ZoneID {
			continue
		}
		// SQL : occurred_at > p_now - make_interval(hours => horizon) (strict).
		if !e.OccurredAt.After(windowStart) {
			continue
		}
		w, ok := weights[e.Factor]
		if !ok {
			continue
		}
		d := decay(req.Now.Sub(e.OccurredAt).Hours(), hl)
		weighted := e.Severity * w * d
		decayedW := w * d
		sw += weighted
		sd += decayedW
		a := perFactor[e.Factor]
		a.weighted += weighted
		a.decayed += decayedW
		perFactor[e.Factor] = a
		count++
	}

	var total float64
	if sd > 0 {
		total = clampScore(100 * sw / sd)
	}

	breakdown := make(map[RiskFactorType]float64, len(perFactor))
	for f, a := range perFactor {
		var s float64
		if a.decayed > 0 {
			s = clampScore(100 * a.weighted / a.decayed)
		}
		breakdown[f] = s
	}

	return Prediction{
		ZoneID:           req.ZoneID,
		HorizonHours:     req.HorizonHours,
		ScoredAt:         req.Now,
		TotalScore:       total,
		Level:            levelFromScore(total),
		EventCount:       count,
		FactorsBreakdown: breakdown,
	}
}
