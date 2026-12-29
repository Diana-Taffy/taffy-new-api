package model

import (
	"errors"
	"fmt"
)

// Common errors
var (
	ErrDatabase = errors.New("database error")
)

// User auth errors
var (
	ErrInvalidCredentials   = errors.New("invalid credentials")
	ErrUserEmptyCredentials = errors.New("empty credentials")
	ErrEmailAlreadyTaken    = errors.New("email already taken")
	ErrEmailNotFound        = errors.New("email not found")
	ErrEmailAmbiguous       = errors.New("email matches multiple users")
)

// Token auth errors
var (
	ErrTokenNotProvided = errors.New("token not provided")
	ErrTokenInvalid     = errors.New("token invalid")
)

// Redemption errors
var (
	ErrRedeemFailed            = errors.New("redeem.failed")
	ErrRedeemBatchLimitReached = errors.New("redeem.batch_limit_reached")
)

type RedeemBatchLimitError struct {
	Limit int
}

func (e *RedeemBatchLimitError) Error() string {
	return fmt.Sprintf("redemption batch limit reached (max %d per user)", e.Limit)
}

func (e *RedeemBatchLimitError) Unwrap() error {
	return ErrRedeemBatchLimitReached
}

// 2FA errors
var ErrTwoFANotEnabled = errors.New("2fa not enabled")
var ErrTwoFAAlreadyEnabled = errors.New("2fa already enabled")
