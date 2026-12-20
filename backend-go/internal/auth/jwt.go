package auth

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// Claims is the JWT payload. TokenID ties the access token to a session so a
// device can be revoked immediately.
type Claims struct {
	UserID    uint64   `json:"uid"`
	SessionID string   `json:"sid"`
	TokenID   string   `json:"tid"`
	Role      string   `json:"role"`
	Scopes    []string `json:"scp,omitempty"`
	jwt.RegisteredClaims
}

// TokenKind distinguishes access tokens from short-lived purpose tokens.
type TokenKind string

const (
	TokenAccess  TokenKind = "access"
	TokenPurpose TokenKind = "purpose"
)

// JWTService signs and verifies tokens with RS256.
type JWTService struct {
	private *rsa.PrivateKey
	public  *rsa.PublicKey
	issuer  string
	access  time.Duration
	refresh time.Duration
}

// NewJWTService loads the key pair from PEM, generating and persisting one on
// first boot if no key material is configured.
func NewJWTService(issuer string, accessTTL, refreshTTL time.Duration, keyDir, privatePEM, publicPEM string) (*JWTService, error) {
	var priv *rsa.PrivateKey
	var pub *rsa.PublicKey

	switch {
	case privatePEM != "":
		key, err := parsePrivateKey([]byte(privatePEM))
		if err != nil {
			return nil, fmt.Errorf("parse OF_JWT_PRIVATE_KEY_PEM: %w", err)
		}
		priv = key
		pub = &key.PublicKey
	case keyDir != "":
		key, err := loadOrCreateKeyPair(keyDir)
		if err != nil {
			return nil, err
		}
		priv, pub = key, &key.PublicKey
	default:
		key, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			return nil, err
		}
		priv, pub = key, &key.PublicKey
	}

	if publicPEM != "" {
		if p, err := parsePublicKey([]byte(publicPEM)); err == nil {
			pub = p
		}
	}
	return &JWTService{private: priv, public: pub, issuer: issuer, access: accessTTL, refresh: refreshTTL}, nil
}

func parsePrivateKey(pemBytes []byte) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode(pemBytes)
	if block == nil {
		return nil, errors.New("no PEM block found")
	}
	if k, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return k, nil
	}
	keyAny, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	k, ok := keyAny.(*rsa.PrivateKey)
	if !ok {
		return nil, errors.New("not an RSA private key")
	}
	return k, nil
}

func parsePublicKey(pemBytes []byte) (*rsa.PublicKey, error) {
	block, _ := pem.Decode(pemBytes)
	if block == nil {
		return nil, errors.New("no PEM block found")
	}
	if k, err := x509.ParsePKIXPublicKey(block.Bytes); err == nil {
		if rk, ok := k.(*rsa.PublicKey); ok {
			return rk, nil
		}
	}
	if k, err := x509.ParsePKCS1PublicKey(block.Bytes); err == nil {
		return k, nil
	}
	return nil, errors.New("unsupported public key")
}

func loadOrCreateKeyPair(dir string) (*rsa.PrivateKey, error) {
	privPath := filepath.Join(dir, "jwt_private.pem")
	pubPath := filepath.Join(dir, "jwt_public.pem")
	if b, err := os.ReadFile(privPath); err == nil {
		priv, err := parsePrivateKey(b)
		if err != nil {
			return nil, fmt.Errorf("parse stored private key: %w", err)
		}
		if _, err := os.Stat(pubPath); err != nil {
			if err := writePublic(pubPath, &priv.PublicKey); err != nil {
				return nil, err
			}
		}
		return priv, nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, err
	}
	privPEM := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(priv)})
	if err := os.WriteFile(privPath, privPEM, 0o600); err != nil {
		return nil, err
	}
	if err := writePublic(pubPath, &priv.PublicKey); err != nil {
		return nil, err
	}
	return priv, nil
}

func writePublic(path string, pub *rsa.PublicKey) error {
	der, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		return err
	}
	return os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}), 0o644)
}

// AccessTTL exposes the configured access token lifetime.
func (s *JWTService) AccessTTL() time.Duration { return s.access }

// RefreshTTL exposes the configured refresh token lifetime.
func (s *JWTService) RefreshTTL() time.Duration { return s.refresh }

// PublicKeyPEM returns the PEM encoded public key (used by /jwks style tooling).
func (s *JWTService) PublicKeyPEM() string {
	der, err := x509.MarshalPKIXPublicKey(s.public)
	if err != nil {
		return ""
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
}

// SignAccess mints an access token bound to a session.
func (s *JWTService) SignAccess(userID uint64, sessionID, role string, scopes []string) (string, string, time.Time, error) {
	now := time.Now().UTC()
	exp := now.Add(s.access)
	tid := uuid.NewString()
	claims := Claims{
		UserID:    userID,
		SessionID: sessionID,
		TokenID:   tid,
		Role:      role,
		Scopes:    scopes,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    s.issuer,
			Subject:   fmt.Sprint(userID),
			Audience:  jwt.ClaimStrings{"openforum"},
			ExpiresAt: jwt.NewNumericDate(exp),
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now.Add(-30 * time.Second)),
			ID:        tid,
		},
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	signed, err := tok.SignedString(s.private)
	return signed, tid, exp, err
}

// SignPurpose mints a short-lived token for a single purpose (e.g. password
// reset links, unsubscribe links).
func (s *JWTService) SignPurpose(userID uint64, purpose string, ttl time.Duration) (string, error) {
	now := time.Now().UTC()
	claims := jwt.MapClaims{
		"uid":     userID,
		"purpose": purpose,
		"iss":     s.issuer,
		"aud":     "openforum",
		"iat":     now.Unix(),
		"exp":     now.Add(ttl).Unix(),
		"jti":     uuid.NewString(),
	}
	return jwt.NewWithClaims(jwt.SigningMethodRS256, claims).SignedString(s.private)
}

// ParsePurpose validates a purpose token and returns the subject user id.
func (s *JWTService) ParsePurpose(tokenStr, purpose string) (uint64, error) {
	claims := jwt.MapClaims{}
	_, err := jwt.ParseWithClaims(tokenStr, claims, s.keyFunc, jwt.WithIssuer(s.issuer), jwt.WithAudience("openforum"))
	if err != nil {
		return 0, err
	}
	if p, _ := claims["purpose"].(string); p != purpose {
		return 0, errors.New("token purpose mismatch")
	}
	uid, ok := claims["uid"].(float64)
	if !ok {
		return 0, errors.New("token missing uid")
	}
	return uint64(uid), nil
}

func (s *JWTService) keyFunc(t *jwt.Token) (interface{}, error) {
	if _, ok := t.Method.(*jwt.SigningMethodRSA); !ok {
		return nil, fmt.Errorf("unexpected signing method %v", t.Header["alg"])
	}
	return s.public, nil
}

// Parse verifies the signature, issuer, audience and expiry.
func (s *JWTService) Parse(tokenStr string) (*Claims, error) {
	claims := &Claims{}
	_, err := jwt.ParseWithClaims(tokenStr, claims, s.keyFunc,
		jwt.WithIssuer(s.issuer), jwt.WithAudience("openforum"), jwt.WithExpirationRequired())
	if err != nil {
		if errors.Is(err, jwt.ErrTokenExpired) {
			return nil, ErrExpired
		}
		return nil, ErrInvalidToken
	}
	if claims.UserID == 0 {
		return nil, errors.New("token missing uid")
	}
	return claims, nil
}
