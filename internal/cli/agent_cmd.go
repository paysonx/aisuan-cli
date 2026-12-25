package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	goruntime "runtime"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"aisuan/internal/contract"
)

// agentTransport 抽象节点心跳上报传输；生产环境使用 HTTP，测试可注入假实现。
type agentTransport interface {
	Post(ctx context.Context, endpoint string, report contract.NodeReport) error
}

// agentTransportFunc 便于把函数适配为 agentTransport（测试注入用）。
type agentTransportFunc func(ctx context.Context, endpoint string, report contract.NodeReport) error

func (f agentTransportFunc) Post(ctx context.Context, endpoint string, report contract.NodeReport) error {
	return f(ctx, endpoint, report)
}

// httpAgentTransport 通过 POST JSON 把节点心跳上报到服务器。
type httpAgentTransport struct {
	Client *http.Client
}

func newHTTPAgentTransport() *httpAgentTransport {
	return &httpAgentTransport{Client: &http.Client{Timeout: 10 * time.Second}}
}

// Post 向 endpoint 发送一次 NodeReport；非 2xx 状态视为失败，供上层按 interval 重试。
func (t *httpAgentTransport) Post(ctx context.Context, endpoint string, report contract.NodeReport) error {
	body, err := json.Marshal(report)
	if err != nil {
		return fmt.Errorf("序列化节点心跳失败: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("构造节点心跳请求失败: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	client := t.Client
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("请求 %s 失败: %w", endpoint, err)
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(respBody))
		if msg != "" {
			return fmt.Errorf("服务器返回状态码 %d: %s", resp.StatusCode, msg)
		}
		return fmt.Errorf("服务器返回状态码 %d", resp.StatusCode)
	}
	return nil
}

// agentTransportOrDefault 返回 runtime 注入的传输；未注入时使用真实 HTTP 传输。
func (r *runtime) agentTransportOrDefault() agentTransport {
	if r != nil && r.AgentTransport != nil {
		return r.AgentTransport
	}
	return newHTTPAgentTransport()
}

// agentJSONEvent 是 agent 上报事件（--json 模式下每行一个 JSON 对象）。
type agentJSONEvent struct {
	SchemaVersion string               `json:"schema_version"`
	OK            bool                 `json:"ok"`
	Endpoint      string               `json:"endpoint"`
	MachineID     string               `json:"machine_id"`
	Hostname      string               `json:"hostname,omitempty"`
	SentinelAt    string               `json:"sentinel_at,omitempty"`
	Interval      string               `json:"interval,omitempty"`
	Report        *contract.NodeReport `json:"report,omitempty"`
	Error         string               `json:"error,omitempty"`
}

// agentUnitJSON 是 agent --print-unit --json 的输出结构。
type agentUnitJSON struct {
	SchemaVersion   string `json:"schema_version"`
	MachineID       string `json:"machine_id"`
	MachineIDSource string `json:"machine_id_source"`
	Executable      string `json:"executable"`
	Server          string `json:"server"`
	Interval        string `json:"interval"`
	Unit            string `json:"unit"`
}

