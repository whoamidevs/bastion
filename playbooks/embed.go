// Package playbooks embeds the built-in playbook catalogue.
package playbooks

import "embed"

// FS holds every built-in *.yaml playbook.
//
//go:embed *.yaml
var FS embed.FS
