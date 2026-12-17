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

	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/webinstaller"
)

func NewCmdWeb() *cobra.Command {
	var listen, workDir string
	cmd := &cobra.Command{
		Use: "web", Short: "Open the ANI installation interface",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			// Ensure native KubeKey templates (e.g. haproxy.cfg for non-root UID 99)
			// are written with standard 0644 permissions even if launched under umask 0077;
			// sensitive .kk-web files explicitly set 0700/0600.
			syscall.Umask(0o022)
			installDir, err := filepath.Abs(filepath.Dir(os.Args[0]))
			if err != nil {
				return err
			}
			if workDir != "" {
				requested, err := filepath.Abs(workDir)
				if err != nil {
					return err
				}
				if requested != installDir {
					return fmt.Errorf("--work-dir must match the native KK installation directory %s", installDir)
				}
			}
			out := cmd.OutOrStdout()
			ui, err := webinstaller.NewServer(webinstaller.ServerOptions{
				WorkDir: filepath.Join(installDir, common.KubeKey), Output: out,
			})
			if err != nil {
				return err
			}
			defer ui.Close()
			listener, err := net.Listen("tcp", listen)
			if err != nil {
				return err
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			server := &http.Server{Handler: ui.Handler(), BaseContext: func(net.Listener) context.Context { return ctx }, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second}
			go func() {
				<-ctx.Done()
				shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				_ = server.Shutdown(shutdown)
			}()
			address := listener.Addr().String()
			host, port, _ := net.SplitHostPort(address)
			fmt.Fprintln(out, "ANI Web 安装器已启动")
			if host == "0.0.0.0" || host == "::" {
				fmt.Fprintf(out, "本机访问  http://127.0.0.1:%s/\n其他机器  http://<安装机IP>:%s/\n", port, port)
			} else {
				fmt.Fprintf(out, "访问地址  http://%s/\n", address)
			}
			fmt.Fprintf(out, "安装目录  %s\n按 Ctrl+C 停止。\n", installDir)
			if err := server.Serve(listener); err != http.ErrServerClosed {
				return err
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&listen, "listen", "0.0.0.0:8080", "Web listen address")
	cmd.Flags().StringVar(&workDir, "work-dir", "", "Installation directory (must match the directory used to invoke kk)")
	return cmd
}
