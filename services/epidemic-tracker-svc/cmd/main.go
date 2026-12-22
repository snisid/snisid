// Commande epidemic-tracker-svc — entrée CLI du module EPIDEMIC_TRACKER (axe 3).
//
// Usage :
//
//	epidemic-tracker-svc -poc                 # exécute les scénarios POC, sortie JSON
//	epidemic-tracker-svc -zone PAP-VV07 -season RAINY
//	                                           # HRI d'un scénario de démonstration
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/snisid/epidemic-tracker-svc/internal/domain"
	"github.com/snisid/epidemic-tracker-svc/internal/service"
)

func main() {
	poc := flag.Bool("poc", false, "exécute les scénarios de preuve (POC) et sort un rapport JSON")
	zone := flag.String("zone", "PAP-VV07", "code du quartier (clé de snisid_eco_social.zone_registry)")
	season := flag.String("season", "RAINY", "saison de référence (DRY|RAINY|SPRING|WINTER)")
	flag.Parse()

	if *poc {
		now := time.Date(2026, 12, 21, 8, 0, 0, 0, time.UTC)
		catalog := []domain.DiseaseInfo{
			{Code: "CHOLERA", Name: "Choléra", Transmission: "WATERBORNE", RefCases14d: 20},
			{Code: "MALARIA", Name: "Paludisme", Transmission: "VECTOR_BORNE", RefCases14d: 50},
			{Code: "DENGUE", Name: "Dengue", Transmission: "VECTOR_BORNE", RefCases14d: 30},
		}
		scenarios := []struct {
			Libelle string
			Entree  domain.HRIInput
		}{
			{
				Libelle: "quartier_critique_eruption_cholera",
				Entree: domain.HRIInput{
					ZoneCode: *zone,
					Season:   domain.SeasonRainy,
					Env:      domain.EnvProfile{PollutionIndex: 0.8, WaterDeficit: 0.6, SanitationDeficit: 0.5, VectorIndex: 0.9},
					Observations: []domain.EpiObservation{
						{DiseaseCode: "CHOLERA", Cases: 32, ReportedAt: now.Add(-48 * time.Hour)},
					},
					Catalog: catalog,
					Now:     now,
				},
			},
			{
				Libelle: "quartier_eleve_pic_contenu",
				Entree: domain.HRIInput{
					ZoneCode: *zone,
					Season:   domain.SeasonDry,
					Env:      domain.EnvProfile{PollutionIndex: 0.5, WaterDeficit: 0.4, SanitationDeficit: 0.4, VectorIndex: 0.5},
					Observations: []domain.EpiObservation{
						{DiseaseCode: "CHOLERA", Cases: 12, ReportedAt: now.Add(-24 * time.Hour)},
					},
					Catalog: catalog,
					Now:     now,
				},
			},
			{
				Libelle: "quartier_faible_hiver_sain",
				Entree: domain.HRIInput{
					ZoneCode: *zone,
					Season:   domain.SeasonWinter,
					Env:      domain.EnvProfile{PollutionIndex: 0.2, WaterDeficit: 0.1, SanitationDeficit: 0.2, VectorIndex: 0.2},
					Catalog:  catalog,
					Now:      now,
				},
			},
		}

		type demo struct {
			Scenario string             `json:"scenario"`
			Res      domain.HRIResult   `json:"result"`
			Snapshot map[string]any     `json:"snapshot_payload"`
		}
		out := make([]demo, 0, len(scenarios))
		for _, sc := range scenarios {
			res, err := service.ComputeHRI(sc.Entree)
			if err != nil {
				fmt.Fprintf(os.Stderr, "POC %s : %v\n", sc.Libelle, err)
				os.Exit(1)
			}
			out = append(out, demo{Scenario: sc.Libelle, Res: res, Snapshot: service.SnapshotPayload(res)})
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		enc.SetEscapeHTML(false)
		if err := enc.Encode(out); err != nil {
			fmt.Fprintf(os.Stderr, "erreur encodage JSON : %v\n", err)
			os.Exit(1)
		}
		return
	}

	in := domain.HRIInput{
		ZoneCode: *zone,
		Season:   *season,
		Now:      time.Now(),
	}
	res, err := service.ComputeHRI(in)
	if err != nil {
		fmt.Fprintf(os.Stderr, "HRI : %v\n", err)
		os.Exit(1)
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(map[string]any{"result": res, "snapshot": service.SnapshotPayload(res)}); err != nil {
		fmt.Fprintf(os.Stderr, "erreur encodage JSON : %v\n", err)
		os.Exit(1)
	}
}
