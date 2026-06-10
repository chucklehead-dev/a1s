package awsclient

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
)

func TestApplyBaseEndpointUsesServiceSpecificEndpoint(t *testing.T) {
	t.Setenv("AWS_ENDPOINT_URL", "http://global.invalid")
	t.Setenv("AWS_ENDPOINT_URL_CLOUDCONTROL", "http://cloudcontrol.invalid")

	var got *string
	ApplyBaseEndpoint(&got, "CLOUDCONTROL")

	if aws.ToString(got) != "http://cloudcontrol.invalid" {
		t.Fatalf("endpoint = %q, want service-specific endpoint", aws.ToString(got))
	}
}

func TestApplyBaseEndpointFallsBackToGlobalEndpoint(t *testing.T) {
	t.Setenv("AWS_ENDPOINT_URL", "http://global.invalid")

	var got *string
	ApplyBaseEndpoint(&got, "CLOUDFORMATION")

	if aws.ToString(got) != "http://global.invalid" {
		t.Fatalf("endpoint = %q, want global endpoint", aws.ToString(got))
	}
}

func TestApplyBaseEndpointHonorsIgnoreEnv(t *testing.T) {
	t.Setenv("AWS_IGNORE_CONFIGURED_ENDPOINT_URLS", "true")
	t.Setenv("AWS_ENDPOINT_URL", "http://global.invalid")

	var got *string
	ApplyBaseEndpoint(&got, "CLOUDCONTROL")

	if got != nil {
		t.Fatalf("endpoint = %q, want nil when endpoint overrides are ignored", aws.ToString(got))
	}
}
