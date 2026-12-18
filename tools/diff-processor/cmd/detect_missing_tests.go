package cmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"

	newProvider "google/provider/new/google/provider"

	"github.com/GoogleCloudPlatform/magic-modules/tools/diff-processor/detector"
	"github.com/GoogleCloudPlatform/magic-modules/tools/diff-processor/diff"
	"github.com/GoogleCloudPlatform/magic-modules/tools/test-reader/reader"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/spf13/cobra"
)

const detectMissingTestsDesc = "Run the missing test detector using the given services directory"

type detectMissingTestsOptions struct {
	rootOptions             *rootOptions
	computeSchemaDiff       func() diff.SchemaDiff
	resourceMap             func() map[string]*schema.Resource
	stdout                  io.Writer
	exhaustive              bool
	exhaustiveChangedFields bool
	includeCovered          bool
	format                  string
}

func newDetectMissingTestsCmd(rootOptions *rootOptions) *cobra.Command {
	o := &detectMissingTestsOptions{
		rootOptions:       rootOptions,
		computeSchemaDiff: getSchemaDiff,
		resourceMap:       newProvider.ResourceMap,
		stdout:            os.Stdout,
		format:            "json",
	}
	cmd := &cobra.Command{
		Use:   "detect-missing-tests SERVICES_DIR",
		Short: detectMissingTestsDesc,
		Long:  detectMissingTestsDesc,
		Args:  cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			return o.run(args)
		},
	}
	cmd.Flags().BoolVar(&o.exhaustive, "exhaustive", false, "Check that new fields are exhaustively tested (SET, MODIFY, UNSET at every nesting level)")
	cmd.Flags().BoolVar(&o.exhaustiveChangedFields, "exhaustive-changed-fields", false, "When --exhaustive is enabled, also check modified existing fields in addition to newly added fields")
	cmd.Flags().BoolVar(&o.includeCovered, "include-covered", false, "When --exhaustive is enabled, also include resources whose target fields are all covered or exempt")
	cmd.Flags().StringVar(&o.format, "format", "json", "Output format when --exhaustive is enabled (json or markdown)")
	return cmd
}

func (o *detectMissingTestsOptions) run(args []string) error {
	sd := o.computeSchemaDiff()
	allTests, errs := readTestsForSchemaDiff(args[0], sd)
	for path, err := range errs {
		log.Printf("error reading path: %s, err: %v", path, err)
	}

	if o.exhaustive {
		if o.format != "" && o.format != "json" && o.format != "markdown" {
			return fmt.Errorf("unsupported --format %q (must be \"json\" or \"markdown\")", o.format)
		}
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
		if o.format == "markdown" {
			_, err := io.WriteString(o.stdout, detector.FormatExhaustiveMarkdown(exhaustiveMissing))
			return err
		}
		if err := json.NewEncoder(o.stdout).Encode(exhaustiveMissing); err != nil {
			return fmt.Errorf("error encoding json: %w", err)
		}
		return nil
	}

	missingTests, err := detector.DetectMissingTests(sd, allTests)
	if err != nil {
		return fmt.Errorf("error detecting missing tests: %v", err)
	}
	if err := json.NewEncoder(o.stdout).Encode(missingTests); err != nil {
		return fmt.Errorf("error encoding json: %w", err)
	}
	return nil
}

// readTestsForSchemaDiff scopes AST parsing to service subdirectories whose
// *_test.go files reference at least one resource present in sd.
func readTestsForSchemaDiff(servicesDir string, sd diff.SchemaDiff) ([]*reader.Test, map[string]error) {
	if len(sd) == 0 {
		return nil, nil
	}
	services, err := servicesForSchemaDiff(servicesDir, sd)
	if err != nil {
		return nil, map[string]error{servicesDir: err}
	}
	if len(services) == 0 {
		return nil, nil
	}
	return reader.ReadTestsForServices(servicesDir, services)
}

func servicesForSchemaDiff(servicesDir string, sd diff.SchemaDiff) ([]string, error) {
	dirs, err := os.ReadDir(servicesDir)
	if err != nil {
		return nil, err
	}
	resourcePatterns := make([][]byte, 0, len(sd))
	for resourceName := range sd {
		resourcePatterns = append(resourcePatterns, []byte(resourceName))
	}
	var services []string
	for _, dir := range dirs {
		if !dir.IsDir() {
			continue
		}
		servicePath := filepath.Join(servicesDir, dir.Name())
		files, err := os.ReadDir(servicePath)
		if err != nil {
			return nil, err
		}
		if serviceMentionsAnyResource(servicePath, files, resourcePatterns) {
			services = append(services, dir.Name())
		}
	}
	return services, nil
}

func serviceMentionsAnyResource(servicePath string, files []os.DirEntry, resourcePatterns [][]byte) bool {
	for _, file := range files {
		if !strings.HasSuffix(file.Name(), "_test.go") {
			continue
		}
		content, err := os.ReadFile(filepath.Join(servicePath, file.Name()))
		if err != nil {
			// Let ReadTestsForServices surface file read errors if needed.
			return true
		}
		for _, pattern := range resourcePatterns {
			if bytes.Contains(content, pattern) {
				return true
			}
		}
	}
	return false
}
