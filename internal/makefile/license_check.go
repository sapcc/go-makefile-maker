// SPDX-FileCopyrightText: 2026 SAP SE or an SAP affiliate company
// SPDX-License-Identifier: Apache-2.0

package makefile

// licenseCheckModuleList returns the shell command that emits, as a stream of
// `go list -m -json` objects, the modules whose licenses the
// check-dependency-licenses target checks.
//
// By default this is the whole module graph. With importedModulesOnly, it is
// only the modules that provide a package imported by the project's own
// packages or tests. This leaves out modules that are in the graph only
// because a dependency's own tests import them, since they are never compiled
// into anything the project builds. Unlike the module graph, the imported
// packages depend on build constraints, so they are resolved for the current
// GOOS and GOARCH.
func licenseCheckModuleList(importedModulesOnly bool) string {
	if !importedModulesOnly {
		return `go list -m -mod=readonly -json all`
	}
	return `go list -mod=readonly -deps -test -f '{{with .Module}}{{.Path}}{{end}}' ./... | sort -u | xargs go list -m -mod=readonly -json`
}
