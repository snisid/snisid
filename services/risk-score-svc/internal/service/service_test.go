package service

import (
	"math"
	"testing"
	"time"

	"github.com/snisid/risk-score-svc/internal/domain"
)

// pocNow : horloge de test figée (détermination des POC).
var pocNow = time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)

// halfLife : 72 h / 6 = 12 h (demi-vie de la migration 022).
func halfLife() float64 { return 72.0 / 6.0 }

// testStore : 6 événements (3 par zone, 1 hors fenêtre, 1 zone absente).
func testStore() MemoryStore {
	return MemoryStore{
		WeightTable: domain.DefaultWeights(),
		AllEvents: []domain.Event{
			// Zone Z-01 : récent et sévère (EPIDEMIC 0.90, il y a 2 h ;
			// CYBER 0.50, il y a 24 h ; INFRA 0.30, il y a 48 h).
			{ZoneID: "Z-01", Factor: domain.FactorEpidemic, OccurredAt: pocNow.Add(-2 * time.Hour), Severity: 0.90, SourceModule: "epidemic-tracker-svc"},
			{ZoneID: "Z-01", Factor: domain.FactorCyber, OccurredAt: pocNow.Add(-24 * time.Hour), Severity: 0.50, SourceModule: "intel-network-svc"},
			{ZoneID: "Z-01", Factor: domain.FactorInfrastructure, OccurredAt: pocNow.Add(-48 * time.Hour), Severity: 0.30, SourceModule: "infra-security-svc"},
			// Zone Z-02 : un seul événement récent modéré (SOCIO 0.60, il y a 6 h).
			{ZoneID: "Z-02", Factor: domain.FactorSocioeconomic, OccurredAt: pocNow.Add(-6 * time.Hour), Severity: 0.60, SourceModule: "eco-social-index"},
			// Z-01 : événement hors fenêtre (72 h + 1 min) — doit être exclu.
			{ZoneID: "Z-01", Factor: domain.FactorTerror, OccurredAt: pocNow.Add(-72*time.Hour - 30*time.Minute), Severity: 1.00, SourceModule: "intel-network-svc"},
			// Zone Z-03 : aucun événement (le flux existe ailleurs, la zone non).
			{ZoneID: "Z-99", Factor: domain.FactorCyber, OccurredAt: pocNow.Add(-3 * time.Hour), Severity: 0.80, SourceModule: "intel-network-svc"},
		},
	}
}

// expectedZoneScore : calcule le score attendu d'une liste d'événements
// (mêmes formules que le domaine — sert de référence indépendante pour les
// tests de niveaux et de décroissance).
func expectedZoneScore(events []domain.Event, weights domain.Weights, now time.Time, horizon int) float64 {
	hl := float64(horizon) / 6.0
	if hl < 1 {
		hl = 1
	}
	var sw, sd float64
	for _, e := range events {
		age := now.Sub(e.OccurredAt).Hours()
		if age > float64(horizon) { // fenêtre stricte : occurred_at > now - horizon
			continue
		}
		w := weights[e.Factor]
		d := math.Pow(0.5, age/hl)
		sw += e.Severity * w * d
		sd += w * d
	}
	if sd == 0 {
		return 0
	}
	v := 100 * sw / sd
	if v > 100 {
		v = 100
	}
	return math.Round(v*100) / 100
}

// TestPOC_WeightedScore : le score de Z-01 est la moyenne pondérée des trois
// facteurs, avec la décroissance exponentielle par demi-vie (12 h sur 72 h).
func TestPOC_WeightedScore(t *testing.T) {
	svc := New(testStore(), pocNow)
	pred, err := svc.Predict("Z-01", 72)
	if err != nil {
		t.Fatalf("prédiction Z-01 : %v", err)
	}
	want := expectedZoneScore(testStore().AllEvents[:3], domain.DefaultWeights(), pocNow, 72)
	if pred.TotalScore != want {
		t.Fatalf("score Z-01 = %v, attendu %v", pred.TotalScore, want)
	}
	if pred.EventCount != 3 {
		t.Fatalf("événements Z-01 = %d, attendu 3 (l'événement hors fenêtre doit être exclu)", pred.EventCount)
	}
}

