package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"

	newProvider "google/provider/new/google/provider"
	oldProvider "google/provider/old/google/provider"

	"github.com/GoogleCloudPlatform/magic-modules/tools/diff-processor/breaking_changes"
	"github.com/GoogleCloudPlatform/magic-modules/tools/diff-processor/detector"
	"github.com/GoogleCloudPlatform/magic-modules/tools/diff-processor/diff"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/spf13/cobra"
)

const runAllDesc = "Run all diff-processor checks in a single process and output structured JSON."

// RunAllResult holds the combined structured output of all 5 diff-processor checks.
type RunAllResult struct {
	BreakingChanges        []breaking_changes.BreakingChange              `json:"breakingChanges"`
	MissingTests           map[string]*detector.MissingTestInfo           `json:"missingTests,omitempty"`
	ExhaustiveMissingTests map[string]*detector.ExhaustiveMissingTestInfo `json:"exhaustiveMissingTests,omitempty"`
	UnreadableTests        detector.UnreadableTestsReport                 `json:"unreadableTests"`
	MissingDocs            MissingDocsSummary                             `json:"missingDocs"`
	MissingIdentity        map[string]*detector.MissingIdentityInfo       `json:"missingIdentity"`
}

type runAllOptions struct {
	rootOptions                 *rootOptions
	computeSchemaDiff           func() diff.SchemaDiff
	computeDatasourceSchemaDiff func() diff.SchemaDiff
	resourceMap                 func() map[string]*schema.Resource
	readServiceTests            func(serviceDir string) ([]string, map[string]error, error)
	knownTests                  []string
	stdout                      io.Writer

	servicesDir             string
	changedServices         []string
	exhaustive              bool
	exhaustiveChangedFields bool
	includeCovered          bool
}

func newRunAllCmd(rootOptions *rootOptions) *cobra.Command {
	o := &runAllOptions{
		rootOptions:       rootOptions,
		computeSchemaDiff: getSchemaDiff,
		computeDatasourceSchemaDiff: func() diff.SchemaDiff {
			return diff.ComputeSchemaDiff(oldProvider.DatasourceMap(), newProvider.DatasourceMap())
		},
		resourceMap:      newProvider.ResourceMap,
		readServiceTests: readServiceTests,
		knownTests:       detector.KnownUnreadableTests,
		stdout:           os.Stdout,
	}
	cmd := &cobra.Command{
		Use:   "run-all REPO_DIR",
		Short: runAllDesc,
		Long:  runAllDesc,
		Args:  cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			return o.run(args)
		},
	}
	cmd.Flags().StringVar(&o.servicesDir, "services-dir", "", "Path to services directory (defaults to REPO_DIR/google/services)")
	cmd.Flags().StringSliceVar(&o.changedServices, "changed-services", nil, "Changed service names to check for unreadable tests")
	cmd.Flags().BoolVar(&o.exhaustive, "exhaustive", false, "Check that new fields are exhaustively tested (SET, MODIFY, UNSET at every nesting level)")
	cmd.Flags().BoolVar(&o.exhaustiveChangedFields, "exhaustive-changed-fields", false, "When --exhaustive is enabled, also check modified existing fields in addition to newly added fields")
	cmd.Flags().BoolVar(&o.includeCovered, "include-covered", false, "When --exhaustive is enabled, also include resources whose target fields are all covered or exempt")
	return cmd
}

func (o *runAllOptions) run(args []string) error {
	repoDir := args[0]
	servicesDir := o.servicesDir
	if servicesDir == "" {
		servicesDir = filepath.Join(repoDir, "google", "services")
	}

	sd := o.computeSchemaDiff()

	result := RunAllResult{
		BreakingChanges: computeBreakingChanges(sd),
	}

	allTests, errs := readTestsForSchemaDiff(servicesDir, sd)
	for path, err := range errs {
		log.Printf("error reading path: %s, err: %v", path, err)
	}

	if o.exhaustive {
		var resMap map[string]*schema.Resource
		if o.resourceMap != nil {
			resMap = o.resourceMap()
		}
		exhaustiveMissing, err := detector.DetectExhaustiveTests(sd, resMap, allTests, detector.ExhaustiveOptions{
			IncludeChangedFields: o.exhaustiveChangedFields,
			IncludeCovered:       o.includeCovered,
		})
		if err != nil {
			return fmt.Errorf("error detecting exhaustive missing tests: %v", err)
		}
		result.ExhaustiveMissingTests = exhaustiveMissing
	} else {
		missingTests, err := detector.DetectMissingTests(sd, allTests)
		if err != nil {
			return fmt.Errorf("error detecting missing tests: %v", err)
		}
		result.MissingTests = missingTests
	}

	unreadable, err := detectUnreadableTests(servicesDir, o.changedServices, o.readServiceTests, o.knownTests)
	if err != nil {
		return err
	}
	result.UnreadableTests = unreadable

	missingDocs, err := detectMissingDocs(sd, o.computeDatasourceSchemaDiff(), repoDir)
	if err != nil {
		return err
	}
	result.MissingDocs = missingDocs

	missingIdentity, err := detectMissingIdentity(sd, servicesDir)
	if err != nil {
		return fmt.Errorf("error detecting missing identity coverage: %v", err)
	}
	result.MissingIdentity = missingIdentity

	if err := json.NewEncoder(o.stdout).Encode(result); err != nil {
		return fmt.Errorf("error encoding json: %w", err)
	}
	return nil
}
