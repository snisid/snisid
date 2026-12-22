package service

import (
	"math"
	"testing"
	"time"

	"github.com/snisid/epidemic-tracker-svc/internal/domain"
)

// Horloge de référence commune aux POC (miroir de NOW() côté SQL).
var pocNow = time.Date(2026, 12, 21, 8, 0, 0, 0, time.UTC)

func approx(t *testing.T, got, want, tol float64) {
	t.Helper()
	if math.Abs(got-want) > tol {
		t.Errorf("valeur = %v, attendu %v (tolérance %v)", got, want, tol)
	}
}

// Catalogue de démonstration : repères alignés sur les maladies de
// services/epidemiological-surveillance-ht.case_reports.disease.
func demoCatalog() []domain.DiseaseInfo {
	return []domain.DiseaseInfo{
		{Code: "CHOLERA", Name: "Choléra", Transmission: "WATERBORNE", RefCases14d: 20},
		{Code: "MALARIA", Name: "Paludisme", Transmission: "VECTOR_BORNE", RefCases14d: 50},
		{Code: "DENGUE", Name: "Dengue", Transmission: "VECTOR_BORNE", RefCases14d: 30},
	}
}

// POC 1 — Quartier CRITIQUE : éruption de choléra (32 cas > repère 20 → Epi 1,0)
// en saison des pluies (×1,0), forte pollution (0,8) et pression vectorielle 0,9.
// Epi = min(32/20, 1) = 1,0 · Env = 0,5·0,8 + 0,3·0,6 + 0,2·0,5 = 0,68
// HRI = 100 × (0,40·1,0 + 0,25·0,68 + 0,20·0,9 + 0,15·1,0) = 90,0 → CRITIQUE
func TestPOC_HRICritique(t *testing.T) {
	in := domain.HRIInput{
		ZoneCode: "PAP-VV07",
		Season:   domain.SeasonRainy,
		Env: domain.EnvProfile{
			PollutionIndex:    0.8,
			WaterDeficit:      0.6,
			SanitationDeficit: 0.5,
			VectorIndex:       0.9,
		},
		Observations: []domain.EpiObservation{
			{DiseaseCode: "CHOLERA", Cases: 32, ReportedAt: pocNow.Add(-48 * time.Hour)},
		},
		Catalog: demoCatalog(),
		Now:     pocNow,
	}
	res, err := ComputeHRI(in)
	if err != nil {
		t.Fatalf("ComputeHRI: %v", err)
	}
	if res.Band != domain.BandCritique {
		t.Errorf("bande = %q, attendu CRITIQUE", res.Band)
	}
	approx(t, res.HRI, 90.0, 0.005)
	approx(t, res.EpiComponent, 1.0, 0.001)
	approx(t, res.EnvComponent, 0.68, 0.001)
	approx(t, res.VectorComponent, 0.9, 0.001)
	approx(t, res.SeasonComponent, 1.0, 0.001)
}

// POC 2 — Quartier ELEVE : pic de choléra contenu (12 cas / repère 20 → Epi 0,6),
// environnement dégradé (Env 0,45), saison sèche (×0,85).
// HRI = 100 × (0,40·0,6 + 0,25·0,45 + 0,20·0,5 + 0,15·0,85) = 58,0 → ELEVE
func TestPOC_HRIEleve(t *testing.T) {
	in := domain.HRIInput{
		ZoneCode: "PAP-VV07",
		Season:   domain.SeasonDry,
		Env: domain.EnvProfile{
			PollutionIndex:    0.5,
			WaterDeficit:      0.4,
			SanitationDeficit: 0.4,
			VectorIndex:       0.5,
		},
		Observations: []domain.EpiObservation{
			{DiseaseCode: "CHOLERA", Cases: 12, ReportedAt: pocNow.Add(-24 * time.Hour)},
		},
		Catalog: demoCatalog(),
		Now:     pocNow,
	}
	res, err := ComputeHRI(in)
	if err != nil {
		t.Fatalf("ComputeHRI: %v", err)
	}
	if res.Band != domain.BandEleve {
		t.Errorf("bande = %q, attendu ELEVE", res.Band)
	}
	approx(t, res.HRI, 58.0, 0.005)
	approx(t, res.EpiComponent, 0.6, 0.001)
	approx(t, res.EnvComponent, 0.45, 0.001)
	approx(t, res.SeasonComponent, 0.85, 0.001)
}

