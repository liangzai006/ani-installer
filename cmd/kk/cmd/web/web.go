package web

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/webui"
	"github.com/kubesphere/kubekey/v3/version"
)

func NewCmdWeb() *cobra.Command {
	var listen, workDir, kubeconfig string
	cmd := &cobra.Command{
		Use: "web", Short: "Open the local ANI installation interface",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			binary, err := os.Executable()
			if err != nil {
				return err
			}
			workDir, err = filepath.Abs(workDir)
			if err != nil {
				return err
			}
			if kubeconfig != "" && !filepath.IsAbs(kubeconfig) {
				absKubeconfig, err := filepath.Abs(kubeconfig)
				if err != nil {
					return err
				}
				if _, err := os.Stat(absKubeconfig); err == nil {
					kubeconfig = absKubeconfig
				} else if candidate := filepath.Join(workDir, kubeconfig); func() bool { _, err := os.Stat(candidate); return err == nil }() {
					kubeconfig = candidate
				} else {
					kubeconfig = absKubeconfig
				}
			}
			ui, err := webui.New(webui.Options{WorkDir: workDir, Binary: binary, Version: version.Get().GitVersion, Kubeconfig: kubeconfig})
			if err != nil {
				return err
			}
			defer ui.Close()
			listener, err := net.Listen("tcp", listen)
			if err != nil {
				return err
			}
			server := &http.Server{Handler: ui.Handler(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			go func() {
				<-ctx.Done()
				shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				_ = server.Shutdown(shutdown)
			}()
			host, port, _ := net.SplitHostPort(listener.Addr().String())
			if host == "0.0.0.0" || host == "::" {
				host = "127.0.0.1"
			}
			fmt.Fprintf(cmd.OutOrStdout(), "ANI Web: http://%s/\nWork directory: %s\n", net.JoinHostPort(host, port), workDir)
			if err := server.Serve(listener); err != http.ErrServerClosed {
				return err
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&listen, "listen", "127.0.0.1:8080", "Web listen address")
	cmd.Flags().StringVar(&workDir, "work-dir", ".", "Existing installation directory containing the artifact and materials")
	cmd.Flags().StringVar(&kubeconfig, "kubeconfig", "", "Kubeconfig for the managed cluster; defaults to native KK output and the local kubeconfig")
	return cmd
}
