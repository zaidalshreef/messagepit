package cmd

import (
	"bytes"
	"strings"
	"testing"
)

func TestVersionUsesLocalBuildAndRejectsUnconfiguredUpdates(t *testing.T) {
	if versionCmd.RunE == nil {
		t.Fatal("version command still uses the upstream self-updater")
	}
	var output bytes.Buffer
	versionCmd.SetOut(&output)
	t.Cleanup(func() {
		versionCmd.SetOut(nil)
		_ = versionCmd.Flags().Set("update", "false")
		_ = versionCmd.Flags().Set("no-release-check", "false")
	})
	if err := versionCmd.RunE(versionCmd, nil); err != nil || !strings.Contains(output.String(), "Automatic release checks are unavailable") {
		t.Fatalf("local version: %q, %v", output.String(), err)
	}
	output.Reset()
	if err := versionCmd.Flags().Set("no-release-check", "true"); err != nil {
		t.Fatal(err)
	}
	if err := versionCmd.RunE(versionCmd, nil); err != nil || strings.Contains(output.String(), "release checks") {
		t.Fatalf("local-only version: %q, %v", output.String(), err)
	}
	if err := versionCmd.Flags().Set("update", "true"); err != nil {
		t.Fatal(err)
	}
	if err := versionCmd.RunE(versionCmd, nil); err == nil || !strings.Contains(err.Error(), "unavailable") {
		t.Fatalf("unsafe update was not rejected: %v", err)
	}
}
