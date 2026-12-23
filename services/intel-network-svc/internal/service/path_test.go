// Tests POC — axe 4 INTELLIGENCE_NETWORK.
// Chaque cas est recalculé à la main depuis les définitions SQL 020 pour
// prouver la concordance du miroir Go (double exécution auditable).
package service

import (
	"testing"

	"github.com/snisid/intel-network-svc/internal/domain"
)

// Réseau de démonstration : 5 personnes + liens criminalisés.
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
		// arête parallèle P1–P2 (faible) : la déduplication doit retenir 0.9
		{EdgeID: "E2", SourceNodeID: "P1", TargetNodeID: "P2", RelationType: "COMMUNICATION", Confidence: 0.4, Frequency: 3, CriminalityScore: 0.7, EvidenceModule: "snisid_social_medias"},
		{EdgeID: "E3", SourceNodeID: "P2", TargetNodeID: "P3", RelationType: "TRANSACTION", Confidence: 0.8, Frequency: 7, CriminalityScore: 0.6, EvidenceModule: "counterintel-ht"},
		{EdgeID: "E4", SourceNodeID: "P3", TargetNodeID: "P4", RelationType: "ASSOCIATION", Confidence: 0.7, Frequency: 2, CriminalityScore: 0.55, EvidenceModule: "snisid_eco_social"},
		// lien direct P1–P4 NON criminalisé (0.2) : invisible si criminal_only
		{EdgeID: "E5", SourceNodeID: "P1", TargetNodeID: "P4", RelationType: "ASSOCIATION", Confidence: 0.3, Frequency: 1, CriminalityScore: 0.2, EvidenceModule: "snisid_social_medias"},
		{EdgeID: "E6", SourceNodeID: "P1", TargetNodeID: "P5", RelationType: "KIN", Confidence: 0.95, Frequency: 40, CriminalityScore: 0.1, EvidenceModule: "snisid_social_medias"},
		{EdgeID: "E7", SourceNodeID: "P5", TargetNodeID: "P4", RelationType: "ASSOCIATION", Confidence: 0.6, Frequency: 5, CriminalityScore: 0.7, EvidenceModule: "counterintel-ht"},
	}
}

// TestPOC_CriminalOnly : P1→P4 en liens criminalisés uniquement.
// Chemin retenu : P1→P2→P3→P4 (3 sauts), goulot = LEAST(0.9,0.8,0.7) = 0.7.
func TestPOC_CriminalOnly(t *testing.T) {
	res, err := ComputeShortestPath(Input{
		Nodes: demoNetwork(), Edges: demoEdges(),
		From: "P1", To: "P4", CriminalOnly: true,
	})
	if err != nil {
		t.Fatalf("erreur inattendue : %v", err)
	}
	if !res.Found {
		t.Fatalf("chemin attendu")
	}
	want := []string{"P1", "P2", "P3", "P4"}
	if len(res.Path) != len(want) {
		t.Fatalf("path = %v, attendu %v", res.Path, want)
	}
	for i := range want {
		if res.Path[i] != want[i] {
			t.Fatalf("path[%d] = %s, attendu %s", i, res.Path[i], want[i])
		}
	}
	if res.Hops != 3 {
		t.Errorf("hops = %d, attendu 3", res.Hops)
	}
	if res.MinConfidence != 0.7 {
		t.Errorf("min_confidence = %v, attendu 0.7 (goulot LEAST)", res.MinConfidence)
	}
}

// TestPOC_DirectPath : sans filtre criminalisé, le chemin direct P1→P4
// (1 saut, conf 0.3) bat la route de 3 sauts.
func TestPOC_DirectPath(t *testing.T) {
	res, err := ComputeShortestPath(Input{
		Nodes: demoNetwork(), Edges: demoEdges(),
		From: "P1", To: "P4", CriminalOnly: false,
	})
	if err != nil {
		t.Fatalf("erreur inattendue : %v", err)
	}
	if !res.Found || res.Hops != 1 {
		t.Fatalf("chemin direct 1 saut attendu, obtenu %+v", res)
	}
	if res.MinConfidence != 0.3 {
		t.Errorf("min_confidence = %v, attendu 0.3", res.MinConfidence)
	}
}

// TestPOC_Dedup : l'arête parallèle P1–P2 (conf 0.4) doit être ignorée au
// profit de la plus forte (0.9) — le goulot reste 0.7, pas 0.4.
func TestPOC_DedupKeepsStrongestEdge(t *testing.T) {
	res, _ := ComputeShortestPath(Input{
		Nodes: demoNetwork(), Edges: demoEdges(),
		From: "P1", To: "P3", CriminalOnly: true,
	})
	// P1→P2 (0.9 après dédup) → P3 (0.8) : goulot = 0.8
	if res.MinConfidence != 0.8 {
		t.Errorf("min_confidence = %v, attendu 0.8 (déduplication max)", res.MinConfidence)
	}
}

