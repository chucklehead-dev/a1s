export const meta = {
  name: 'cfn-verify2',
  description: 'Exhaustively verify all remaining auto-resolved segment-unique CFN reference mappings',
  phases: [{ title: 'Verify2', detail: 'audit every unverified segment-unique mapping' }],
}

const dir = '/home/chuck/src/a2s/refs/batches'
const out = '/home/chuck/src/a2s/refs/out'
const pad = (n) => String(n).padStart(3, '0')

const VERIFY = (file) => `You are auditing automatically-derived inter-resource reference mappings from AWS CloudFormation schemas.

Read ${dir}/${file}: an array of {source_type, entries[]}, each entry = {path, proposed_target, why}. proposed_target was guessed purely because the property's leaf name matched that type's final segment — this is OFTEN WRONG for generic words. Be skeptical.

For each entry judge whether proposed_target is the resource this property actually references:
- "confirm": correct. final_target = proposed_target.
- "correct": it IS a reference but to a DIFFERENT type. final_target = the corrected "AWS::..." type.
- "reject": NOT a cross-resource reference. final_target="". Reject when the property is:
   * the resource's own id/arn/name (self),
   * a data field/column/attribute NAME, a data TYPE name, an enum, a tag, an owner string, a region/AZ, a version string, or any free-form value — NOT a pointer to a separate AWS resource of the proposed type,
   * an intra-document element (a sub-part defined within the same resource).
  Common false matches to REJECT: FieldName/FieldId→Cases::Field (these name data fields, not a Cases Field resource), CustomAction inside a QuickSight visual→Chatbot::CustomAction, a data Type→Cassandra::Type, Owner→DataZone::Owner, Location/AvailabilityZone→GameLift::Location, a Lambda Version string vs an actual AWS::Lambda::Version resource — use judgement.
Use the path: a deeply-nested leaf inside a visualization/definition tree is usually intra-document data, not a resource reference.

Write JSON to ${out}/${file}, EXACT shape:
{"results":[{"path":"...","source_type":"...","verdict":"confirm|correct|reject","final_target":"AWS::... or empty string","reason":"short"}]}
One object per entry; preserve path and source_type verbatim. Write ONLY the JSON file (valid JSON). Then reply: wrote <N>`

const thunks = []
for (let i = 30; i <= 86; i++) {
  const f = `verify_${pad(i)}.json`
  thunks.push(() => agent(VERIFY(f), {label: f, phase: 'Verify2', agentType: 'general-purpose'}))
}
const res = await parallel(thunks)
const ok = res.filter(Boolean).length
return { dispatched: thunks.length, completed: ok, failed: thunks.length - ok }
