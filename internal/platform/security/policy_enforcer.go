package security

import (
	"context"
	"github.com/snisid/platform/internal/platform/logger"
	"go.uber.org/zap"
)

type PolicyDecision string

const (
	DecisionAllow     PolicyDecision = "ALLOW"
	DecisionDeny      PolicyDecision = "DENY"
	DecisionChallenge PolicyDecision = "CHALLENGE"
)

type PolicyEnforcer struct {
	scorer *AdaptiveTrustScorer
}

func NewPolicyEnforcer(scorer *AdaptiveTrustScorer) *PolicyEnforcer {
	return &PolicyEnforcer{scorer: scorer}
}

func (e *PolicyEnforcer) Authorize(ctx context.Context, principal string, action string, resource string) (PolicyDecision, error) {
	logger.Info(ctx, "Evaluating Zero Trust policy", 
		zap.String("principal", principal),
		zap.String("action", action),
		zap.String("resource", resource),
	)

	// Fail-closed : sans signaux de confiance verifies (MFA, sante de l'appareil,
	// score d'anomalie), l'acces est refuse. Ne jamais utiliser de valeurs factices.
	logger.Warn(ctx, "Access DENIED: no verified trust signals supplied",
		zap.String("principal", principal),
		zap.String("action", action),
		zap.String("resource", resource),
	)
	return DecisionDeny, nil
}

// AuthorizeWithSignals evalue la politique avec des signaux reels fournis par les
// sources de confiance (MFA, MDM, detection d'anomalies). Fail-closed si aucun signal.
func (e *PolicyEnforcer) AuthorizeWithSignals(ctx context.Context, principal, action, resource string, signals []TrustSignal) (PolicyDecision, error) {
	if len(signals) == 0 {
		return DecisionDeny, nil
	}
	trust := e.scorer.CalculateScore(ctx, principal, signals)

	if trust.Score < 50 {
		logger.Warn(ctx, "Access DENIED: Insufficient trust score", zap.Int("score", trust.Score))
		return DecisionDeny, nil
	}

	if trust.Score < 80 && action == "WRITE" {
		logger.Info(ctx, "Access CHALLENGE: High-sensitivity write requires elevation")
		return DecisionChallenge, nil
	}

	logger.Info(ctx, "Access GRANTED: Policy evaluation successful")
	return DecisionAllow, nil
}
