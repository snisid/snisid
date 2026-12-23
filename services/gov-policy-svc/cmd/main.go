// Commande gov-policy-svc — axe 5 GOVERNANCE_POLICY.
// Usage:
//   go run ./cmd -poc                        # exécution des scénarios POC (démo)
//   go run ./cmd -data D1 -level 1          # arbitrage sur la politique démo interne
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/snisid/gov-policy-svc/internal/domain"
	"github.com/snisid/gov-policy-svc/internal/service"
)

var demoToday = time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)

func main() {
	poc := flag.Bool("poc", false, "exécuter les scénarios de démonstration POC")
	data := flag.String("data", "D1", "identifiant de données (data_id)")
	level := flag.Int("level", 1, "niveau d'accès requis (0=PUBLIC..5=TOP_SECRET)")
	requester := flag.String("requester", "P-GOV1", "demandeur (partner_key / AgencyID)")
	flag.Parse()

	if *poc {
		runPOC()
		return
	}

	policy := demoPolicy()
	req := domain.Request{DataID: *data, RequiredLevel: domain.AccessLevel(*level), Requester: *requester, Today: demoToday}
	decision, err := policy.Query(req)
	if err != nil {
		fmt.Fprintf(os.Stderr, "gov-policy-svc: %v\n", err)
		os.Exit(1)
	}
	var j service.Journal
	entry := j.Record(req, decision, demoToday)
	out, _ := json.MarshalIndent(map[string]interface{}{
		"decision": decision,
		"journal":  j.Entries(),
		"audit":    auditPayload(entry),
	}, "", "  ")
	fmt.Println(string(out))
}

func demoPolicy() service.Policy {
	return service.Policy{
		Data: []domain.GovData{
			{DataID: "D1", Dataset: "SNISID_SOCIAL", Classification: domain.LevelRestricted, OwnerModule: "snisid_social_medias", RecordCount: 5975},
			{DataID: "D2", Dataset: "SNISID_INTEL_NET", Classification: domain.LevelTopSecret, OwnerModule: "intel-network-svc", RecordCount: 12},
			{DataID: "D3", Dataset: "SNISID_ECO", Classification: domain.LevelInternal, OwnerModule: "eco-social-svc", RecordCount: 340},
		},
		MoUs: []domain.Mou{
			{MouKey: "M-GOV1", PartnerKey: "P-GOV1", PartnerAgency: "Agence nationale", AllowedLevel: domain.LevelTopSecret, LegalBasis: domain.BasisTreaty, PartnerStatus: domain.StatusActive, ValidUntil: demoToday.AddDate(0, 1, 1)},
			{MouKey: "M-GOV2", PartnerKey: "P-GOV1", PartnerAgency: "Agence nationale", AllowedLevel: domain.LevelConfidential, LegalBasis: domain.BasisMou, PartnerStatus: domain.StatusActive, ValidUntil: demoToday.AddDate(0, 0, 9)},
			{MouKey: "M-PRI1", PartnerKey: "P-PRIV1", PartnerAgency: "Partenaire privé", AllowedLevel: domain.LevelSecret, LegalBasis: domain.BasisResearch, PartnerStatus: domain.StatusActive, ValidUntil: demoToday.AddDate(0, -6, 0)},
		},
		Rules: []domain.PolicyRule{
			{RuleKey: "R-DENY1", Dataset: "SNISID_INTEL_NET", Condition: "pas de partage transfrontalier", Action: domain.ActionDeny, Priority: 1},
			{RuleKey: "R-ALLOW1", Dataset: "SNISID_SOCIAL", Condition: "cadre statutoire", Action: domain.ActionAllow, Priority: 5},
		},
	}
}

func runPOC() {
	policy := demoPolicy()
	scenarios := []struct {
		name string
		req  domain.Request
	}{
		{"clearance interne D3 (INTERNAL requis)", domain.Request{DataID: "D3", RequiredLevel: domain.LevelInternal, Requester: "P-GOV2", Today: demoToday}},
		{"MoU couvre D1 (RESTRICTED, demande INTERNAL)", domain.Request{DataID: "D1", RequiredLevel: domain.LevelInternal, Requester: "P-GOV1", Today: demoToday}},
		{"DENY absolu D2 (TOP_SECRET requis)", domain.Request{DataID: "D2", RequiredLevel: domain.LevelTopSecret, Requester: "P-GOV1", Today: demoToday}},
		{"MoU expiré D3 (P-PRIV1, PUBLIC requis)", domain.Request{DataID: "D3", RequiredLevel: domain.LevelPublic, Requester: "P-PRIV1", Today: demoToday}},
		{"donnée introuvable D9", domain.Request{DataID: "D9", RequiredLevel: domain.LevelInternal, Requester: "P-GOV1", Today: demoToday}},
	}

	var j service.Journal
	out := map[string]interface{}{}
	for _, s := range scenarios {
		decision, err := policy.Query(s.req)
		if err != nil {
			fmt.Fprintf(os.Stderr, "gov-policy-svc: %v\n", err)
			os.Exit(1)
		}
		entry := j.Record(s.req, decision, demoToday)
		out[s.name] = map[string]interface{}{
			"decision": decision,
			"audit":    auditPayload(entry),
		}
	}
	data, _ := json.MarshalIndent(out, "", "  ")
	fmt.Println(string(data))
}

// auditPayload : charge du journal d'accès (miroir de la table
// data_access_log) — prouve la traçabilité CJIS-style.
func auditPayload(e service.LogEntry) map[string]interface{} {
	return map[string]interface{}{
		"sequence":      e.Sequence,
		"requester":     e.Requester,
		"data_id":       e.DataID,
		"required_level": e.RequiredLevel.String(),
		"allowed":       e.Allowed,
		"basis":         e.Basis,
		"rule_applied":  e.RuleApplied,
		"reason":        e.Reason,
	}
}
