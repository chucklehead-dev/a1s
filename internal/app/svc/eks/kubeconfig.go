package eks

// Ephemeral kubeconfig generation: the `aws eks update-kubeconfig`-equivalent
// §4.5 prescribes (DescribeCluster → write a kubeconfig), pointed at a TEMP
// file and never the user's ~/.kube/config. The credential mechanism is the
// same one update-kubeconfig writes — an exec credential plugin running
// `aws eks get-token` — NOT an embedded bearer token: get-token output
// expires in ~15 minutes, which would strand a longer k9s session, while the
// exec plugin re-mints tokens on demand for the handoff's whole life.
//
// The document is serialized as JSON. JSON is a YAML subset, so every
// kubeconfig consumer (client-go's clientcmd, which k9s uses) loads it
// unchanged, and encoding/json gives deterministic, correctly-quoted output
// (ARNs, URLs, base64 CA data) without a YAML dependency.

import (
	"encoding/json"
	"fmt"
	"os"
)

// kubeconfigFilePerm is the temp kubeconfig's mode. The file carries no
// credentials (the exec plugin mints tokens on demand) but names the cluster
// endpoint; 0600 matches what update-kubeconfig enforces on ~/.kube/config.
const kubeconfigFilePerm = 0o600

// execAPIVersion is the client.authentication.k8s.io ExecCredential version
// `aws eks get-token` emits by default (and update-kubeconfig writes).
const execAPIVersion = "client.authentication.k8s.io/v1beta1"

// kubeconfig is the minimal kubeconfig document update-kubeconfig writes for
// one cluster: one cluster, one user, one context, all named by the cluster
// ARN. Field names are the kubeconfig v1 wire names.
type kubeconfig struct {
	APIVersion     string         `json:"apiVersion"`
	Kind           string         `json:"kind"`
	Clusters       []namedCluster `json:"clusters"`
	Contexts       []namedContext `json:"contexts"`
	CurrentContext string         `json:"current-context"`
	Preferences    struct{}       `json:"preferences"`
	Users          []namedUser    `json:"users"`
}

type namedCluster struct {
	Name    string        `json:"name"`
	Cluster clusterDetail `json:"cluster"`
}

type clusterDetail struct {
	CertificateAuthorityData string `json:"certificate-authority-data"`
	Server                   string `json:"server"`
}

type namedContext struct {
	Name    string        `json:"name"`
	Context contextDetail `json:"context"`
}

type contextDetail struct {
	Cluster string `json:"cluster"`
	User    string `json:"user"`
}

type namedUser struct {
	Name string     `json:"name"`
	User userDetail `json:"user"`
}

type userDetail struct {
	Exec execConfig `json:"exec"`
}

// execConfig is the exec credential plugin block: `aws eks get-token`,
// region- and cluster-pinned, with the source profile exported via env when
// the origin credential is an SDK profile (the ssmProfileForScope precedent:
// non-profile credentials cannot be named to an external process and fall
// back to the CLI's ambient credential chain).
type execConfig struct {
	APIVersion      string       `json:"apiVersion"`
	Command         string       `json:"command"`
	Args            []string     `json:"args"`
	Env             []execEnvVar `json:"env,omitempty"`
	InteractiveMode string       `json:"interactiveMode"`
}

type execEnvVar struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// BuildKubeconfig renders the ephemeral kubeconfig document for one cluster.
// awsCLIPath is the resolved `aws` binary (LookAWSCLI) embedded verbatim so
// the exec plugin does not depend on k9s's PATH; profile is the source SDK
// profile name ("" for non-profile credentials).
func BuildKubeconfig(info ClusterConnection, awsCLIPath, profile string) ([]byte, error) {
	if info.Name == "" || info.Endpoint == "" || info.CertificateAuthorityData == "" {
		return nil, fmt.Errorf("incomplete cluster connection material (name/endpoint/CA are required)")
	}
	entry := info.ARN
	if entry == "" {
		entry = info.Name
	}
	exec := execConfig{
		APIVersion: execAPIVersion,
		Command:    awsCLIPath,
		Args: []string{
			"--region", info.Region,
			"eks", "get-token",
			"--cluster-name", info.Name,
			"--output", "json",
		},
		InteractiveMode: "Never",
	}
	if profile != "" {
		exec.Env = []execEnvVar{{Name: "AWS_PROFILE", Value: profile}}
	}
	doc := kubeconfig{
		APIVersion: "v1",
		Kind:       "Config",
		Clusters: []namedCluster{{
			Name: entry,
			Cluster: clusterDetail{
				CertificateAuthorityData: info.CertificateAuthorityData,
				Server:                   info.Endpoint,
			},
		}},
		Contexts: []namedContext{{
			Name:    entry,
			Context: contextDetail{Cluster: entry, User: entry},
		}},
		CurrentContext: entry,
		Users: []namedUser{{
			Name: entry,
			User: userDetail{Exec: exec},
		}},
	}
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal kubeconfig: %w", err)
	}
	return append(raw, '\n'), nil
}

// ClusterConnection is the connection material the kubeconfig embeds:
// DescribeCluster's answer plus the origin region the get-token call signs
// for.
type ClusterConnection struct {
	Name                     string
	ARN                      string
	Endpoint                 string
	CertificateAuthorityData string
	Region                   string
}

// WriteKubeconfig writes the document to a fresh `a1s-eks-*.kubeconfig` temp
// file under dir (the OS temp dir when dir is empty) with 0600 permissions,
// returning the path. The caller owns deletion (HandleK9sExited removes it on
// every exit; failures before the handoff remove it immediately).
func WriteKubeconfig(dir string, doc []byte) (string, error) {
	if dir == "" {
		dir = os.TempDir()
	}
	f, err := os.CreateTemp(dir, "a1s-eks-*.kubeconfig")
	if err != nil {
		return "", fmt.Errorf("create temp kubeconfig: %w", err)
	}
	path := f.Name()
	// CreateTemp opens 0600 already; Chmod pins the contract explicitly in
	// case of exotic umask/ACL platforms.
	if err := f.Chmod(kubeconfigFilePerm); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return "", fmt.Errorf("chmod temp kubeconfig: %w", err)
	}
	if _, err := f.Write(doc); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return "", fmt.Errorf("write temp kubeconfig: %w", err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return "", fmt.Errorf("close temp kubeconfig: %w", err)
	}
	return path, nil
}

// RemoveKubeconfig deletes the ephemeral kubeconfig, tolerating an
// already-gone file (cleanup must be idempotent across exit paths).
func RemoveKubeconfig(path string) error {
	if path == "" {
		return nil
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
