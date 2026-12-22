package service

import (
	"testing"
	"time"

	"github.com/snisid/gov-policy-svc/internal/domain"
)

// today du POC : 22/12/2026 — M-GOV1/M-GOV2 valides, M-PRI1 expiré.
var pocToday = time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)

func pocPolicy() Policy {
	return Policy{
		Data: []domain.GovData{
			{DataID: "D1", Dataset: "SNISID_SOCIAL", Classification: domain.LevelRestricted, OwnerModule: "snisid_social_medias", RecordCount: 5975},
			{DataID: "D2", Dataset: "SNISID_INTEL_NET", Classification: domain.LevelTopSecret, OwnerModule: "intel-network-svc", RecordCount: 12},
			{DataID: "D3", Dataset: "SNISID_ECO", Classification: domain.LevelInternal, OwnerModule: "eco-social-svc", RecordCount: 340},
		},
		MoUs: []domain.Mou{
			{MouKey: "M-GOV1", PartnerKey: "P-GOV1", PartnerAgency: "Agence nationale", AllowedLevel: domain.LevelTopSecret, LegalBasis: domain.BasisTreaty, PartnerStatus: domain.StatusActive, ValidUntil: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)},
			{MouKey: "M-GOV2", PartnerKey: "P-GOV1", PartnerAgency: "Agence nationale", AllowedLevel: domain.LevelConfidential, LegalBasis: domain.BasisMou, PartnerStatus: domain.StatusActive, ValidUntil: time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)},
			{MouKey: "M-PRI1", PartnerKey: "P-PRIV1", PartnerAgency: "Partenaire privé", AllowedLevel: domain.LevelSecret, LegalBasis: domain.BasisResearch, PartnerStatus: domain.StatusActive, ValidUntil: time.Date(2026, 6, 30, 0, 0, 0, 0, time.UTC)},
		},
		Rules: []domain.PolicyRule{
			{RuleKey: "R-DENY1", Dataset: "SNISID_INTEL_NET", Condition: "pas de partage transfrontalier", Action: domain.ActionDeny, Priority: 1},
			{RuleKey: "R-ALLOW1", Dataset: "SNISID_SOCIAL", Condition: "cadre statutoire", Action: domain.ActionAllow, Priority: 5},
		},
	}
}

// Scenario 4 : classe (INTERNAL=1) <= niveau requis (INTERNAL=1) -> CLEARANCE.
func TestPOC_Clearance(t *testing.T) {
	d, err := pocPolicy().Query(domain.Request{DataID: "D3", RequiredLevel: domain.LevelInternal, Requester: "P-GOV2", Today: pocToday})
	if err != nil {
		t.Fatalf("erreur inattendue : %v", err)
	}
	want := domain.AccessDecision{Found: true, DataID: "D3", Classification: domain.LevelInternal, Allowed: true, EffectiveBasis: "CLEARANCE", RuleApplied: "", Reason: "CLASSIFICATION_OK"}
	if d != want {
		t.Fatalf("clearance : got %+v want %+v", d, want)
	}
}

// Scenario 1 : RESTRICTED=2 > INTERNAL=1, règle ALLOW non bloquante,
// MoU M-GOV1 (TOP_SECRET=5, actif, valide) couvre -> MOU_COVERED:M-GOV1.
func TestPOC_MouCovered(t *testing.T) {
	d, err := pocPolicy().Query(domain.Request{DataID: "D1", RequiredLevel: domain.LevelInternal, Requester: "P-GOV1", Today: pocToday})
	if err != nil {
		t.Fatalf("erreur inattendue : %v", err)
	}
	want := domain.AccessDecision{Found: true, DataID: "D1", Classification: domain.LevelRestricted, Allowed: true, EffectiveBasis: "MOU", RuleApplied: "", Reason: "MOU_COVERED:M-GOV1"}
	if d != want {
		t.Fatalf("MoU : got %+v want %+v", d, want)
	}
}

// Scenario 2/6 : DENY est ABSOLU — même si la clearance (TOP_SECRET)
// suffirait, la règle R-DENY1 sur SNISID_INTEL_NET rejette.
func TestPOC_RuleDenyAbsolute(t *testing.T) {
	p := pocPolicy()
	for _, lvl := range []domain.AccessLevel{domain.LevelSecret, domain.LevelTopSecret} {
		d, err := p.Query(domain.Request{DataID: "D2", RequiredLevel: lvl, Requester: "P-GOV1", Today: pocToday})
		if err != nil {
			t.Fatalf("erreur inattendue (niveau %s) : %v", lvl, err)
		}
		if d.Allowed || d.EffectiveBasis != "RULE_DENY" || d.RuleApplied != "R-DENY1" || d.Reason != "RULE_DENIED:R-DENY1" {
			t.Fatalf("DENY (niveau %s) : got %+v", lvl, d)
		}
	}
}

