// SPDX-FileCopyrightText: 2026 SAP SE or an SAP affiliate company
// SPDX-License-Identifier: Apache-2.0

package renovate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sapcc/go-makefile-maker/internal/core"
	"github.com/sapcc/go-makefile-maker/internal/golang"
)

func TestRenderConfigOutput(t *testing.T) {
	tests := []struct {
		name           string
		forkProcessing bool
		outputFile     string
	}{
		{
			name:       "default output",
			outputFile: ".github/renovate.json5",
		},
		{
			name:           "fork processing enabled",
			forkProcessing: true,
			outputFile:     "renovate.json",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Chdir(t.TempDir())

			configFiles := []string{".github/renovate.json5", ".github/renovate.json", "renovate.json"}
			for _, path := range append(configFiles, "unrelated.txt") {
				writeTestFile(t, path, "stale")
			}

			cfg := core.Configuration{
				Renovate: core.RenovateConfig{
					Enabled:        true,
					ForkProcessing: tt.forkProcessing,
				},
			}
			RenderConfig(cfg, golang.ScanResult{}, nil)

			for _, path := range configFiles {
				if path == tt.outputFile {
					assertFileExists(t, path, true)
				} else {
					assertFileExists(t, path, false)
				}
			}
			assertFileExists(t, "unrelated.txt", true)

			content, err := os.ReadFile(tt.outputFile)
			if err != nil {
				t.Fatalf("cannot read %s: %v", tt.outputFile, err)
			}
			if tt.forkProcessing {
				if !strings.Contains(string(content), `"forkProcessing": "enabled"`) {
					t.Errorf("%s does not enable forkProcessing", tt.outputFile)
				}
			} else if strings.Contains(string(content), "forkProcessing") {
				t.Errorf("%s should not contain forkProcessing", tt.outputFile)
			}
		})
	}
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if dir := filepath.Dir(path); dir != "." {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatalf("cannot create directory %s: %v", dir, err)
		}
	}
	if err := os.WriteFile(path, []byte(content), 0o666); err != nil {
		t.Fatalf("cannot write %s: %v", path, err)
	}
}

func assertFileExists(t *testing.T, path string, shouldExist bool) {
	t.Helper()
	_, err := os.Stat(path)
	exists := !os.IsNotExist(err)

	if shouldExist && !exists {
		t.Errorf("%s should exist but doesn't", path)
	}
	if !shouldExist && exists {
		t.Errorf("%s should not exist but does", path)
	}
}
