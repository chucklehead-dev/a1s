# AWS CloudFormation Inter-Resource Reference Catalog

Derived from the embedded JSON Schemas in `cfn_schemas/` (1,590 resource types). Each entry maps a **source type** + **source property path** to the **destination resource type** it references.

## How it was built

1. **Parse** every schema (root `properties` + `definitions`, resolving `$ref`); arrays of scalars are captured as the array property itself.
2. **Authoritative signal**: 25 properties carry explicit CloudFormation `relationshipRef` annotations (ground truth).
3. **Heuristic resolution**: property naming (`SubnetId`→`Subnet`), service affinity, curated aliases (`RoleArn`→IAM::Role), and suffix matching (`SnsTopicArn`→SNS::Topic).
4. **LLM disambiguation & verification** (150 + 57 agents): resolve ambiguous multi-type matches using descriptions/context, recover alias references, adversarially verify *every* heuristic mapping, and reject false friends (e.g. `FieldName`≠`Cases::Field`, intra-document references, self-identifiers).

## Headline numbers

| metric | count |
|---|---|
| source types with ≥1 reference | 1207 |
| total references catalogued | 4551 |
| → to a CFN type present in the corpus | 4488 |
| → to an AWS type not in the corpus | 63 |
| distinct destination types | 713 |
| external (no CFN type) properties | 2250 |
| rejected by verification (false friends) | 2685 |
| corrected by verification | 36 |


## Most-referenced destination types

| count | destination type | in corpus |
|---:|---|:---:|
| 537 | `AWS::IAM::Role` | ✓ |
| 283 | `AWS::KMS::Key` | ✓ |
| 229 | `AWS::S3::Bucket` | ✓ |
| 181 | `AWS::SecretsManager::Secret` | ✓ |
| 156 | `AWS::EC2::Subnet` | ✓ |
| 142 | `AWS::EC2::SecurityGroup` | ✓ |
| 97 | `AWS::Logs::LogGroup` | ✓ |
| 92 | `AWS::EC2::VPC` | ✓ |
| 76 | `AWS::Lambda::Function` | ✓ |
| 60 | `AWS::SNS::Topic` | ✓ |
| 39 | `AWS::EC2::NetworkInterface` | ✓ |
| 37 | `AWS::SageMaker::StudioLifecycleConfig` | ✓ |
| 36 | `AWS::Glue::Database` | ✓ |
| 36 | `AWS::CertificateManager::Certificate` | ✓ |
| 32 | `AWS::EC2::TransitGateway` | ✓ |
| 32 | `AWS::Connect::Instance` | ✓ |
| 30 | `AWS::SageMaker::Image` | ✓ |
| 29 | `AWS::EC2::VPCEndpoint` | ✓ |
| 29 | `AWS::EC2::RouteTable` | ✓ |
| 29 | `AWS::Glue::Table` | ✓ |
| 29 | `AWS::EC2::PrefixList` | ✓ |
| 26 | `AWS::EC2::TransitGatewayAttachment` | ✓ |
| 25 | `AWS::Logs::LogStream` | ✓ |
| 25 | `AWS::KinesisFirehose::DeliveryStream` | ✓ |
| 25 | `AWS::DataZone::Domain` | ✓ |
| 24 | `AWS::Cognito::UserPool` | ✓ |
| 23 | `AWS::EC2::Instance` | ✓ |
| 22 | `AWS::Route53::HostedZone` | ✓ |
| 22 | `AWS::EC2::LaunchTemplate` | ✓ |
| 21 | `AWS::Kinesis::Stream` | ✓ |

## References by source service (top 25)

| service | references |
|---|---:|
| EC2 | 528 |
| SageMaker | 281 |
| KinesisFirehose | 115 |
| IoT | 112 |
| DataZone | 95 |
| Bedrock | 89 |
| ECS | 82 |
| Glue | 82 |
| QuickSight | 82 |
| DMS | 78 |
| Connect | 69 |
| BedrockAgentCore | 64 |
| DataSync | 62 |
| MediaConnect | 62 |
| RDS | 57 |
| Wisdom | 57 |
| Greengrass | 45 |
| Batch | 44 |
| CloudFront | 44 |
| Transfer | 44 |
| ApiGateway | 43 |
| ImageBuilder | 43 |
| NetworkManager | 43 |
| Cognito | 42 |
| DataBrew | 37 |

