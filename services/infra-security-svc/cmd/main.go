// Command infra-security-svc : moteur de l'axe 2 (INFRASTRUCTURE_SECURITY).
//
// -poc  : simulation de démonstration SIMULATE_FAILURE(P-GEN1) sans base.
// -asset X [-zone Z] : simulation pour un actif (le graphe POC par défaut,
//                      ou le graphe JSON passé via -graph).
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"

	"github.com/snisid/infra-security-svc/internal/domain"
	"github.com/snisid/infra-security-svc/internal/service"
)

func main() {
	poc := flag.Bool("poc", false, "scénario POC SIMULATE_FAILURE(P-GEN1)")
	asset := flag.String("asset", "", "actif défaillant (avec -graph)")
	zone := flag.String("zone", "", "zone d'impact optionnelle")
	graphFile := flag.String("graph", "", "fichier JSON du graphe {\"assets\":[…],\"edges\":[…]}")
	flag.Parse()

	var svc *service.Service
	var err error
	if *poc || *graphFile == "" {
		svc, err = service.New(pocAssets(), pocEdges())
	} else {
		var g struct {
			Assets []domain.Asset `json:"assets"`
			Edges  []domain.Edge  `json:"edges"`
		}
		data, rerr := os.ReadFile(*graphFile)
		if rerr != nil {
			log.Fatalf("lecture %s : %v", *graphFile, rerr)
		}
		if uerr := json.Unmarshal(data, &g); uerr != nil {
			log.Fatalf("JSON invalide : %v", uerr)
		}
		svc, err = service.New(g.Assets, g.Edges)
	}
	if err != nil {
		log.Fatal(err)
	}

	target := *asset
	if *poc || target == "" {
		target = "P-GEN1"
	}
	res, err := svc.SimulateFailure(target, *zone)
	if err != nil {
		log.Fatal(err)
	}
	out, _ := json.MarshalIndent(res, "", "  ")
	fmt.Println(string(out))
}

func pocAssets() []domain.Asset {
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

func pocEdges() []domain.Edge {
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
