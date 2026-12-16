// Package sealed embeds stores.yaml, the list of stores the tool reads.
package sealed

import _ "embed"

// StoresYAML lists each store: the name its ids go under and the bantool
// scraper whose prices carry them, in the order the files write the ids.
//
//go:embed stores.yaml
var StoresYAML []byte
