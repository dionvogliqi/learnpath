package main

import "embed"

// dataFS holds the skill graph and the seed files for fallbacks.
//
//go:embed data
var dataFS embed.FS
