// Package domain — axe 5 GOVERNANCE_POLICY.
// Miroir Go de la fonction SQL snisid_gov_policy.query_by_policy
// (database/migrations/021_governance_policy.up.sql) : arbitrage
// déterministe du partage légal d'un ensemble de données.
package domain

import (
	"sort"
	"time"
)

// AccessLevel : les 6 niveaux d'accès, ordonnés par sensibilité croissante.
// L'ordre suit l'ENUM Postgres (et les ordinaux 0..5 de la migration 021).
type AccessLevel int

const (
	LevelPublic       AccessLevel = 0 // PUBLIC
	LevelInternal     AccessLevel = 1 // INTERNAL
	LevelRestricted   AccessLevel = 2 // RESTRICTED
	LevelConfidential AccessLevel = 3 // CONFIDENTIAL
	LevelSecret       AccessLevel = 4 // SECRET
	LevelTopSecret    AccessLevel = 5 // TOP_SECRET
)

var levelNames = map[AccessLevel]string{
	LevelPublic: "PUBLIC", LevelInternal: "INTERNAL", LevelRestricted: "RESTRICTED",
	LevelConfidential: "CONFIDENTIAL", LevelSecret: "SECRET", LevelTopSecret: "TOP_SECRET",
}

// String rend le niveau lisible (valeur alignée sur l'ENUM SQL).
func (l AccessLevel) String() string {
	if s, ok := levelNames[l]; ok {
		return s
	}
	return "UNKNOWN"
}

// LegalBasis : cadre juridique admissible pour un partage (identique à l'ENUM
// snisid_gov_policy.legal_basis).
type LegalBasis string

const (
	BasisStatute      LegalBasis = "STATUTE"
	BasisCourtOrder   LegalBasis = "COURT_ORDER"
	BasisConsent      LegalBasis = "CONSENT"
	BasisInterpol     LegalBasis = "INTERPOL"
	BasisEvidence     LegalBasis = "EVIDENCE"
	BasisResearch     LegalBasis = "RESEARCH"
	BasisCounterIntel LegalBasis = "COUNTERINTEL"
	BasisMou          LegalBasis = "MOU"
	BasisTreaty       LegalBasis = "TREATY"
	BasisDeclassified LegalBasis = "DECLASSIFIED"
)

// PartnerStatus : statuts alignés sur partner-manager-svc (PartnerStatus).
type PartnerStatus string

const (
	StatusActive    PartnerStatus = "ACTIVE"
	StatusSuspended PartnerStatus = "SUSPENDED"
	StatusRevoked   PartnerStatus = "REVOKED"
	StatusPending   PartnerStatus = "PENDING"
)

// GovData : catalogue d'un ensemble de données (table gov_data).
type GovData struct {
	DataID         string      `json:"data_id"`
	Dataset        string      `json:"dataset"`
	Classification AccessLevel `json:"classification"`
	OwnerModule    string      `json:"owner_module"`
	RecordCount    int         `json:"record_count"`
}

// Mou : accord de partage (table gov_mou). PartnerKey est l'AgencyID
// déclaré par partner-manager-svc.
type Mou struct {
	MouKey        string        `json:"mou_key"`
	PartnerKey    string        `json:"partner_key"`
	PartnerAgency string        `json:"partner_agency"`
	AllowedLevel  AccessLevel   `json:"allowed_level"`
	LegalBasis    LegalBasis    `json:"legal_basis"`
	PartnerStatus PartnerStatus `json:"partner_status"`
	ValidUntil    time.Time     `json:"valid_until"`
}

// RuleAction : action d'une règle de politique (ALLOW | DENY, table
// gov_policy_rule).
type RuleAction string

const (
	ActionAllow RuleAction = "ALLOW"
	ActionDeny  RuleAction = "DENY"
)

// PolicyRule : règle d'exception (DENY l'emporte sur ALLOW).
type PolicyRule struct {
	RuleKey   string     `json:"rule_key"`
	Dataset   string     `json:"dataset"` // data_id OU nom de dataset visé
	Condition string     `json:"condition"`
	Action    RuleAction `json:"action"`
	Priority  int        `json:"priority"` // 0 = la plus forte
}

// Bases juridiques d'une décision (colonne effective_basis). Préfixe
// DecisionBasis : distingue du LegalBasis (colonne legal_basis des MoU),
// dont le membre "MOU" porterait le même nom.
const (
	DecisionBasisRuleDeny       = "RULE_DENY"
	DecisionBasisClearance      = "CLEARANCE"
	DecisionBasisMou            = "MOU"
	DecisionBasisClassification = "CLASSIFICATION"
)

// AccessDecision : résultat de l'arbitrage QUERY_BY_POLICY.
type AccessDecision struct {
	Found          bool        `json:"found"`
	DataID         string      `json:"data_id"`
	Classification AccessLevel `json:"classification,omitempty"`
	Allowed        bool        `json:"allowed"`
	EffectiveBasis string      `json:"effective_basis"`
	RuleApplied    string      `json:"rule_applied"`
	Reason         string      `json:"reason"`
}

