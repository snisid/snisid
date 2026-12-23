package security

import (
	"errors"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/snisid/platform/internal/config"
)

type Claims struct {
	Role   string `json:"role"`
	Agency string `json:"agency"`
	jwt.RegisteredClaims
}

type JWTService struct {
	secret     string
	ttl        time.Duration
	refreshTTL time.Duration
}

func NewJWTService(cfg config.JWTConfig) *JWTService {
	return &JWTService{
		secret:     cfg.Secret,
		ttl:        cfg.TTL,
		refreshTTL: cfg.RefreshTTL,
	}
}

func (s *JWTService) SignToken(subject, role, agency string) (string, error) {
	now := time.Now()
	claims := Claims{
		Role:   role,
		Agency: agency,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   subject,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(s.ttl)),
		},
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(s.secret))
}

// validMethods liste blanche stricte : empeche les attaques par confusion d'algorithme (alg=none, HS/RS).
var validMethods = []string{"HS256"}

func (s *JWTService) ParseToken(tokenStr string) (*Claims, error) {
	if s.secret == "" {
		return nil, errors.New("jwt secret is not configured")
	}
	return parseTokenWithSecret(s.secret, tokenStr)
}

func ParseToken(secret, tokenStr string) (*Claims, error) {
	if secret == "" {
		return nil, errors.New("jwt secret is not configured")
	}
	return parseTokenWithSecret(secret, tokenStr)
}

func parseTokenWithSecret(secret, tokenStr string) (*Claims, error) {
	token, err := jwt.ParseWithClaims(tokenStr, &Claims{}, func(token *jwt.Token) (interface{}, error) {
		return []byte(secret), nil
	}, jwt.WithValidMethods(validMethods))
	if err != nil {
		return nil, err
	}
	claims, ok := token.Claims.(*Claims)
	if !ok || !token.Valid {
		return nil, errors.New("invalid token")
	}
	return claims, nil
}