// POC 3 — Quartier FAIBLE : aucun cas, environnement sain, saison hivernale
// (×0,4). HRI = 100 × (0 + 0,25·0,17 + 0,20·0,2 + 0,15·0,4) = 14,25 → FAIBLE
func TestPOC_HRIFaible(t *testing.T) {
	in := domain.HRIInput{
		ZoneCode: "PAP-VV07",
		Season:   domain.SeasonWinter,
		Env: domain.EnvProfile{
			PollutionIndex:    0.2,
			WaterDeficit:      0.1,
			SanitationDeficit: 0.2,
			VectorIndex:       0.2,
		},
		Observations: nil,
		Catalog:      demoCatalog(),
		Now:          pocNow,
	}
	res, err := ComputeHRI(in)
	if err != nil {
		t.Fatalf("ComputeHRI: %v", err)
	}
	if res.Band != domain.BandFaible {
		t.Errorf("bande = %q, attendu FAIBLE", res.Band)
	}
	approx(t, res.HRI, 14.25, 0.005)
	approx(t, res.EpiComponent, 0.0, 0.001)
	approx(t, res.EnvComponent, 0.17, 0.001)
	approx(t, res.SeasonComponent, 0.4, 0.001)
}

// POC 4 — Fenêtre glissante de 14 jours : seuls les cas récents comptent.
// 10 cas (J-13) + 30 cas (J-15, hors fenêtre) + 5 cas à J-14 pile (strictement
// exclus, miroir du `reported_at > NOW() - 14 days`) → Epi = 10/20 = 0,5.
func TestPOC_FenetreGlissante14Jours(t *testing.T) {
	in := domain.HRIInput{
		ZoneCode: "PAP-VV07",
		Season:   domain.SeasonRainy,
		Env:      domain.EnvProfile{},
		Observations: []domain.EpiObservation{
			{DiseaseCode: "CHOLERA", Cases: 10, ReportedAt: pocNow.Add(-13 * 24 * time.Hour)},
			{DiseaseCode: "CHOLERA", Cases: 30, ReportedAt: pocNow.Add(-15 * 24 * time.Hour)},
			{DiseaseCode: "CHOLERA", Cases: 5, ReportedAt: pocNow.Add(-domain.WindowEpi)},
			// Maladie hors catalogue : ignorée (miroir du JOIN SQL).
			{DiseaseCode: "MEASLES", Cases: 99, ReportedAt: pocNow.Add(-1 * time.Hour)},
		},
		Catalog: demoCatalog(),
		Now:     pocNow,
	}
	res, err := ComputeHRI(in)
	if err != nil {
		t.Fatalf("ComputeHRI: %v", err)
	}
	approx(t, res.EpiComponent, 0.5, 0.001)
}

// POC 5 — Snapshot d'audit : le payload JSONB de health_risk_snapshot
// porte bien l'indice, la bande et les 4 composantes (preuve d'audit machine).
func TestPOC_SnapshotPayload(t *testing.T) {
	in := domain.HRIInput{
		ZoneCode: "PAP-VV07",
		Season:   domain.SeasonRainy,
		Env: domain.EnvProfile{
			PollutionIndex: 0.8, WaterDeficit: 0.6,
			SanitationDeficit: 0.5, VectorIndex: 0.9,
		},
		Observations: []domain.EpiObservation{{DiseaseCode: "CHOLERA", Cases: 32, ReportedAt: pocNow.Add(-48 * time.Hour)}},
		Catalog:      demoCatalog(),
		Now:          pocNow,
	}
	res, err := ComputeHRI(in)
	if err != nil {
		t.Fatalf("ComputeHRI: %v", err)
	}
	payload := SnapshotPayload(res)
	if payload["hri"] != res.HRI || payload["band"] != res.Band {
		t.Errorf("payload hri/band = %v/%v, attendu %v/%q", payload["hri"], payload["band"], res.HRI, res.Band)
	}
	comps, ok := payload["components"].(map[string]float64)
	if !ok {
		t.Fatalf("payload.components absent ou de mauvais type")
	}
	approx(t, comps["epi"], 1.0, 0.001)
	approx(t, comps["vector"], 0.9, 0.001)
}

// POC 6 — Contrats de validation de la couche service (renfort Go).
func TestValidationEntrees(t *testing.T) {
	base := domain.HRIInput{ZoneCode: "PAP-VV07", Season: domain.SeasonRainy, Now: pocNow, Catalog: demoCatalog()}

	if _, err := ComputeHRI(domain.HRIInput{Season: domain.SeasonRainy, Now: pocNow}); err == nil {
		t.Error("zone vide : erreur attendue")
	}
	if _, err := ComputeHRI(domain.HRIInput{ZoneCode: "X", Season: "MONSOON", Now: pocNow}); err == nil {
		t.Error("saison inconnue : erreur attendue")
	}
	if _, err := ComputeHRI(domain.HRIInput{ZoneCode: "X", Season: domain.SeasonDry}); err == nil {
		t.Error("horloge nulle : erreur attendue")
	}
	neg := base
	neg.Observations = []domain.EpiObservation{{DiseaseCode: "CHOLERA", Cases: -1, ReportedAt: pocNow}}
	if _, err := ComputeHRI(neg); err == nil {
		t.Error("cas négatifs : erreur attendue")
	}
	badRef := base
	badRef.Catalog = []domain.DiseaseInfo{{Code: "CHOLERA", RefCases14d: 0}}
	if _, err := ComputeHRI(badRef); err == nil {
		t.Error("repère non borné : erreur attendue")
	}
}