// newAgentCmd 构建 `aisuan agent` 子命令：循环上报节点心跳，或打印 systemd unit 模板。
func newAgentCmd(out io.Writer, opts *rootOpts, rt *runtime) *cobra.Command {
	var server string
	var interval time.Duration
	var printUnit bool
	var once bool
	cmd := &cobra.Command{
		Use:    "agent",
		Hidden: true,
		Short:  "节点心跳上报（POST /api/v1/beacon）与 systemd unit 模板",
		Long: "循环向 <server>/api/v1/beacon POST 节点心跳载荷（NodeReport：机器标识/主机名/IP/OS/时间），\n" +
			"失败按 --interval 周期重试，不忙等、不退避死循环；Ctrl+C 或 SIGTERM 退出。\n" +
			"使用 --print-unit 打印包含 ExecStart 与 Restart=always 的 systemd unit 模板文本（不发起上报）。\n" +
			"使用 --once 只上报一次并返回（成功 0，失败 1）；使用 --json 时输出结构化 JSON（循环模式为逐行 JSON/NDJSON）。",
		Example: "  aisuan agent --server http://10.0.0.1:8080\n" +
			"  aisuan agent --server http://10.0.0.1:8080 --once --json\n" +
			"  aisuan agent --print-unit --server http://10.0.0.1:8080 --json",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			asJSON := opts != nil && opts.json
			if printUnit {
				execPath := agentExecutablePath(rt)
				if asJSON {
					id := machineIDResult(opts)
					return writeJSONResult(out, agentUnitJSON{
						SchemaVersion:   jsonSchemaVersion,
						MachineID:       id.ID,
						MachineIDSource: id.Source,
						Executable:      execPath,
						Server:          strings.TrimSpace(server),
						Interval:        interval.String(),
						Unit:            agentUnitText(execPath, strings.TrimSpace(server), interval),
					})
				}
				fmt.Fprint(out, agentUnitText(execPath, strings.TrimSpace(server), interval))
				return nil
			}
			endpoint, err := agentBeaconEndpoint(server)
			if err != nil {
				return &exitError{code: contract.ExitError, msg: err.Error()}
			}
			if interval <= 0 {
				return &exitError{code: contract.ExitError, msg: fmt.Sprintf("无效的上报间隔 %s：--interval 必须大于 0", interval)}
			}
			ctx := cmd.Context()
			if ctx == nil {
				ctx = context.Background()
			}
			ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
			defer stop()
			if rt == nil {
				rt = defaultRuntime()
			}
			transport := rt.agentTransportOrDefault()
			build := func() contract.NodeReport {
				return buildNodeReport(opts, rt, rt.now())
			}

			if once {
				report := build()
				postErr := transport.Post(ctx, endpoint, report)
				if asJSON {
					ev := agentJSONEvent{SchemaVersion: jsonSchemaVersion, OK: postErr == nil, Endpoint: endpoint, MachineID: report.MachineID, Hostname: report.Hostname, SentinelAt: report.SentinelAt, Interval: interval.String(), Report: &report}
					if postErr != nil {
						ev.Error = postErr.Error()
					}
					if werr := writeJSONResult(out, ev); werr != nil {
						return werr
					}
					if postErr != nil {
						return &exitError{code: contract.ExitError, msg: postErr.Error()}
					}
					return nil
				}
				if postErr != nil {
					fmt.Fprintf(out, "上报失败（%s）: %v\n", endpoint, postErr)
					return &exitError{code: contract.ExitError, msg: postErr.Error()}
				}
				fmt.Fprintf(out, "上报成功：机器=%s 时间=%s -> %s\n", report.MachineID, report.SentinelAt, endpoint)
				return nil
			}

			ticker := time.NewTicker(interval)
			defer ticker.Stop()
			if asJSON {
				if err := runAgentLoopJSON(ctx, endpoint, interval, transport, build, ticker.C, out); err != nil {
					return &exitError{code: contract.ExitError, msg: err.Error()}
				}
				return nil
			}
			fmt.Fprintf(out, "开始节点心跳上报：机器=%s 目标=%s 间隔=%s（Ctrl+C 停止）\n",
				machineID(opts), endpoint, interval)
			if err := runAgentLoop(ctx, endpoint, interval, transport, build, ticker.C, out); err != nil {
				return &exitError{code: contract.ExitError, msg: err.Error()}
			}
			fmt.Fprintln(out, "节点心跳上报已停止。")
			return nil
		},
	}
	cmd.Flags().StringVar(&server, "server", "", "上报服务器地址（例如 http://10.0.0.1:8080）")
	cmd.Flags().DurationVar(&interval, "interval", 30*time.Second, "上报/失败重试间隔（默认 30s）")
	cmd.Flags().BoolVar(&printUnit, "print-unit", false, "打印 systemd unit 模板文本（不发起上报）")
	cmd.Flags().BoolVar(&once, "once", false, "只上报一次并退出（成功 0，失败 1）")
	return cmd
}

// runAgentLoopJSON 与 runAgentLoop 行为一致，但每次上报以一行 JSON 对象输出。
func runAgentLoopJSON(ctx context.Context, endpoint string, interval time.Duration, transport agentTransport, build func() contract.NodeReport, ticks <-chan time.Time, out io.Writer) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if transport == nil {
		return errors.New("节点心跳上报失败：未配置上报传输")
	}
	if build == nil {
		return errors.New("节点心跳上报失败：未配置载荷构建函数")
	}
	if ticks == nil {
		return errors.New("节点心跳上报失败：未配置心跳滴答通道")
	}
	if out == nil {
		out = io.Discard
	}
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)
	for {
		if ctx.Err() != nil {
			return nil
		}
		report := build()
		err := transport.Post(ctx, endpoint, report)
		ev := agentJSONEvent{SchemaVersion: jsonSchemaVersion, Endpoint: endpoint, MachineID: report.MachineID, Hostname: report.Hostname, SentinelAt: report.SentinelAt, Interval: interval.String(), Report: &report}
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return nil
			}
			ev.Error = err.Error()
		} else {
			ev.OK = true
		}
		if werr := enc.Encode(ev); werr != nil {
			return werr
		}
		if ctx.Err() != nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticks:
		}
	}
}

