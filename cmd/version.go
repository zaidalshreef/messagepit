package cmd

import (
	"errors"
	"fmt"
	"os"
	"runtime"

	"github.com/coreydaley/messagepit/config"
	"github.com/spf13/cobra"
)

var versionCmd = &cobra.Command{
	Use:   "version",
	Short: "Display the installed MIM DevLab version",
	RunE: func(cmd *cobra.Command, _ []string) error {
		update, _ := cmd.Flags().GetBool("update")
		if update {
			return errors.New("automatic updates are unavailable for MIM DevLab; use your installation process to update")
		}
		fmt.Fprintf(cmd.OutOrStdout(), "%s %s compiled with %s on %s/%s\n",
			os.Args[0], config.Version, runtime.Version(), runtime.GOOS, runtime.GOARCH)
		noReleaseCheck, _ := cmd.Flags().GetBool("no-release-check")
		if !noReleaseCheck {
			fmt.Fprintln(cmd.OutOrStdout(), "Automatic release checks are unavailable for this build.")
		}
		return nil
	},
}

func init() {
	rootCmd.AddCommand(versionCmd)

	versionCmd.Flags().BoolP("update", "u", false, "automatic updates are unavailable")
	versionCmd.Flags().Bool("no-release-check", false, "show the installed version only")
}
