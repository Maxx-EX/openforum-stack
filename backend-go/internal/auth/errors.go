package auth

import "errors"

// Authentication error sentinels mapped to API codes by the middleware.
var (
	ErrExpired         = errors.New("token expired")
	ErrInvalidToken    = errors.New("invalid token")
	ErrAccountDisabled = errors.New("account disabled")
	ErrAccountLocked   = errors.New("account locked")
	ErrSessionRevoked  = errors.New("session revoked")
)
