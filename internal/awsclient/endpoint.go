package awsclient

import (
	"os"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
)

// ApplyBaseEndpoint honors the AWS_ENDPOINT_URL[_<SERVICE>] override
// convention when constructing a service client, unless
// AWS_IGNORE_CONFIGURED_ENDPOINT_URLS disables it. The SDK mock harness
// drives clients through this hook.
func ApplyBaseEndpoint(dst **string, service string) {
	if strings.EqualFold(os.Getenv("AWS_IGNORE_CONFIGURED_ENDPOINT_URLS"), "true") {
		return
	}
	for _, key := range []string{"AWS_ENDPOINT_URL_" + service, "AWS_ENDPOINT_URL"} {
		if value := strings.TrimSpace(os.Getenv(key)); value != "" {
			*dst = aws.String(value)
			return
		}
	}
}
