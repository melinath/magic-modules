package cmd

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/GoogleCloudPlatform/magic-modules/tools/diff-processor/diff"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func TestRunAllCmd(t *testing.T) {
	repoDir := t.TempDir()
	servicesDir := filepath.Join(repoDir, "google", "services")
	if err := os.MkdirAll(filepath.Join(servicesDir, "example"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeServiceTestFile(t, servicesDir, "example", readableServiceTestFile)

	oldResMap := map[string]*schema.Resource{
		"google_readable": {
			Schema: map[string]*schema.Schema{
				"removed_field": {Description: "removed", Optional: true},
			},
		},
	}
	newResMap := map[string]*schema.Resource{
		"google_readable": {
			Schema: map[string]*schema.Schema{
				"new_field": {Description: "added", Optional: true},
			},
		},
	}

	t.Run("default", func(t *testing.T) {
		schemaDiffCalls := 0
		var buf bytes.Buffer
		o := &runAllOptions{
			computeSchemaDiff: func() diff.SchemaDiff {
				schemaDiffCalls++
				return diff.ComputeSchemaDiff(oldResMap, newResMap)
			},
			computeDatasourceSchemaDiff: func() diff.SchemaDiff {
				return diff.SchemaDiff{}
			},
			resourceMap:      func() map[string]*schema.Resource { return newResMap },
			readServiceTests: readServiceTests,
			knownTests:       []string{"TestAccReadable"},
			stdout:           &buf,
			changedServices:  []string{"example"},
		}
		if err := o.run([]string{repoDir}); err != nil {
			t.Fatalf("run() returned error: %v", err)
		}
		if schemaDiffCalls != 1 {
			t.Errorf("computeSchemaDiff called %d times, want 1", schemaDiffCalls)
		}

		var got RunAllResult
		if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
			t.Fatalf("unmarshal error: %v", err)
		}
		if len(got.BreakingChanges) == 0 {
			t.Errorf("expected breaking changes for removed_field, got none")
		}
		if info, ok := got.MissingTests["google_readable"]; !ok || len(info.UntestedFields) != 1 || info.UntestedFields[0] != "new_field" {
			t.Errorf("unexpected missingTests: %+v", got.MissingTests)
		}
		if len(got.ExhaustiveMissingTests) != 0 {
			t.Errorf("expected empty exhaustiveMissingTests in non-exhaustive mode, got %+v", got.ExhaustiveMissingTests)
		}
		if len(got.UnreadableTests.StaleUnreadableTests) != 1 || got.UnreadableTests.StaleUnreadableTests[0] != "TestAccReadable" {
			t.Errorf("unexpected unreadableTests: %+v", got.UnreadableTests)
		}
		if len(got.MissingDocs.Resource) != 1 || got.MissingDocs.Resource[0].Name != "google_readable" {
			t.Errorf("unexpected missingDocs: %+v", got.MissingDocs)
		}
		if got.MissingIdentity == nil {
			t.Errorf("expected non-nil missingIdentity map")
		}
	})

	t.Run("exhaustive", func(t *testing.T) {
		var buf bytes.Buffer
		o := &runAllOptions{
			computeSchemaDiff: func() diff.SchemaDiff {
				return diff.ComputeSchemaDiff(oldResMap, newResMap)
			},
			computeDatasourceSchemaDiff: func() diff.SchemaDiff {
				return diff.SchemaDiff{}
			},
			resourceMap:      func() map[string]*schema.Resource { return newResMap },
			readServiceTests: readServiceTests,
			stdout:           &buf,
			exhaustive:       true,
			includeCovered:   true,
		}
		if err := o.run([]string{repoDir}); err != nil {
			t.Fatalf("run() returned error: %v", err)
		}

		var got RunAllResult
		if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
			t.Fatalf("unmarshal error: %v", err)
		}
		if len(got.MissingTests) != 0 {
			t.Errorf("expected empty missingTests in exhaustive mode, got %+v", got.MissingTests)
		}
		if _, ok := got.ExhaustiveMissingTests["google_readable"]; !ok {
			t.Errorf("expected google_readable in exhaustiveMissingTests, got %+v", got.ExhaustiveMissingTests)
		}
	})
}
