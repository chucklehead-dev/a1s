# eks-handoff.tape — EKS kubeconfig + k9s handoff: switch to demo EKS
# clusters, press enter to open the launch confirmation, confirm, then let a
# tape-local fake k9s binary show the KUBECONFIG handoff before returning to
# a1s with cleanup status.
#
# Run from the repo root with a demo world up (tests/vhs/start-demo-world.sh),
# or via tests/vhs/record-all.sh. The hidden setup creates fake `k9s` and `aws`
# binaries on PATH so the tape is deterministic and does not need local tools.

Output docs/demo/eks-handoff.gif
Output .tmp/vhs-demo/frames/eks-handoff.txt

Set Shell "bash"
Set Width 1200
Set Height 750
Set FontSize 14
Set FontFamily "JetBrains Mono,Noto Color Emoji"
Set Theme "Catppuccin Mocha"
Set Padding 12
Set TypingSpeed 60ms

Hide
Type `EKS_FAKE_BIN="$(mktemp -d "${TMPDIR:-/tmp}/a1s-eks-bin-XXXXXX")"`
Enter
Type `printf '#!/usr/bin/env bash\nprintf "\033[2J\033[H"\necho "k9s demo connected to platform-dev"\necho "KUBECONFIG=$KUBECONFIG"\nsleep 1\n' > "$EKS_FAKE_BIN/k9s"`
Enter
Type `printf '#!/usr/bin/env bash\nexit 0\n' > "$EKS_FAKE_BIN/aws"`
Enter
Type `chmod +x "$EKS_FAKE_BIN/k9s" "$EKS_FAKE_BIN/aws"`
Enter
Type `source tests/vhs/.demo-env.sh && PATH="$EKS_FAKE_BIN:$PATH" a1s_demo`
Enter
Sleep 5s
Show

# Switch to demo EKS clusters via the command palette.
Sleep 2s
Type ":"
Sleep 800ms
Type "eks-clusters"
Sleep 800ms
Enter
Sleep 4s

# Open the handoff confirmation.
Enter
Sleep 2.5s

# Confirm: DescribeCluster writes the kubeconfig, then fake k9s runs and exits.
Enter
Sleep 5s
