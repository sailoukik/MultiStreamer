package cmd

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/charmbracelet/x/term"
	"github.com/sailoukik/MultiStreamer/internal/config"
	"github.com/sailoukik/MultiStreamer/internal/provider/subsonic"
	"github.com/spf13/cobra"
)

var subsonicCmd = &cobra.Command{
	Use:   "subsonic",
	Short: "Manage your Navidrome or Subsonic server login",
}

var subsonicLoginCmd = &cobra.Command{
	Use:   "login",
	Short: "Connect to a Navidrome or Subsonic server",
	Long: `Asks for the server address, user name and password, and checks them.

The password is not stored. The config file keeps a token made from it, which
still gives access to your account on that server, so keep the file private.`,
	RunE: func(*cobra.Command, []string) error {
		cfg, err := config.Load(cfgFile)
		if err != nil {
			return fmt.Errorf("loading config: %w", err)
		}
		in := bufio.NewReader(os.Stdin)
		ask := func(label string) string {
			fmt.Print(label)
			s, _ := in.ReadString('\n')
			return strings.TrimSpace(s)
		}
		server := ask("Server address (https://…): ")
		if strings.HasPrefix(strings.ToLower(server), "http://") {
			fmt.Println("Note: http is not encrypted. Use it only on a network you trust.")
		}
		user := ask("User name: ")
		if !term.IsTerminal(os.Stdin.Fd()) {
			return errors.New("the password must be typed in a terminal")
		}
		fmt.Print("Password (hidden): ")
		pw, err := term.ReadPassword(os.Stdin.Fd())
		fmt.Println()
		if err != nil {
			return err
		}
		creds, err := subsonic.NewCredentials(server, user, string(pw))
		if err != nil {
			return err
		}
		prov, err := subsonic.New(creds)
		if err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := prov.Ping(ctx); err != nil {
			return fmt.Errorf("could not log in: %w", err)
		}
		cfg.SetSubsonic(creds.URL, creds.User, creds.Token, creds.Salt)
		if err := cfg.Save(cfgFile); err != nil {
			return fmt.Errorf("saving config: %w", err)
		}
		fmt.Println("Connected. Start with: multistreamer --subsonic")
		return nil
	},
}

var subsonicLogoutCmd = &cobra.Command{
	Use:   "logout",
	Short: "Forget the saved server login",
	RunE: func(*cobra.Command, []string) error {
		cfg, err := config.Load(cfgFile)
		if err != nil {
			return fmt.Errorf("loading config: %w", err)
		}
		cfg.SetSubsonic("", "", "", "")
		if err := cfg.Save(cfgFile); err != nil {
			return fmt.Errorf("saving config: %w", err)
		}
		fmt.Println("Server login removed.")
		return nil
	},
}

func init() {
	subsonicCmd.AddCommand(subsonicLoginCmd, subsonicLogoutCmd)
	authCmd.AddCommand(subsonicCmd)
}
