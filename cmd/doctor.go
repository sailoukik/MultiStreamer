//go:build linux || (windows && cgo)

package cmd

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"

	"github.com/sailoukik/MultiStreamer/internal/config"
	"github.com/sailoukik/MultiStreamer/internal/player/gst"
	"github.com/sailoukik/MultiStreamer/internal/provider/ytmusic"
	"github.com/sailoukik/MultiStreamer/internal/version"
	"github.com/spf13/cobra"
)

var doctorCmd = &cobra.Command{
	Use:   "doctor [music file]",
	Short: "Check that everything MultiStreamer needs is there",
	Long:  "Checks the sound engine, the sound devices and yt-dlp, without playing anything. With a music file, it also decodes that file.",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		cmd.SilenceUsage = true
		cfg, err := config.Load(cfgFile)
		if err != nil {
			return fmt.Errorf("loading config: %w", err)
		}
		file := ""
		if len(args) == 1 {
			if file, err = filepath.Abs(args[0]); err != nil {
				return err
			}
		}
		return doctor(cmd.OutOrStdout(), cfg.YtDlpPath, file)
	},
}

func doctor(w io.Writer, ytDlp, file string) error {
	problems := 0
	report := func(what string, err error, good string) {
		if err != nil {
			problems++
			_, _ = fmt.Fprintf(w, "PROBLEM  %s: %v\n", what, err)
			return
		}
		_, _ = fmt.Fprintf(w, "ok       %s: %s\n", what, good)
	}
	_, _ = fmt.Fprintf(w, "MultiStreamer %s, %s\n", version.Version, gst.Version())
	for _, f := range gst.Formats() {
		report(f.Name, f.Err, "can be played")
	}
	if outs, known := soundDevices(); known {
		var err error
		if len(outs) == 0 {
			err = errors.New("none found")
		}
		report("sound devices", err, fmt.Sprintf("%q", outs))
	}
	if file != "" {
		_, _, _, err := gst.MeasureLoudness(rootCmd.Context(), gst.FileURI(file))
		report(filepath.Base(file), err, "decoded to the end")
	}
	// Only YouTube Music needs this, so it does not count as a problem.
	if path, err := ytmusic.FindYtDlp(ytDlp); err != nil {
		_, _ = fmt.Fprintf(w, "missing  yt-dlp: %v\n", err)
	} else {
		report("yt-dlp", nil, path)
	}
	if problems > 0 {
		return fmt.Errorf("%d problem(s) found", problems)
	}
	return nil
}

func init() { rootCmd.AddCommand(doctorCmd) }
