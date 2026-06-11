package awsclient

import "testing"

func TestSSMEndpointDefaultsToRegionalEndpoint(t *testing.T) {
	t.Setenv("AWS_ENDPOINT_URL", "")
	t.Setenv("AWS_ENDPOINT_URL_SSM", "")

	if got, want := SSMEndpoint("eu-west-2"), "https://ssm.eu-west-2.amazonaws.com"; got != want {
		t.Fatalf("SSMEndpoint = %q, want %q", got, want)
	}
}

func TestSSMEndpointHonorsServiceOverride(t *testing.T) {
	t.Setenv("AWS_ENDPOINT_URL", "http://global.invalid")
	t.Setenv("AWS_ENDPOINT_URL_SSM", "http://ssm-mock.invalid")

	if got, want := SSMEndpoint("us-east-1"), "http://ssm-mock.invalid"; got != want {
		t.Fatalf("SSMEndpoint = %q, want %q", got, want)
	}
}

func TestSSMEndpointHonorsIgnoreEnv(t *testing.T) {
	t.Setenv("AWS_IGNORE_CONFIGURED_ENDPOINT_URLS", "true")
	t.Setenv("AWS_ENDPOINT_URL_SSM", "http://ssm-mock.invalid")

	if got, want := SSMEndpoint("us-east-1"), "https://ssm.us-east-1.amazonaws.com"; got != want {
		t.Fatalf("SSMEndpoint = %q, want %q", got, want)
	}
}
