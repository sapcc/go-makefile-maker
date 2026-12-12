// SPDX-FileCopyrightText: 2022 SAP SE or an SAP affiliate company
// SPDX-License-Identifier: Apache-2.0

package renovate

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"strings"

	"github.com/sapcc/go-bits/logg"
	"github.com/sapcc/go-bits/must"
	. "go.xyrillian.de/gg/option"

	"github.com/sapcc/go-makefile-maker/internal/core"
	"github.com/sapcc/go-makefile-maker/internal/golang"
	"github.com/sapcc/go-makefile-maker/internal/util"
)

type constraints struct {
	Go string `json:"go,omitempty"`
}

type config struct {
	Schema                 string             `json:"$schema"`
	Extends                []string           `json:"extends"`
	Assignees              []string           `json:"assignees,omitempty"`
	CommitMessageAction    string             `json:"commitMessageAction,omitempty"`
	ForkProcessing         string             `json:"forkProcessing,omitempty"`
	IgnorePaths            []string           `json:"ignorePaths,omitempty"`
	MinimumReleaseAge      string             `json:"minimumReleaseAge,omitempty"`
	Constraints            *constraints       `json:"constraints,omitempty"`
	DependencyDashboard    map[string]any     `json:"dependencyDashboard,omitempty"`
	OsvVulnerabilityAlerts bool               `json:"osvVulnerabilityAlerts,omitempty"`
	PostUpdateOptions      []string           `json:"postUpdateOptions,omitempty"`
	PackageRules           []core.PackageRule `json:"packageRules,omitempty"`
	CustomManagers         []any              `json:"customManagers,omitempty"`
	CustomDatasources      map[string]any     `json:"customDatasources,omitempty"`
	PrHourlyLimit          int                `json:"prHourlyLimit"`
	Schedule               []string           `json:"schedule,omitempty"`
	SemanticCommits        string             `json:"semanticCommits,omitempty"`
}

