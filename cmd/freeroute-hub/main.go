// Command freeroute-hub is the P0 control plane and CLI for FreeRoute Hub.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"freeroute-hub/internal/apix"
	"freeroute-hub/internal/config"
	"freeroute-hub/internal/domain"
	"freeroute-hub/internal/httpapi"
	"freeroute-hub/internal/provider"
	"freeroute-hub/internal/service"
	"freeroute-hub/internal/store"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("启动配置校验失败: %v", err)
	}
	app := buildApp(cfg)
	switch os.Args[1] {
	case "serve":
		if err := serve(cfg, app); err != nil {
			log.Fatal(err)
		}
	case "doctor":
		fs := flag.NewFlagSet("doctor", flag.ExitOnError)
		output := fs.String("output", "text", "输出格式：text | json")
		combo := fs.String("combo", "", "目标 combo（默认 workbuddy）")
		_ = fs.Parse(os.Args[2:])
		runDoctor(cfg, app, *output, *combo)
	case "baseline":
		fs := flag.NewFlagSet("baseline", flag.ExitOnError)
		_ = fs.Parse(os.Args[2:])
		printEnvelope(app.Service.BuildBaseline(), 0)
	case "snippet":
		fs := flag.NewFlagSet("snippet", flag.ExitOnError)
		client := fs.String("client", "workbuddy", "workbuddy | dsh | feishu | doubao | agent")
		combo := fs.String("combo", "workbuddy", "命名 combo")
		reveal := fs.Bool("reveal", false, "导出明文 Key（仅 Admin）")
		_ = fs.Parse(os.Args[2:])
		res, err := app.Service.GenerateSnippet(domain.RoleAdmin, service.SnippetInput{
			Client: *client, ComboName: *combo, Key: cfg.ProxyKey, RevealKey: *reveal,
		})
		if err != nil {
			printError(err)
			return
		}
		fmt.Println(res.Snippet)
	case "probe":
		fs := flag.NewFlagSet("probe", flag.ExitOnError)
		inst := fs.String("instance", "", "实例 ID")
		_ = fs.Parse(os.Args[2:])
		id := *inst
		if id == "" {
			for k := range app.Service.Store.Instances() {
				id = k
				break
			}
		}
		res, err := app.Service.ProbeInstance(context.Background(), id)
		if err != nil && res.ErrorCode != apix.AdminAuthRequired {
			printError(err)
			return
		}
		printEnvelope(res, 0)
	case "version":
		fmt.Println(httpapi.AppVersion)
	default:
		usage()
		os.Exit(2)
	}
}

type appBundle struct {
	Service *service.Service
	Adapter provider.Adapter
	Store   *store.MemoryStore
}

func buildApp(cfg config.Config) appBundle {
	s := store.NewMemoryStore()
	var adapter provider.Adapter
	if cfg.Mode == "sandbox" {
		store.SeedSandbox(s, cfg.BaseURL, "sandbox:FR_PROXY_KEY")
		adapter = provider.NewSandboxAdapter()
	} else {
		adapter = provider.NewOmniRouteAdapter(cfg.BaseURL, cfg.ProxyKey, cfg.AdminToken, cfg.AdminTokenHeader, "/api/health", cfg.ProbeTimeout)
	}
	return appBundle{
		Service: service.New(cfg, s, adapter),
		Adapter: adapter,
		Store:   s,
	}
}

func serve(cfg config.Config, app appBundle) error {
	srv := httpapi.New(cfg, app.Service)
	httpSrv := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           srv,
		ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shutdown)
	}()
	log.Printf("FreeRoute Hub %s | mode=%s | listen=http://%s | auth=%s", httpapi.AppVersion, cfg.Mode, cfg.ListenAddr, cfg.AuthMode)
	if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		return err
	}
	return nil
}

func runDoctor(cfg config.Config, app appBundle, output, combo string) {
	res, err := app.Service.RunDoctor(context.Background(), domain.RoleAdmin, "", combo)
	if err != nil {
		printError(err)
		return
	}
	exitCode := 0
	if res.Report.Status == "block" {
		exitCode = 1
	}
	if output == "json" {
		printEnvelope(res.Report, exitCode)
		return
	}
	fmt.Printf("体检报告 %s | 状态: %s | 扣费: %.4f\n", res.Report.ID, res.Report.Status, res.Report.BillingDelta)
	for _, c := range res.Report.Checks {
		fmt.Printf("[%s] %s: %s", strings.ToUpper(c.Status), c.Name, c.Message)
		if c.FixCommand != "" {
			fmt.Printf(" | 修复: %s", c.FixCommand)
		}
		fmt.Println()
	}
	if exitCode != 0 {
		os.Exit(exitCode)
	}
}

func printEnvelope(data any, exitCode int) {
	b, _ := json.MarshalIndent(apix.DataResponse{OK: true, Data: data}, "", "  ")
	fmt.Println(string(b))
	if exitCode != 0 {
		os.Exit(exitCode)
	}
}

func printError(err error) {
	ae := apix.AsAppError(err)
	if ae == nil {
		fmt.Fprintf(os.Stderr, "%s\n", err)
		os.Exit(1)
	}
	b, _ := json.MarshalIndent(apix.ErrorResponse{
		OK: false, Error: apix.ErrorBody{Code: ae.Code, Message: ae.Message},
	}, "", "  ")
	fmt.Fprintln(os.Stderr, string(b))
	os.Exit(1)
}

func usage() {
	fmt.Println(`FreeRoute Hub P0 控制面
用法: freeroute-hub <command> [flags]

  serve                  启动 HTTP 控制面 + /v1 四协议兼容网关与 Web UI
  doctor [--output json] [--combo name]   运行 EX-27 五项体检（含 P0 四项必测）
  baseline               输出 PR-10 实测基线表
  snippet --client workbuddy|dsh|... --combo name [--reveal]   生成配置片段（PR-07）
  probe [--instance id]  双通道探活（PR-01）
  version                输出版本

配置: 参见 .env.example（FR_MODE=sandbox 可零 Key 跑通全链路）`)
}
