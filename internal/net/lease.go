package net

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

type LeaseClaims struct {
	Sub       string    `json:"sub"`
	Node      string    `json:"node"`
	Ops       []string  `json:"ops"`
	IssuedAt  time.Time `json:"iat"`
	ExpiresAt time.Time `json:"exp"`
}

func IssueLease(caDir, sub, node string, ops []string, ttl time.Duration) (string, error) {
	if ttl <= 0 {
		return "", errors.New("lease ttl must be positive")
	}
	_, caPriv, err := loadCA(caDir)
	if err != nil {
		return "", err
	}
	now := time.Now().UTC()
	claims := LeaseClaims{
		Sub:       sub,
		Node:      node,
		Ops:       append([]string(nil), ops...),
		IssuedAt:  now,
		ExpiresAt: now.Add(ttl),
	}
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", fmt.Errorf("marshal lease claims: %w", err)
	}
	sig := ed25519.Sign(caPriv, payload)
	enc := base64.RawURLEncoding
	return enc.EncodeToString(payload) + "." + enc.EncodeToString(sig), nil
}

func VerifyLease(caCertPEM []byte, token, node string, ops []string) error {
	claims, err := parseLease(caCertPEM, token)
	if err != nil {
		return err
	}
	if !time.Now().Before(claims.ExpiresAt) {
		return errors.New("lease expired")
	}
	if claims.Node != "*" && claims.Node != node {
		return fmt.Errorf("lease not valid for node %q (authorized for %q)", node, claims.Node)
	}
	allowed := make(map[string]bool, len(claims.Ops))
	for _, op := range claims.Ops {
		allowed[op] = true
	}
	if allowed["*"] {
		return nil
	}
	for _, op := range ops {
		if name := commandName(op); !allowed[name] {
			return fmt.Errorf("lease does not authorize op %q", name)
		}
	}
	return nil
}

func commandName(op string) string {
	op = strings.TrimSpace(op)
	if i := strings.IndexAny(op, " \t\r\n"); i >= 0 {
		return op[:i]
	}
	return op
}

func parseLease(caCertPEM []byte, token string) (LeaseClaims, error) {
	var claims LeaseClaims
	if token == "" {
		return claims, errors.New("lease token is empty")
	}
	caCert, err := parseCertPEM(caCertPEM)
	if err != nil {
		return claims, fmt.Errorf("parse CA cert: %w", err)
	}
	pub, ok := caCert.PublicKey.(ed25519.PublicKey)
	if !ok {
		return claims, errors.New("CA public key is not Ed25519")
	}
	parts := strings.Split(token, ".")
	if len(parts) != 2 {
		return claims, errors.New("malformed lease token")
	}
	enc := base64.RawURLEncoding.Strict()
	payload, err := enc.DecodeString(parts[0])
	if err != nil {
		return claims, fmt.Errorf("decode lease payload: %w", err)
	}
	sig, err := enc.DecodeString(parts[1])
	if err != nil {
		return claims, fmt.Errorf("decode lease signature: %w", err)
	}
	if len(sig) != ed25519.SignatureSize || !ed25519.Verify(pub, payload, sig) {
		return claims, errors.New("invalid lease signature")
	}
	if err := json.Unmarshal(payload, &claims); err != nil {
		return claims, fmt.Errorf("unmarshal lease claims: %w", err)
	}
	return claims, nil
}