// RenderConfig writes the renovate configuration files from the provided config and scan results.
func RenderConfig(cfg core.Configuration, scanResult golang.ScanResult, generatedGHWorkflowPaths []string) {
	isGoMakefileMakerRepo := scanResult.ModulePath == "github.com/sapcc/go-makefile-maker"
	isInternalRenovate := strings.HasPrefix(cfg.Metadata.URL, "https://github.wdf.sap.corp")

	// Our default rule is to have Renovate send us PRs once a week. (More
	// frequent PRs become too overwhelming with the sheer amount of repos that
	// we manage.) Friday works well for this because when we merge, we can let
	// the changes simmer in QA over the weekend, and then have high confidence
	// when we deploy these updates on Monday.
	schedule := "before 8am on Friday"
	if isInternalRenovate {
		schedule = "on Friday"
	}
	// However, for pure library repos, we do the PRs on Thursday instead, so
	// that the dependency updates in these library repos trickle down into the
	// application repos without an extra week of delay.
	//
	// TODO: checking on GoVersion is only an aid until we can properly detect rust applications
	if scanResult.GoVersion != "" && len(cfg.Binaries) == 0 {
		schedule = "before 8am on Thursday"
		if isInternalRenovate {
			schedule = "on Thursday"
		}
	}

	renovateConfig := config{
		Schema: "https://docs.renovatebot.com/renovate-schema.json",
		Extends: []string{
			"config:recommended",
			"default:pinDigestsDisabled",
			"docker:pinDigests",
			"mergeConfidence:all-badges",
		},
		Assignees: cfg.Renovate.Assignees,
		// CommitMessageAction is the verb that appears at the start of Renovate's
		// commit messages (and therefore, PR titles). The default value is "Update".
		// We choose something more specific because some of us have filter rules
		// in their mail client to separate Renovate PRs from other PRs.
		CommitMessageAction:    "Renovate: Update",
		OsvVulnerabilityAlerts: true,
		MinimumReleaseAge:      "3 days",
		PrHourlyLimit:          0,
		Schedule:               []string{schedule},
		SemanticCommits:        "disabled",
	}
	renovateConfig.DependencyDashboard = map[string]any{"osvVulnerabilitySummary": "all"}
	if isGoMakefileMakerRepo {
		// receive e.g. critical Go compiler updates immediately
		renovateConfig.MinimumReleaseAge = ""
	}
	if cfg.Renovate.ForkProcessing {
		renovateConfig.ForkProcessing = "enabled"
	}

	// Digest-only updates (e.g. pinned GitHub Actions) don't include a version bump,
	// so Renovate can't fetch release notes and the PR body's changelog link falls
	// back to an empty "/compare/<old>..<new>" URL without repo prefix. Populate a
	// templated changelogUrl so the link resolves to the correct GitHub compare view.
	//
	// We match on the github-releases datasource (used by our custom regex managers
	// and the native github-actions manager) and template the URL from packageName
	// directly, because {{sourceUrl}} is not always populated for digest updates
	// tracked via custom regex managers.
	// See https://www.jvt.me/posts/2025/05/08/renovate-digest-changelog/
	renovateConfig.PackageRules = append(renovateConfig.PackageRules, core.PackageRule{
		MatchDatasources: []string{"github-releases", "github-tags"},
		MatchUpdateTypes: []string{"digest"},
		ChangelogURL:     "https://github.com/{{packageName}}/compare/{{currentDigest}}..{{newDigest}}",
	})

	if scanResult.GoVersion != "" {
		renovateConfig.Constraints = &constraints{
			Go: cfg.Renovate.GoVersion,
		}
		renovateConfig.PostUpdateOptions = append([]string{"gomodTidy", "gomodUpdateImportPaths"}, renovateConfig.PostUpdateOptions...)

		// Default package rules.
		// More explicit rules must come after more generic ones, as otherwise things get rematched/grouped again
		//
		// NOTE: When changing this list, please also adjust the documentation for
		// default package rules in the README.

		// combine all dependencies not under github.com/sapcc/
		renovateConfig.PackageRules = append(renovateConfig.PackageRules, core.PackageRule{
			MatchPackageNames: []string{`/.*/`},
			MatchUpdateTypes:  []string{"minor", "patch"},
			GroupName:         "External dependencies",
			AutoMerge:         false,
		})
		// combine and automerge all dependencies under github.com/sapcc/
		renovateConfig.PackageRules = append(renovateConfig.PackageRules, core.PackageRule{
			MatchPackageNames: []string{`/^github\.com\/sapcc\/.*/`},
			GroupName:         "github.com/sapcc",
			AutoMerge:         true,
		})

		renovateConfig.PackageRules = append(renovateConfig.PackageRules, core.PackageRule{
			MatchPackageNames:  []string{"go", "golang", "actions/go-versions"},
			GroupName:          "golang",
			SeparateMinorPatch: Some(true),
		})
		renovateConfig.PackageRules = append(renovateConfig.PackageRules, core.PackageRule{
			MatchPackageNames:           []string{"go", "golang", "actions/go-versions"},
			MatchUpdateTypes:            []string{"minor", "major"},
			DependencyDashboardApproval: Some(true),
		})
	}

	if cfg.GitHubWorkflow != nil && cfg.GitHubWorkflow.IsSelfHostedRunner {
		renovateConfig.PackageRules = append(renovateConfig.PackageRules, core.PackageRule{
			MatchPackageNames: []string{"actions/upload-artifact"},
			AllowedVersions:   "v2",
		})
	}

	// in repos that are not go-makefile-maker itself, disable updates of
	// Docker images and everything in the GitHub Actions managed by go-makefile-maker
	if isGoMakefileMakerRepo {
		renovateConfig.Extends = append(renovateConfig.Extends, "docker:enableMajor", "customManagers:dockerfileVersions")
		// Ignore Dockerfile templates that contain Go template expressions which
		// confuse the dockerfile manager (it tries to resolve e.g. "{{" as an image name).
		renovateConfig.IgnorePaths = append(renovateConfig.IgnorePaths, "**/Dockerfile.tmpl")
		// Disable pinDigests for Docker images managed through custom.regex managers
		// since those are tracked as plain version strings in constants.go, not as digests.
		renovateConfig.PackageRules = append(renovateConfig.PackageRules, core.PackageRule{
			MatchPackageNames: []string{"alpine", "postgres"},
			MatchManagers:     []string{"custom.regex"},
			PinDigests:        Some(false),
		})
	} else {
		if cfg.Dockerfile.Enabled {
			renovateConfig.Extends = append(renovateConfig.Extends, "docker:disable")
		}
		if len(generatedGHWorkflowPaths) > 0 {
			renovateConfig.PackageRules = append(renovateConfig.PackageRules, core.PackageRule{
				MatchFileNames: generatedGHWorkflowPaths,
				Enabled:        Some(false),
			})
		}
	}

	// Custom package rules specified in config.
	//
	// Renovate will evaluate all packageRules and not stop once it gets a first match
	// therefore the packageRules should be in the order of importance so that user
	// defined rules can override settings from earlier rules.
	renovateConfig.PackageRules = append(renovateConfig.PackageRules, cfg.Renovate.PackageRules...)

	// CustomManagers specified in config.
	//
	// With customManagers using regex you can configure Renovate so it finds dependencies
	// that are not detected by its other built-in package managers.
	renovateConfig.CustomManagers = append(renovateConfig.CustomManagers, cfg.Renovate.CustomManagers...)
	renovateConfig.CustomDatasources = cfg.Renovate.CustomDatasources

	var buf bytes.Buffer
	buf.WriteString("// This file is AUTOGENERATED with https://github.com/sapcc/go-makefile-maker -- DO NOT EDIT. Edit Makefile.maker.yaml instead.\n")
	encoder := json.NewEncoder(&buf)
	encoder.SetIndent("", "  ")
	encoder.SetEscapeHTML(false) // in order to preserve `<` in allowedVersions field
	must.Succeed(encoder.Encode(renovateConfig))

	outputFile := ".github/renovate.json5"
	if cfg.Renovate.ForkProcessing {
		// Hosted Renovate checks the repository root for renovate.json before
		// cloning, so fork processing requires the config at this exact path.
		outputFile = "renovate.json"
		must.Succeed(os.RemoveAll(".github/renovate.json5"))
		must.Succeed(os.RemoveAll(".github/renovate.json"))
	} else {
		must.Succeed(os.MkdirAll(".github", 0750))
		must.Succeed(os.RemoveAll("renovate.json"))
		must.Succeed(os.RemoveAll(".github/renovate.json"))
	}

	must.Succeed(util.WriteFile(outputFile, buf.Bytes()))

	validator, err := exec.LookPath("renovate-config-validator")
	if err != nil {
		logg.Info("renovate-config-validator not found in PATH, skipping validation of generated %s file", outputFile)
	} else {
		logg.Debug("-> running renovate-config-validator")
		cmd := exec.Command(validator)
		cmd.Stderr = os.Stderr
		output, err := cmd.Output()
		if err != nil {
			logg.Fatal(string(output))
		}
	}
}
