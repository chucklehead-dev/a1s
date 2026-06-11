package awsclient

// SSM Session Manager seams: the managed-instance check and StartSession.
// The session itself (the websocket data channel) is NOT modeled here — the
// app hands the StartSession payload to the AWS session-manager-plugin via
// tea.ExecProcess (see internal/app/sessions), exactly like the AWS CLI.

import (
	"context"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	ssmtypes "github.com/aws/aws-sdk-go-v2/service/ssm/types"
)

// SSMInstanceInfo is one instance's SSM management status as reported by
// DescribeInstanceInformation. Managed is false when SSM has no
// instance-information record for the instance at all (no agent, no
// registration, or no instance profile).
type SSMInstanceInfo struct {
	InstanceID   string
	Managed      bool
	PingStatus   string // generated ssm/types.PingStatus value: Online | ConnectionLost | Inactive
	PlatformName string
	AgentVersion string
}

// SSMInstanceInformer reports whether an EC2 instance is SSM-managed.
type SSMInstanceInformer interface {
	DescribeInstanceInformation(ctx context.Context, instanceID string) (SSMInstanceInfo, error)
}

// SSMStartSessionRequest selects what StartSession runs: an interactive
// shell when DocumentName is empty (the service launches its default shell
// document), or a named session document such as
// AWS-StartPortForwardingSession with its parameters.
type SSMStartSessionRequest struct {
	Target       string
	DocumentName string
	Parameters   map[string][]string
}

// SSMSession is the StartSession response payload session-manager-plugin
// consumes: session id, websocket stream URL, and the one-time auth token.
type SSMSession struct {
	SessionID  string
	StreamURL  string
	TokenValue string
}

// SSMSessionStarter starts one Session Manager session.
type SSMSessionStarter interface {
	StartSession(ctx context.Context, req SSMStartSessionRequest) (SSMSession, error)
}

// SSMSessionAPI bundles the two seams the instance-session flow consumes
// from one origin-scope SSM client.
type SSMSessionAPI interface {
	SSMInstanceInformer
	SSMSessionStarter
}

// SSMSessionClient is the production SSMSessionAPI over an SSM client.
type SSMSessionClient struct{ SSM *ssm.Client }

func (c SSMSessionClient) DescribeInstanceInformation(ctx context.Context, instanceID string) (SSMInstanceInfo, error) {
	out, err := c.SSM.DescribeInstanceInformation(ctx, &ssm.DescribeInstanceInformationInput{
		Filters: []ssmtypes.InstanceInformationStringFilter{{
			Key:    aws.String("InstanceIds"),
			Values: []string{instanceID},
		}},
	})
	if err != nil {
		return SSMInstanceInfo{}, fmt.Errorf("describe SSM instance information for %s: %w", instanceID, err)
	}
	for _, info := range out.InstanceInformationList {
		if aws.ToString(info.InstanceId) != instanceID {
			continue
		}
		return SSMInstanceInfo{
			InstanceID:   instanceID,
			Managed:      true,
			PingStatus:   string(info.PingStatus),
			PlatformName: aws.ToString(info.PlatformName),
			AgentVersion: aws.ToString(info.AgentVersion),
		}, nil
	}
	// No record: the instance exists but is not SSM-managed. Not an error —
	// the caller degrades to an operator-facing explanation.
	return SSMInstanceInfo{InstanceID: instanceID}, nil
}

func (c SSMSessionClient) StartSession(ctx context.Context, req SSMStartSessionRequest) (SSMSession, error) {
	input := &ssm.StartSessionInput{Target: aws.String(req.Target)}
	if req.DocumentName != "" {
		input.DocumentName = aws.String(req.DocumentName)
	}
	if len(req.Parameters) > 0 {
		input.Parameters = req.Parameters
	}
	out, err := c.SSM.StartSession(ctx, input)
	if err != nil {
		return SSMSession{}, fmt.Errorf("start SSM session on %s: %w", req.Target, err)
	}
	return SSMSession{
		SessionID:  aws.ToString(out.SessionId),
		StreamURL:  aws.ToString(out.StreamUrl),
		TokenValue: aws.ToString(out.TokenValue),
	}, nil
}

// SSMEndpoint is the SSM endpoint URL handed to session-manager-plugin (the
// plugin's final argv element, used for session resume). It honors the same
// AWS_ENDPOINT_URL[_SSM] override convention client construction uses
// (ApplyBaseEndpoint), so harness mocks observe the handoff endpoint too.
func SSMEndpoint(region string) string {
	var override *string
	ApplyBaseEndpoint(&override, "SSM")
	if override != nil {
		return *override
	}
	return "https://ssm." + region + ".amazonaws.com"
}
