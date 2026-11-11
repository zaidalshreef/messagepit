package cmd

import (
	"encoding/json"
	"fmt"
	"os"

	webpush "github.com/SherClockHolmes/webpush-go"
	"github.com/spf13/cobra"
)

var webPushKeysCmd = &cobra.Command{
	Use:   "generate-webpush-keys <file>",
	Short: "Generate a protected key file for background notifications",
	Args:  cobra.ExactArgs(1),
	RunE: func(_ *cobra.Command, args []string) error {
		if err := generateWebPushKeys(args[0]); err != nil {
			return err
		}
		fmt.Fprintln(os.Stdout, "Web Push keys saved to", args[0])
		return nil
	},
}

func init() { rootCmd.AddCommand(webPushKeysCmd) }

func generateWebPushKeys(path string) error {
	private, public, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return err
	}
	written := false
	defer func() {
		_ = file.Close()
		if !written {
			if current, err := os.Stat(path); err == nil && os.SameFile(info, current) {
				_ = os.Remove(path)
			}
		}
	}()
	keys := struct {
		PublicKey  string `json:"public_key"`
		PrivateKey string `json:"private_key"`
	}{PublicKey: public, PrivateKey: private}
	if err := json.NewEncoder(file).Encode(keys); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	written = true
	return nil
}