## Worked example: `AWS::EC2::Instance`

| property path | references |
|---|---|
| `BlockDeviceMappings/*/Ebs/KmsKeyId` | `AWS::KMS::Key` |
| `BlockDeviceMappings/*/Ebs/SnapshotId` | `AWS::EC2::Snapshot` |
| `HostId` | `AWS::EC2::Host` |
| `HostResourceGroupArn` | `AWS::ResourceGroups::Group` |
| `IamInstanceProfile` | `AWS::IAM::InstanceProfile` |
| `KeyName` | `AWS::EC2::KeyPair` |
| `LaunchTemplate/LaunchTemplateId` | `AWS::EC2::LaunchTemplate` |
| `LaunchTemplate/LaunchTemplateName` | `AWS::EC2::LaunchTemplate` |
| `LicenseSpecifications/*/LicenseConfigurationArn` | `AWS::LicenseManager::LicenseConfiguration` |
| `NetworkInterfaces/*/NetworkInterfaceId` | `AWS::EC2::NetworkInterface` |
| `NetworkInterfaces/*/SubnetId` | `AWS::EC2::Subnet` |
| `PlacementGroupName` | `AWS::EC2::PlacementGroup` |
| `SecurityGroupIds` | `AWS::EC2::SecurityGroup` |
| `SsmAssociations/*/DocumentName` | `AWS::SSM::Document` |
| `SubnetId` | `AWS::EC2::Subnet` |
| `Volumes/*/VolumeId` | `AWS::EC2::Volume` |
| `VpcId` | `AWS::EC2::VPC` |

## External references (real AWS concepts with no CloudFormation type)

These properties point at things outside the resource registry (AMIs, account ids, regions, ARNs of unmanaged services, OIDs, etc.). Full list in `external_references.json`. Sample:

