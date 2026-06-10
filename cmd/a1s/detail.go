package main

import (
	"github.com/chucklehead-dev/a1s/internal/awsclient"
)

// ccDetailGetter aliases awsclient.CCDetailGetter (the production
// fetch.DetailGetter over CloudControl GetResource).
type ccDetailGetter = awsclient.CCDetailGetter
