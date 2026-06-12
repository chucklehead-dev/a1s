package config

// This file owns the built-in defaults materialized into new and reset
// config files.

// DefaultConfig returns the materialized configuration written by reset flows.
// It preserves the existing zero-value effective behavior while making the
// current schema marker and runtime defaults explicit on disk.
func DefaultConfig() Config {
	fetchDefaults := (Config{}).FetchConfig()
	deleteDefaults := (Config{}).DeleteConfig()
	bulkDefaults := (Config{}).BulkWarningConfig()
	return Config{
		Version:             CurrentConfigVersion,
		ResourceTypeAliases: DefaultResourceTypeAliases(),
		Fetch: FetchSettings{
			PageSize:       fetchDefaults.PageSize,
			PrefetchPages:  fetchDefaults.PrefetchPages,
			DetailFetchers: fetchDefaults.DetailFetchers,
			Burst:          fetchDefaults.Burst,
			RatePerSecond:  fetchDefaults.RatePerSecond,
			PrefetchAhead:  fetchDefaults.PrefetchAhead,
		},
		Delete: DeleteSettings{
			ParallelChunkSize:          deleteDefaults.ParallelChunkSize,
			IgnoreFurtherErrorsDefault: deleteDefaults.IgnoreFurtherErrorsDefault,
		},
		BulkWarnings: BulkWarningSettings{
			DismissedDefault:    bulkDefaults.DismissedDefault,
			InitialThreshold:    bulkDefaults.InitialThreshold,
			ThresholdMultiplier: bulkDefaults.ThresholdMultiplier,
		},
		// Seed the full built-in metrics catalog into new/reset configs so the
		// catalog the user actually runs is visible and editable on disk. After
		// seeding the persisted section is authoritative (seed-only-on-create):
		// runtime resolution is always built-ins <- this section, so an absent
		// section — or an absent type within it — still gets full built-in
		// behavior. --reset-config is the re-sync path for built-in changes.
		Metrics: DefaultMetrics(),
	}
}

// DefaultResourceTypeAliases returns the resource aliases materialized into new
// and reset config files. The returned map is a copy so callers can freely edit
// it; after config is loaded, the persisted map is authoritative and may remove
// or override these defaults.
func DefaultResourceTypeAliases() map[string]string {
	return cloneStringMap(defaultResourceTypeAliases)
}

var defaultResourceTypeAliases = map[string]string{
	"buckets":              "AWS::S3::Bucket",
	"db-cluster-snapshots": "AWS::RDS::DBClusterSnapshot",
	"db-clusters":          "AWS::RDS::DBCluster",
	"db-instances":         "AWS::RDS::DBInstance",
	"db-snapshots":         "AWS::RDS::DBSnapshot",
	"ddb":                  "AWS::DynamoDB::Table",
	"dynamodb":             "AWS::DynamoDB::Table",
	"ebs":                  "AWS::EC2::Volume",
	"ebs-snapshots":        "AWS::EC2::Snapshot",
	"ebs-volumes":          "AWS::EC2::Volume",
	"ec2":                  "AWS::EC2::Instance",
	"ec2-instances":        "AWS::EC2::Instance",
	"ecr":                  "AWS::ECR::Repository",
	"ecs":                  "AWS::ECS::Cluster",
	"ecs-clusters":         "AWS::ECS::Cluster",
	"ecs-services":         "AWS::ECS::Service",
	"functions":            "AWS::Lambda::Function",
	"groups":               "AWS::IAM::Group",
	"igw":                  "AWS::EC2::InternetGateway",
	"instances":            "AWS::EC2::Instance",
	"key-aliases":          "AWS::KMS::Alias",
	"kms":                  "AWS::KMS::Key",
	"kms-aliases":          "AWS::KMS::Alias",
	"kms-keys":             "AWS::KMS::Key",
	"lambda":               "AWS::Lambda::Function",
	"log-groups":           "AWS::Logs::LogGroup",
	"logs":                 "AWS::Logs::LogGroup",
	"policies":             "AWS::IAM::ManagedPolicy",
	"queues":               "AWS::SQS::Queue",
	"rds":                  "AWS::RDS::DBInstance",
	"repos":                "AWS::ECR::Repository",
	"repositories":         "AWS::ECR::Repository",
	"roles":                "AWS::IAM::Role",
	"route-tables":         "AWS::EC2::RouteTable",
	"s3":                   "AWS::S3::Bucket",
	"security-groups":      "AWS::EC2::SecurityGroup",
	"sg":                   "AWS::EC2::SecurityGroup",
	"snapshots":            "AWS::EC2::Snapshot",
	"sns":                  "AWS::SNS::Topic",
	"sqs":                  "AWS::SQS::Queue",
	"subnets":              "AWS::EC2::Subnet",
	"tables":               "AWS::DynamoDB::Table",
	"task-defs":            "AWS::ECS::TaskDefinition",
	"topics":               "AWS::SNS::Topic",
	"users":                "AWS::IAM::User",
	"volumes":              "AWS::EC2::Volume",
	"vpcs":                 "AWS::EC2::VPC",
}

func cloneStringMap(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}
