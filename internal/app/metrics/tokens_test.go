package metrics

import "testing"

func TestResolveTemplate(t *testing.T) {
	scope := ScopeTokens{Region: "us-east-1", AccountID: "123456789012"}
	tests := []struct {
		name     string
		template string
		id       string
		want     string
		wantBad  bool
	}{
		{name: "identifier verbatim", template: "{identifier}", id: "my-func", want: "my-func"},
		{name: "queue name from url", template: "{queue-name}", id: "https://sqs.us-east-1.amazonaws.com/123456789012/my-queue", want: "my-queue"},
		{name: "sns topic name from arn", template: "{arn-final-segment}", id: "arn:aws:sns:us-east-1:123456789012:my-topic", want: "my-topic"},
		{name: "ecs cluster from pipe id", template: "{ecs-cluster}", id: "prod-cluster|web-service", want: "prod-cluster"},
		{name: "ecs service from pipe id", template: "{ecs-service}", id: "prod-cluster|web-service", want: "web-service"},
		{name: "ecs cluster from arn", template: "{ecs-cluster}", id: "arn:aws:ecs:us-east-1:123456789012:service/prod-cluster/web-service", want: "prod-cluster"},
		{name: "alb id from arn", template: "{alb-id}", id: "arn:aws:elasticloadbalancing:us-east-1:123456789012:loadbalancer/app/my-alb/50dc6c495c0c9188", want: "app/my-alb/50dc6c495c0c9188"},
		{name: "arn-final-segment accepts bare name", template: "{arn-final-segment}", id: "already-bare-topic", want: "already-bare-topic"},
		{name: "region scope token", template: "{region}", id: "", want: "us-east-1"},
		{name: "accountId scope token", template: "{accountId}", id: "", want: "123456789012"},
		{name: "literal value, no token", template: "payments-api", id: "ignored", want: "payments-api"},
		{name: "composition with prefix", template: "prefix-{identifier}", id: "fn", want: "prefix-fn"},
		{name: "alb recipe rejects non-arn non-app", template: "{alb-id}", id: "not-an-arn", wantBad: true},
		{name: "arn-final-segment rejects malformed arn", template: "{arn-final-segment}", id: "arn:aws:sns:incomplete", wantBad: true},
		{name: "empty identifier rejected", template: "{identifier}", id: "", wantBad: true},
		{name: "missing scope rejected", template: "{region}", id: "x", want: "x-but-region-missing", wantBad: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sc := scope
			if tt.name == "missing scope rejected" {
				sc = ScopeTokens{} // no region
			}
			got, ok := resolveTemplate(tt.template, tt.id, sc)
			if tt.wantBad {
				if ok {
					t.Fatalf("expected resolution to fail, got %q", got)
				}
				return
			}
			if !ok {
				t.Fatal("resolution failed unexpectedly")
			}
			if got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestTokensIn(t *testing.T) {
	got := tokensIn("prefix-{identifier}-{region}")
	want := []string{"identifier", "region"}
	if len(got) != len(want) {
		t.Fatalf("tokensIn = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("token %d = %q, want %q", i, got[i], want[i])
		}
	}
	if n := len(tokensIn("no-tokens-here")); n != 0 {
		t.Errorf("tokensIn(literal) returned %d tokens, want 0", n)
	}
}
