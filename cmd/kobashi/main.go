package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"time"

	"github.com/xjin6/kobashi/assets"
	"github.com/xjin6/kobashi/internal/bridge"
	"github.com/xjin6/kobashi/internal/desktop"
	"github.com/xjin6/kobashi/internal/imagemcp"
)

var Version = "dev"
var BuildDate = ""

func main() {
	headless := flag.Bool("no-open", false, "Run the native bridge without a window")
	imageMCP := flag.Bool("image-mcp", false, "Serve the local image tool over stdio")
	bridgePID := flag.Int("bridge-pid", 0, "Exit image MCP when this Kobashi bridge process exits")
	selfTest := flag.Bool("self-test", false, "Report native runtime and embedded assets without starting services")
	licenses := flag.Bool("licenses", false, "Print bundled third-party notices without starting services")
	grokOnly := flag.Bool("grok-only", false, "Run only the Grok gateway using the desktop-owned session")
	grokPrepare := flag.Bool("grok-prepare", false, "Prepare the managed Grok desktop profile")
	startup := flag.Bool("startup", false, "Launch using the login-startup window preference")
	home := flag.String("home", "", "Use an isolated home directory")
	offset := flag.Int("port-offset", 0, "Offset all six loopback ports for isolated testing")
	noStartup := flag.Bool("no-startup-registration", false, "Do not change OS login-startup registration")
	flag.Parse()
	if *licenses {
		fmt.Print(string(assets.ThirdPartyNotices))
		return
	}
	if *selfTest {
		checks := map[string]bool{"icon": len(assets.Icon) > 0, "artwork": len(assets.Artwork) > 0, "github": len(assets.GitHub) > 0, "claude": len(assets.Claude) > 0, "codex": len(assets.Codex) > 0, "codexMenu": len(assets.CodexMenu) > 0, "grok": len(assets.Grok) > 0, "antigravity": len(assets.Antigravity) > 0, "workbuddy": len(assets.WorkBuddy) > 0, "workbuddyMenu": len(assets.WorkBuddyMenu) > 0, "licenses": len(assets.ThirdPartyNotices) > 0}
		ok := true
		for _, available := range checks {
			ok = ok && available
		}
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"version": Version, "arch": runtime.GOARCH, "os": runtime.GOOS, "runtime": "go", "native": true, "ok": ok, "assets": checks, "modes": []string{"desktop", "no-open", "image-mcp"}})
		if !ok {
			os.Exit(1)
		}
		return
	}
	isolated := *home != ""
	if *offset < 0 || *offset > 40000 {
		fmt.Fprintln(os.Stderr, "invalid port offset")
		os.Exit(1)
	}
	if *imageMCP {
		mcpCtx, stop := bridgeLifetime(context.Background(), *bridgePID, 500*time.Millisecond, bridgeProcessAlive)
		defer stop()
		if err := imagemcp.Run(mcpCtx, os.Stdin, os.Stdout, imagemcp.Options{Home: *home, Gateway: fmt.Sprintf("http://127.0.0.1:%d/v1", 18921+*offset), Version: Version}); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if runtime.GOOS == "windows" && !*headless && !*grokOnly && !*grokPrepare && *offset == 0 && *home == "" && desktop.FocusExisting() {
		return
	}
	if *home == "" {
		var err error
		*home, err = os.UserHomeDir()
		if err != nil {
			desktop.ShowError(err.Error())
			os.Exit(1)
		}
	}
	absoluteHome, err := filepath.Abs(*home)
	if err != nil {
		desktop.ShowError(err.Error())
		os.Exit(1)
	}
	*home = absoluteHome
	dir := filepath.Join(*home, ".kobashi")
	if err := os.MkdirAll(dir, 0700); err != nil {
		desktop.ShowError(err.Error())
		os.Exit(1)
	}
	logFile, err := os.OpenFile(filepath.Join(dir, "kobashi.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		desktop.ShowError(err.Error())
		os.Exit(1)
	}
	defer logFile.Close()
	log.SetOutput(logWriter(logFile, os.Stderr))
	if Version == "dev" {
		if data, err := os.ReadFile("package.json"); err == nil {
			var pkg struct{ Version string }
			if json.Unmarshal(data, &pkg) == nil {
				Version = pkg.Version
			}
		}
	}
	executable, err := os.Executable()
	if err != nil {
		desktop.ShowError(err.Error())
		os.Exit(1)
	}
	options := bridge.Options{Home: *home, Executable: executable, AppPath: os.Getenv("KOBASHI_APP_PATH"), Version: Version, ReleaseDate: BuildDate, ControlToken: os.Getenv("KOBASHI_CONTROL_TOKEN"),
		Ports: bridge.Ports{Codex: 18921 + *offset, Control: 18922 + *offset, Claude: 18923 + *offset, Grok: 18924 + *offset, Antigravity: 18925 + *offset, WorkBuddy: 18926 + *offset}, Desktop: !*headless || os.Getenv("KOBASHI_APP_PATH") != ""}
	if *noStartup {
		options.Startup = func(bool) error { return nil }
	}
	if isolated {
		options.CodexHome = filepath.Join(*home, ".codex")
		options.WorkBuddyHome = filepath.Join(*home, ".workbuddy-ai")
		options.Startup = func(bool) error { return nil }
		var mu sync.Mutex
		env := map[string]string{}
		options.ReadEnvironment = func(key string) (*string, error) {
			mu.Lock()
			defer mu.Unlock()
			v, ok := env[key]
			if !ok {
				return nil, nil
			}
			return &v, nil
		}
		options.WriteEnvironment = func(key string, v *string) error {
			mu.Lock()
			defer mu.Unlock()
			if v == nil {
				delete(env, key)
			} else {
				env[key] = *v
			}
			return nil
		}
	}
	app, err := bridge.New(options)
	if err == nil && *grokPrepare {
		err = app.LoadGrokSession()
		if err == nil {
			var root, agentHome string
			root, agentHome, err = app.PrepareGrokProfile(context.Background())
			if err == nil {
				_ = json.NewEncoder(os.Stdout).Encode(map[string]string{"profile": root, "agentHome": agentHome})
			}
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if err == nil {
		if *grokOnly {
			err = app.StartGrokOnly()
		} else {
			err = app.Start()
		}
	}
	if err != nil {
		log.Print(err)
		desktop.ShowError(err.Error())
		os.Exit(1)
	}
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	go func() {
		select {
		case <-signals:
			_ = app.Stop()
		case <-app.Closed():
		}
	}()
	if options.AppPath != "" {
		// The Cocoa parent owns this pipe. EOF also cleans up after a parent crash.
		go func() {
			scanner := bufio.NewScanner(os.Stdin)
			for scanner.Scan() {
			}
			if err := scanner.Err(); err != nil {
				log.Print(err)
			}
			_ = app.Stop()
		}()
	}
	if *headless || *grokOnly {
		<-app.Closed()
	} else {
		if err = desktop.Run(app, *startup && app.Settings().CloseToTray); err != nil {
			desktop.ShowError(err.Error())
			log.Print(err)
		}
	}
	signal.Stop(signals)
	if stopErr := app.Stop(); err == nil {
		err = stopErr
	}
	if err != nil {
		log.Print(err)
		os.Exit(1)
	}
}

func bridgeLifetime(parent context.Context, pid int, interval time.Duration, alive func(int) bool) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(parent)
	if pid <= 0 {
		return ctx, cancel
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			if !alive(pid) {
				cancel()
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	return ctx, cancel
}

type primaryLogWriter struct{ primary, optional io.Writer }

func logWriter(primary, optional io.Writer) io.Writer {
	return primaryLogWriter{primary: primary, optional: optional}
}

func (w primaryLogWriter) Write(data []byte) (int, error) {
	n, err := w.primary.Write(data)
	if err != nil || n != len(data) {
		return n, err
	}
	// Windows GUI executables often have no valid stderr. Diagnostics must
	// still reach the private log file; console output is strictly best effort.
	_, _ = w.optional.Write(data)
	return n, nil
}
