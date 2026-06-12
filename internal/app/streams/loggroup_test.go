package streams

import "testing"

func TestLogGroupForTypeConventions(t *testing.T) {
	cases := []struct {
		name       string
		typeName   string
		identifier string
		want       string
		ok         bool
	}{
		{"log group is itself", "AWS::Logs::LogGroup", "/my/group", "/my/group", true},
		{"lambda", "AWS::Lambda::Function", "my-fn", "/aws/lambda/my-fn", true},
		{"codebuild", "AWS::CodeBuild::Project", "my-proj", "/aws/codebuild/my-proj", true},
		{"eks cluster", "AWS::EKS::Cluster", "my-cluster", "/aws/eks/my-cluster/cluster", true},
		{"appsync", "AWS::AppSync::GraphQLApi", "abc123", "/aws/appsync/apis/abc123", true},
		{"non-log type", "AWS::EC2::Instance", "i-0123", "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := LogGroupForType(c.typeName, c.identifier)
			if ok != c.ok || got != c.want {
				t.Fatalf("LogGroupForType(%q,%q) = (%q,%v), want (%q,%v)", c.typeName, c.identifier, got, ok, c.want, c.ok)
			}
		})
	}
}

func TestLogGroupFromProperties(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
		ok   bool
	}{
		{"empty", "", "", false},
		{"invalid json", "{not json", "", false},
		{"no log group", `{"Arn":"arn:aws:ec2:us-east-1:1:instance/i-0"}`, "", false},
		{
			name: "explicit LogGroupName",
			raw:  `{"LoggingConfig":{"LogGroup":"/custom/lambda"}}`,
			want: "/custom/lambda", ok: true,
		},
		{
			name: "step functions LogGroupArn (nested array)",
			raw:  `{"LoggingConfiguration":{"Destinations":[{"CloudWatchLogsLogGroup":{"LogGroupArn":"arn:aws:logs:us-east-1:111122223333:log-group:/aws/vendedlogs/states/my-sm:*"}}]}}`,
			want: "/aws/vendedlogs/states/my-sm", ok: true,
		},
		{
			name: "ecs awslogs-group option",
			raw:  `{"ContainerDefinitions":[{"LogConfiguration":{"LogDriver":"awslogs","Options":{"awslogs-group":"/ecs/my-task","awslogs-region":"us-east-1"}}}]}`,
			want: "/ecs/my-task", ok: true,
		},
		{
			name: "api gateway access log DestinationArn",
			raw:  `{"AccessLogSettings":{"DestinationArn":"arn:aws:logs:us-east-1:111122223333:log-group:api-gw-access:*"}}`,
			want: "api-gw-access", ok: true,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := LogGroupFromProperties(c.raw)
			if ok != c.ok || got != c.want {
				t.Fatalf("LogGroupFromProperties(%q) = (%q,%v), want (%q,%v)", c.raw, got, ok, c.want, c.ok)
			}
		})
	}
}

func TestLogGroupFromARN(t *testing.T) {
	cases := []struct {
		arn  string
		want string
		ok   bool
	}{
		{"arn:aws:logs:us-east-1:1:log-group:/aws/lambda/fn:*", "/aws/lambda/fn", true},
		{"arn:aws:logs:us-east-1:1:log-group:plain", "plain", true},
		{"arn:aws:sns:us-east-1:1:topic", "", false},
		{"", "", false},
	}
	for _, c := range cases {
		got, ok := logGroupFromARN(c.arn)
		if ok != c.ok || got != c.want {
			t.Errorf("logGroupFromARN(%q) = (%q,%v), want (%q,%v)", c.arn, got, ok, c.want, c.ok)
		}
	}
}
