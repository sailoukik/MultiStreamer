package cmd

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	tea "charm.land/bubbletea/v2"
	"github.com/sailoukik/MultiStreamer/internal/assets"
	"github.com/sailoukik/MultiStreamer/internal/auth"
	"github.com/sailoukik/MultiStreamer/internal/config"
	"github.com/sailoukik/MultiStreamer/internal/lastfm"
	demoPlayer "github.com/sailoukik/MultiStreamer/internal/player/demo"
	localPlayer "github.com/sailoukik/MultiStreamer/internal/player/local"
	"github.com/sailoukik/MultiStreamer/internal/provider"
	demoProvider "github.com/sailoukik/MultiStreamer/internal/provider/demo"
	localProvider "github.com/sailoukik/MultiStreamer/internal/provider/local"
	"github.com/sailoukik/MultiStreamer/internal/provider/multi"
	"github.com/sailoukik/MultiStreamer/internal/provider/subsonic"
	"github.com/sailoukik/MultiStreamer/internal/provider/ytmusic"
	"github.com/sailoukik/MultiStreamer/internal/tui"
	"github.com/sailoukik/MultiStreamer/internal/tui/styles"
	"github.com/sailoukik/MultiStreamer/internal/vibe"
	"github.com/spf13/cobra"
)

var cfgFile string
var debug bool
var memProfiling bool
var demo bool
var noUpdate bool
var local bool
var useSubsonic bool
var useYouTube bool
var hybrid bool
var musicDir string
var noDiscord bool

var rootCmd = &cobra.Command{
	Use:   "multistreamer",
	Short: "MultiStreamer — a vibe-driven music player for your terminal",
	Long:  "MultiStreamer — a vibe-driven music player for your terminal.\n\nRun without arguments to open the TUI.",
	RunE:  runTUI,
}

