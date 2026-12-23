// Command eco-social-svc : moteur de l'axe 1 (ECO-SOCIAL_INDEX).
//
// Sans base de données, -poc lance le scénario de démonstration
// Port-au-Prince ; -json charge une zone depuis un fichier JSON
// (champs de domain.ZoneInput + "quartier_cases" facultatif).
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"

	"github.com/snisid/eco-social-svc/internal/domain"
	"github.com/snisid/eco-social-svc/internal/service"
)

func main() {
	poc := flag.Bool("poc", false, "scénario POC Port-au-Prince (sans base de données)")
	jsonFile := flag.String("json", "", "évaluer une zone depuis un fichier JSON")
	flag.Parse()

	svc := service.New()
	var (
		a   service.ZoneAssessment
		err error
	)

	switch {
	case *poc:
		in := domain.ZoneInput{
			ZoneCode:        "PAP-VV07",
			Commune:         "PORT-AU-PRINCE",
			Departement:     "OUEST",
			PopulationEst:   85000,
			PovertyRate:     0.6,
			CrimeCases365d:  42,
			AvgCaseSeverity: 4.2,
		}
		a, err = svc.Assess(in, []float64{14, 9, 7, 6, 4, 2})

	case *jsonFile != "":
		var raw struct {
			domain.ZoneInput
			QuartierCases []float64 `json:"quartier_cases"`
		}
		data, rerr := os.ReadFile(*jsonFile)
		if rerr != nil {
			log.Fatalf("lecture %s : %v", *jsonFile, rerr)
		}
		if uerr := json.Unmarshal(data, &raw); uerr != nil {
			log.Fatalf("JSON invalide : %v", uerr)
		}
		a, err = svc.Assess(raw.ZoneInput, raw.QuartierCases)

	default:
		flag.Usage()
		os.Exit(2)
	}

	if err != nil {
		log.Fatal(err)
	}
	out, _ := json.MarshalIndent(a, "", "  ")
	fmt.Println(string(out))
}
