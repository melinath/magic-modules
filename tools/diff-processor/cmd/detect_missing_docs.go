package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"

	"github.com/GoogleCloudPlatform/magic-modules/tools/diff-processor/detector"
	"github.com/GoogleCloudPlatform/magic-modules/tools/diff-processor/diff"
	"github.com/spf13/cobra"

	newProvider "google/provider/new/google/provider"
	oldProvider "google/provider/old/google/provider"
)

const detectMissingDocDesc = `Compute list of fields missing documents`

type MissingDocsInfo struct {
	Name     string
	FilePath string
	Fields   []string
}

type detectMissingDocsOptions struct {
	rootOptions                 *rootOptions
	computeSchemaDiff           func() diff.SchemaDiff
	computeDatasourceSchemaDiff func() diff.SchemaDiff
	stdout                      io.Writer
}

type MissingDocsSummary struct {
	Resource   []detector.MissingDocDetails
	DataSource []detector.MissingDocDetails
}

func newDetectMissingDocsCmd(rootOptions *rootOptions) *cobra.Command {
	o := &detectMissingDocsOptions{
		rootOptions:       rootOptions,
		computeSchemaDiff: getSchemaDiff,
		computeDatasourceSchemaDiff: func() diff.SchemaDiff {
			return diff.ComputeSchemaDiff(oldProvider.DatasourceMap(), newProvider.DatasourceMap())
		},
		stdout: os.Stdout,
	}
	cmd := &cobra.Command{
		Use:   "detect-missing-docs",
		Short: detectMissingDocDesc,
		Long:  detectMissingDocDesc,
		Args:  cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			return o.run(args)
		},
	}
	return cmd
}
func (o *detectMissingDocsOptions) run(args []string) error {
	sum, err := detectMissingDocs(o.computeSchemaDiff(), o.computeDatasourceSchemaDiff(), args[0])
	if err != nil {
		return err
	}

	if err := json.NewEncoder(o.stdout).Encode(sum); err != nil {
		return fmt.Errorf("error encoding json: %w", err)
	}

	return nil
}

func detectMissingDocs(sd, datasourceSD diff.SchemaDiff, repoPath string) (MissingDocsSummary, error) {
	detectedResources, err := detector.DetectMissingDocs(sd, repoPath)
	if err != nil {
		return MissingDocsSummary{}, err
	}

	detectedDataSources, err := detector.DetectMissingDocsForDatasource(datasourceSD, repoPath)
	if err != nil {
		return MissingDocsSummary{}, err
	}

	return MissingDocsSummary{
		Resource:   sortMissingDocDetails(detectedResources),
		DataSource: sortMissingDocDetails(detectedDataSources),
	}, nil
}

func sortMissingDocDetails(m map[string]detector.MissingDocDetails) []detector.MissingDocDetails {
	itemNames := slices.Sorted(maps.Keys(m))
	arr := []detector.MissingDocDetails{}
	for _, itemName := range itemNames {
		details := m[itemName]
		arr = append(arr, detector.MissingDocDetails{
			Name:     itemName,
			FilePath: details.FilePath,
			Fields:   details.Fields,
		})
	}
	return arr
}
