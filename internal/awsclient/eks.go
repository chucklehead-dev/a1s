package awsclient

// EKS cluster-describe seam: the single read the svc/eks kubeconfig + k9s
// handoff flow needs. DescribeCluster resolves the cluster endpoint and
// certificate authority that the ephemeral kubeconfig embeds; the Kubernetes
// API channel itself is NOT modeled here — the app writes a temp kubeconfig
// and hands the terminal to the external k9s binary via tea.ExecProcess (see
// internal/app/svc/eks), never speaking the cluster API itself.

import (
	"context"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	ekssdk "github.com/aws/aws-sdk-go-v2/service/eks"
)

// EKSClusterInfo is the slice of eks:DescribeCluster the handoff consumes:
// exactly what `aws eks update-kubeconfig` reads to write a kubeconfig entry.
type EKSClusterInfo struct {
	// Name is the cluster name (also the AWS::EKS::Cluster identifier).
	Name string
	// ARN is the cluster ARN, used as the kubeconfig context/cluster/user name
	// (mirroring update-kubeconfig's naming).
	ARN string
	// Endpoint is the Kubernetes API server endpoint URL.
	Endpoint string
	// CertificateAuthorityData is the base64-encoded cluster CA bundle
	// (kubeconfig certificate-authority-data, verbatim from DescribeCluster).
	CertificateAuthorityData string
	// Status is the cluster lifecycle status (generated eks/types
	// ClusterStatus enum string: ACTIVE, CREATING, UPDATING, DELETING, …).
	// Only ACTIVE clusters accept API traffic, so the handoff degrades on
	// anything else.
	Status string
	// Version is the Kubernetes version (display only).
	Version string
}

// EKSClusterDescriber resolves a cluster's connection material through the
// row's origin-scope client.
type EKSClusterDescriber interface {
	DescribeCluster(ctx context.Context, name string) (EKSClusterInfo, error)
}

// EKSClient is the production EKSClusterDescriber over a generated EKS client.
type EKSClient struct{ EKS *ekssdk.Client }

func (c EKSClient) DescribeCluster(ctx context.Context, name string) (EKSClusterInfo, error) {
	out, err := c.EKS.DescribeCluster(ctx, &ekssdk.DescribeClusterInput{Name: aws.String(name)})
	if err != nil {
		return EKSClusterInfo{}, fmt.Errorf("describe EKS cluster %s: %w", name, err)
	}
	if out.Cluster == nil {
		return EKSClusterInfo{}, fmt.Errorf("describe EKS cluster %s returned no cluster", name)
	}
	cluster := out.Cluster
	info := EKSClusterInfo{
		Name:     aws.ToString(cluster.Name),
		ARN:      aws.ToString(cluster.Arn),
		Endpoint: aws.ToString(cluster.Endpoint),
		Status:   string(cluster.Status),
		Version:  aws.ToString(cluster.Version),
	}
	if cluster.CertificateAuthority != nil {
		info.CertificateAuthorityData = aws.ToString(cluster.CertificateAuthority.Data)
	}
	return info, nil
}
