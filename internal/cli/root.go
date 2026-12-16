package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"aisuan/internal/checktools"
	"aisuan/internal/collector"
	"aisuan/internal/contract"
)

// exitError 携带进程退出码与（可选）错误消息，由 execute 统一映射。
type exitError struct {
	code int
	msg  string
}

func (e *exitError) Error() string { return e.msg }

// rootOpts 汇总根命令的全部 flag。
type rootOpts struct {
	mock, json, verbose bool
	output, config      string

	cpu, memory, disk, network, gpu, bmc, raid, motherboard, all, ecc bool
}

// Execute 是 CLI 的进程入口：os.Exit(cli.Execute())。
func Execute() int {
	return execute(os.Args[1:], os.Stdout)
}

// execute 以注入参数与输出执行 CLI，返回进程退出码（测试用）。
func execute(args []string, out io.Writer) int {
	root := newRootCmd(out)
	root.SetArgs(args)
	root.SetOut(out)
	root.SetErr(out)
	root.SilenceUsage = true
	root.SilenceErrors = true

	if err := root.Execute(); err != nil {
		var ee *exitError
		if errors.As(err, &ee) {
			if ee.msg != "" {
				fmt.Fprintln(out, ee.msg)
			}
			return ee.code
		}
		fmt.Fprintln(out, err.Error())
		return contract.ExitError
	}
	return contract.ExitOK
}

// newRootCmd 构建命令树并注入输出 writer。
func newRootCmd(out io.Writer) *cobra.Command {
	var opts rootOpts

	root := &cobra.Command{
		Use:   "aisuan",
		Short: "Ubuntu Server 服务器交付验收与硬件诊断工具",
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 && cmd.Flags().NFlag() == 0 {
				return cmd.Help()
			}
			return runCollect(&opts, out)
		},
	}

	// 持久 flag（--output/--config 为 M2 预留，M1 不生效）。
	root.PersistentFlags().BoolVar(&opts.mock, "mock", false, "使用模拟数据（确定性样例）")
	root.PersistentFlags().BoolVar(&opts.json, "json", false, "输出 JSON 报告")
	root.PersistentFlags().BoolVar(&opts.verbose, "verbose", false, "输出详细日志（M1 预留）")
	root.PersistentFlags().StringVar(&opts.output, "output", "", "报告输出路径（M2 预留）")
	root.PersistentFlags().StringVar(&opts.config, "config", "", "配置文件路径（M2 预留）")

	// 查询 flag（互斥，恰好一个）。
	root.Flags().BoolVar(&opts.cpu, "cpu", false, "采集 CPU 模块")
	root.Flags().BoolVar(&opts.memory, "memory", false, "采集内存模块")
	root.Flags().BoolVar(&opts.disk, "disk", false, "采集磁盘模块")
	root.Flags().BoolVar(&opts.network, "network", false, "采集网卡模块")
	root.Flags().BoolVar(&opts.gpu, "gpu", false, "采集 GPU 模块")
	root.Flags().BoolVar(&opts.bmc, "bmc", false, "采集 BMC 模块")
	root.Flags().BoolVar(&opts.raid, "raid", false, "采集 RAID 模块")
	root.Flags().BoolVar(&opts.motherboard, "motherboard", false, "采集主板模块")
	root.Flags().BoolVar(&opts.all, "all", false, "采集全部模块")
	root.Flags().BoolVar(&opts.ecc, "ecc", false, "采集 GPU 时展开 ECC 错误计数（仅 --gpu）")

	root.AddCommand(newCheckToolsCmd(out))
	return root
}

// newCheckToolsCmd 构建 check-tools 子命令。
func newCheckToolsCmd(out io.Writer) *cobra.Command {
	return &cobra.Command{
		Use:   "check-tools",
		Short: "检测依赖工具是否存在",
		RunE: func(cmd *cobra.Command, args []string) error {
			tools := checktools.Detect(collector.RequiredTools(), nil)
			renderToolchain(out, tools)
			return &exitError{code: checktools.Status(tools)}
		},
	}
}

// runCollect 校验参数、采集、渲染，并映射退出码。
func runCollect(o *rootOpts, out io.Writer) error {
	names, err := o.selectedModules()
	if err != nil {
		return &exitError{code: contract.ExitError, msg: err.Error()}
	}
	if o.ecc && !o.gpu {
		return &exitError{code: contract.ExitError, msg: "--ecc 仅可与 --gpu 同时使用"}
	}

	mode := contract.ModeReal
	if o.mock {
		mode = contract.ModeMock
	}

	report, err := collector.CollectReport(context.Background(), mode, names, o.ecc)
	if err != nil {
		return &exitError{code: contract.ExitError, msg: err.Error()}
	}

	if o.json {
		b, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			return &exitError{code: contract.ExitError, msg: err.Error()}
		}
		fmt.Fprintln(out, string(b))
	} else {
		renderReport(out, report)
	}

	for _, m := range report.Modules {
		if m.Status != contract.ModuleOK {
			return &exitError{code: contract.ExitPartial}
		}
	}
	return nil
}

// selectedModules 解析互斥的查询 flag，返回要采集的模块名（空切片表示全部）。
func (o *rootOpts) selectedModules() ([]string, error) {
	names := []string{}
	if o.cpu {
		names = append(names, "cpu")
	}
	if o.memory {
		names = append(names, "memory")
	}
	if o.disk {
		names = append(names, "disk")
	}
	if o.network {
		names = append(names, "network")
	}
	if o.gpu {
		names = append(names, "gpu")
	}
	if o.bmc {
		names = append(names, "bmc")
	}
	if o.raid {
		names = append(names, "raid")
	}
	if o.motherboard {
		names = append(names, "motherboard")
	}

	if o.all {
		if len(names) > 0 {
			return nil, fmt.Errorf("--all 与单项查询 flag 互斥")
		}
		return nil, nil
	}
	switch len(names) {
	case 0:
		return nil, fmt.Errorf("需指定一个查询模块（--all 或 --<模块>）")
	case 1:
		return names, nil
	default:
		return nil, fmt.Errorf("查询 flag 互斥，只能指定一个")
	}
}
