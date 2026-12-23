// Package domain implémente la Modélisation de Dépendance de l'axe 2
// (INFRASTRUCTURE_SECURITY) de la plateforme SNISID Data Base :
// le graphe inter-actif et la fonction SIMULATE_FAILURE, qui pré-calcule
// l'impact systémique (cascade, profondeur, zones, RTO, sévérité) d'une
// panne avant qu'elle n'arrive.
//
// Zéro dépendance externe (stdlib uniquement) ; le miroir SQL est dans
// database/migrations/018_infrastructure_security.up.sql (WITH RECURSIVE)
// — double exécution auditable, comme l'axe 1.
package domain

import (
	"errors"
	"fmt"
	"math"
	"sort"
)

// Criticité — alignée sur critical-infra-protection-ht (Criticality).
type Criticality string

const (
	CritCritical Criticality = "CRITICAL"
	CritHigh     Criticality = "HIGH"
	CritMedium   Criticality = "MEDIUM"
	CritLow      Criticality = "LOW"
)

// Poids de criticité utilisés dans le score d'impact.
var criticalityWeight = map[Criticality]float64{
	CritCritical: 1.0,
	CritHigh:     0.8,
	CritMedium:   0.5,
	CritLow:      0.25,
}

// Asset : un actif infrastructurel (miroir du CriticalAsset, épuré).
type Asset struct {
	ID          string      // ex. "P-GEN1"
	Name        string
	Sector      string      // ENERGY / TELECOM / DATA / BANKING / WATER / HEALTH
	Criticality Criticality
	ImpactZone  string      // clé de snisid_eco_social.zone_registry
	RTOHours    float64    // objectif de reprise de service
}

// Edge : arête du graphe de dépendance — A « dépend de » B.
// Poids ∈ [0,1] : intensité de la dépendance (0.9 = quasi vitale).
type Edge struct {
	From   string  // l'actif qui dépend
	To     string  // l'actif dont il dépend
	Weight float64
	Type   string // POWER / COMMS / DATA / BACKUP / OTHER
}

// AffectedAsset : résultat par actif atteint par la cascade.
type AffectedAsset struct {
	Asset        Asset
	Depth        int     // saut minimum depuis la panne
	PathWeight   float64 // produit des poids le long du chemin le plus fort
	ImpactScore  float64 // poids de criticité × PathWeight
	ZoneMatch    bool
}

// FailureImpact : résultat de SIMULATE_FAILURE.
type FailureImpact struct {
	FailedAsset    string         `json:"failed_asset"`
	ImpactZone     string         `json:"impact_zone"`
	AssetsAffected int            `json:"assets_affected"`
	CascadeDepth   int            `json:"cascade_depth"` // profondeur max de la cascade
	Affected       []AffectedAsset `json:"affected"`
	TotalImpact    float64        `json:"total_impact"`    // Σ des ImpactScore
	MeanImpact     float64        `json:"mean_impact"`     // TotalImpact / affectés
	MaxRTOHours    float64        `json:"max_rto_hours"`
	AffectedZones  []string       `json:"affected_zones"`
	SeverityBand   string         `json:"severity_band"` // FAIBLE/MOYEN/ELEVE/CRITIQUE
}

// Seuils de sévérité (sur MeanImpact, borné [0,1]) — miroir du ENUM SQL.
const (
	SevCritique = "CRITIQUE" // MeanImpact ≥ 0,60
	SevEleve    = "ELEVE"    // ≥ 0,35
	SevMoyen    = "MOYEN"   // ≥ 0,15
	SevFaible   = "FAIBLE"  // < 0,15
)

// Graph est le graphe de dépendance.
type Graph struct {
	assets map[string]Asset
	edges  []Edge
}

