// SPDX-FileCopyrightText: 2026 SAP SE or an SAP affiliate company
// SPDX-License-Identifier: Apache-2.0

package makefile

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// writeModuleFixture creates a main module that imports a package from module
// "example.com/used", whose own test imports module "example.com/unused".
// Like any dependency's test-only import, "example.com/unused" is in the module
// graph but compiled into nothing the main module builds or tests.
func writeModuleFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"main/go.mod": `module example.com/main

go 1.21

require example.com/used v0.0.0

replace example.com/used => ../used

replace example.com/unused => ../unused
`,
		"main/main.go": `package main

import _ "example.com/used"

func main() {}
`,
		"used/go.mod": `module example.com/used

go 1.21

require example.com/unused v0.0.0
`,
		"used/used.go": `package used
`,
		"used/used_test.go": `package used

import (
	"testing"

	_ "example.com/unused"
)

func TestNothing(t *testing.T) {}
`,
		"unused/go.mod": `module example.com/unused

go 1.21
`,
		"unused/unused.go": `package unused
`,
	}
	for name, content := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(root, "main")
}

// listedModulePaths runs the module listing command of the dependency licence
// check in dir and returns the paths of the modules it emits.
func listedModulePaths(t *testing.T, dir string, importedModulesOnly bool) []string {
	t.Helper()
	cmd := exec.Command("sh", "-c", licenseCheckModuleList(importedModulesOnly)) //nolint:gosec // the command is the fixed string under test
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOFLAGS=", "GOWORK=off", "GOPROXY=off")
	cmd.Stderr = os.Stderr
	output, err := cmd.Output()
	if err != nil {
		t.Fatalf("module listing command failed: %s", err.Error())
	}

	var paths []string
	decoder := json.NewDecoder(strings.NewReader(string(output)))
	for {
		var module struct{ Path string }
		err := decoder.Decode(&module)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("module listing command emitted invalid JSON: %s", err.Error())
		}
		paths = append(paths, module.Path)
	}
	slices.Sort(paths)
	return paths
}

func TestLicenseCheckModuleListCoversWholeModuleGraphByDefault(t *testing.T) {
	dir := writeModuleFixture(t)

	got := listedModulePaths(t, dir, false)
	want := []string{"example.com/main", "example.com/unused", "example.com/used"}
	if !slices.Equal(got, want) {
		t.Errorf("expected modules %v, got %v", want, got)
	}
}

func TestLicenseCheckModuleListCoversOnlyImportedModulesWhenRequested(t *testing.T) {
	dir := writeModuleFixture(t)

	got := listedModulePaths(t, dir, true)
	want := []string{"example.com/main", "example.com/used"}
	if !slices.Equal(got, want) {
		t.Errorf("expected modules %v, got %v", want, got)
	}
}
