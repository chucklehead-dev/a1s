export const meta = {
  name: 'cfn-resolve2',
  description: 'Resolve missed bare-type-named reference candidates to CFN types',
  phases: [{ title: 'Resolve2', detail: 'classify bare type-named properties' }],
}
const dir = '/home/chuck/src/a2s/refs/batches'
const out = '/home/chuck/src/a2s/refs/out'
const pad = (n) => String(n).padStart(3, '0')

const RESOLVE = (file) => `You are cataloguing inter-resource references in AWS CloudFormation resource type schemas.

Read the JSON file at ${dir}/${file}: an array of {source_type, entries[]}. Each entry is a property whose NAME resembles an AWS resource type but which carries NO Id/Arn suffix, so it MIGHT be a reference OR might just be a plain value (a version string, a framework name, a data type, an org-unit field in a certificate subject, etc.). Be skeptical — most of these are NOT references.
- path: JSON-pointer ('*' = array element); the leaf and any qualifier matter.
- name: the property's leaf name.
- desc: description (may be truncated) — USE THIS to decide.
- options: heuristic destination-type guesses; hints only, may be wrong/empty.

Classify each entry:
- "resource_ref": genuinely points to another AWS resource → target="AWS::Service::Resource" (e.g. an S3 "Bucket" property → AWS::S3::Bucket; a "Database" naming a Glue database → AWS::Glue::Database; an "IamInstanceProfile" → AWS::IAM::InstanceProfile). Only when the description/context shows it identifies a separate resource.
- "self": the resource's own field/name/id.
- "intra_document": a sub-element within the same resource document.
- "external_no_cfn_type": a real AWS concept with no CFN type (region, AZ, account id, OID, a certificate-subject Organization/OrganizationalUnit field, a git repository URL, an OAuth access token, a free-form version/framework string) → name it in reason.
- "unknown".
Reject plain values: a "Version"/"SchemaVersion" string, a "Framework" name, a "Location" string, a "Command" text, "Permissions" lists, a data "Type" — these are NOT resource references unless the description clearly says otherwise.

Write JSON to ${out}/${file}, EXACT shape:
{"results":[{"path":"...","source_type":"...","target":"AWS::... or empty string","classification":"resource_ref|self|intra_document|external_no_cfn_type|unknown","confidence":0.0,"reason":"short"}]}
One result per entry; preserve path and source_type. Write ONLY the JSON file (valid JSON). Then reply: wrote <N>`

const thunks = []
for (let i = 97; i <= 114; i++) {
  const f = `resolve_${pad(i)}.json`
  thunks.push(() => agent(RESOLVE(f), {label: f, phase: 'Resolve2', agentType: 'general-purpose'}))
}
const res = await parallel(thunks)
return { dispatched: thunks.length, completed: res.filter(Boolean).length }