func Execute() {
	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func init() {
	rootCmd.PersistentFlags().StringVar(&cfgFile, "config", "", "config file (default: ~/.config/multistreamer/config.json; Windows: %APPDATA%\\multistreamer\\config.json)")
	rootCmd.PersistentFlags().BoolVar(&debug, "debug", false, "enable debug logging")
	rootCmd.PersistentFlags().BoolVar(&memProfiling, "mem-profiling", false, "show live RSS in the header")
	rootCmd.PersistentFlags().BoolVar(&demo, "demo", false, "run with built-in fake data — no Apple account or internet required")
	rootCmd.PersistentFlags().BoolVar(&noUpdate, "no-update", false, "skip automatic update check on startup")
	rootCmd.PersistentFlags().BoolVar(&desktopNotifications, "notifications", false, "enable standalone OS track-change notifications")
	rootCmd.PersistentFlags().BoolVar(&local, "local", false, "run with local music files (no Apple account required)")
	rootCmd.PersistentFlags().BoolVar(&useSubsonic, "subsonic", false, "play from your Navidrome or Subsonic server, plus local files if a music directory is set")
	rootCmd.PersistentFlags().BoolVar(&useYouTube, "youtube", false, "play from YouTube Music without an account (needs yt-dlp), plus local files if a music directory is set")
	rootCmd.PersistentFlags().BoolVar(&hybrid, "hybrid", false, "play matching local lossless files from music_dir in Apple Music queues")
	rootCmd.PersistentFlags().StringVar(&musicDir, "music-dir", "", "path to your music directory (saved to config)")
	rootCmd.PersistentFlags().BoolVar(&noDiscord, "no-discord", false, "disable Discord Rich Presence")
	rootCmd.PersistentFlags().BoolVar(&mcpIPC, "mcp-ipc", false, "enable local authenticated control IPC for 'multistreamer mcp'")
}

func runTUI(_ *cobra.Command, _ []string) error {
	defer vibe.CloseDefaultACPPool()

	cfgPath, err := config.ConfigPath(cfgFile)
	if err != nil {
		return fmt.Errorf("resolving config path: %w", err)
	}
	cfg, err := config.Load(cfgFile)
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}

	audioBitrateKbps, err := cfg.AudioBitrateKbps()
	if err != nil {
		return err
	}

	opts := tui.Options{MemProfiling: memProfiling}

	// Apply theme before creating any TUI model so all panels pick up the palette.
	theme, themeErr := styles.LoadTheme(cfg.Theme, filepath.Dir(cfgPath))
	if themeErr != nil && debug {
		fmt.Fprintf(os.Stderr, "debug: theme: %v (falling back to default)\n", themeErr)
	}
	styles.Apply(theme)

	// Without Apple Music set up, a plain start plays the user's own files rather
	// than ending in an error about developer tokens.
	if !local && !useSubsonic && !useYouTube && !demo && !hybrid &&
		cfg.DeveloperToken() == "" && !auth.CanFetchDeveloperToken() {
		local = true
	}

	if !local && musicDir != "" {
		cfg.MusicDir = musicDir
		if saveErr := cfg.Save(cfgFile); saveErr != nil && debug {
			fmt.Fprintf(os.Stderr, "debug: saving music dir: %v\n", saveErr)
		}
	}
	if hybrid {
		cfg.HybridPlayback = true
	}

	if local || useSubsonic || useYouTube {
		// if --music-dir was passed, it will save to config.
		if musicDir != "" {
			cfg.MusicDir = musicDir
			if saveErr := cfg.Save(cfgFile); saveErr != nil && debug {
				fmt.Fprintf(os.Stderr, "debug: saving music dir: %v\n", saveErr)
			}
		}

		// If musicDir is still empty, prompt the user on the command line
		// before launching the TUI.
		if cfg.MusicDir == "" && !useSubsonic && !useYouTube {
			fmt.Print("Enter path to your music directory: ")
			dir, _ := bufio.NewReader(os.Stdin).ReadString('\n')
			dir = strings.TrimSpace(dir)
			if dir == "" {
				return fmt.Errorf("no music directory provided")
			}
			cfg.MusicDir = dir
			if saveErr := cfg.Save(cfgFile); saveErr != nil && debug {
				fmt.Fprintf(os.Stderr, "debug: saving music dir: %v\n", saveErr)
			}
			fmt.Println("Music directory saved. You can change it anytime in Settings.")
		}

		iconPath := assets.InstallIcon()
		assets.InstallDesktopEntry()
		var sources []multi.Source
		var localProv *localProvider.Provider
		if cfg.MusicDir != "" {
			if localProv, err = localProvider.New(cfg.MusicDir); err != nil {
				return fmt.Errorf("local provider: %w", err)
			}
			sources = append(sources, multi.Source{
				Provider: localProv,
				Owns:     multi.HasPrefix(localProvider.Prefixes()...),
			})
		}
		var relay *subsonic.Relay
		if useSubsonic {
			subProv, err := subsonic.New(subsonic.Credentials{
				URL: cfg.SubsonicURL, User: cfg.SubsonicUser, Token: cfg.SubsonicToken, Salt: cfg.SubsonicSalt,
			})
			if err != nil {
				return fmt.Errorf("%w; run: multistreamer auth subsonic login", err)
			}
			if relay, err = subsonic.NewRelay(subProv); err != nil {
				return fmt.Errorf("starting the stream relay: %w", err)
			}
			defer func() { _ = relay.Close() }()
			sources = append(sources, multi.Source{
				Provider: subProv,
				Owns:     multi.HasPrefix(subsonic.Prefixes()...),
			})
		}
		var ytRelay *ytmusic.Relay
		if useYouTube {
			exe, err := ytmusic.FindYtDlp(cfg.YtDlpPath)
			if err != nil {
				return err
			}
			if ytRelay, err = ytmusic.NewRelay(exe); err != nil {
				return fmt.Errorf("starting the YouTube Music relay: %w", err)
			}
			defer func() { _ = ytRelay.Close() }()
			sources = append(sources, multi.Source{
				Provider: ytmusic.New(),
				Owns:     multi.HasPrefix(ytmusic.Prefixes()...),
			})
		}
		prov := multi.New(sources...)
		plyr, err := localPlayer.New(func(msg string) {
			fmt.Fprintln(os.Stderr, msg)
		})
		if err != nil {
			return err
		}
		defer func() { _ = plyr.Close() }()
		if relay != nil {
			s, ok := any(plyr).(interface {
				AddSource(string, func(provider.Track) (string, error))
			})
			if !ok {
				return errors.New("--subsonic works only on Linux for now")
			}
			s.AddSource(subsonic.TrackPrefix, relay.Resolve)
		}
		if ytRelay != nil {
			s, ok := any(plyr).(interface {
				AddSource(string, func(provider.Track) (string, error))
				SetFailureReason(func(provider.Track) error)
			})
			if !ok {
				return errors.New("--youtube works only on Linux for now")
			}
			s.AddSource(ytmusic.TrackPrefix, ytRelay.Resolve)
			s.SetFailureReason(ytRelay.Failure)
		}
		// Only local files fill the first queue: a server library can be huge,
		// and may be unreachable.
		var tracks []provider.Track
		if localProv != nil {
			if tracks, err = localProv.GetLibraryTracks(context.Background()); err != nil {
				return fmt.Errorf("loading local tracks: %w", err)
			}
		}
		if s, ok := any(plyr).(interface {
			SetLookup(func(string) (provider.Track, bool))
		}); ok {
			s.SetLookup(prov.Track)
		}
		plyr.LoadTracks(tracks)
		startMediaControls(plyr)
		opts.IconPath = iconPath
		opts.InitialTracks = tracks
		opts.Backend = "Local mode · playing from " + cfg.MusicDir
		if localProv != nil {
			opts.ScanNotice = localProv.ScanNotice()
			opts.MusicFolder = newMusicFolder(localProv, plyr, cfg)
		}
		if useSubsonic || useYouTube {
			var names []string
			if useYouTube {
				names = append(names, "YouTube Music")
			}
			if useSubsonic {
				names = append(names, "Subsonic server")
			}
			if localProv != nil {
				names = append(names, cfg.MusicDir)
			}
			opts.Backend = strings.Join(names, " + ")
		}
		var progRef atomic.Pointer[tea.Program]
		stopIPC, ipcLog := startControlIPC(cfg, prov, plyr, func(tracks []provider.Track) {
			if pr := progRef.Load(); pr != nil {
				pr.Send(tui.QueueSyncMsg{Tracks: tracks})
			}
		})
		defer stopIPC()
		if ipcLog != "" {
			opts.InitialLogs = append(opts.InitialLogs, ipcLog)
		}
		prog := tea.NewProgram(tui.New(cfg, prov, plyr, opts))
		progRef.Store(prog)
		debugLog := func(msg string) { prog.Send(tui.DebugLogMsg(msg)) }
		stopRPC := startDiscordRPC(cfg, plyr, debugLog)
		defer stopRPC()
		stopNotify := startDesktopNotifications(cfg, plyr, iconPath, func(msg string) { prog.Send(tui.DebugLogMsg(msg)) })
		defer stopNotify()
		_, err = prog.Run()
		return err
	}

	if demo {
		iconPath := assets.InstallIcon()
		assets.InstallDesktopEntry()
		p := demoPlayer.New()
		dp := demoProvider.Provider{}
		opts.IconPath = iconPath
		opts.Backend = "Demo mode · built-in fake tracks, no credentials required"
		var progRef atomic.Pointer[tea.Program]
		stopIPC, ipcLog := startControlIPC(cfg, dp, p, func(tracks []provider.Track) {
			if pr := progRef.Load(); pr != nil {
				pr.Send(tui.QueueSyncMsg{Tracks: tracks})
			}
		})
		defer stopIPC()
		if ipcLog != "" {
			opts.InitialLogs = append(opts.InitialLogs, ipcLog)
		}
		prog := tea.NewProgram(tui.New(cfg, dp, p, opts))
		progRef.Store(prog)
		stopNotify := startDesktopNotifications(cfg, p, iconPath, func(msg string) { prog.Send(tui.DebugLogMsg(msg)) })
		defer stopNotify()
		_, err = prog.Run()
		return err
	}

	_, tokenErr := auth.ResolveDeveloperTokenAsync(cfg)
	lastfm.ApplyEmbedded(cfg)

	brokerLogs := auth.BrokerLogs()
	if debug {
		for _, msg := range brokerLogs {
			fmt.Fprintf(os.Stderr, "debug: %s\n", msg)
		}
	}
	opts.InitialLogs = brokerLogs

	if tokenErr != nil && cfg.DeveloperToken() == "" {
		return tokenErr
	}

	if cfg.DeveloperToken() == "" {
		return fmt.Errorf("apple developer token not set.\n\nSet apple_developer_token in %s\nor run: go run ./scripts/gen-devtoken", cfgPath)
	}

	// Make sure the desktop can resolve the MPRIS DesktopEntry property to an
	// icon (idempotent, best-effort). An install that brought its own entry and
	// icon, such as a package or the install script, is left alone; otherwise a
	// hidden fallback entry is written once.
	iconPath := assets.InstallIcon()
	assets.InstallDesktopEntry()
	opts.IconPath = iconPath

	onUserToken := func(token string) {
		cfg.SetUserToken(token)
		if saveErr := cfg.Save(""); saveErr != nil && debug {
			fmt.Fprintf(os.Stderr, "debug: saving user token: %v\n", saveErr)
		}
	}
	var sfMu sync.Mutex
	onStorefront := func(sf string) {
		if sf == "" {
			return
		}
		sfMu.Lock()
		defer sfMu.Unlock()
		if sf != cfg.Storefront() {
			cfg.SetStorefront(sf)
			if saveErr := cfg.Save(""); saveErr != nil && debug {
				fmt.Fprintf(os.Stderr, "debug: saving storefront: %v\n", saveErr)
			}
		}
	}

	return runBrowserlessFlow(cfg, opts, onUserToken, onStorefront, audioBitrateKbps)

}
