// Package service — axe 6 ANALYSE PRÉDICTIVE.
// Orchestration du « SNISID Risk Score Proactif » : flux d'événements +
// pondérations calibrées → prédiction par zone (miroir de la fonction SQL
// snisid_risk.predict_zone_risk, migration 022).
package service

import (
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/snisid/risk-score-svc/internal/domain"
)

// ErrInvalidRequest : champ manquant ou incohérent de la demande.
var ErrInvalidRequest = errors.New("demande de prédiction invalide")

// Store : source des événements et des pondérations (miroir des tables
// risk_event et risk_factor_weight — en production : requêtes SQL).
type Store interface {
	Events(zoneID string) []domain.Event
	Weights() domain.Weights
}

// MemoryStore : implémentation en mémoire (POC et tests).
// Champs renommés (AllEvents/WeightTable) pour ne pas coller avec les
// méthodes du même nom qui implémentent Store.
type MemoryStore struct {
	AllEvents   []domain.Event
	WeightTable domain.Weights
}

// Events implémente Store (le domaine refiltre par zone).
func (m MemoryStore) Events(zoneID string) []domain.Event { return m.AllEvents }

// Weights implémente Store.
func (m MemoryStore) Weights() domain.Weights { return m.WeightTable }

// Service : service de prédiction.
type Service struct {
	store Store
	now   time.Time
}

// New : construit un Service (horloge injectée pour la détermination).
func New(store Store, now time.Time) *Service {
	return &Service{store: store, now: now}
}

// Predict : valide la demande puis calcule la prédiction de la zone.
// Horizon ≤ 0 → 72 h (défaut SQL, p_horizon_hours DEFAULT 72).
func (s *Service) Predict(zoneID string, horizonHours int) (domain.Prediction, error) {
	if zoneID == "" {
		return domain.Prediction{}, ErrInvalidRequest
	}
	if horizonHours <= 0 {
		horizonHours = 72
	}
	weights := s.store.Weights()
	if len(weights) == 0 {
		weights = domain.DefaultWeights()
	}
	req := domain.PredictionRequest{
		ZoneID:       zoneID,
		HorizonHours: horizonHours,
		Now:          s.now,
	}
	pred := domain.PredictZoneRisk(req, s.store.Events(zoneID), weights)
	pred.ScoredAt = s.now
	return pred, nil
}

// RequiredAccessLevel : pont axe 6 → axe 5 (GOVERNANCE_POLICY).
// Le niveau de risque détermine le niveau d'accès requis pour les jeux de
// données de la zone : LOW → INTERNAL, MEDIUM → RESTRICTED,
// HIGH/CRITICAL → CONFIDENTIAL. Ce niveau s'insère dans
// gov_policy.query_by_policy(Data_ID, Required_Access_Level).
func RequiredAccessLevel(p domain.Prediction) string {
	switch p.Level {
	case domain.LevelLow:
		return "INTERNAL"
	case domain.LevelMedium:
		return "RESTRICTED"
	default: // HIGH, CRITICAL
		return "CONFIDENTIAL"
	}
}

// SnapshotEntry : ligne de l'instantané (miroir de la table risk_zone_score).
type SnapshotEntry struct {
	ZoneID     string
	ScoredAt   time.Time
	Horizon    int
	TotalScore float64
	Level      string
	EventCount int
	Breakdown  map[string]float64
	Required   string
}

// Snapshot : journal des instantanés produits (audit, recomputable).
type Snapshot struct {
	entries []SnapshotEntry
}

// Record : enregistre un instantané (séquencé par zone, horodaté).
func (sn *Snapshot) Record(p domain.Prediction) SnapshotEntry {
	byZone := make(map[string]float64, len(p.FactorsBreakdown))
	for f, s := range p.FactorsBreakdown {
		byZone[string(f)] = s
	}
	e := SnapshotEntry{
		ZoneID:     p.ZoneID,
		ScoredAt:   p.ScoredAt,
		Horizon:    p.HorizonHours,
		TotalScore: p.TotalScore,
		Level:      string(p.Level),
		EventCount: p.EventCount,
		Breakdown:  byZone,
		Required:   RequiredAccessLevel(p),
	}
	sn.entries = append(sn.entries, e)
	return e
}

// Entries : instantanés classés (zone, horodaté décroissant) — stabilité
// d'affichage et de comparaison.
func (sn *Snapshot) Entries() []SnapshotEntry {
	out := make([]SnapshotEntry, len(sn.entries))
	copy(out, sn.entries)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].ZoneID != out[j].ZoneID {
			return out[i].ZoneID < out[j].ZoneID
		}
		return out[i].ScoredAt.After(out[j].ScoredAt)
	})
	return out
}

// String : résumé lisible (usage CLI).
func (sn *Snapshot) String() string {
	return fmt.Sprintf("%d instantané(s)", len(sn.entries))
}
