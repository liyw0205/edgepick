// Package shells embeds the launcher shared by native clients.
package shells

import _ "embed"

//go:embed console.html
var Console string
