// Package kairos supplies the extension shipped with this build.
package kairos

import "embed"

// Extension excludes the installation-specific pairing file, even on a rebuild.
//
//go:embed extension/*.js extension/*.html extension/*.css extension/manifest.json extension/README.md extension/icons extension/vendor
var Extension embed.FS
