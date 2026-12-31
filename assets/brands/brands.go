// Package brands has the logos of the networks that Polynet joins. They only say
// which kind a network is. They belong to their owners and are not covered by
// Polynet's license.
//
// tailscale.svg is client/web/src/assets/icons/tailscale-icon.svg of
// github.com/tailscale/tailscale. easytier.png is
// easytier-gui/src-tauri/icons/128x128@2x.png of github.com/EasyTier/EasyTier.
package brands

import _ "embed"

//go:embed tailscale.svg
var Tailscale []byte

//go:embed easytier.png
var EasyTier []byte
