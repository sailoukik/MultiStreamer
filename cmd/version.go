package cmd

import (
	"fmt"

	"github.com/sailoukik/MultiStreamer/internal/version"
	"github.com/spf13/cobra"
)

var versionCmd = &cobra.Command{
	Use:   "version",
	Short: "Print version information",
	Run: func(cmd *cobra.Command, args []string) {
		fmt.Printf("MultiStreamer %s\n", version.Version)
		fmt.Println("made by Sai Loukik")
		fmt.Println("https://github.com/sailoukik/MultiStreamer")
	},
}

func init() {
	rootCmd.AddCommand(versionCmd)
}
