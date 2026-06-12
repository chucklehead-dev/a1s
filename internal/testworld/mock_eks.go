package testworld

// EKS operations: DescribeCluster only (the single read the kubeconfig + k9s
// handoff issues). EKS speaks restJson1 with PATH-routed operations:
//
//	GET /clusters/{name}
//
// so — like Lambda Invoke and S3 — it is intercepted in mock.go's ServeHTTP
// before the generic body-consuming dispatch; the signing name in the
// Credential scope is "eks" (one more member of serviceForRequest's known
// signing-name union).
//
// Key derivation: every response map key below is the exact camelCase wire
// name from the generated aws-sdk-go-v2 restJson1 deserializers
// (awsRestjson1_deserializeDocumentCluster / ...Certificate); the real
// eks.Client round-trips in mock_eks_test.go are the Smithy fidelity gate.
//
// NOT modeled (the untestable-headless boundary, per the design): the
// Kubernetes API channel and the k9s handoff itself. Live testing of a real
// k9s session is DELIBERATELY OMITTED (maintainer decision); the handoff is
// exercised against a fake k9s binary in the integration tier.

import (
	"net/http"
	"strings"
)

// routeEKSDescribeCluster matches GET /clusters/{name} (the generated
// serializer's SplitURI path for DescribeCluster) and returns the cluster
// name. Deeper /clusters/{name}/... paths are other EKS operations the
// harness does not model and fall through to the generic dispatch's
// unknown-operation answer.
func routeEKSDescribeCluster(r *http.Request) (string, bool) {
	if r.Method != http.MethodGet {
		return "", false
	}
	name, ok := strings.CutPrefix(r.URL.Path, "/clusters/")
	if !ok || name == "" || strings.Contains(name, "/") {
		return "", false
	}
	return name, true
}

// eksDescribeCluster serves eks.DescribeCluster from the world's EKSClusters
// fixtures. Sparse fixture fields (ARN, endpoint, CA data, status, version)
// get deterministic stand-ins so worlds stay terse and assertions stable.
func (s *MockServer) eksDescribeCluster(w http.ResponseWriter, world World, region, name string) (int, string) {
	if !allowedService(world, "eks") {
		writeRestJSONError(w, http.StatusBadRequest, "UnknownOperationException", "service is not allowed by this scenario")
		return http.StatusBadRequest, "unexpected service eks"
	}
	if errFixture, ok := s.mockError("eks", "DescribeCluster", scopeID(region), region, ""); ok {
		writeRestJSONError(w, errFixture.Status, errFixture.Code, errFixture.Message)
		return errFixture.Status, ""
	}
	for _, c := range world.EKSClusters {
		if c.Region != "" && c.Region != region {
			continue
		}
		if c.Name != name {
			continue
		}
		writeRestJSON(w, map[string]any{
			// Key from eks.DescribeClusterOutput ("cluster").
			"cluster": eksWireCluster(c, region),
		})
		return http.StatusOK, ""
	}
	writeRestJSONError(w, http.StatusNotFound, "ResourceNotFoundException", "No cluster found for name: "+name+".")
	return http.StatusNotFound, "eks cluster not found " + region + " " + name
}

// eksWireCluster shapes one fixture as the DescribeCluster wire document.
// Keys from eks/types.Cluster via the generated restJson1 deserializer.
func eksWireCluster(c EKSClusterFixture, region string) map[string]any {
	arn := c.ARN
	if arn == "" {
		arn = "arn:aws:eks:" + region + ":123456789012:cluster/" + c.Name
	}
	endpoint := c.Endpoint
	if endpoint == "" {
		endpoint = "https://" + strings.ToUpper(deterministicSuffix(c.Name+"|"+region)) + ".gr7." + region + ".eks.amazonaws.com"
	}
	caData := c.CertificateAuthorityData
	if caData == "" {
		// Deterministic base64 stand-in (never a real certificate).
		caData = "bW9jay1jYS1kYXRhLQ==" // "mock-ca-data-"
	}
	status := c.Status
	if status == "" {
		status = "ACTIVE"
	}
	version := c.Version
	if version == "" {
		version = "1.32"
	}
	return map[string]any{
		"name":     c.Name,
		"arn":      arn,
		"endpoint": endpoint,
		// Key from eks/types.Certificate ("data").
		"certificateAuthority": map[string]any{"data": caData},
		"status":               status,
		"version":              version,
	}
}