// NewGraph construit et valide un graphe (règles d'intégrité d'abord).
func NewGraph(assets []Asset, edges []Edge) (*Graph, error) {
	g := &Graph{assets: make(map[string]Asset, len(assets))}
	ids := make(map[string]bool, len(assets))
	for _, a := range assets {
		if a.ID == "" {
			return nil, errors.New("domain: asset sans ID")
		}
		if ids[a.ID] {
			return nil, fmt.Errorf("domain: asset dupliqué %q", a.ID)
		}
		ids[a.ID] = true
		g.assets[a.ID] = a
	}
	for _, e := range edges {
		if !ids[e.From] || !ids[e.To] {
			return nil, fmt.Errorf("domain: arête %q→%q vers asset inconnu", e.From, e.To)
		}
		if e.Weight < 0 || e.Weight > 1 {
			return nil, fmt.Errorf("domain: poids de dépendance hors [0,1] (%q→%q)", e.From, e.To)
		}
	}
	g.edges = edges
	return g, nil
}

// SimulateFailure pré-calcule l'impact systémique d'une panne de failedAsset.
// La cascade propage vers les actifs qui EN DÉPENDENT (aval), le long des
// arêtes du chemin le plus fort ; p_impactZone filtre (ou, si vide, résume)
// les zones concernées.
func (g *Graph) SimulateFailure(failedAsset, impactZone string) (FailureImpact, error) {
	fail := g.assets[failedAsset]
	if fail == (Asset{}) {
		return FailureImpact{}, fmt.Errorf("domain: asset inconnu %q", failedAsset)
	}

	// Relaxation itérative du « meilleur chemin » (produit des poids) :
	// bestW[a] = max sur les dépendances d'a de (w × bestW[depend]) ;
	// borné au nombre d'actifs → converge sur DAG, détecte les cycles.
	bestW := map[string]float64{failedAsset: 1.0}
	depth := map[string]int{failedAsset: 0}
	for iter := 0; iter < len(g.assets); iter++ {
		changed := false
		for _, e := range g.edges {
			if w, ok := bestW[e.To]; ok {
				cand := e.Weight * w
				if cand > bestW[e.From]+1e-12 {
					bestW[e.From] = cand
					depth[e.From] = depth[e.To] + 1
					changed = true
				}
			}
		}
		if !changed {
			break
		}
	}

	out := FailureImpact{
		FailedAsset: failedAsset,
		ImpactZone:  impactZone,
	}
	zones := map[string]bool{}
	for id, w := range bestW {
		if id == failedAsset || w <= 0 {
			continue
		}
		out.CascadeDepth = max(out.CascadeDepth, depth[id]) // profondeur de la cascade complète
		a := g.assets[id]
		if impactZone != "" && a.ImpactZone != impactZone {
			continue // vue filtrée par zone
		}
		aa := AffectedAsset{
			Asset:       a,
			Depth:       depth[id],
			PathWeight:  round6(w),
			ImpactScore: round6(a.score(w)),
		}
		out.Affected = append(out.Affected, aa)
		out.TotalImpact += aa.ImpactScore
		if a.RTOHours > out.MaxRTOHours {
			out.MaxRTOHours = a.RTOHours
		}
		if a.ImpactZone != "" {
			zones[a.ImpactZone] = true
		}
	}
	out.TotalImpact = round4(out.TotalImpact)
	out.AssetsAffected = len(out.Affected)
	if len(out.Affected) > 0 {
		out.MeanImpact = round4(out.TotalImpact / float64(len(out.Affected)))
	}
	out.SeverityBand = band(out.MeanImpact)
	sort.Slice(out.Affected, func(i, j int) bool { return out.Affected[i].ImpactScore > out.Affected[j].ImpactScore })
	for z := range zones {
		out.AffectedZones = append(out.AffectedZones, z)
	}
	sort.Strings(out.AffectedZones)
	return out, nil
}

// score : contribution d'un actif atteint = poids de criticité × force du chemin.
func (a Asset) score(pathWeight float64) float64 {
	w, ok := criticalityWeight[a.Criticality]
	if !ok {
		w = 0.25
	}
	return w * pathWeight
}

func band(mean float64) string {
	switch {
	case mean >= 0.60:
		return SevCritique
	case mean >= 0.35:
		return SevEleve
	case mean >= 0.15:
		return SevMoyen
	default:
		return SevFaible
	}
}

func round4(v float64) float64 { return math.Round(v*10000) / 10000 }
func round6(v float64) float64 { return math.Round(v*1e6) / 1e6 }
func max(a, b int) int        { if b > a { return b }; return a }
