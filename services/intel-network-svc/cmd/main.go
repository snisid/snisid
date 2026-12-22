// Commande intel-network-svc — axe 4 INTELLIGENCE_NETWORK.
// Usage:
//   go run ./cmd -poc                     # exécution des scénarios POC (démo)
//   go run ./cmd -from P1 -to P4          # chemin le plus court (graphe démo interne)
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"github.com/snisid/intel-network-svc/internal/domain"
	"github.com/snisid/intel-network-svc/internal/service"
)

func main() {
	poc := flag.Bool("poc", false, "exécuter les scénarios de démonstration POC")
	from := flag.String("from", "P1", "nœud d'origine")
	to := flag.String("to", "P4", "nœud cible")
	criminalOnly := flag.Bool("criminal-only", true, "rester sur les liens criminalisés (seuil 0.5)")
	maxDepth := flag.Int("max-depth", domain.DefaultMaxDepth, "profondeur maximale (nombre de nœuds)")
	flag.Parse()

	if *poc {
		runPOC()
		return
	}

	nodes, edges := demoNetwork(), demoEdges()
	in := service.Input{
		Nodes: nodes, Edges: edges,
		From: *from, To: *to,
		MaxDepth: *maxDepth, CriminalOnly: *criminalOnly,
	}
	res, err := service.ComputeShortestPath(in)
	if err != nil {
		fail(res, err)
	}
	printResult(in.From, in.To, res)
}

func demoNetwork() []domain.Node {
	return []domain.Node{
		{NodeID: "P1", EntityType: domain.EntityTypePerson, Label: "P1"},
		{NodeID: "P2", EntityType: domain.EntityTypePerson, Label: "P2"},
		{NodeID: "P3", EntityType: domain.EntityTypePerson, Label: "P3"},
		{NodeID: "P4", EntityType: domain.EntityTypePerson, Label: "P4"},
		{NodeID: "P5", EntityType: domain.EntityTypePerson, Label: "P5"},
	}
}

func demoEdges() []domain.Edge {
	return []domain.Edge{
		{EdgeID: "E1", SourceNodeID: "P1", TargetNodeID: "P2", RelationType: "FINANCIAL", Confidence: 0.9, Frequency: 12, CriminalityScore: 0.8, EvidenceModule: "counterintel-ht"},
		{EdgeID: "E3", SourceNodeID: "P2", TargetNodeID: "P3", RelationType: "TRANSACTION", Confidence: 0.8, Frequency: 7, CriminalityScore: 0.6, EvidenceModule: "counterintel-ht"},
		{EdgeID: "E4", SourceNodeID: "P3", TargetNodeID: "P4", RelationType: "ASSOCIATION", Confidence: 0.7, Frequency: 2, CriminalityScore: 0.55, EvidenceModule: "snisid_eco_social"},
		{EdgeID: "E5", SourceNodeID: "P1", TargetNodeID: "P4", RelationType: "ASSOCIATION", Confidence: 0.3, Frequency: 1, CriminalityScore: 0.2, EvidenceModule: "snisid_social_medias"},
		{EdgeID: "E7", SourceNodeID: "P5", TargetNodeID: "P4", RelationType: "ASSOCIATION", Confidence: 0.6, Frequency: 5, CriminalityScore: 0.7, EvidenceModule: "counterintel-ht"},
	}
}

func runPOC() {
	nodes, edges := demoNetwork(), demoEdges()
	scenarios := []struct {
		name string
		in   service.Input
	}{
		{"liens criminalisés P1→P4", service.Input{Nodes: nodes, Edges: edges, From: "P1", To: "P4", CriminalOnly: true}},
		{"chemin direct P1→P4", service.Input{Nodes: nodes, Edges: edges, From: "P1", To: "P4", CriminalOnly: false}},
		{"route complète P1→P5", service.Input{Nodes: nodes, Edges: edges, From: "P1", To: "P5", CriminalOnly: true}},
	}
	out := map[string]interface{}{}
	for _, s := range scenarios {
		res, err := service.ComputeShortestPath(s.in)
		if err != nil {
			fail(res, err)
		}
		out[s.name] = map[string]interface{}{
			"result": res,
			"audit":  service.SnapshotPayload(res),
		}
	}
	data, _ := json.MarshalIndent(out, "", "  ")
	fmt.Println(string(data))
}

func printResult(from, to string, res domain.PathResult) {
	if !res.Found {
		fmt.Fprintf(os.Stderr, "pas de chemin trouvé de %q vers %q\n", from, to)
		os.Exit(2)
	}
	data, _ := json.MarshalIndent(map[string]interface{}{
		"result": res,
		"audit":  service.SnapshotPayload(res),
	}, "", "  ")
	fmt.Println(string(data))
}

func fail(res domain.PathResult, err error) {
	fmt.Fprintf(os.Stderr, "intel-network-svc: %v (résultat partiel : %+v)\n", err, res)
	os.Exit(1)
}
