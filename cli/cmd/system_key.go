package cmd

import (
	"fmt"

	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/spf13/cobra"
)

func init() {
	cmd := &cobra.Command{Use: "system-key", Short: "Manage configuration-only system credentials"}
	cmd.AddCommand(&cobra.Command{
		Use: "generate", Short: "Generate a system bearer key and its configuration hash locally",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			secret, hash := config.GenerateSystemKey()
			_, err := fmt.Fprintf(cmd.OutOrStdout(), "Bearer key (save securely, shown once): %s\nServer configuration: key_hash = %q\n", secret, hash)
			return err
		},
	})
	rootCmd.AddCommand(cmd)
}
