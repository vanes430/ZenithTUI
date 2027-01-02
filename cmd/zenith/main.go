// zenith-tui: WhatsApp AI bot with a Bubble Tea v2 monitoring dashboard.
package main

import (
	"flag"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"zenith-tui/internal/ipc"
)

type runOptions struct {
	configPath string
	mode       string
	socketPath string
	host       string
	port       int
	serverURL  string
	username   string
	password   string
}

func main() {
	configPath := flag.String("config", "config.conf", "path to HOCON config file")
	serveFlag := flag.Bool("serve", false, "start/attach background server and serve Web UI over HTTP")
	mode := flag.String("mode", "supervisor", "run mode: supervisor (background server + TUI panel), serve (server + HTTP API), server (server, unix IPC only), tui, attach (TUI client for a serve backend), or stop")
	socketPath := flag.String("socket", filepath.Join("data", "zenith.sock"), "IPC unix socket path for server/tui modes")
	host := flag.String("host", "127.0.0.1", "bind host for -mode serve")
	port := flag.Int("port", 4096, "bind port for -mode serve")
	serverURL := flag.String("server", "", "server URL for -mode attach (default http://<host>:<port>)")
	username := flag.String("username", "zenith", "HTTP basic-auth username for serve/attach")
	password := flag.String("password", "", "HTTP basic-auth password for serve/attach (required when -host is not loopback)")
	flag.Parse()

	if *serveFlag {
		bindHost := *host
		hostSet := false
		flag.Visit(func(f *flag.Flag) {
			if f.Name == "host" {
				hostSet = true
			}
		})
		if !hostSet {
			bindHost = "0.0.0.0"
		}
		if err := runWebServe(*configPath, *socketPath, bindHost, *port, *username, *password); err != nil {
			fmt.Fprintf(os.Stderr, "zenith-tui: %v\n", err)
			os.Exit(1)
		}
		return
	}

	options := runOptions{
		configPath: *configPath,
		mode:       *mode,
		socketPath: *socketPath,
		host:       *host,
		port:       *port,
		serverURL:  *serverURL,
		username:   *username,
		password:   *password,
	}
	code, err := run(options)
	if err != nil {
		fmt.Fprintf(os.Stderr, "zenith-tui: %v\n", err)
		os.Exit(1)
	}
	if code != 0 {
		os.Exit(code)
	}
}

// run dispatches the selected process role.
func run(options runOptions) (int, error) {
	switch strings.ToLower(strings.TrimSpace(options.mode)) {
	case "server":
		if err := runServer(options.configPath, options.socketPath, "", "", ""); err != nil {
			return 1, err
		}
		return 0, nil
	case "serve":
		if options.password == "" && !ipc.IsLoopbackHost(options.host) {
			return 1, fmt.Errorf("serve: -password is required when -host %q is not loopback", options.host)
		}
		httpAddr := net.JoinHostPort(options.host, strconv.Itoa(options.port))
		fmt.Fprintf(os.Stderr, "zenith serve: http://%s + unix %s\n", httpAddr, options.socketPath)
		if err := runServer(options.configPath, options.socketPath, httpAddr, options.username, options.password); err != nil {
			return 1, err
		}
		return 0, nil
	case "attach":
		serverURL := options.serverURL
		if serverURL == "" {
			serverURL = fmt.Sprintf("http://%s:%d", options.host, options.port)
		}
		return runAttach(options.configPath, serverURL, options.username, options.password)
	case "tui":
		return runTUI(options.configPath, options.socketPath)
	case "stop":
		return runStop(options.socketPath)
	case "supervisor", "all", "dual", "":
		return runSupervisor(options.configPath, options.socketPath)
	default:
		return 1, fmt.Errorf("unknown mode %q (use supervisor, serve, server, tui, attach, or stop)", options.mode)
	}
}
