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

// TestLogGroupFromPropertiesDeterministicForMultipleGroups guards R1.4: a
// resource whose properties carry MULTIPLE log-group references (MWAA exposes
// several <X>Logs.CloudWatchLogGroupArn fields) must resolve to the SAME group
// every time, despite Go's randomized map iteration. The winner is the
// alphabetically-first nested object's group — DagProcessingLogs sorts before
// the others, and within it the ARN field is the only candidate.
func TestLogGroupFromPropertiesDeterministicForMultipleGroups(t *testing.T) {
	const mwaa = `{
      "LoggingConfiguration": {
        "WebserverLogs":      {"CloudWatchLogGroupArn": "arn:aws:logs:us-east-1:1:log-group:mwaa-webserver:*"},
        "SchedulerLogs":      {"CloudWatchLogGroupArn": "arn:aws:logs:us-east-1:1:log-group:mwaa-scheduler:*"},
        "WorkerLogs":         {"CloudWatchLogGroupArn": "arn:aws:logs:us-east-1:1:log-group:mwaa-worker:*"},
        "TaskLogs":           {"CloudWatchLogGroupArn": "arn:aws:logs:us-east-1:1:log-group:mwaa-task:*"},
        "DagProcessingLogs":  {"CloudWatchLogGroupArn": "arn:aws:logs:us-east-1:1:log-group:mwaa-dag-processing:*"}
      }
    }`

	want, ok := LogGroupFromProperties(mwaa)
	if !ok {
		t.Fatal("LogGroupFromProperties found no group in the MWAA properties")
	}
	if want != "mwaa-dag-processing" {
		t.Fatalf("stable winner = %q, want mwaa-dag-processing (alphabetically-first nested key)", want)
	}
	// Repeat: a randomized map walk would eventually pick a different group.
	for i := 0; i < 256; i++ {
		got, ok := LogGroupFromProperties(mwaa)
		if !ok || got != want {
			t.Fatalf("run %d: LogGroupFromProperties = (%q,%v), want stable (%q,true)", i, got, ok, want)
		}
	}
}

// TestLogGroupFromPropertiesDeterministicMultipleFieldsSameObject guards the
// same-object case: several matching fields on ONE object resolve to a stable
// winner (the alphabetically-first direct name field).
func TestLogGroupFromPropertiesDeterministicMultipleFieldsSameObject(t *testing.T) {
	const raw = `{
      "AlphaLogGroupName": "/aws/group-a",
      "BetaLogGroupName":  "/aws/group-b",
      "GammaLogGroupName": "/aws/group-c"
    }`
	want, ok := LogGroupFromProperties(raw)
	if !ok || want != "/aws/group-a" {
		t.Fatalf("same-object winner = (%q,%v), want (/aws/group-a,true)", want, ok)
	}
	for i := 0; i < 256; i++ {
		got, ok := LogGroupFromProperties(raw)
		if !ok || got != want {
			t.Fatalf("run %d: = (%q,%v), want stable (%q,true)", i, got, ok, want)
		}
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
