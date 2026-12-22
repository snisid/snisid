// Commande POC du module axe 6 — « SNISID Risk Score Proactif ».
// Miroir exécutable de la fonction SQL snisid_risk.predict_zone_risk
// (migration 022) : prédit le niveau de risque d'une zone sur 72 h
// (Faible/Moyen/Élevé/Critique = LOW/MEDIUM/HIGH/CRITICAL) et le niveau
// d'accès requis pour ses jeux de données (pont axe 5).
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/snisid/risk-score-svc/internal/domain"
	"github.com/snisid/risk-score-svc/internal/service"
)

// demoNow : horloge figée du POC (2026-12-22 09:00 UTC).
var demoNow = time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)

// demoEvents : flux d'événements de démonstration, produits par les modules
// sources des axes 1 à 4 (documente les ponts d'intégration).
func demoEvents() []domain.Event {
	return []domain.Event{
		// Z-ALPES-01 : vague épidémique récente + intrusion cyber détectée.
		{ZoneID: "Z-ALPES-01", Factor: domain.FactorEpidemic, OccurredAt: demoNow.Add(-2 * time.Hour), Severity: 0.90, SourceModule: "epidemic-tracker-svc"},
		{ZoneID: "Z-ALPES-01", Factor: domain.FactorCyber, OccurredAt: demoNow.Add(-24 * time.Hour), Severity: 0.50, SourceModule: "intel-network-svc"},
		{ZoneID: "Z-ALPES-01", Factor: domain.FactorInfrastructure, OccurredAt: demoNow.Add(-48 * time.Hour), Severity: 0.30, SourceModule: "infra-security-svc"},

		// Z-DELTA-02 : fragilité socio-économique modérée, signal récent.
		{ZoneID: "Z-DELTA-02", Factor: domain.FactorSocioeconomic, OccurredAt: demoNow.Add(-6 * time.Hour), Severity: 0.60, SourceModule: "eco-social-index"},

		// Z-CORE-03 : zone calme — aucun événement dans la fenêtre.
		// (pas de ligne : la prédiction reste LOW par construction)

		// Z-SECTOR-04 : signal de menace terroriste plein, très récent.
		{ZoneID: "Z-SECTOR-04", Factor: domain.FactorTerror, OccurredAt: demoNow.Add(-5 * time.Hour), Severity: 1.00, SourceModule: "intel-network-svc"},
	}
}

// pocReport : forme JSON de sortie du POC (une entrée par scénario).
type pocReport struct {
	Scenarios []scenarioResult `json:"scenarios"`
	Journal   string           `json:"journal"`
}

type scenarioResult struct {
	Zone           string                 `json:"zone"`
	HorizonHours   int                    `json:"horizon_hours"`
	TotalScore     float64                `json:"total_score"`
	Level          string                 `json:"level"`
	EventCount     int                    `json:"event_count"`
	RequiredAccess string                 `json:"required_access"` // pont axe 5
	Breakdown      map[string]float64     `json:"factors_breakdown"`
}

// runPOC : quatre scénarios couvrant les quatre niveaux + journal.
func runPOC() {
	store := service.MemoryStore{WeightTable: domain.DefaultWeights(), AllEvents: demoEvents()}
	svc := service.New(store, demoNow)

	scenarios := []struct {
		zone    string
		horizon int
	}{
		{"Z-ALPES-01", 72},  // HIGH (mix épidémie + cyber + infra)
		{"Z-DELTA-02", 72},  // MEDIUM (socio-économique)
		{"Z-CORE-03", 72},   // LOW (aucun événement)
		{"Z-SECTOR-04", 72}, // CRITICAL (menace terroriste)
		{"Z-ALPES-01", 96},  // horizon étendu : même zone, plus d'histoire
	}

	rep := pocReport{}
	snap := &service.Snapshot{}
	for _, sc := range scenarios {
		pred, err := svc.Predict(sc.zone, sc.horizon)
		if err != nil {
			fmt.Fprintf(os.Stderr, "erreur scénario %s : %v\n", sc.zone, err)
			os.Exit(1)
		}
		snap.Record(pred)
		breakdown := make(map[string]float64, len(pred.FactorsBreakdown))
		for f, s := range pred.FactorsBreakdown {
			breakdown[string(f)] = s
		}
		rep.Scenarios = append(rep.Scenarios, scenarioResult{
			Zone:           pred.ZoneID,
			HorizonHours:   pred.HorizonHours,
			TotalScore:     pred.TotalScore,
			Level:          string(pred.Level),
			EventCount:     pred.EventCount,
			RequiredAccess: service.RequiredAccessLevel(pred),
			Breakdown:      breakdown,
		})
	}
	rep.Journal = snap.String()

	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(rep)
}

func main() {
	poc := flag.Bool("poc", false, "exécute le POC (4 niveaux + journal d'instantanés)")
	zone := flag.String("zone", "", "zone à prédire (sans -poc)")
	horizon := flag.Int("horizon", 72, "horizon de prédiction en heures (défaut 72)")
	flag.Parse()

	if *poc {
		runPOC()
		return
	}

	store := service.MemoryStore{WeightTable: domain.DefaultWeights(), AllEvents: demoEvents()}
	svc := service.New(store, demoNow)
	if *zone == "" {
		fmt.Fprintln(os.Stderr, "usage : -poc   ou   -zone <ID> [-horizon <h>]")
		os.Exit(2)
	}
	pred, err := svc.Predict(*zone, *horizon)
	if err != nil {
		fmt.Fprintf(os.Stderr, "prédiction %q : %v\n", *zone, err)
		os.Exit(1)
	}
	out, _ := json.MarshalIndent(pred, "", "  ")
	fmt.Printf("%s\n", out)
	fmt.Printf("niveau d'accès requis (axe 5) : %s\n", service.RequiredAccessLevel(pred))
}
