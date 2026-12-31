package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	pb "github.com/liangbai2333/polynet/internal/gen/polynet/v1"
	"github.com/liangbai2333/polynet/internal/problem"
)

func readSecret(cmd *cobra.Command, label string) (string, error) {
	in := cmd.InOrStdin()
	var value string
	if f, ok := in.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		fmt.Fprintf(cmd.ErrOrStderr(), "%s: ", label)
		data, err := term.ReadPassword(int(f.Fd()))
		fmt.Fprintln(cmd.ErrOrStderr())
		if err != nil {
			return "", fmt.Errorf("cannot read %s", label)
		}
		value = string(data)
	} else {
		line, err := bufio.NewReader(in).ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return "", fmt.Errorf("cannot read %s", label)
		}
		value = line
		if trimmed, ok := strings.CutSuffix(line, "\n"); ok {
			value = strings.TrimSuffix(trimmed, "\r")
		}
	}
	if value == "" {
		return "", fmt.Errorf("%s cannot be empty", label)
	}
	return value, nil
}

func openURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return errors.New("invalid login URL")
	}
	return openInBrowser(raw)
}

func (o *options) logoutCommand() *cobra.Command {
	return &cobra.Command{Use: "logout NAME", Short: "Log out of a tailnet", Args: cobra.ExactArgs(1),
		ValidArgsFunction: o.completeNetworks,
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := o.client()
			if err != nil {
				return err
			}
			res, err := c.Logout(cmd.Context(), &pb.LogoutRequest{Name: args[0]})
			return o.result(cmd, res, err, fmt.Sprintf("Logged out of %s.", args[0]))
		},
	}
}

func (o *options) loginCommand() *cobra.Command {
	var keyStdin, noBrowser bool
	cmd := &cobra.Command{Use: "login NAME", Short: "Log in to a tailnet", Args: cobra.ExactArgs(1),
		ValidArgsFunction: o.completeNetworks,
		RunE: func(cmd *cobra.Command, args []string) error {
			req := &pb.LoginRequest{Name: args[0]}
			if keyStdin {
				key, err := readSecret(cmd, "Tailscale auth key")
				if err != nil {
					return err
				}
				req.AuthKey = key
			}
			return o.login(cmd, req, noBrowser)
		},
	}
	cmd.Flags().BoolVar(&keyStdin, "auth-key-stdin", false, "Read the Tailscale auth key from stdin")
	cmd.Flags().BoolVar(&noBrowser, "no-browser", false, "Print the login URL without opening a browser")
	return cmd
}

func findNetwork(s *pb.Status, name string) *pb.NetworkStatus {
	for _, n := range s.GetNetworks() {
		if n.Name == name {
			return n
		}
	}
	return nil
}

func loginFailed(n *pb.NetworkStatus) bool {
	if n.GetState() == pb.NetworkState_NETWORK_STATE_FAILED {
		return true
	}
	for _, p := range n.GetProblems() {
		if p.GetCode() == "login_failed" {
			return true
		}
	}
	return false
}

func (o *options) login(cmd *cobra.Command, req *pb.LoginRequest, noBrowser bool) error {
	c, err := o.client()
	if err != nil {
		return err
	}
	ctx := cmd.Context()
	stream, err := c.WatchStatus(ctx, &pb.WatchStatusRequest{})
	if err != nil {
		return err
	}
	defer stream.Close()
	// Receiving the first snapshot proves the subscription is live before
	// Login can publish a URL or even finish synchronously.
	msg, err := stream.Receive()
	if err != nil {
		return err
	}
	o.warnVersion(cmd.ErrOrStderr(), msg.Status)
	if _, err = c.Login(ctx, req); err != nil {
		return err
	}
	// A previous login may have left a URL, a terminal state, or a
	// login_failed problem while the network still needs login. The network
	// may also have been resumed just now.
	initial := findNetwork(msg.Status, req.Name)
	if initial.GetLoginUrl() != "" ||
		initial.GetState() == pb.NetworkState_NETWORK_STATE_CONNECTED ||
		initial.GetPaused() || loginFailed(initial) {
		current, err := c.GetStatus(ctx, &pb.GetStatusRequest{})
		if err != nil {
			return err
		}
		msg = &pb.WatchStatusResponse{Status: current.Status}
	}
	var lastURL string
	warned := make(map[string]bool) // of the problems that a login waits out
	for {
		n := findNetwork(msg.Status, req.Name)
		if n == nil {
			return fmt.Errorf("network %q disappeared during login", req.Name)
		}
		if o.json {
			if err := writeJSON(cmd.OutOrStdout(), msg); err != nil {
				return err
			}
		}
		if n.Paused { // since the login began
			return problem.New(problem.NetworkPaused, map[string]string{problem.ParamNetwork: req.Name})
		}
		if loginFailed(n) {
			if !o.json {
				for _, p := range n.Problems {
					fmt.Fprintln(cmd.ErrOrStderr(), problemText(p))
				}
			}
			return fmt.Errorf("login to %s failed", req.Name)
		}
		if !o.json {
			for _, p := range n.Problems {
				if (p.Code == "fake_ip" || p.Code == "cannot_connect") && !warned[p.Code] {
					fmt.Fprintln(cmd.ErrOrStderr(), problemText(p))
					warned[p.Code] = true
				}
			}
		}
		if n.LoginUrl != "" && n.LoginUrl != lastURL {
			lastURL = n.LoginUrl
			if !o.json {
				fmt.Fprintln(cmd.OutOrStdout(), printable(lastURL))
			}
			if !noBrowser && o.openURL(lastURL) != nil {
				fmt.Fprintln(cmd.ErrOrStderr(), "Open the login URL in your browser.")
			}
		}
		if n.State == pb.NetworkState_NETWORK_STATE_CONNECTED {
			if !o.json {
				fmt.Fprintf(cmd.OutOrStdout(), "Connected to %s.\n", req.Name)
			}
			return nil
		}
		msg, err = stream.Receive()
		if err != nil {
			return err
		}
	}
}
