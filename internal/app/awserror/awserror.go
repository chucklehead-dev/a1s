// Package awserror classifies AWS SDK errors into actionable recovery hints
// for display. It classifies by the smithy error CODE, never by
// string-matching the message, and reads only the code, never any
// token-bearing field. internal/fetch stays deliberately AWS-free (its
// isThrottle is its own dependency-free string check on the fetch hot path).
package awserror

import (
	"errors"

	"github.com/aws/smithy-go"
)

// Hint returns a short, actionable recovery hint for the few classes of AWS
// error the user can actually do something about — request throttling, access
// denied, and an expired session — or "" for everything else (the raw message
// is shown alone).
//
// CloudControl has a typed ThrottlingException but NO typed
// AccessDenied/Expired exception, so all three are matched uniformly through
// smithy.APIError.ErrorCode — ThrottlingException implements it too (code
// "ThrottlingException").
func Hint(err error) string {
	var api smithy.APIError
	if !errors.As(err, &api) {
		return ""
	}
	switch api.ErrorCode() {
	case "ThrottlingException", "Throttling", "ThrottlingError", "TooManyRequestsException", "RequestLimitExceeded":
		return "rate-limited — lower --rate (or wait), then refresh with r"
	case "AccessDeniedException", "AccessDenied", "UnauthorizedException", "UnauthorizedOperation", "ForbiddenException":
		return "access denied — choose another credential or scope from the command palette"
	case "ExpiredTokenException", "ExpiredToken", "InvalidGrantException", "UnauthorizedClientException":
		return "session expired — re-authorize the SSO registration credential from the command palette"
	}
	return ""
}

// Format renders an error for display, appending an actionable hint on a new
// line when one applies (see Hint). It is the single funnel the error handlers
// use in place of err.Error(), so every surfaced failure carries a recovery
// hint when its class warrants one. A non-AWS error (or an unclassified one)
// renders as its plain message. The footer collapses the newline to a space;
// in-body error fields keep the hint on its own line.
func Format(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	if hint := Hint(err); hint != "" {
		return msg + "\n(" + hint + ")"
	}
	return msg
}
