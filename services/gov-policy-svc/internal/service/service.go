// Package service — axe 5 GOVERNANCE_POLICY.
// Orchestration : validation des paramètres d'arbitrage + journal
// d'accès (miroir de la table data_access_log, CJIS-style).
package service

import (
	"errors"
	"fmt"
	"time"

	"github.com/snisid/gov-policy-svc/internal/domain"
)

// Policy : état immuable d'une politique de partage —
// catalogue de données, MoU et règles (miroirs des tables
// gov_data, gov_mou, gov_policy_rule de la migration 021).
type Policy struct {
	Data  []domain.GovData
	MoUs  []domain.Mou
	Rules []domain.PolicyRule
}

// ErrInvalidRequest : paramètre manquant ou hors domaine.
var ErrInvalidRequest = errors.New("gov-policy-svc: requête invalide")

// validate vérifie les préconditions de QUERY_BY_POLICY (colonne CHECK
// de la migration 021 : niveaux 0..5, data_id et demandeur non vides).
func validate(req domain.Request) error {
	if req.DataID == "" {
		return fmt.Errorf("%w: data_id vide", ErrInvalidRequest)
	}
	if req.Requester == "" {
		return fmt.Errorf("%w: demandeur vide", ErrInvalidRequest)
	}
	if req.RequiredLevel < 0 || req.RequiredLevel > domain.LevelTopSecret {
		return fmt.Errorf("%w: niveau requis hors domaine (%d)", ErrInvalidRequest, req.RequiredLevel)
	}
	return nil
}

// Query arbitre la demande de partage (miroir de query_by_policy)
// après validation stricte.
func (p Policy) Query(req domain.Request) (domain.AccessDecision, error) {
	if err := validate(req); err != nil {
		return domain.AccessDecision{}, err
	}
	return domain.QueryByPolicy(req, p.Data, p.MoUs, p.Rules), nil
}

// LogEntry : écriture du journal d'accès (table data_access_log).
type LogEntry struct {
	Sequence      int64       `json:"sequence"`
	RecordedAt    time.Time   `json:"recorded_at"`
	Requester     string      `json:"requester"`
	DataID        string      `json:"data_id"`
	RequiredLevel domain.AccessLevel `json:"required_level"`
	Allowed       bool        `json:"allowed"`
	Basis         string      `json:"basis"`
	RuleApplied   string      `json:"rule_applied"`
	Reason        string      `json:"reason"`
}

// Journal : journal d'audit séquentiel en mémoire (miroir du
// BIGSERIAL + requested_at de data_access_log).
type Journal struct {
	entries []LogEntry
}

// Record inscrit la décision d'arbitrage dans le journal
// (chaque QUERY_BY_POLICY produit une ligne traçable).
func (j *Journal) Record(req domain.Request, d domain.AccessDecision, now time.Time) LogEntry {
	e := LogEntry{
		Sequence:      int64(len(j.entries) + 1),
		RecordedAt:    now,
		Requester:     req.Requester,
		DataID:        req.DataID,
		RequiredLevel: req.RequiredLevel,
		Allowed:       d.Allowed,
		Basis:         d.EffectiveBasis,
		RuleApplied:   d.RuleApplied,
		Reason:        d.Reason,
	}
	j.entries = append(j.entries, e)
	return e
}

// Entries retourne le journal complet (lecture seule, ordre séquentiel).
func (j *Journal) Entries() []LogEntry {
	out := make([]LogEntry, len(j.entries))
	copy(out, j.entries)
	return out
}
