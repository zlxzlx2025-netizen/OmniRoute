// OmniRoute 智能流量调度平台：单一可执行文件，用子命令启动各个组件。
//
//	omniroute all        在一个进程内启动全部组件（演示推荐）
//	omniroute gateway    数据面网关
//	omniroute control    控制面（含前端）
//	omniroute sim        模拟集群
//	omniroute loadgen    流量发生器
//	omniroute observer   观测汇聚
//	omniroute hash       计算名单的加盐哈希
package main

import (
	"context"
	"flag"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/zlxzlx2025-netizen/omniroute/internal/control"
	"github.com/zlxzlx2025-netizen/omniroute/internal/gateway"
	"github.com/zlxzlx2025-netizen/omniroute/internal/loadgen"
	"github.com/zlxzlx2025-netizen/omniroute/internal/observer"
	"github.com/zlxzlx2025-netizen/omniroute/internal/sim"
	"github.com/zlxzlx2025-netizen/omniroute/pkg/extract"
	"github.com/zlxzlx2025-netizen/omniroute/pkg/hashx"
)

var version = "0.1.0"

type flags struct {
	configDir    string
	dataDir      string
	webDir       string
	host         string
	gatewayAddr  string
	gatewayAdmin string
	controlAddr  string
	simAdmin     string
	loadgenAddr  string
	observerAddr string
	sampleRate   float64
}

func (f *flags) url(addr string) string {
	if strings.HasPrefix(addr, ":") {
		return "http://" + f.host + addr
	}
	return "http://" + addr
}

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo})))
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	cmd := os.Args[1]
	if cmd == "hash" {
		runHash(os.Args[2:])
		return
	}
	if cmd == "version" || cmd == "-v" || cmd == "--version" {
		fmt.Println("omniroute", version)
		return
	}

	var f flags
	fs := flag.NewFlagSet(cmd, flag.ExitOnError)
	fs.StringVar(&f.configDir, "configs", "configs", "配置目录")
	fs.StringVar(&f.dataDir, "data", "data", "运行数据目录")
	fs.StringVar(&f.webDir, "web", "", "前端静态文件目录（缺省使用内嵌前端）")
	fs.StringVar(&f.host, "host", "127.0.0.1", "组件间互相访问使用的主机名")
	fs.StringVar(&f.gatewayAddr, "gateway-addr", ":8080", "网关业务入口")
	fs.StringVar(&f.gatewayAdmin, "gateway-admin", ":8081", "网关管理接口")
	fs.StringVar(&f.controlAddr, "control-addr", ":9090", "控制面地址")
	fs.StringVar(&f.simAdmin, "sim-admin", ":9200", "模拟集群管理接口")
	fs.StringVar(&f.loadgenAddr, "loadgen-addr", ":9300", "流量发生器管理接口")
	fs.StringVar(&f.observerAddr, "observer-addr", ":9400", "观测汇聚地址")
	fs.Float64Var(&f.sampleRate, "sample", 0.01, "背景流量完整链路抽样比例")
	_ = fs.Parse(os.Args[2:])

	raiseFileLimit()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	runners := map[string]func(context.Context, *flags) error{
		"gateway":  runGateway,
		"control":  runControl,
		"sim":      runSim,
		"loadgen":  runLoadgen,
		"observer": runObserver,
	}
	if cmd == "all" {
		errc := make(chan error, len(runners))
		for _, name := range []string{"observer", "sim", "control", "gateway", "loadgen"} {
			name, run := name, runners[name]
			go func() { errc <- fmt.Errorf("%s: %w", name, run(ctx, &f)) }()
		}
		printBanner(&f)
		select {
		case err := <-errc:
			slog.Error("组件退出", "err", err)
			os.Exit(1)
		case <-ctx.Done():
		}
		return
	}
	run, ok := runners[cmd]
	if !ok {
		usage()
		os.Exit(2)
	}
	if err := run(ctx, &f); err != nil {
		slog.Error("退出", "err", err)
		os.Exit(1)
	}
}

func runGateway(ctx context.Context, f *flags) error {
	return gateway.Run(ctx, gateway.Options{
		Addr: f.gatewayAddr, AdminAddr: f.gatewayAdmin,
		ControlURL: f.url(f.controlAddr), ObserverURL: f.url(f.observerAddr), SampleRate: f.sampleRate,
	})
}

func runControl(ctx context.Context, f *flags) error {
	var web fs.FS
	if f.webDir != "" {
		web = os.DirFS(f.webDir)
	} else {
		web = embeddedWeb()
	}
	return control.Run(ctx, control.Options{
		Addr: f.controlAddr, ConfigDir: f.configDir, DataDir: f.dataDir,
		SimURL: f.url(f.simAdmin), GatewayURL: f.url(f.gatewayAddr), GatewayAdmin: f.url(f.gatewayAdmin),
		LoadgenURL: f.url(f.loadgenAddr), ObserverURL: f.url(f.observerAddr), Web: web,
	})
}

func runSim(ctx context.Context, f *flags) error {
	return sim.Run(ctx, sim.Options{
		TopologyFile: filepath.Join(f.configDir, "topology.json"),
		AdminAddr:    f.simAdmin, ObserverURL: f.url(f.observerAddr),
	})
}

func runLoadgen(ctx context.Context, f *flags) error {
	return loadgen.Run(ctx, loadgen.Options{
		Addr: f.loadgenAddr, ConfigFile: filepath.Join(f.configDir, "loadgen.json"), TargetURL: f.url(f.gatewayAddr),
		ReadyURL: f.url(f.gatewayAdmin) + "/readyz",
	})
}

func runObserver(ctx context.Context, f *flags) error {
	return observer.Run(ctx, observer.Options{Addr: f.observerAddr, DataDir: f.dataDir})
}

// runHash 计算号码的加盐哈希，用于维护 hashed_set 类型的名单。
func runHash(args []string) {
	fs := flag.NewFlagSet("hash", flag.ExitOnError)
	salt := fs.String("salt", "", "盐值（必须与数据集配置一致）")
	_ = fs.Parse(args)
	if *salt == "" || fs.NArg() == 0 {
		fmt.Fprintln(os.Stderr, "用法：omniroute hash -salt <盐值> <号码>...")
		os.Exit(2)
	}
	for _, v := range fs.Args() {
		fmt.Println(hashx.SaltedSHA256(*salt, extract.NormalizeMSISDN(v)))
	}
}

func printBanner(f *flags) {
	fmt.Fprintf(os.Stderr, `
  ╔══════════════════════════════════════════════════╗
  ║   OmniRoute 智能流量调度平台  v%-18s║
  ╚══════════════════════════════════════════════════╝
   控制台 / 监控大屏 / 演示主舞台  %s
   网关业务入口                    %s

`, version, f.url(f.controlAddr), f.url(f.gatewayAddr))
}

func usage() {
	fmt.Fprint(os.Stderr, `OmniRoute 智能流量调度平台

用法：omniroute <命令> [参数]

命令：
  all        在一个进程内启动全部组件（演示推荐）
  gateway    数据面网关
  control    控制面（含前端）
  sim        模拟集群
  loadgen    流量发生器
  observer   观测汇聚
  hash       计算名单的加盐哈希
  version    显示版本

查看某个命令的参数：omniroute <命令> -h
`)
}