// TestPOC_Levels : les quatre niveaux sont atteints sur des zones distinctes.
func TestPOC_Levels(t *testing.T) {
	svc := New(testStore(), pocNow)

	// Z-01 : mix récent/sévére (EPIDEMIC 0.90 2h, CYBER 0.50 24h, INFRA 0.30 48h)
	// → score ≈ 79.87 → HIGH (70 ≤ score < 90).
	if got, err := svc.Predict("Z-01", 72); err != nil || got.Level != domain.LevelHigh {
		t.Fatalf("Z-01 niveau = %q (score %v), attendu HIGH", got.Level, got.TotalScore)
	}

	// Z-02 : un seul événement récent modéré (SOCIO 0.60, il y a 6 h)
	// → moyenne pondérée simple = 60 → MEDIUM.
	if got, _ := svc.Predict("Z-02", 72); got.Level != domain.LevelMedium || got.TotalScore != 60 {
		t.Fatalf("Z-02 = %q/%v, attendu MEDIUM/60", got.Level, got.TotalScore)
	}

	// Z-03 : aucun événement → 0/LOW, une ligne quand même.
	if got, _ := svc.Predict("Z-03", 72); got.Level != domain.LevelLow || got.TotalScore != 0 || got.EventCount != 0 {
		t.Fatalf("Z-03 = %q/%v/%d, attendu LOW/0/0", got.Level, got.TotalScore, got.EventCount)
	}

	// CRITICAL : un événement terroriste à pleine sévérité, récent (5 h).
	crit := New(MemoryStore{
		WeightTable: domain.DefaultWeights(),
		AllEvents: []domain.Event{
			{ZoneID: "Z-04", Factor: domain.FactorTerror, OccurredAt: pocNow.Add(-5 * time.Hour), Severity: 1.00, SourceModule: "intel-network-svc"},
		},
	}, pocNow)
	if got, _ := crit.Predict("Z-04", 72); got.Level != domain.LevelCritical {
		t.Fatalf("Z-04 = %q/%v, attendu CRITICAL", got.Level, got.TotalScore)
	}
}

// TestPOC_HighThreshold : le seuil HIGH (≥ 70, < 90) est bien distinct
// de CRITICAL (≥ 90) — le seuil est testé de part et d'autre.
func TestPOC_HighThreshold(t *testing.T) {
	// Zone dont le score tombe entre 70 et 89 : sévérité 0.75 sur 100 → HIGH.
	svc := New(MemoryStore{
		WeightTable: domain.DefaultWeights(),
		AllEvents: []domain.Event{
			{ZoneID: "Z-05", Factor: domain.FactorCyber, OccurredAt: pocNow.Add(-1 * time.Hour), Severity: 0.75, SourceModule: "intel-network-svc"},
		},
	}, pocNow)
	if got, _ := svc.Predict("Z-05", 72); got.Level != domain.LevelHigh {
		t.Fatalf("Z-05 = %q/%v, attendu HIGH (score < 90)", got.Level, got.TotalScore)
	}
	// Même zone, sévérité 0.95 → score ≥ 90 → CRITICAL.
	sev := 0.95
	if got, _ := New(MemoryStore{
		WeightTable: domain.DefaultWeights(),
		AllEvents: []domain.Event{
			{ZoneID: "Z-05", Factor: domain.FactorCyber, OccurredAt: pocNow.Add(-1 * time.Hour), Severity: sev, SourceModule: "intel-network-svc"},
		},
	}, pocNow).Predict("Z-05", 72); got.Level != domain.LevelCritical {
		t.Fatalf("Z-05 (0.95) = %q, attendu CRITICAL (score ≥ 90)", got.Level)
	}
}

// TestPOC_WindowExclusion : l'événement daté de 72 h 30 min est exclu de
// la fenêtre 72 h, mais inclus dans une fenêtre de 96 h — le paramètre
// horizon change la prédiction.
func TestPOC_WindowExclusion(t *testing.T) {
	evts := []domain.Event{
		{ZoneID: "Z-06", Factor: domain.FactorCyber, OccurredAt: pocNow.Add(-72*time.Hour - 30*time.Minute), Severity: 1.00, SourceModule: "intel-network-svc"},
	}
	store := MemoryStore{WeightTable: domain.DefaultWeights(), AllEvents: evts}

	if got, _ := New(store, pocNow).Predict("Z-06", 72); got.EventCount != 0 || got.TotalScore != 0 {
		t.Fatalf("Z-06 (horizon 72) = %v/%d, attendu 0/0 (événement hors fenêtre)", got.TotalScore, got.EventCount)
	}
	if got, _ := New(store, pocNow).Predict("Z-06", 96); got.EventCount != 1 || got.TotalScore == 0 {
		t.Fatalf("Z-06 (horizon 96) = %v/%d, attendu score > 0 avec 1 événement", got.TotalScore, got.EventCount)
	}
}

// TestPOC_Decay : à facteurs et sévérités échangés, l'âge change le score —
// l'événement récent domine la moyenne pondérée (demi-vie 12 h sur 72 h :
// 3 demi-vies → facteur 0.125). Avec un seul événement, la décroissance
// s'annule dans le ratio (décroissance × poids / décroissance × poids) :
// le test emploie donc deux événements par zone pour rendre l'âge observable.
func TestPOC_Decay(t *testing.T) {
	mk := func(recent, old float64) *Service {
		return New(MemoryStore{
			WeightTable: domain.DefaultWeights(),
			AllEvents: []domain.Event{
				{ZoneID: "Z-08", Factor: domain.FactorCyber, OccurredAt: pocNow, Severity: recent, SourceModule: "intel-network-svc"},
				{ZoneID: "Z-08", Factor: domain.FactorCyber, OccurredAt: pocNow.Add(-36 * time.Hour), Severity: old, SourceModule: "intel-network-svc"},
			},
		}, pocNow)
	}
	// Zone « pic récent » : 0.90 à 0 h (decay 1) + 0.10 à 36 h (decay 0.125)
	// → (0.90 + 0.0125) / 1.125 × 100 = 81.11.
	a, _ := mk(0.90, 0.10).Predict("Z-08", 72)
	if a.TotalScore != 81.11 {
		t.Fatalf("pic récent = %v, attendu 81.11", a.TotalScore)
	}
	// Zone « pic ancien » : 0.10 à 0 h + 0.90 à 36 h
	// → (0.10 + 0.1125) / 1.125 × 100 = 18.89.
	b, _ := mk(0.10, 0.90).Predict("Z-08", 72)
	if b.TotalScore != 18.89 {
		t.Fatalf("pic ancien = %v, attendu 18.89", b.TotalScore)
	}
	// Même moyenne arithmétique de sévérité (0.50), score très différent :
	// c'est l'effet de la décroissance par demi-vie.
	if !(a.TotalScore > b.TotalScore) {
		t.Fatalf("décroissance : pic récent %v ≤ pic ancien %v", a.TotalScore, b.TotalScore)
	}
}