| source type | property | concept |
|---|---|---|
| `AWS::ACMPCA::Certificate` | `TemplateArn` | ACM-PCA certificate configuration template (EndEntityCertificate/V1), no CFN res |
| `AWS::ACMPCA::Certificate` | `ApiPassthrough/Extensions/CertificatePolicies/*/CertPolicyId` | Object Identifier (OID) of certificate policy, not a CFN resource |
| `AWS::ACMPCA::Certificate` | `ApiPassthrough/Extensions/SubjectAlternativeNames/*/DirectoryName/Organization` | X.509 certificate subject Organization (O) field, a free-form legal name, not an |
| `AWS::ACMPCA::Certificate` | `ApiPassthrough/Extensions/SubjectAlternativeNames/*/DirectoryName/OrganizationalUnit` | X.509 certificate subject OrganizationalUnit (OU) field, free-form text, not an  |
| `AWS::ACMPCA::Certificate` | `ApiPassthrough/Subject/Organization` | X.509 certificate subject Organization (O) field, free-form legal name |
| `AWS::ACMPCA::Certificate` | `ApiPassthrough/Subject/OrganizationalUnit` | X.509 certificate subject OrganizationalUnit (OU) field, free-form text |
| `AWS::ACMPCA::Certificate` | `ApiPassthrough/Extensions/SubjectAlternativeNames/*/RegisteredId` | OID (object identifier) string, a PKI concept with no CFN resource type |
| `AWS::ACMPCA::CertificateAuthority` | `CsrExtensions/SubjectInformationAccess/*/AccessLocation/Rfc822Name` | X.509 Rfc822Name (email) string, not a CFN resource |
| `AWS::ACMPCA::CertificateAuthority` | `CsrExtensions/SubjectInformationAccess/*/AccessLocation/DnsName` | X.509 DnsName string, not a CFN resource |
| `AWS::ACMPCA::CertificateAuthority` | `CsrExtensions/SubjectInformationAccess/*/AccessLocation/RegisteredId` | X.509 ObjectIdentifier (OID) string, not a CFN resource |
| `AWS::ACMPCA::CertificateAuthority` | `Subject/Organization` | X.509 subject Organization (O) field, free-form legal name |
| `AWS::ACMPCA::CertificateAuthority` | `Subject/OrganizationalUnit` | X.509 subject OrganizationalUnit (OU) field, free-form text |
| `AWS::ACMPCA::CertificateAuthority` | `CsrExtensions/SubjectInformationAccess/*/AccessLocation/DirectoryName/Organization` | X.509 directory-name Organization (O) field, free-form text |
| `AWS::ACMPCA::CertificateAuthority` | `CsrExtensions/SubjectInformationAccess/*/AccessLocation/DirectoryName/OrganizationalUnit` | X.509 directory-name OrganizationalUnit (OU) field, free-form text |
| `AWS::ACMPCA::CertificateAuthority` | `KeyStorageSecurityStandard` | Compliance standard enum string (e.g. FIPS_140_2_LEVEL_3), not a SecurityHub Sta |
| `AWS::ACMPCA::Permission` | `SourceAccount` | Calling AWS account id, no CloudFormation resource type |
| `AWS::ARCRegionSwitch::Plan` | `Workflows/*/Steps/*/ExecutionBlockConfiguration/ArcRoutingControlConfig/ExternalId` | ExternalId for cross-account role assumption, not a CFN resource |
| `AWS::ARCRegionSwitch::Plan` | `Workflows/*/Steps/*/ExecutionBlockConfiguration/GlobalAuroraConfig/ExternalId` | ExternalId for cross-account role assumption, not a CFN resource |
| `AWS::ARCRegionSwitch::Plan` | `Workflows/*/Steps/*/ExecutionBlockConfiguration/RegionSwitchPlanConfig/ExternalId` | ExternalId for cross-account role assumption, not a CFN resource |
| `AWS::ARCRegionSwitch::Plan` | `Workflows/*/Steps/*/ExecutionBlockConfiguration/Route53HealthCheckConfig/ExternalId` | ExternalId for cross-account role assumption, not a CFN resource |
| `AWS::ARCRegionSwitch::Plan` | `Workflows/*/Steps/*/ExecutionBlockConfiguration/DocumentDbConfig/ExternalId` | ExternalId for cross-account role assumption, not a CFN resource |
| `AWS::ARCRegionSwitch::Plan` | `Workflows/*/Steps/*/ExecutionBlockConfiguration/RdsPromoteReadReplicaConfig/ExternalId` | ExternalId for cross-account role assumption, not a CFN resource |
| `AWS::ARCRegionSwitch::Plan` | `Workflows/*/Steps/*/ExecutionBlockConfiguration/RdsCreateCrossRegionReadReplicaConfig/ExternalId` | ExternalId for cross-account role assumption, not a CFN resource |
| `AWS::ARCRegionSwitch::Plan` | `Version` | Plan version identifier string, not a Lambda Version |
| `AWS::ARCRegionSwitch::Plan` | `Workflows/*/Steps/*/ExecutionBlockConfiguration/EksResourceScalingConfig/KubernetesResourceType/ApiVersion` | Kubernetes API version string (apps/v1 etc.), not a Lambda version |
| `AWS::ARCRegionSwitch::Plan` | `Workflows/*/Steps/*/ExecutionBlockConfiguration/CustomActionLambdaConfig/Lambdas/*/ExternalId` | External identifier string for a Lambda in cross-account context; no dedicated C |
| `AWS::ARCRegionSwitch::Plan` | `Workflows/*/Steps/*/ExecutionBlockConfiguration/Ec2AsgCapacityIncreaseConfig/Asgs/*/ExternalId` | External identifier for an ASG, likely a cross-account/cross-region opaque ID wi |
| `AWS::ARCRegionSwitch::Plan` | `Workflows/*/Steps/*/ExecutionBlockConfiguration/EcsCapacityIncreaseConfig/Services/*/ExternalId` | External identifier for an ECS service, likely cross-account opaque ID with no C |
| `AWS::ARCRegionSwitch::Plan` | `Workflows/*/Steps/*/ExecutionBlockConfiguration/EksResourceScalingConfig/EksClusters/*/ExternalId` | External identifier for an EKS cluster in cross-account context, no CFN type for |
| `AWS::ARCRegionSwitch::Plan` | `Route53HealthChecks/RecordNames` | DNS record names (strings) for Route 53 health checks; record name is not a CFN  |

## Output files

- `reference_catalog.json` — `{source_type: {property_path: destination_type}}` (the map you asked for)
- `reference_catalog_in_registry.json` — same, restricted to destinations that exist as CFN types in the corpus
- `reference_catalog_detailed.json` — adds `in_registry`, `source` (how resolved), `confidence`, full `path`
- `external_references.json` — properties referencing AWS concepts with no CFN type

