package service

import (
	"testing"

	"github.com/snisid/infra-security-svc/internal/domain"
)

// POC (axe 2, preuve « c ») : SIMULATE_FAILURE de la centrale électrique
// P-GEN1 — cascade 2 sauts vers les actifs qui en dépendent, et
// pré-calcule de l'impact sur les zones Z-01..Z-03.
//
// Graphe (arêtes : X « dépend de » Y, poids) :
//
//	TEL1→GEN1 0,9   TEL2→GEN1 0,6   DC1→TEL1 0,8   DC1→GEN1 0,7
//	BANK1→DC1 1,0   BANK1→TEL1 0,5  WATER1→GEN1 0,4 HOSP1→GEN1 0,5  HOSP1→WATER1 0,3
func TestPOC_SimulateFailure_Gen1(t *testing.T) {
	svc, err := New(testAssets(), testEdges())
	if err != nil {
		t.Fatal(err)
	}
	res, err := svc.SimulateFailure("P-GEN1", "")
	if err != nil {
		t.Fatal(err)
	}

	if res.AssetsAffected != 6 {
		t.Fatalf("actifs affectés = %d, attendu 6", res.AssetsAffected)
	}
	if res.CascadeDepth != 3 {
		t.Fatalf("profondeur cascade = %d, attendu 3 (BANK1 ← DC1 ← TEL1 ← GEN1)", res.CascadeDepth)
	}
	// Impact attendus (criticité × meilleur chemin) :
	// TEL1 0,8×0,9=0,72 · TEL2 0,5×0,6=0,30 · DC1 1,0×0,72=0,72
	// WATER1 0,5×0,4=0,20 · HOSP1 1,0×0,5=0,50 · BANK1 1,0×0,72=0,72
	if got := res.TotalImpact; got < 3.155 || got > 3.165 {
		t.Fatalf("impact total = %v, attendu ≈ 3,16", got)
	}
	if res.MaxRTOHours != 24 {
		t.Fatalf("RTO max = %v, attendu 24 h (BANK1)", res.MaxRTOHours)
	}
	if len(res.AffectedZones) != 3 {
		t.Fatalf("zones = %v, attendu [Z-01 Z-02 Z-03]", res.AffectedZones)
	}
	if res.SeverityBand != domain.SevEleve {
		t.Fatalf("sévérité = %s, attendu %s (moyenne 3,16/6 ≈ 0,527)", res.SeverityBand, domain.SevEleve)
	}
	t.Logf("POC SIMULATE_FAILURE(P-GEN1) : 6 affectés, cascade %d, impact %v, zones %v, RTO max %.0fh, bande %s",
		res.CascadeDepth, res.TotalImpact, res.AffectedZones, res.MaxRTOHours, res.SeverityBand)
}

// Filtrage par zone (la signature exacte du mandat : Infrastructure_ID, Impact_Zone) :
// la même panne ne touche qu'2 actifs dans Z-03 ; la profondeur de cascade
// (propriété du graphe) reste 3, les métriques (impact, RTO, zones) sont filtrées.
func TestPOC_SimulateFailure_FiltreZone(t *testing.T) {
	svc, _ := New(testAssets(), testEdges())
	res, err := svc.SimulateFailure("P-GEN1", "Z-03")
	if err != nil {
		t.Fatal(err)
	}
	if res.AssetsAffected != 2 || res.AffectedZones[0] != "Z-03" {
		t.Fatalf("filtrage Z-03 : %d actifs, zones %v — attendu 2 (WATER1, HOSP1)", res.AssetsAffected, res.AffectedZones)
	}
	if res.CascadeDepth != 3 {
		t.Fatalf("profondeur filtrée Z-03 = %d, attendu 3 (cascade complète du graphe)", res.CascadeDepth)
	}
	// Impact filtré : WATER1 0,20 + HOSP1 0,50 = 0,70 ; moyenne 0,35 → ELEVE (≥ 0,35)
	if got := res.TotalImpact; got < 0.695 || got > 0.705 {
		t.Fatalf("impact total Z-03 = %v, attendu ≈ 0,70", got)
	}
	if res.MaxRTOHours != 12 {
		t.Fatalf("RTO max Z-03 = %v, attendu 12 h (WATER1)", res.MaxRTOHours)
	}
}

// Panne d'un actif isolé : aucun effet en cascade.
func TestPOC_PanneSansCascade(t *testing.T) {
	svc, _ := New(testAssets(), testEdges())
	res, err := svc.SimulateFailure("P-TEL2", "")
	if err != nil {
		t.Fatal(err)
	}
	if res.AssetsAffected != 0 {
		t.Fatalf("panne TEL2 : %d affectés, attendu 0 (aucun actif ne dépend de TEL2)", res.AssetsAffected)
	}
	if res.SeverityBand != domain.SevFaible {
		t.Fatalf("bande = %s, attendu FAIBLE", res.SeverityBand)
	}
}

func TestAssetInconnu(t *testing.T) {
	svc, _ := New(testAssets(), testEdges())
	if _, err := svc.SimulateFailure("P-X99", ""); err == nil {
		t.Fatal("asset inconnu — erreur attendue")
	}
}

func testAssets() []domain.Asset {
	return []domain.Asset{
		{ID: "P-GEN1", Name: "Centrale GEN1", Sector: "ENERGY", Criticality: domain.CritCritical, ImpactZone: "Z-01", RTOHours: 2},
		{ID: "P-TEL1", Name: "Boucle télécom 1", Sector: "TELECOM", Criticality: domain.CritHigh, ImpactZone: "Z-01", RTOHours: 4},
		{ID: "P-TEL2", Name: "Boucle télécom 2", Sector: "TELECOM", Criticality: domain.CritMedium, ImpactZone: "Z-02", RTOHours: 6},
		{ID: "P-DC1", Name: "Data center 1", Sector: "DATA", Criticality: domain.CritCritical, ImpactZone: "Z-01", RTOHours: 8},
		{ID: "P-BANK1", Name: "Core bancaire 1", Sector: "BANKING", Criticality: domain.CritCritical, ImpactZone: "Z-01", RTOHours: 24},
		{ID: "P-WATER1", Name: "Pompage eau 1", Sector: "WATER", Criticality: domain.CritMedium, ImpactZone: "Z-03", RTOHours: 12},
		{ID: "P-HOSP1", Name: "Hôpital central", Sector: "HEALTH", Criticality: domain.CritCritical, ImpactZone: "Z-03", RTOHours: 2},
	}
}

func testEdges() []domain.Edge {
	return []domain.Edge{
		{From: "P-TEL1", To: "P-GEN1", Weight: 0.9, Type: "POWER"},
		{From: "P-TEL2", To: "P-GEN1", Weight: 0.6, Type: "POWER"},
		{From: "P-DC1", To: "P-TEL1", Weight: 0.8, Type: "COMMS"},
		{From: "P-DC1", To: "P-GEN1", Weight: 0.7, Type: "BACKUP"},
		{From: "P-BANK1", To: "P-DC1", Weight: 1.0, Type: "DATA"},
		{From: "P-BANK1", To: "P-TEL1", Weight: 0.5, Type: "COMMS"},
		{From: "P-WATER1", To: "P-GEN1", Weight: 0.4, Type: "POWER"},
		{From: "P-HOSP1", To: "P-GEN1", Weight: 0.5, Type: "POWER"},
		{From: "P-HOSP1", To: "P-WATER1", Weight: 0.3, Type: "OTHER"},
	}
}