// TestPOC_Breakdown : le détail par facteur est cohérent avec le score
// global, et vide pour une zone sans événement.
func TestPOC_Breakdown(t *testing.T) {
	svc := New(testStore(), pocNow)
	pred, _ := svc.Predict("Z-01", 72)
	if len(pred.FactorsBreakdown) != 3 {
		t.Fatalf("Z-01 : %d facteurs au détail, attendu 3", len(pred.FactorsBreakdown))
	}
	// EPIDEMIC récent et sévère domine le détail.
	if pred.FactorsBreakdown[domain.FactorEpidemic] <= pred.FactorsBreakdown[domain.FactorInfrastructure] {
		t.Fatalf("détail incohérent : EPIDEMIC (%v) devrait dépasser INFRASTRUCTURE (%v)",
			pred.FactorsBreakdown[domain.FactorEpidemic], pred.FactorsBreakdown[domain.FactorInfrastructure])
	}
	if empty, _ := svc.Predict("Z-03", 72); len(empty.FactorsBreakdown) != 0 {
		t.Fatalf("Z-03 : détail non vide (%v) pour une zone sans événement", empty.FactorsBreakdown)
	}
}

// TestPOC_RequiredLevel : le pont axe 6 → axe 5 mappe le niveau de risque
// sur le niveau d'accès requis (INTERNAL/RESTRICTED/CONFIDENTIAL).
func TestPOC_RequiredLevel(t *testing.T) {
	svc := New(testStore(), pocNow)
	if got := RequiredAccessLevel(domain.Prediction{Level: domain.LevelLow}); got != "INTERNAL" {
		t.Fatalf("LOW → %q, attendu INTERNAL", got)
	}
	if got := RequiredAccessLevel(domain.Prediction{Level: domain.LevelMedium}); got != "RESTRICTED" {
		t.Fatalf("MEDIUM → %q, attendu RESTRICTED", got)
	}
	for _, lvl := range []domain.RiskLevel{domain.LevelHigh, domain.LevelCritical} {
		if got := RequiredAccessLevel(domain.Prediction{Level: lvl}); got != "CONFIDENTIAL" {
			t.Fatalf("%s → %q, attendu CONFIDENTIAL", lvl, got)
		}
	}
	// Cohérence bout-en-bout : la prédiction Z-02 (MEDIUM) exige RESTRICTED.
	if got, _ := svc.Predict("Z-02", 72); RequiredAccessLevel(got) != "RESTRICTED" {
		t.Fatalf("Z-02 MEDIUM → %q, attendu RESTRICTED", RequiredAccessLevel(got))
	}
}

// TestPOC_Snapshot : le journal d'instantanés est séquencé par zone et
// horodaté décroissant, et porte le niveau d'accès requis.
func TestPOC_Snapshot(t *testing.T) {
	svc := New(testStore(), pocNow)
	sn := &Snapshot{}
	p1, _ := svc.Predict("Z-02", 72)
	e1 := sn.Record(p1)
	p2, _ := svc.Predict("Z-01", 72)
	sn.Record(p2)
	p3, _ := svc.Predict("Z-02", 48) // même zone, horizon réduit (plus récent)
	e3 := sn.Record(p3)

	entries := sn.Entries()
	if len(entries) != 3 {
		t.Fatalf("journal : %d entrées, attendu 3", len(entries))
	}
	// Z-01 avant Z-02 (tri par zone) ; à zone égale, horodaté décroissant.
	if entries[0].ZoneID != "Z-01" || entries[1].ZoneID != "Z-02" || entries[2].ZoneID != "Z-02" {
		t.Fatalf("ordre du journal inattendu : %v", []string{entries[0].ZoneID, entries[1].ZoneID, entries[2].ZoneID})
	}
	if !e3.ScoredAt.Equal(e1.ScoredAt) {
		t.Fatalf("horodatage : %v ≠ %v (même service, même horloge)", e3.ScoredAt, e1.ScoredAt)
	}
	if e1.Required != "RESTRICTED" {
		t.Fatalf("Z-02 (MEDIUM) requiert %q, attendu RESTRICTED", e1.Required)
	}
}
