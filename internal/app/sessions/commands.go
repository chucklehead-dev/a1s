package sessions

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// CallTimeout bounds every single AWS call the session flow issues.
const CallTimeout = 30 * time.Second

// VerifyInstanceCmd checks whether the instance is SSM-managed through the
// row's origin-scope client. Gen attributes the result to the live modal.
func VerifyInstanceCmd(api awsclient.SSMInstanceInformer, gen int, instanceID string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), CallTimeout)
		defer cancel()
		info, err := api.DescribeInstanceInformation(ctx, instanceID)
		return VerifiedMsg{Gen: gen, Info: info, Err: err}
	}
}

// StartSessionCmd starts the SSM session through the row's origin-scope
// client. Gen attributes the result to the live modal.
func StartSessionCmd(api awsclient.SSMSessionStarter, gen int, req awsclient.SSMStartSessionRequest) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), CallTimeout)
		defer cancel()
		session, err := api.StartSession(ctx, req)
		return StartedMsg{Gen: gen, Session: session, Err: err}
	}
}

// PluginHandoffCmd suspends the TUI and hands the terminal to
// session-manager-plugin via tea.ExecProcess (the $EDITOR pattern),
// returning PluginExitedMsg when the session ends. The package owns both
// ends of the round-trip: this command and the message its handler consumes.
func PluginHandoffCmd(pluginPath, sessionID string, args []string) tea.Cmd {
	return tea.ExecProcess(exec.Command(pluginPath, args...), func(err error) tea.Msg { //nolint:gosec // pluginPath comes from exec.LookPath(PluginBinary); args are built by PluginArgs
		return PluginExitedMsg{SessionID: sessionID, Err: err}
	})
}

// PluginArgs builds session-manager-plugin's argv (after the binary),
// mirroring the AWS CLI's invocation exactly:
//
//  1. the StartSession response JSON ({"SessionId","TokenValue","StreamUrl"})
//  2. the AWS region
//  3. the literal operation name "StartSession"
//  4. the source AWS profile name ("" when credentials are not profile-backed;
//     the plugin only uses it to re-issue StartSession on reconnect)
//  5. the StartSession request parameters JSON ({"Target",...})
//  6. the SSM endpoint URL
func PluginArgs(session awsclient.SSMSession, region, profile string, req awsclient.SSMStartSessionRequest, endpoint string) ([]string, error) {
	type startSessionResponse struct {
		SessionID  string `json:"SessionId"`
		TokenValue string `json:"TokenValue"`
		StreamURL  string `json:"StreamUrl"`
	}
	type startSessionRequest struct {
		Target       string              `json:"Target"`
		DocumentName string              `json:"DocumentName,omitempty"`
		Parameters   map[string][]string `json:"Parameters,omitempty"`
	}
	payload, err := json.Marshal(startSessionResponse{
		SessionID:  session.SessionID,
		TokenValue: session.TokenValue,
		StreamURL:  session.StreamURL,
	})
	if err != nil {
		return nil, fmt.Errorf("marshal session payload: %w", err)
	}
	request, err := json.Marshal(startSessionRequest{
		Target:       req.Target,
		DocumentName: req.DocumentName,
		Parameters:   req.Parameters,
	})
	if err != nil {
		return nil, fmt.Errorf("marshal session request: %w", err)
	}
	return []string{string(payload), region, "StartSession", profile, string(request), endpoint}, nil
}