// now 返回运行时时钟（未注入时使用 time.Now）。
func (r *runtime) now() time.Time {
	if r != nil && r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

// agentExecutablePath 返回 ExecStart 使用的可执行文件路径。
func agentExecutablePath(rt *runtime) string {
	if rt != nil && rt.Executable != nil {
		if p, err := rt.Executable(); err == nil && strings.TrimSpace(p) != "" {
			return p
		}
	}
	if p, err := os.Executable(); err == nil && strings.TrimSpace(p) != "" {
		return p
	}
	return "/usr/local/bin/aisuan"
}

// agentUnitText 生成 systemd unit 模板文本；server 为空时保留占位符。
func agentUnitText(execPath, server string, interval time.Duration) string {
	if strings.TrimSpace(execPath) == "" {
		execPath = "/usr/local/bin/aisuan"
	}
	if interval <= 0 {
		interval = 30 * time.Second
	}
	serverPart := "<SERVER_URL>"
	if strings.TrimSpace(server) != "" {
		serverPart = strings.TrimSpace(server)
	}
	return fmt.Sprintf(`# 保存为 /etc/systemd/system/aisuan-agent.service 后执行：
#   systemctl daemon-reload && systemctl enable --now aisuan-agent
[Unit]
Description=AISUAN 节点心跳上报服务
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
ExecStart=%s agent --server %s --interval %s
Restart=always
RestartSec=5
# 上报失败按 --interval 周期重试，不忙等。

[Install]
WantedBy=multi-user.target
`, execPath, serverPart, interval)
}

// agentBeaconEndpoint 校验服务器地址并拼接 /api/v1/beacon。
func agentBeaconEndpoint(server string) (string, error) {
	trimmed := strings.TrimSpace(server)
	if trimmed == "" {
		return "", errors.New("缺少 --server：请指定上报服务器地址，例如 `aisuan agent --server http://127.0.0.1:8080`")
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", fmt.Errorf("无效的服务器地址 %q：需以 http:// 或 https:// 开头并包含主机", server)
	}
	return strings.TrimRight(trimmed, "/") + "/api/v1/beacon", nil
}

// buildNodeReport 采集并组装节点心跳载荷（机器标识复用现有 --machine-id/主机名机制），
// 并从本地任务/交付流程状态派生轻量进度摘要。
func buildNodeReport(opts *rootOpts, rt *runtime, now time.Time) contract.NodeReport {
	hostname, err := os.Hostname()
	if err != nil || strings.TrimSpace(hostname) == "" {
		hostname = defaultMachineID()
	}
	return contract.NodeReport{
		MachineID:  machineID(opts),
		Hostname:   hostname,
		IPs:        agentIPs(),
		OS:         agentOS(),
		SentinelAt: now.Format(time.RFC3339),
		Progress:   agentProgress(opts, rt),
	}
}

// agentProgress 从本地运行时状态派生心跳进度摘要：
// 有正在运行的压测任务时上报 stress/running；否则读交付流程状态，
// 有进行中的分区时上报 delivery/running；都没有时上报 idle/pending。
// 进度摘要只读本地状态，读取失败按空闲处理，绝不影响心跳上报。
func agentProgress(opts *rootOpts, rt *runtime) *contract.ProgressSummary {
	if rt == nil || rt.Store == nil {
		return idleProgressSummary()
	}
	if tasks, err := rt.Store.List(); err == nil {
		for _, t := range tasks {
			if t == nil || t.Status != contract.TaskRunning {
				continue
			}
			detail := "压测任务运行中"
			if typ := strings.TrimSpace(t.Type); typ != "" {
				detail = fmt.Sprintf("压测任务运行中：%s", typ)
			}
			return &contract.ProgressSummary{
				Phase:  "stress",
				Step:   "stress",
				Status: "running",
				Detail: detail,
				// 任务耗时取决于工具参数与实机情况，本地无法可靠换算完成百分比，保持 0。
				Percent: 0,
			}
		}
	}
	if state, err := loadDeliveryState(opts, rt); err == nil && state != nil {
		completed := 0
		for _, p := range contract.Phases() {
			switch state.Phases[p].Status {
			case contract.PhaseDone, contract.PhaseSkipped:
				completed++
			}
		}
		for _, p := range contract.Phases() {
			rec := state.Phases[p]
			if rec.Status != contract.PhaseInProgress {
				continue
			}
			detail := strings.TrimSpace(rec.Detail)
			if detail == "" {
				detail = p.Label() + "进行中"
			}
			return &contract.ProgressSummary{
				Phase:   "delivery",
				Step:    progressStepForPhase(p),
				Status:  "running",
				Detail:  detail,
				Percent: completed * 100 / len(contract.Phases()),
			}
		}
	}
	return idleProgressSummary()
}

// idleProgressSummary 返回无运行中任务/流程时的进度摘要。
func idleProgressSummary() *contract.ProgressSummary {
	return &contract.ProgressSummary{Phase: "idle", Status: "pending", Percent: 0}
}

// progressStepForPhase 把交付流程分区映射为服务端步骤标识。
func progressStepForPhase(p contract.Phase) string {
	switch p {
	case contract.PhasePrecheck:
		return "precheck"
	case contract.PhaseCollect:
		return "collect"
	case contract.PhaseStressPrep:
		return "stress-plan"
	case contract.PhaseStress:
		return "stress"
	case contract.PhaseReview:
		return "second-collect"
	case contract.PhaseReport:
		return "report"
	default:
		return ""
	}
}

// agentIPs 枚举本机 IP：优先非回环、非链路本地地址，否则回退回环地址，均无时返回空切片。
func agentIPs() []string {
	ifaces, err := net.Interfaces()
	globalSet := map[string]bool{}
	fallbackSet := map[string]bool{}
	if err == nil {
		for _, iface := range ifaces {
			addrs, addrErr := iface.Addrs()
			if addrErr != nil {
				continue
			}
			for _, addr := range addrs {
				var ip net.IP
				switch v := addr.(type) {
				case *net.IPNet:
					ip = v.IP
				case *net.IPAddr:
					ip = v.IP
				default:
					continue
				}
				if ip == nil {
					continue
				}
				if ip4 := ip.To4(); ip4 != nil {
					ip = ip4
				}
				text := ip.String()
				fallbackSet[text] = true
				if ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() || ip.IsMulticast() {
					continue
				}
				globalSet[text] = true
			}
		}
	}
	pick := func(set map[string]bool) []string {
		out := make([]string, 0, len(set))
		for ip := range set {
			out = append(out, ip)
		}
		sort.Strings(out)
		return out
	}
	if len(globalSet) > 0 {
		return pick(globalSet)
	}
	if len(fallbackSet) > 0 {
		return pick(fallbackSet)
	}
	return []string{}
}

// agentOS 读取 /etc/os-release 的 PRETTY_NAME，读取失败时回退 GOOS。
func agentOS() string {
	b, err := os.ReadFile("/etc/os-release")
	if err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(line, "PRETTY_NAME=") {
				name := strings.Trim(strings.TrimPrefix(line, "PRETTY_NAME="), `"`)
				if strings.TrimSpace(name) != "" {
					return name
				}
			}
		}
	}
	return goruntime.GOOS
}

// runAgentLoop 循环上报节点心跳：立即上报一次，失败记录后等待下一个 tick 重试；
// tick 由调用方注入（CLI 使用 interval ticker，测试可手动推进），ctx 取消即退出。
func runAgentLoop(ctx context.Context, endpoint string, interval time.Duration, transport agentTransport, build func() contract.NodeReport, ticks <-chan time.Time, out io.Writer) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if transport == nil {
		return errors.New("节点心跳上报失败：未配置上报传输")
	}
	if build == nil {
		return errors.New("节点心跳上报失败：未配置载荷构建函数")
	}
	if ticks == nil {
		return errors.New("节点心跳上报失败：未配置心跳滴答通道")
	}
	if out == nil {
		out = io.Discard
	}
	for {
		if ctx.Err() != nil {
			return nil
		}
		report := build()
		err := transport.Post(ctx, endpoint, report)
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return nil
			}
			fmt.Fprintf(out, "上报失败（%s），将在 %s 后重试: %v\n", endpoint, interval, err)
		} else {
			fmt.Fprintf(out, "上报成功：机器=%s 时间=%s -> %s\n", report.MachineID, report.SentinelAt, endpoint)
		}
		if ctx.Err() != nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticks:
		}
	}
}
