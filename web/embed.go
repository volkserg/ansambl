package web

import "embed"

// Assets embeds the single-page UI and static stylesheets/scripts.
//
//go:embed index.html assets/*
var Assets embed.FS