// Scenario 3 : le seul MoU de P-PRIV1 est expiré (30/06/2026 < 22/12/2026)
// -> niveau insuffisant, pas de base MoU.
func TestPOC_ExpiredMouRejected(t *testing.T) {
	d, err := pocPolicy().Query(domain.Request{DataID: "D3", RequiredLevel: domain.LevelPublic, Requester: "P-PRIV1", Today: pocToday})
	if err != nil {
		t.Fatalf("erreur inattendue : %v", err)
	}
	want := domain.AccessDecision{Found: true, DataID: "D3", Classification: domain.LevelInternal, Allowed: false, EffectiveBasis: "CLASSIFICATION", RuleApplied: "", Reason: "LEVEL_INSUFFICIENT"}
	if d != want {
		t.Fatalf("MoU expiré : got %+v want %+v", d, want)
	}
}

// Scenario 5 : donnée absente -> found=false, DATA_NOT_FOUND.
func TestPOC_DataNotFound(t *testing.T) {
	d, err := pocPolicy().Query(domain.Request{DataID: "D9", RequiredLevel: domain.LevelInternal, Requester: "P-GOV1", Today: pocToday})
	if err != nil {
		t.Fatalf("erreur inattendue : %v", err)
	}
	if d.Found || d.Reason != "DATA_NOT_FOUND" || d.Allowed {
		t.Fatalf("introuvable : got %+v", d)
	}
}

// Ex æquo MoU : deux MoU au même plafond -> le mou_key le plus petit
// l'empporte ; les statuts non-ACTIFS sont ignorés.
func TestPOC_SelectMouTieBreak(t *testing.T) {
	mous := []domain.Mou{
		{MouKey: "M-X3", PartnerKey: "P-X", AllowedLevel: domain.LevelSecret, PartnerStatus: domain.StatusActive, ValidUntil: pocToday.AddDate(0, 1, 0)},
		{MouKey: "M-X1", PartnerKey: "P-X", AllowedLevel: domain.LevelSecret, PartnerStatus: domain.StatusActive, ValidUntil: pocToday.AddDate(0, 1, 0)},
		{MouKey: "M-X0", PartnerKey: "P-X", AllowedLevel: domain.LevelTopSecret, PartnerStatus: domain.StatusSuspended, ValidUntil: pocToday.AddDate(0, 1, 0)},
	}
	m := domain.SelectMou(mous, "P-X", pocToday)
	if m == nil || m.MouKey != "M-X1" || m.AllowedLevel != domain.LevelSecret {
		t.Fatalf("ex æquo : got %+v", m)
	}
}

// Validation stricte des préconditions (CHECK de la migration 021).
func TestPOC_Validation(t *testing.T) {
	p := pocPolicy()
	for _, req := range []domain.Request{
		{DataID: "", Requester: "P-GOV1"},
		{DataID: "D1", Requester: ""},
		{DataID: "D1", RequiredLevel: 9, Requester: "P-GOV1"},
	} {
		if _, err := p.Query(req); err == nil {
			t.Fatalf("validation : requête invalide acceptée %+v", req)
		}
	}
}

// Journal d'accès : chaque arbitrage produit une ligne séquencée
// (miroir de data_access_log).
func TestPOC_Journal(t *testing.T) {
	p := pocPolicy()
	var j Journal
	d1, _ := p.Query(domain.Request{DataID: "D1", RequiredLevel: domain.LevelInternal, Requester: "P-GOV1", Today: pocToday})
	e1 := j.Record(domain.Request{DataID: "D1", RequiredLevel: domain.LevelInternal, Requester: "P-GOV1", Today: pocToday}, d1, pocToday)
	d2, _ := p.Query(domain.Request{DataID: "D2", RequiredLevel: domain.LevelTopSecret, Requester: "P-GOV1", Today: pocToday})
	e2 := j.Record(domain.Request{DataID: "D2", RequiredLevel: domain.LevelTopSecret, Requester: "P-GOV1", Today: pocToday}, d2, pocToday)

	if e1.Sequence != 1 || e1.Reason != "MOU_COVERED:M-GOV1" || !e1.Allowed {
		t.Fatalf("entrée 1 : got %+v", e1)
	}
	if e2.Sequence != 2 || e2.Reason != "RULE_DENIED:R-DENY1" || e2.Allowed {
		t.Fatalf("entrée 2 : got %+v", e2)
	}
	if got := j.Entries(); len(got) != 2 || got[0].Basis != "MOU" || got[1].Basis != "RULE_DENY" {
		t.Fatalf("journal : got %+v", got)
	}
}
