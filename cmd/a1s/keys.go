package main

import (
	appkeys "github.com/chucklehead-dev/a1s/internal/app/keys"
)

// The key-binding vocabulary lives in internal/app/keys; these aliases keep
// the package-local names the screens and registry read.
type keyMap = appkeys.Map

type helpLayout = appkeys.HelpLayout
