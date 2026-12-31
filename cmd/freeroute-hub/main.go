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
	"freeroute-hub/internal/router"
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
	case "launch":
		fs := flag.NewFlagSet("launch", flag.ExitOnError)
		port := fs.String("port", "20128", "本地代理端口")
		_ = fs.Parse(os.Args[2:])
		if len(fs.Args()) == 0 {
			fmt.Fprintln(os.Stderr, "用法: freeroute-hub launch <dsh|modelscope|ollama> [--port port]")
			os.Exit(2)
		}
		target := fs.Args()[0]
		printLaunchSpec(target, cfg, *port)
	case "repl":
		fs := flag.NewFlagSet("repl", flag.ExitOnError)
		combo := fs.String("combo", "workbuddy", "目标 combo")
		_ = fs.Parse(os.Args[2:])
		runRepl(app, *combo)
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
		omni := provider.NewOmniRouteAdapter(cfg.BaseURL, cfg.ProxyKey, cfg.AdminToken, cfg.AdminTokenHeader, "", cfg.ProbeTimeout)
		omni.AllowUnverifiedBalance = cfg.AllowUnverifiedBalance
		adapter = omni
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
	if cfg.TLSCertFile != "" && cfg.TLSKeyFile != "" {
		log.Printf("TLS enabled: cert=%s key=%s (PR-25)", cfg.TLSCertFile, cfg.TLSKeyFile)
		if cfg.PublicURL != "" {
			log.Printf("Public URL: %s", cfg.PublicURL)
		}
		if err := httpSrv.ListenAndServeTLS(cfg.TLSCertFile, cfg.TLSKeyFile); err != nil && err != http.ErrServerClosed {
			return err
		}
		return nil
	}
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
  launch <dsh|modelscope|ollama> [--port port]   生成启动指令（PR-20）
  repl [--combo name]    试跑 combo 并打印结果（PR-24）
  version                输出版本

配置: 参见 .env.example（FR_MODE=sandbox 可零 Key 跑通全链路）`)
}

// printLaunchSpec outputs the launch command for a target platform (PR-20).
func printLaunchSpec(target string, cfg config.Config, port string) {
	baseURL := cfg.BaseURL
	if baseURL == "" {
		baseURL = "http://127.0.0.1:" + port
	}
	switch target {
	case "dsh":
		fmt.Printf("# dsh (DeepSeek Harness) 原生接入（PR-20）\n")
		fmt.Printf("export DSH_HOME=$HOME/.dsh\n")
		fmt.Printf("cat >> $DSH_HOME/cordis.patch.yml << 'EOF'\n")
		fmt.Printf("llmProvider:\n")
		fmt.Printf("  baseUrl: %s\n", baseURL)
		fmt.Printf("  apiKey: %s\n", cfg.ProxyKey)
		fmt.Printf("compat:\n")
		fmt.Printf("  maxTokensField: max_tokens\n")
		fmt.Printf("  supportsDeveloperRole: false\n")
		fmt.Printf("  thinkingFormat: deepseek\n")
		fmt.Printf("  supportsMidConvoToolChanges: true\n")
		fmt.Printf("reasoningEfforts: medium\n")
		fmt.Printf("auxiliaryModel: %s\n", cfg.BaseURL+"/v1")
		fmt.Printf("EOF\n")
		fmt.Printf("# 启动: dsh --launch\n")
		fmt.Printf("# 验证: curl -H 'x-deepseek-harness-session-id: test-123' %s/v1/chat/completions\n", baseURL)
	case "modelscope":
		fmt.Printf("# ModelScope 直连（PR-20）\n")
		fmt.Printf("export MODELSCOPE_API_KEY=<your-key>\n")
		fmt.Printf("export MODELSCOPE_BASE_URL=%s\n", baseURL)
		fmt.Printf("# dsh 启动: dsh --provider modelscope\n")
	case "ollama":
		fmt.Printf("# Ollama 本地兜底（PR-22）\n")
		fmt.Printf("ollama pull qwen3:14b\n")
		fmt.Printf("ollama serve &\n")
		fmt.Printf("# 验证: curl %s/api/tags\n", baseURL)
	default:
		fmt.Fprintf(os.Stderr, "未知目标: %s（可选: dsh | modelscope | ollama）\n", target)
		os.Exit(2)
	}
}

// runRepl runs a test request through the router and prints the result (PR-24).
func runRepl(app appBundle, comboName string) {
	res, err := app.Service.Router.Execute(context.Background(), router.RouteRequest{
		RequestID:      "repl-" + fmt.Sprint(time.Now().UnixNano()),
		ClientPlatform: "repl",
		RequestedModel: comboName,
		Messages:       []provider.Message{{Role: "user", Content: "repl 试跑: 请回复 OK"}},
	})
	if err != nil {
		printError(err)
		return
	}
	out := map[string]any{
		"finalModel":    res.Trace.FinalModel,
		"finalProvider": res.Trace.FinalProvider,
		"status":        res.Trace.Status,
		"hops":          len(res.Trace.Hops),
		"switches":      len(res.Switches),
		"latencyMs":     res.Trace.TotalLatencyMs,
		"response":      res.Response.Content,
	}
	printEnvelope(out, 0)
}
