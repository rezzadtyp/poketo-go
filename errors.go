package poketo

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Error codes returned by the API. Codes are English and stable; messages are Indonesian.
const (
	CodeInvalidRequest          = "invalid_request"
	CodeUnauthorized            = "unauthorized"
	CodeSandboxOnly             = "sandbox_only"
	CodeNotFound                = "not_found"
	CodeInvoiceNotPending       = "invoice_not_pending"
	CodeIdempotencyInProgress   = "idempotency_in_progress"
	CodeIdempotencyKeyReused    = "idempotency_key_reused"
	CodeAccountSuspended        = "account_suspended"
	CodeKYCRequired             = "kyc_required"
	CodeBusinessProfileRequired = "business_profile_required"
	CodeBusinessReviewPending   = "business_review_pending"
	CodeBusinessRejected        = "business_rejected"
	CodeTooManyRequests         = "too_many_requests"
	CodeInternalError           = "internal_error"

	// Connect.
	CodeConnectNotEnabled   = "connect_not_enabled"
	CodeConnectNotSupported = "connect_not_supported"
	CodeAccountNotFound     = "account_not_found"
	CodeAccountPending      = "account_pending"
	CodeAccountRevoked      = "account_revoked"
	CodeAccountKYCRequired  = "account_kyc_required"
)

// Error is an error response from the API: {"error": {"code", "message"}}.
type Error struct {
	// StatusCode is the HTTP status.
	StatusCode int `json:"-"`
	// Code is a stable, English error code such as "invoice_not_pending". Responses that are not Poketo JSON
	// errors get "http_error".
	Code string `json:"code"`
	// Message explains the error in Indonesian.
	Message string `json:"message"`
	// RetryAfter is the Retry-After header of a 429 response.
	RetryAfter time.Duration `json:"-"`
}

func (e *Error) Error() string {
	return fmt.Sprintf("poketo: %d %s: %s", e.StatusCode, e.Code, e.Message)
}

// IsCode reports whether err is a Poketo API error with this code.
func IsCode(err error, code string) bool {
	var e *Error
	return errors.As(err, &e) && e.Code == code
}

// IsNotFound reports whether err is a 404 from the API.
func IsNotFound(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.StatusCode == http.StatusNotFound
}

func newError(resp *http.Response, raw []byte) *Error {
	var env struct {
		Error *Error `json:"error"`
	}
	e := &Error{}
	if json.Unmarshal(raw, &env) == nil && env.Error != nil && env.Error.Code != "" {
		e = env.Error
	} else {
		e.Code = "http_error"
		e.Message = strings.TrimSpace(string(raw[:min(len(raw), 300)]))
		if e.Message == "" {
			e.Message = http.StatusText(resp.StatusCode)
		}
	}
	e.StatusCode = resp.StatusCode
	e.RetryAfter = parseRetryAfter(resp.Header.Get("Retry-After"))
	return e
}
