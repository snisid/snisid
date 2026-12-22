package service

import (
	"testing"

	"github.com/snisid/eco-social-svc/internal/domain"
)

// POC (axe 1, preuve « c » du mandat) : associer un taux de pauvreté 0,6 à
// une zone de forte criminalité de Port-au-Prince (département OUEST) et
// vérifier que le moteur produit un indice cohérent et bandé ELEVE.
//
// Scénario :
//   population   85 000 habitants
//   pauvreté     0,60
//   dossiers     42 sur 365 j, sévérité moyenne 4,2 / 5
//   répartition  [14, 9, 7, 6, 4, 2] dossiers par quartier (Gini sécurité ≈ 0,3016)
//
// Attendu (miroir des fonctions SQL) :
//   crime_norm = min(1, (42/85000·100000)/100 · 4,2/5) ≈ 0,4151
//   IPC        = 0,6 × (0,5 + 0,5·0,4151)                ≈ 0,4245
//   indice     = 100 × (0,45·0,6 + 0,35·0,4151 + 0,20·0,3016) ≈ 47,56 → ELEVE
func TestPOC_PortAuPrince_ZoneDeForteCriminalite(t *testing.T) {
	svc := New()
	in := domain.ZoneInput{
		ZoneCode:        "PAP-VV07",
		Commune:         "PORT-AU-PRINCE",
		Departement:     "OUEST",
		PopulationEst:   85000,
		PovertyRate:     0.6,
		CrimeCases365d:  42,
		AvgCaseSeverity: 4.2,
	}
	a, err := svc.Assess(in, []float64{14, 9, 7, 6, 4, 2})
	if err != nil {
		t.Fatal(err)
	}

	if got := a.SecurityGini; got < 0.30 || got > 0.31 {
		t.Fatalf("Gini sécurité = %v, attendu ≈ 0,3016 (76/252)", got)
	}
	if got := a.IPC; got < 0.4245-1e-4 || got > 0.4245+1e-4 {
		t.Fatalf("IPC = %v, attendu 0,4245", got)
	}
	if got := a.SocioSecIndex; got < 47.55 || got > 47.57 {
		t.Fatalf("indice = %v, attendu 47,56", got)
	}
	if a.RiskBand != domain.BandEleve {
		t.Fatalf("bande = %s, attendu %s", a.RiskBand, domain.BandEleve)
	}
	t.Logf("POC Port-au-Prince : indice=%.2f ipc=%.4f crime_norm=%.4f gini_sec=%.4f bande=%s",
		a.SocioSecIndex, a.IPC, a.CrimeNorm, a.SecurityGini, a.RiskBand)
}

// Contraste : zone stable à faible pression — doit rester FAIBLE.
func TestPOC_ZoneStable_BandeFaible(t *testing.T) {
	svc := New()
	in := domain.ZoneInput{
		ZoneCode:        "CAP-03",
		Commune:         "CAPTIERE",
		Departement:     "CENTRE",
		PopulationEst:   120000,
		PovertyRate:     0.15,
		CrimeCases365d:  6,
		AvgCaseSeverity: 2.1,
	}
	a, err := svc.Assess(in, []float64{3, 1, 1})
	if err != nil {
		t.Fatal(err)
	}
	if got := a.SocioSecIndex; got < 12.81 || got > 12.83 {
		t.Fatalf("indice = %v, attendu ≈ 12,82", got)
	}
	if a.RiskBand != domain.BandFaible {
		t.Fatalf("bande = %s, attendu %s", a.RiskBand, domain.BandFaible)
	}
	t.Logf("POC zone stable : indice=%.2f bande=%s", a.SocioSecIndex, a.RiskBand)
}

// Bornes : saturation du composite et absence totale de signal.
func TestBornesIndices(t *testing.T) {
	svc := New()

	saturé, err := svc.Assess(domain.ZoneInput{
		ZoneCode: "X-1", PopulationEst: 100000, PovertyRate: 1.0,
		CrimeCases365d: 120, AvgCaseSeverity: 5, SecurityGini: 1,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if saturé.SocioSecIndex != 100 || saturé.RiskBand != domain.BandCritique {
		t.Fatalf("cas saturé : indice=%v bande=%s, attendu 100/CRITIQUE",
			saturé.SocioSecIndex, saturé.RiskBand)
	}

	silencieux, err := svc.Assess(domain.ZoneInput{
		ZoneCode: "X-2", PopulationEst: 100000,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if silencieux.SocioSecIndex != 0 || silencieux.RiskBand != domain.BandFaible {
		t.Fatalf("cas nul : indice=%v bande=%s, attendu 0/FAIBLE",
			silencieux.SocioSecIndex, silencieux.RiskBand)
	}
}

// Cas limites du Gini : vide, uniforme, négatif (erreur).
func TestGiniCasLimites(t *testing.T) {
	if g, err := domain.Gini(nil); g != 0 || err != nil {
		t.Fatalf("Gini(vide) = %v, %v — attendu 0/nil", g, err)
	}
	if g, err := domain.Gini([]float64{5, 5, 5}); g != 0 || err != nil {
		t.Fatalf("Gini(uniforme) = %v, %v — attendu 0/nil", g, err)
	}
	if _, err := domain.Gini([]float64{1, -1}); err == nil {
		t.Fatal("Gini(valeur négative) — erreur attendue")
	}
}
