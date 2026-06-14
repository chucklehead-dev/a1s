# related.tape — the related-references flow: `o` on a row opens the related
# references modal, `enter` on a secondary-key row scans the target type until
# it finds the matching primary identifier, peeks the referenced resource as
# read-only YAML, and `esc` unwinds back to the list.
#
# Uses the relation-pair world (tests/vhs/start-related-world.sh) which seeds
# every Redshift cluster detail with an IAM role ARN. The ARN is a secondary key
# for AWS::IAM::Role, so the recording shows the "searching … (page N)" status
# before the role peek opens.
#
# Run from the repo root with the related world up, or via record-all.sh.

Output docs/demo/related.gif
Output .tmp/vhs-demo/frames/related.txt

Set Shell "bash"
Set Width 1200
Set Height 750
Set FontSize 14
Set FontFamily "JetBrains Mono,Noto Color Emoji"
Set Theme "Catppuccin Mocha"
Set Padding 12
Set TypingSpeed 60ms

Hide
Type "source tests/vhs/.related-env.sh && a1s_related"
Enter
Sleep 5s
Show

# Establish the investigation group list.
Sleep 2s

# Open the related references modal for the selected row.
Type "o"
Sleep 3s

# The modal shows the IamRoles reference as a secondary-key row.
# Press enter to scan for and peek the IAM role.
Enter
Sleep 4s

# The peek shows the IAM role YAML. Press esc to close the peek.
Escape
Sleep 1.5s

# Press esc again to close the related references modal.
Escape
Sleep 2s
