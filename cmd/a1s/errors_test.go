package main

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	cctypes "github.com/aws/aws-sdk-go-v2/service/cloudcontrol/types"
	"github.com/aws/smithy-go"
)

// apiErr is a minimal smithy.APIError test double with a settable error code.
type apiErr struct{ code string }

func (e apiErr) Error() string                 { return e.code + ": something failed" }
func (e apiErr) ErrorCode() string             { return e.code }
func (e apiErr) ErrorMessage() string          { return "something failed" }
func (e apiErr) ErrorFault() smithy.ErrorFault { return smithy.FaultUnknown }

func TestAWSErrorHint_Classes(t *testing.T) {
	cases := []struct {
		code    string
		wantSub string // substring expected in the hint ("" => no hint)
	}{
		{"ThrottlingException", "lower --rate"},
		{"TooManyRequestsException", "lower --rate"},
		{"AccessDeniedException", "command palette"},
		{"UnauthorizedOperation", "command palette"},
		{"ExpiredTokenException", "re-authorize"},
		{"InvalidGrantException", "re-authorize"},
		{"ValidationException", ""}, // unclassified -> no hint
		{"SomethingElse", ""},
	}
	for _, tc := range cases {
		t.Run(tc.code, func(t *testing.T) {
			hint := awsErrorHint(apiErr{code: tc.code})
			if tc.wantSub == "" {
				if hint != "" {
					t.Errorf("code %q: got hint %q, want none", tc.code, hint)
				}
				return
			}
			if !strings.Contains(hint, tc.wantSub) {
				t.Errorf("code %q: hint %q does not contain %q", tc.code, hint, tc.wantSub)
			}
		})
	}
}

func TestAWSErrorHint_NonAPIError(t *testing.T) {
	if hint := awsErrorHint(errors.New("plain failure")); hint != "" {
		t.Errorf("non-API error produced a hint: %q", hint)
	}
	if hint := awsErrorHint(nil); hint != "" {
		t.Errorf("nil error produced a hint: %q", hint)
	}
}

// A real cloudcontrol typed exception is classified (it implements smithy.APIError
// with ErrorCode "ThrottlingException"), even when wrapped with %w by a lister.
func TestAWSErrorHint_RealTypedAndWrapped(t *testing.T) {
	thr := &cctypes.ThrottlingException{Message: aws.String("slow down")}
	if hint := awsErrorHint(thr); !strings.Contains(hint, "lower --rate") {
		t.Errorf("real ThrottlingException not classified: %q", hint)
	}
	wrapped := fmt.Errorf("AWS::EC2::Instance could not be listed: %w", thr)
	if hint := awsErrorHint(wrapped); !strings.Contains(hint, "lower --rate") {
		t.Errorf("wrapped ThrottlingException not classified through %%w: %q", hint)
	}
}

func TestFormatAWSError(t *testing.T) {
	// Unclassified: plain message, no hint appended.
	if got := formatAWSError(errors.New("boom")); got != "boom" {
		t.Errorf("plain error = %q, want %q", got, "boom")
	}
	// nil -> empty.
	if got := formatAWSError(nil); got != "" {
		t.Errorf("nil error = %q, want empty", got)
	}
	// Classified: message plus a parenthetical hint on a new line.
	got := formatAWSError(apiErr{code: "AccessDeniedException"})
	if !strings.HasPrefix(got, "AccessDeniedException: something failed") {
		t.Errorf("formatted error lost the original message: %q", got)
	}
	if !strings.Contains(got, "\n(") || !strings.Contains(got, "command palette") {
		t.Errorf("formatted error missing the hint line: %q", got)
	}
}