// TestPOC_NoPath : aucune route criminalisée de P1 vers un nœud isolé.
func TestPOC_NoPath(t *testing.T) {
	res, err := ComputeShortestPath(Input{
		Nodes: demoNetwork(),
		Edges: []domain.Edge{{
			EdgeID: "E8", SourceNodeID: "P5", TargetNodeID: "P4",
			RelationType: "ASSOCIATION", Confidence: 0.6, CriminalityScore: 0.7,
		}},
		From: "P1", To: "P2", CriminalOnly: true,
	})
	if err != nil {
		t.Fatalf("erreur inattendue : %v", err)
	}
	if res.Found {
		t.Fatalf("pas de chemin attendu, obtenu %+v", res)
	}
}

// TestPOC_DepthBound : profondeur bornée — P1→P5 en criminal_only exige
// 5 nœuds ; maxDepth=2 nœuds interdit la route → non trouvé.
func TestPOC_DepthBound(t *testing.T) {
	strict, _ := ComputeShortestPath(Input{
		Nodes: demoNetwork(), Edges: demoEdges(),
		From: "P1", To: "P5", MaxDepth: 2, CriminalOnly: true,
	})
	if strict.Found {
		t.Fatalf("maxDepth=2 doit interdire P1→P5, obtenu %+v", strict)
	}
	free, _ := ComputeShortestPath(Input{
		Nodes: demoNetwork(), Edges: demoEdges(),
		From: "P1", To: "P5", CriminalOnly: true,
	})
	// P1→P2→P3→P4→P5 : goulot = LEAST(0.9,0.8,0.7,0.6) = 0.6
	if !free.Found || free.Hops != 4 || free.MinConfidence != 0.6 {
		t.Fatalf("route complète attendue (4 sauts, goulot 0.6), obtenu %+v", free)
	}
}

// TestPOC_Lexicographic : deux chemins de même longueur ; le plus petit au
// sens lexicographique est retenu (déterminisme d'audit, miroir MIN(path)).
func TestPOC_Lexicographic(t *testing.T) {
	nodes := []domain.Node{
		{NodeID: "A"}, {NodeID: "B"}, {NodeID: "C"}, {NodeID: "D"},
	}
	edges := []domain.Edge{
		{EdgeID: "e1", SourceNodeID: "A", TargetNodeID: "B", Confidence: 0.9, CriminalityScore: 0.9},
		{EdgeID: "e2", SourceNodeID: "A", TargetNodeID: "C", Confidence: 0.5, CriminalityScore: 0.9},
		{EdgeID: "e3", SourceNodeID: "B", TargetNodeID: "D", Confidence: 0.8, CriminalityScore: 0.9},
		{EdgeID: "e4", SourceNodeID: "C", TargetNodeID: "D", Confidence: 0.95, CriminalityScore: 0.9},
	}
	res, _ := ComputeShortestPath(Input{
		Nodes: nodes, Edges: edges,
		From: "A", To: "D", CriminalOnly: true,
	})
	// [A B D] < [A C D] ; goulot = 0.8
	if res.Hops != 2 || res.MinConfidence != 0.8 {
		t.Fatalf("attendu [A B D] goulot 0.8, obtenu %+v", res)
	}
	for i, want := range []string{"A", "B", "D"} {
		if res.Path[i] != want {
			t.Fatalf("path[%d] = %s, attendu %s", i, res.Path[i], want)
		}
	}
}

// TestPOC_Snapshot : la charge d'audit contient bien les 6 clés du
// JSONB snisid_intel_net.intel_net_snapshot.payload.
func TestPOC_Snapshot(t *testing.T) {
	res, _ := ComputeShortestPath(Input{
		Nodes: demoNetwork(), Edges: demoEdges(),
		From: "P1", To: "P4", CriminalOnly: true,
	})
	payload := SnapshotPayload(res)
	for _, k := range []string{"found", "hops", "path", "min_confidence", "criminal_only", "max_depth"} {
		if _, ok := payload[k]; !ok {
			t.Errorf("clé d'audit manquante : %s", k)
		}
	}
}

// TestValidationEntrees : préconditions du service.
func TestValidationEntrees(t *testing.T) {
	cases := []struct {
		name string
		in   Input
		want error
	}{
		{"réseau vide", Input{From: "P1", To: "P2"}, ErrEmptyNetwork},
		{"origine manquante", Input{Nodes: demoNetwork(), To: "P2"}, ErrMissingFrom},
		{"cible manquante", Input{Nodes: demoNetwork(), From: "P1"}, ErrMissingTo},
		{"nœud inconnu", Input{Nodes: demoNetwork(), Edges: demoEdges(), From: "P1", To: "ZZ"}, ErrUnknownNode},
		{"arête auto", Input{Nodes: demoNetwork(), Edges: []domain.Edge{
			{SourceNodeID: "P1", TargetNodeID: "P1", Confidence: 0.9, CriminalityScore: 0.9}}, From: "P1", To: "P2"}, ErrBadEdge},
		{"confiance hors bornes", Input{Nodes: demoNetwork(), Edges: []domain.Edge{
			{SourceNodeID: "P1", TargetNodeID: "P2", Confidence: 1.5, CriminalityScore: 0.9}}, From: "P1", To: "P2"}, ErrBadEdge},
	}
	for _, c := range cases {
		_, err := ComputeShortestPath(c.in)
		if err != c.want {
			t.Errorf("%s : err = %v, attendu %v", c.name, err, c.want)
		}
	}
}
