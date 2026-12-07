// SPDX-FileCopyrightText: 2022 SAP SE or an SAP affiliate company
// SPDX-License-Identifier: Apache-2.0

package ghworkflow

import (
	"fmt"
	"strings"

	. "go.xyrillian.de/gg/option"

	"github.com/sapcc/go-makefile-maker/internal/core"
)

// This workflow contains only linters and checks which run fast.
// It runs before the other workflows to reduce the amount of created GitHub Action workflows in case of basic errors.
func checksWorkflow(cfg core.Configuration) Option[workflow] {
	ghwCfg := cfg.GitHubWorkflow
	w := newWorkflow("Checks", ghwCfg.Global.DefaultBranch, nil)
	w.On.WorkflowDispatch.manualTrigger = true
	j := baseJobWithGo("Checks", cfg)

	// see https://github.com/golangci/golangci-lint-action#annotations
	w.Permissions.Checks = tokenScopeWrite
	j.addStep(jobStep{
		Name: "Run golangci-lint",
		Uses: core.GolangciLintAction,
		With: map[string]any{
			"version": core.GolangCiLintVersion,
		},
	})

	if cfg.ShellCheck.IsEnabled() {
		// delete the pretty out of date installed version of shellcheck so that make install-shellcheck installs the current version
		if !ghwCfg.IsSelfHostedRunner {
			j.addStep(jobStep{
				Name: "Delete pre-installed shellcheck",
				Run:  `sudo rm -f "$(which shellcheck)"`,
			})
		}
		j.addStep(jobStep{
			Name: "Run shellcheck",
			Run:  "make run-shellcheck",
		})
	}

	if ghwCfg.SecurityChecks.IsEnabled() {
		j.addStep(jobStep{
			Name: "Dependency Licenses Review",
			Run:  "make check-dependency-licenses",
		})
	}

	// TODO: reenable in GitHub Enterprise once this action is allowed again
	if !strings.HasPrefix(cfg.Metadata.URL, "https://github.wdf.sap.corp") {
		j.addStep(jobStep{
			Name: "Check for spelling errors",
			Uses: core.TyposAction,
			Env: map[string]string{
				"CLICOLOR": "1",
			},
		})
	}

	if ghwCfg.License.IsEnabled() {
		j.addStep(jobStep{
			Name: "Check if source code files have license header",
			Run:  "make check-addlicense",
		})
	}

	if cfg.Reuse.IsEnabled() {
		j.addStep(jobStep{
			Name: "REUSE Compliance Check",
			Uses: core.ReuseAction,
		})
		j.addStep(jobStep{
			Name: "Set remote HEAD",
			Run: fmt.Sprintf(`# go-makefile-maker reads refs/remotes/origin/HEAD to detect the default
# branch, which actions/checkout does not set in a shallow clone.
git fetch --no-tags --depth=1 origin %q
git remote set-head origin %q`, ghwCfg.Global.DefaultBranch, ghwCfg.Global.DefaultBranch),
		})
		j.addStep(jobStep{
			Name: "Regenerate REUSE.toml",
			Run:  "go run github.com/sapcc/go-makefile-maker@latest",
		})
		j.addStep(jobStep{
			Name: "Check for REUSE.toml drift",
			Run: `if ! git diff --exit-code REUSE.toml; then
  echo ""
  echo "REUSE.toml is out of sync!"
  echo "Run 'go-makefile-maker' locally and commit the updated REUSE.toml."
  exit 1
fi`,
		})
	}

	w.Jobs = map[string]job{"checks": j}
	return Some(w)
}