// Request : paramètres d'un arbitrage QUERY_BY_POLICY.
type Request struct {
	DataID        string
	RequiredLevel AccessLevel
	Requester     string
	// Today : date de référence pour la validité des MoU
	// (CURRENT_DATE en SQL ; injectable pour le POC déterministe).
	Today time.Time
}

// dateGE renvoie a >= b pour des dates pures (y/m/d), sans dépendre du
// fuseau horaire — fidèle au « valid_until >= p_today » entre deux DATE SQL.
func dateGE(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	if ay != by {
		return ay > by
	}
	if am != bm {
		return am > bm
	}
	return ad >= bd
}

// FindRule : première règle applicable, tri (priority ASC, rule_key ASC),
// comme ORDER BY r.priority, r.rule_key ... LIMIT 1 en SQL.
func FindRule(rules []PolicyRule, data *GovData) *PolicyRule {
	if data == nil {
		return nil
	}
	matches := make([]PolicyRule, 0, len(rules))
	for _, r := range rules {
		if r.Dataset == data.DataID || r.Dataset == data.Dataset {
			matches = append(matches, r)
		}
	}
	if len(matches) == 0 {
		return nil
	}
	sort.SliceStable(matches, func(i, j int) bool {
		if matches[i].Priority != matches[j].Priority {
			return matches[i].Priority < matches[j].Priority
		}
		return matches[i].RuleKey < matches[j].RuleKey
	})
	return &matches[0]
}

// SelectMou : MoU retenu pour le demandeur — plafond maximal (plafond DESC),
// ex æquo par mou_key ASC, limité aux MoU ACTIVE et valables à p_today.
// Identique au LATERAL SQL.
func SelectMou(mous []Mou, requester string, today time.Time) *Mou {
	candidates := make([]Mou, 0, len(mous))
	for _, m := range mous {
		if m.PartnerKey != requester {
			continue
		}
		if m.PartnerStatus != StatusActive {
			continue
		}
		if !dateGE(m.ValidUntil, today) {
			continue
		}
		candidates = append(candidates, m)
	}
	if len(candidates) == 0 {
		return nil
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].AllowedLevel != candidates[j].AllowedLevel {
			return candidates[i].AllowedLevel > candidates[j].AllowedLevel
		}
		return candidates[i].MouKey < candidates[j].MouKey
	})
	out := candidates[0]
	return &out
}

// QueryByPolicy : miroir exact de la fonction SQL. Cascade déterministe :
//  1. donnée introuvable            -> found=false, DATA_NOT_FOUND ;
//  2. règle DENY applicable         -> allowed=false, RULE_DENY ;
//  3. classe <= niveau requis       -> allowed=true,  CLEARANCE ;
//  4. MoU actif couvrant la classe  -> allowed=true,  MOU ;
//  5. sinon                         -> allowed=false, CLASSIFICATION.
func QueryByPolicy(req Request, data []GovData, mous []Mou, rules []PolicyRule) AccessDecision {
	var found *GovData
	for i := range data {
		if data[i].DataID == req.DataID {
			found = &data[i]
			break
		}
	}
	if found == nil {
		return AccessDecision{
			Found: false, DataID: req.DataID, Allowed: false,
			EffectiveBasis: "", RuleApplied: "", Reason: "DATA_NOT_FOUND",
		}
	}
	if rule := FindRule(rules, found); rule != nil && rule.Action == ActionDeny {
		return AccessDecision{
			Found: true, DataID: found.DataID, Classification: found.Classification,
			Allowed: false, EffectiveBasis: DecisionBasisRuleDeny, RuleApplied: rule.RuleKey,
			Reason: "RULE_DENIED:" + rule.RuleKey,
		}
	}
	ra := ""
	if rule := FindRule(rules, found); rule != nil {
		ra = rule.RuleKey
	}
	if found.Classification <= req.RequiredLevel {
		return AccessDecision{
			Found: true, DataID: found.DataID, Classification: found.Classification,
			Allowed: true, EffectiveBasis: DecisionBasisClearance, RuleApplied: ra,
			Reason: "CLASSIFICATION_OK",
		}
	}
	if m := SelectMou(mous, req.Requester, req.Today); m != nil && m.AllowedLevel >= found.Classification {
		return AccessDecision{
			Found: true, DataID: found.DataID, Classification: found.Classification,
			Allowed: true, EffectiveBasis: DecisionBasisMou, RuleApplied: "",
			Reason: "MOU_COVERED:" + m.MouKey,
		}
	}
	return AccessDecision{
		Found: true, DataID: found.DataID, Classification: found.Classification,
		Allowed: false, EffectiveBasis: DecisionBasisClassification, RuleApplied: ra,
		Reason: "LEVEL_INSUFFICIENT",
	}
}
